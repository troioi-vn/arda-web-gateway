package gateway

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// The manager lock protects subscription, replay and live delivery together.
// Only the manager sends to or closes a subscriber's channel.
func (m *Manager) Subscribe() (<-chan TerminalEvent, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch := make(chan TerminalEvent, 64)
	m.clients[ch] = struct{}{}
	m.metrics.IncWSConnections()
	ch <- m.eventLocked("session.status", strings.Join(m.output.chunks, ""))
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.removeLocked(ch)
	}
}

func (m *Manager) removeLocked(ch chan TerminalEvent) {
	if _, ok := m.clients[ch]; ok {
		delete(m.clients, ch)
		close(ch)
		m.metrics.DecWSConnections()
	}
}

func (m *Manager) eventLocked(kind, text string) TerminalEvent {
	st := m.statusLocked()
	event := TerminalEvent{Event: kind, SessionID: st.SessionID, Connected: st.Connected, PrivateInput: st.PrivateInput,
		Text: text, QueueDepth: st.QueueDepth, QueueMax: st.QueueMax, Timestamp: time.Now().UTC().Format(time.RFC3339Nano)}
	if kind == "queue.rejected" {
		event.QueueRejectCode = "QUEUE_FULL"
	}
	return event
}

func (m *Manager) publishLocked(kind, text string) {
	m.broadcastLocked(m.eventLocked(kind, text))
}

func (m *Manager) broadcastLocked(event TerminalEvent) {
	m.metrics.IncEventsBroadcast()
	for ch := range m.clients {
		select {
		case ch <- event:
		default:
			m.removeLocked(ch)
		}
	}
}

const maxOutputBytes = 32 * 1024

type transcript struct {
	chunks  []string
	size    int
	cursor  int64
	changed chan struct{}
	latest  *Ticket   // Cleared even by a transient private input boundary.
	sends   []*Ticket // Recent lines from any client, oldest first.
}

// sent records a line at the current cursor. Its answer can only come later.
func (t *transcript) sent(ticket *Ticket) {
	t.latest = ticket
	t.signal() // A later send invalidates a reply read even before any output.
	t.sends = append(t.sends, ticket)
	if extra := len(t.sends) - 64; extra > 0 {
		t.sends = slices.Delete(t.sends, 0, extra)
	}
}

func (t *transcript) signal() {
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *transcript) reset() {
	t.chunks = nil
	t.sends = nil
	t.latest = nil
	t.size = 0
	t.cursor++
	t.signal()
}

func (t *transcript) append(text string) {
	t.cursor++
	t.chunks = append(t.chunks, text)
	t.size += len(text)
	for t.size > maxOutputBytes || len(t.chunks) > 512 {
		t.size -= len(t.chunks[0])
		t.chunks[0] = ""
		t.chunks = t.chunks[1:]
	}
	t.signal()
}

type Output struct {
	state.PromptStatus
	PrivateThrough   int64
	Status           Status
	Text             string
	Cursor           int64
	Truncated        bool
	Unread           *state.Unread
	LastRoomChange   *state.RoomChange
	CompanionWarning *state.CompanionWarning
	Hazards          []state.Hazard
	Spells           []state.SpellTimer
	Acknowledged     int64
	Search           *state.Search
	RecallRisk       *state.RecallRisk
	// Everything retained, including what precedes the requested cursor.
	// History[i] has the cursor Start+i+1.
	History []string
	Start   int64
	sends   []*Ticket
	Latest  *Ticket
}

type Answer struct {
	Start                     int64 // First chunk of this block, not the closing prompt's cursor.
	Empty                     bool
	Stood, RoomShown, Effects bool
	Confirmation              state.Confirmation
	RecallFailed              bool
	SpellFailed, NoEffects    bool
	LashHit                   bool
	Climb, Fell, SearchBegan  bool
	Refused                   bool
	Trail                     string
	Page                      *state.HelpPage
}

