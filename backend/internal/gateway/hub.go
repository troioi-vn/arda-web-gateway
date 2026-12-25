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
	Acknowledged     int64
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
}

// Followable reports whether this ticket has a specific reply marker.
// Generic prompt-terminated text is insufficient for a late read.
func (t *Ticket) Followable() bool {
	return t.look || t.effects || t.direction || t.recall || t.help || t.confirmation != state.NoConfirmation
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
	case (t.look || t.direction) && a.RoomShown:
		return "room_shown"
	case t.effects && a.NoEffects:
		return "no_effects"
	case t.effects && a.Effects:
		return "effects"
	case a.Confirmation == state.MissingHelp:
		return "help_missing"
	case a.Confirmation.IsHelp():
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
	for _, s := range o.sends {
		sameAction := t.confirmation != state.NoConfirmation && t.confirmation == s.confirmation ||
			t.recall && s.spell
		if s.cursor >= o.Start && (t.sentAt.Sub(s.sentAt) < timeout || sameAction) {
			open = append(open, s)
		}
	}
	for i, answer := range answers {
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
		// An exact confirmation can realign the queue after an
		// unsolicited-looking page. Only the oldest matching send owns it.
		if answer.Confirmation.IsHelp() {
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
		Hazards:          m.session.inbox.Hazards(), Acknowledged: m.session.inbox.Acknowledged(),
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
