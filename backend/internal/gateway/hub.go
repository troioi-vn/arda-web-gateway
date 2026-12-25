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
	sends   []*Ticket // Recent lines from any client, oldest first.
}

// sent records a line at the current cursor. Its answer can only come later.
func (t *transcript) sent(ticket *Ticket) {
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
	Status    Status
	Text      string
	Cursor    int64
	Truncated bool
	Unread    *state.Unread
	// Everything retained, including what precedes the requested cursor.
	// History[i] has the cursor Start+i+1.
	History []string
	Start   int64
	sends   []*Ticket
}

// Answered reports whether the game has answered t. The caller supplies the
// cursors of the prompts that end an answer. The game works through its input
// in order, so each answer belongs to the oldest open line, whoever typed it.
// A line sent more than timeout before t no longer counts as open, nor does
// one whose answer may have left the bounded transcript.
func (o Output) Answered(t *Ticket, timeout time.Duration, answers []int64) bool {
	open := make([]*Ticket, 0, len(o.sends))
	for _, s := range o.sends {
		if s.cursor >= o.Start && t.sentAt.Sub(s.sentAt) < timeout {
			open = append(open, s)
		}
	}
	for _, cursor := range answers {
		if len(open) == 0 || cursor <= open[0].cursor {
			continue
		}
		if open[0] == t {
			return true
		}
		open = open[1:]
	}
	return false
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
		Status: m.statusLocked(), Text: strings.Join(t.chunks[offset:], ""),
		Cursor: t.cursor, Truncated: missed && after != 0,
		Unread: m.unreadLocked(), History: slices.Clone(t.chunks), Start: start, sends: slices.Clone(t.sends),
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