// Followable reports whether this ticket has a specific reply marker.
// Generic prompt-terminated text is insufficient for a late read.
func (t *Ticket) Followable() bool {
	return t.look || t.effects || t.track || t.direction || t.climb || t.recall || t.help || t.confirmation != state.NoConfirmation
}

// Outcome describes only evidence from an answer already assigned by
// AnswerIndex. Even a freshly described room does not prove the destination.
func (t *Ticket) Outcome(a Answer) string {
	switch {
	case t.recall && a.SpellFailed:
		return "recall_fizzled"
	case t.recall && a.RecallFailed:
		return "recall_blocked"
	case t.recall && a.RoomShown:
		return "recall_room"
	case (t.direction || t.climb) && a.Fell:
		return "climb_failed"
	case (t.look || t.direction || t.climb) && a.RoomShown:
		return "room_shown"
	case t.track:
		return a.Trail
	case t.effects && a.NoEffects:
		return "no_effects"
	case t.effects && a.Effects:
		return "effects"
	case a.Confirmation == state.MissingHelp:
		return "help_missing"
	case a.Confirmation.IsHelp(), t.help && a.Page != nil:
		return "help_page"
	case a.Confirmation == state.ZoneList:
		return "zone_list"
	case a.Confirmation == state.Saved:
		return "saved"
	case a.Confirmation == state.QuestCancelled:
		return "quest_cancelled"
	}
	return ""
}

// HeldBy names a skill sent just before t. The game answers these skills at
// once and then holds the next line for two or three seconds.
func (o Output) HeldBy(t *Ticket) string {
	i := slices.Index(o.sends, t)
	if i < 1 || t.sentAt.Sub(o.sends[i-1].sentAt) >= skillDelay {
		return ""
	}
	switch before := o.sends[i-1]; {
	case before.track:
		return "выследить"
	case before.bury:
		return "закопать"
	}
	return ""
}

// LastMove returns a move sent less than window ago, or nil. Until it is
// answered, even a fresh description can be of the room being left.
func (o Output) LastMove(window time.Duration) *Ticket {
	for _, t := range slices.Backward(o.sends) {
		if t.direction || t.climb || t.recall {
			if time.Since(t.sentAt) < window {
				return t
			}
			break
		}
	}
	return nil
}

// AnswerIndex returns the matching reply index or -1. The game works through its input
// in order, so each answer belongs to the oldest open line, whoever typed it.
// Keep earlier attempts at the same confirmed action beyond the usual
// timeout so a late confirmation cannot acknowledge a newer attempt.
func (o Output) AnswerIndex(t *Ticket, timeout time.Duration, answers []Answer) int {
	index, _ := o.MatchAnswer(t, timeout, answers)
	return index
}

