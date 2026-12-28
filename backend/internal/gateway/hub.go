package gateway

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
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
	ch <- m.eventLocked("session.status", joinChunks(m.output.chunks))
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
	if event.Copilot = m.copilot.State; !m.copilot.Until.IsZero() {
		event.CopilotUntil = m.copilot.Until.UTC().Format(time.RFC3339)
	}
	if kind == "queue.rejected" {
		event.QueueRejectCode = rejectFull
	}
	return event
}

const (
	rejectFull     = "QUEUE_FULL"
	rejectAnswered = "INPUT_ANSWERED"
)

func (m *Manager) rejectLocked(code, text string) {
	event := m.eventLocked("queue.rejected", text)
	event.QueueRejectCode = code
	m.broadcastLocked(event)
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

// Chunk pins the rules used at ingestion until this text leaves history.
// Replaying a prompt must not reinterpret an earlier reply under new rules.
type Chunk struct {
	Text string
	// Private marks output that came while the game asked for hidden input.
	Private bool
	Rules   *catalog.Set
	// Remotes marks the answers that describe another place. Only the sent lines tell.
	Remotes []state.RemotePrompt
}

// Replay feeds the chunk to a parser as it was understood on arrival.
func (c Chunk) Replay(p *state.Parser) []state.Event {
	return state.PinRemote(p.FeedWithCatalog(c.Text, c.Rules).Events, c.Remotes)
}

func joinChunks(chunks []Chunk) string {
	var b strings.Builder
	for _, c := range chunks {
		b.WriteString(c.Text)
	}
	return b.String()
}

func publicChunks(chunks []Chunk) string {
	var b strings.Builder
	for _, c := range chunks {
		if !c.Private {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

type transcript struct {
	chunks  []Chunk
	size    int
	cursor  int64
	changed chan struct{}
	latest  *Ticket   // Cleared even by a transient private input boundary.
	sends   []*Ticket // Recent lines from any client, oldest first.
	seq     int64
	silent  []int64 // Numbers of the lines sent since the game last kept up, oldest first.
}

// sent records a line at the current cursor. Its answer can only come later.
func (t *transcript) sent(ticket *Ticket) {
	t.latest = ticket
	t.signal() // A later send invalidates a reply read even before any output.
	t.seq++
	ticket.intent.Seq = t.seq
	if len(t.silent) > 0 {
		ticket.intent.OwedFrom = t.silent[0]
	}
	if t.silent = append(t.silent, t.seq); len(t.silent) > 64 {
		t.silent = t.silent[1:]
	}
	t.sends = append(t.sends, ticket)
	if extra := len(t.sends) - 64; extra > 0 {
		t.sends = slices.Delete(t.sends, 0, extra)
	}
}

// owesSpell reports whether the game has yet to answer an earlier spell.
func (t *transcript) owesSpell() bool {
	return len(t.silent) > 0 && slices.ContainsFunc(t.sends, func(s *Ticket) bool {
		return s.intent.Seq >= t.silent[0] && s.intent.Casts()
	})
}

// heard retires one line per prompt, whatever the prompt ended. The game reads
// one line at a time and ends every answer with a prompt. A tick has one too,
// so this errs towards the usual timeout and never holds a line for longer.
func (t *transcript) heard(prompts int64) {
	t.silent = t.silent[min(int(prompts), len(t.silent)):]
}

func (t *transcript) signal() {
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *transcript) reset() {
	t.chunks = nil
	t.sends = nil
	t.silent = nil
	t.latest = nil
	t.size = 0
	t.cursor++
	t.signal()
}

func (t *transcript) append(chunk Chunk) {
	t.cursor++
	t.chunks = append(t.chunks, chunk)
	t.size += len(chunk.Text)
	for t.size > maxOutputBytes || len(t.chunks) > 512 {
		t.size -= len(t.chunks[0].Text)
		t.chunks[0] = Chunk{}
		t.chunks = t.chunks[1:]
	}
	t.signal()
}

type Output struct {
	Hidden *HiddenInput // Public gateway only.
	state.PromptStatus
	PrivateThrough   int64
	Status           Status
	Text             string
	Cursor           int64
	Truncated        bool
	Unread           *state.Unread
	LastRoomChange   *state.RoomChange
	QuestReady       state.LineNotice
	ZoneReset        state.LineNotice
	WeaponCheck      *state.WeaponCheck
	ItemCheck        *state.ItemCheck
	Zone             *state.ZoneObservation
	RecallUncertain  bool
	Vision           string
	CompanionWarning *state.CompanionWarning
	Hazards          []state.Hazard
	Spells           []state.SpellTimer
	Acknowledged     int64
	Search           *state.Search
	RecallRisk       *state.RecallRisk
	Danger           *state.Danger
	FightDoubt       string // Empty only while a fight is known to be on.
	Target           state.Target
	// Everything retained, including what precedes the requested cursor.
	// History[i] has the cursor Start+i+1.
	History []Chunk
	Start   int64
	sends   []*Ticket
	Latest  *Ticket
}

func (t *Ticket) Followable() bool              { return t.intent.Followable() }
func (t *Ticket) Outcome(a reply.Answer) string { return t.intent.Outcome(a) }

const skillDelay = 4 * time.Second

// HeldBy names a skill sent just before t. The game answers these skills at
// once and then holds the next line for two or three seconds.
func (o Output) HeldBy(t *Ticket) string {
	i := slices.Index(o.sends, t)
	if i < 1 || t.intent.SentAt.Sub(o.sends[i-1].intent.SentAt) >= skillDelay {
		return ""
	}
	return o.sends[i-1].intent.DelaySkill()
}

// LastMove returns a move sent less than window ago, or nil. Until it is
// answered, even a fresh description can be of the room being left.
func (o Output) LastMove(window time.Duration) *Ticket {
	for _, t := range slices.Backward(o.sends) {
		if t.intent.Moves() {
			if time.Since(t.intent.SentAt) < window {
				return t
			}
			break
		}
	}
	return nil
}

func (o Output) AnswerIndex(t *Ticket, timeout time.Duration, answers []reply.Answer) int {
	index, _ := o.MatchAnswer(t, timeout, answers)
	return index
}

// The matcher only sees immutable dispatch facts. Keep ticket identity even
// for identical commands dispatched at the same transcript cursor.
func (o Output) MatchAnswer(t *Ticket, timeout time.Duration, answers []reply.Answer) (int, string) {
	sends := make([]*reply.Intent, len(o.sends))
	for i, s := range o.sends {
		sends[i] = &s.intent
	}
	history := reply.History{Sends: sends, Start: o.Start, PrivateThrough: o.PrivateThrough}
	return history.MatchAnswer(&t.intent, timeout, answers)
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
	text := joinChunks(t.chunks[offset:])
	if m.Public {
		text = publicChunks(t.chunks[offset:])
	}
	return Output{
		Hidden:         m.hiddenLocked(),
		PromptStatus:   m.session.inbox.PromptStatus,
		PrivateThrough: m.session.privateThrough,
		Status:         m.statusLocked(), Text: text,
		Cursor: t.cursor, Truncated: missed && after != 0,
		LastRoomChange:   m.session.inbox.LastRoomChange(),
		QuestReady:       m.session.inbox.QuestReady,
		ZoneReset:        m.session.inbox.ZoneReset,
		WeaponCheck:      m.session.inbox.WeaponCheck(),
		ItemCheck:        m.session.inbox.ItemCheck(),
		Zone:             m.session.inbox.Zone,
		RecallUncertain:  m.session.inbox.RecallUncertain,
		Vision:           m.session.inbox.Vision(),
		CompanionWarning: m.session.inbox.LastCompanionWarning(),
		Hazards:          m.session.inbox.Hazards(), Spells: m.session.inbox.Spells(), Acknowledged: m.session.inbox.Acknowledged(),
		Search: m.session.inbox.LastSearch(), RecallRisk: m.session.inbox.RecallRisk(), Danger: m.session.inbox.Danger(),
		FightDoubt: m.session.inbox.FightDoubt(), Target: m.session.inbox.Target(),
		Unread: m.unreadLocked(), History: slices.Clone(t.chunks), Start: start, sends: slices.Clone(t.sends), Latest: t.latest,
	}, t.changed
}

// ReadWindow waits for a bounded burst of output. It never consumes data
// for another reader. The caller's deadline also bounds the quiet period.
// Without ready, any new output will do. A local reader returns at once from a
// hidden prompt. A copilot can wait there, since it sees what the prompt asks.
func (m *Manager) ReadWindow(ctx context.Context, after int64, quiet time.Duration, ready func(Output) bool) Output {
	for {
		out, changed := m.Observe(after)
		// Look before the early returns, so a final event is still recognized.
		done := after != out.Cursor
		if ready != nil {
			done = ready(out)
		}
		if !out.Status.Connected || (ready != nil && out.Status.PrivateInput && out.Hidden == nil) || out.Truncated || ctx.Err() != nil {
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

// answerWindow bounds how long an unanswered line can still claim a reply.
const answerWindow = 10 * time.Second

// settleDigLocked gives a refusal that many commands share to the копать it
// answers, if any. The game answers in order, so the same matching that
// assigns every other reply decides whose it is. A doubt leaves the dig alone.
func (m *Manager) settleDigLocked(text string) {
	inbox := &m.session.inbox
	if !inbox.AwaitsDig() || !strings.ContainsRune(text, '>') {
		return // Replay the transcript only while a dig waits and a prompt may have come.
	}
	out := m.historyLocked()
	blocks := out.replay()
	var refusals []int
	for i, event := range blocks.events {
		if event.Senseless && blocks.cursors[i] == m.output.cursor && blocks.cursors[i] > out.PrivateThrough {
			refusals = append(refusals, i)
		}
	}
	var digs []*Ticket
	for _, t := range out.sends {
		if t.intent.SearchAction() == "dig" {
			digs = append(digs, t)
		}
	}
	for _, refusal := range refusals {
		for i, t := range digs {
			if out.AnswerIndex(t, answerWindow, blocks.answers) == refusal {
				inbox.RefuseDig(i == len(digs)-1)
			}
		}
	}
}

// replies are the retained blocks that can answer a line, oldest first.
type replies struct {
	answers []reply.Answer
	events  []state.Event
	cursors []int64 // Of the prompt that ended each block.
}

// replay splits the retained text into blocks. Their bounds follow replay in httpapi.
func (o Output) replay() replies {
	parser := state.NewParser()
	var found replies
	start := o.Start + 1
	for i, chunk := range o.History {
		cursor := o.Start + int64(i) + 1
		for _, event := range chunk.Replay(parser) {
			if event.Kind != state.Prompted {
				continue
			}
			if event.Reply {
				found.answers = append(found.answers, reply.FromPrompt(start, event))
				found.events = append(found.events, event)
				found.cursors = append(found.cursors, cursor)
			}
			start = cursor
		}
		if cursor == o.PrivateThrough {
			parser = state.NewParser() // Hidden input never joins a public answer.
		}
		if !parser.InBlock() {
			start = cursor + 1
		}
	}
	return found
}

func (m *Manager) historyLocked() Output {
	t := &m.output
	return Output{PrivateThrough: m.session.privateThrough, History: t.chunks, Start: t.cursor - int64(len(t.chunks)), sends: t.sends}
}
