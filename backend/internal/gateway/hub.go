package gateway

import (
	"context"
	"strings"
	"time"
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
}

func (t *transcript) signal() {
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *transcript) reset() {
	t.chunks = nil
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
}

func (m *Manager) ReadOutput(ctx context.Context, after int64) Output {
	return m.ReadWindow(ctx, after, 0, nil)
}

// ReadWindow waits for a bounded burst of output. It never consumes data
// for another reader. The caller's deadline also bounds the quiet period.
func (m *Manager) ReadWindow(ctx context.Context, after int64, quiet time.Duration, ready func(Output) bool) Output {
	for {
		m.mu.Lock()
		t := &m.output
		start := t.cursor - int64(len(t.chunks))
		offset := after - start
		missed := offset < 0 || after > t.cursor
		if missed {
			offset = 0
		}
		out := Output{m.statusLocked(), strings.Join(t.chunks[offset:], ""), t.cursor, missed && after != 0}
		changed := t.changed
		m.mu.Unlock()

		if !out.Status.Connected || (ready != nil && out.Status.PrivateInput) || out.Truncated || ctx.Err() != nil {
			return out
		}
		var settled <-chan time.Time
		if after != out.Cursor && (ready == nil || ready(out)) {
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