// MatchAnswer reports only the shape and assignment of candidate replies.
// It never copies a command, opponent or transcript into diagnostics.
func (o Output) MatchAnswer(t *Ticket, timeout time.Duration, answers []Answer) (int, string) {
	reason := "no_reply_block"
	open := make([]*Ticket, 0, len(o.sends))
	var late []*Ticket // Earlier help requests past the usual timeout.
	for _, s := range o.sends {
		sameAction := t.confirmation != state.NoConfirmation && t.confirmation == s.confirmation ||
			t.recall && s.spell || t.track && s.track && t.sentAt.Sub(s.sentAt) < helpMemory
		if s.cursor >= o.Start && (t.sentAt.Sub(s.sentAt) < timeout || sameAction) {
			open = append(open, s)
		} else if t.help && s.help && s.cursor >= o.Start && t.sentAt.Sub(s.sentAt) < helpMemory {
			late = append(late, s)
		}
	}
	for i, answer := range answers {
		if answer.Page != nil || answer.Confirmation == state.MissingHelp {
			var claimed bool
			if late, claimed = claimLate(late, open, answer); claimed {
				continue
			}
		}
		if len(open) == 0 || answer.Start <= open[0].cursor {
			continue
		}
		if answer.Start > t.cursor && !answer.Empty && reason == "no_reply_block" {
			reason = "incompatible_reply"
		}
		// A page beginning with a newline can leave a help ticket
		// unmatched. Only bypass a contiguous prefix of commands that
		// cannot stand up, move or cast recall. Never bypass another move,
		// a skill, cancellation, or an unknown command.
		if answer.Confirmation == state.NoConfirmation && open[0].info && (answer.Stood || answer.RoomShown || answer.Effects || answer.RecallFailed) {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return !s.info })
			if j >= 0 && answer.Start > open[j].cursor &&
				(answer.Effects && open[j].effects || answer.Stood && open[j].stand || answer.RoomShown && (open[j].direction || open[j].look) || answer.RecallFailed && open[j].recall) {
				open = open[j:]
			}
		}
		// An attack often gets only a combat prompt, which confirms nothing
		// and leaves its ticket open. It cannot produce a spell's own reply,
		// so pass over attacks, and only attacks, to the next spell in line.
		if answer.Confirmation == state.NoConfirmation && !answer.RoomShown && (answer.LashHit || answer.SpellFailed || answer.Refused) {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return !s.attack })
			if j > 0 && answer.Start > open[j].cursor && (answer.LashHit && open[j].lash || (answer.SpellFailed || answer.Refused) && open[j].spell) {
				open = open[j:]
			}
			if answer.LashHit && open[0].attack {
				continue
			}
		}
		// Only a move can end in a fall or in climbing practice. It may pass
		// over attacks and read-only commands, never over another move or skill.
		if answer.Climb {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return !s.attack && !s.info })
			if j > 0 && answer.Start > open[j].cursor && (open[j].direction || open[j].climb) {
				open = open[j:]
			}
			if !open[0].direction && !open[0].climb {
				continue
			}
		}
		// A trail belongs to выследить alone. A late one must not release a
		// move, and a room cannot answer выследить, so it goes to the move.
		if answer.Trail != "" {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return !s.attack && !s.info })
			if j > 0 && answer.Start > open[j].cursor && open[j].track {
				open = open[j:]
			}
			if !open[0].track {
				continue
			}
		} else if answer.RoomShown && open[0].track {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return !s.track })
			if j < 0 || answer.Start <= open[j].cursor || !open[j].direction && !open[j].look {
				continue
			}
			open = open[j:]
		}
		if answer.SearchBegan {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return !s.attack && !s.info })
			if j > 0 && answer.Start > open[j].cursor && (open[j].search || open[j].dig) {
				open = open[j:]
			}
		}
		// An exact confirmation can realign the queue after an
		// unsolicited-looking page. Only the oldest matching send owns it.
		if answer.Page != nil && (!open[0].help || answer.Confirmation == state.NoConfirmation || open[0].confirmation == state.NoConfirmation) {
			// Shape alone is not enough. The page must name the topic of the
			// oldest open line, which must itself be a help request.
			first := open[0]
			if !first.help || first.confirmation != state.NoConfirmation || first.cursor < o.PrivateThrough {
				continue
			}
			if !answer.Page.Titles(first.topic) && !answer.Page.Mentions(first.topic) {
				if answer.Start > t.cursor {
					reason = "other_topic"
				}
				continue
			}
		} else if answer.Confirmation.IsHelp() {
			// A different or abbreviated query might produce the same page.
			// Never skip an outstanding ticket to claim it, even on a miss.
			first := open[0]
			if !first.help || first.cursor < o.PrivateThrough ||
				answer.Confirmation != state.MissingHelp && first.confirmation != answer.Confirmation {
				continue
			}
		} else if answer.Confirmation != state.NoConfirmation {
			j := slices.IndexFunc(open, func(s *Ticket) bool { return s.confirmation == answer.Confirmation })
			if j < 0 || answer.Start <= open[j].cursor {
				continue
			}
			open = open[j:]
		} else if open[0].confirmation != state.NoConfirmation || open[0].help && open[0].guard != nil {
			// A tick, chat, cooldown or a late answer cannot unlock the route.
			continue
		}
		// A list of effects can start on a new line. Only its own
		// command can claim that page. Conversely, unrelated output
		// cannot finish a paced observation.
		if answer.Effects != open[0].effects || open[0].look && open[0].guard != nil && !answer.RoomShown {
			continue
		}
		// A refusal never proves travel. A successful recall must show
		// a named room and exits. Preserve FIFO for other spells and skills.
		if answer.RecallFailed && (!open[0].recall || answer.RoomShown) {
			continue
		}
		if answer.SpellFailed && (!open[0].spell || answer.RoomShown) {
			continue
		}
		if open[0].recall && !answer.RecallFailed && !answer.SpellFailed && !answer.RoomShown {
			continue
		}
		// Health ticks can be indistinguishable from a blank Enter.
		if answer.Empty && !open[0].blank {
			continue
		}
		if open[0] == t {
			return i, ""
		}
		if answer.Start > t.cursor && !answer.Empty && open[0].sentAt.Before(t.sentAt) {
			reason = "earlier_step"
		}
		open = open[1:]
	}
	return -1, reason
}

const helpMemory = time.Minute

// Skill delay seen in play, with some room for lag.
const skillDelay = 4 * time.Second

// claimLate gives a page to an earlier help request that nothing answered in
// time. Otherwise a slow page could confirm the next request, since pages
// mention each other. A page titled after the current request stays with it.
func claimLate(late, open []*Ticket, a Answer) ([]*Ticket, bool) {
	n := 0
	for n < len(late) && late[n].cursor < a.Start {
		n++
	}
	current := len(open) > 0 && a.Start > open[0].cursor
	if n == 0 || current && (a.Page == nil || a.Page.Titles(open[0].topic)) {
		return late, false
	}
	for i, t := range late[:n] {
		if a.Page != nil && a.Page.Titles(t.topic) {
			return late[i+1:], true
		}
	}
	return late[1:], true
}

func (m *Manager) ReadOutput(ctx context.Context, after int64) Output {
	return m.ReadWindow(ctx, after, 0, nil)
}

// Observe returns the output after a cursor and a channel that closes on the
// next change. Taking both under one lock leaves no gap to miss output in.
func (m *Manager) Observe(after int64) (Output, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &m.output
	start := t.cursor - int64(len(t.chunks))
	offset := after - start
	missed := offset < 0 || after > t.cursor
	if missed {
		offset = 0
	}
	return Output{
		PromptStatus:   m.session.inbox.PromptStatus,
		PrivateThrough: m.session.privateThrough,
		Status:         m.statusLocked(), Text: strings.Join(t.chunks[offset:], ""),
		Cursor: t.cursor, Truncated: missed && after != 0,
		LastRoomChange:   m.session.inbox.LastRoomChange(),
		CompanionWarning: m.session.inbox.LastCompanionWarning(),
		Hazards:          m.session.inbox.Hazards(), Spells: m.session.inbox.Spells(), Acknowledged: m.session.inbox.Acknowledged(),
		Search: m.session.inbox.LastSearch(), RecallRisk: m.session.inbox.RecallRisk(),
		Unread: m.unreadLocked(), History: slices.Clone(t.chunks), Start: start, sends: slices.Clone(t.sends), Latest: t.latest,
	}, t.changed
}

// ReadWindow waits for a bounded burst of output. It never consumes data
// for another reader. The caller's deadline also bounds the quiet period.
// Without ready, any new output will do.
func (m *Manager) ReadWindow(ctx context.Context, after int64, quiet time.Duration, ready func(Output) bool) Output {
	for {
		out, changed := m.Observe(after)
		// Look before the early returns, so a final event is still recognized.
		done := after != out.Cursor
		if ready != nil {
			done = ready(out)
		}
		if !out.Status.Connected || (ready != nil && out.Status.PrivateInput) || out.Truncated || ctx.Err() != nil {
			return out
		}
		var settled <-chan time.Time
		if done {
			if quiet <= 0 {
				return out
			}
			settled = time.After(quiet)
		}
		select {
		case <-ctx.Done():
			return out
		case <-settled:
			return out
		case <-changed:
		}
	}
}
