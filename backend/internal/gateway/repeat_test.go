package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// The socket reader can still be logging its shutdown while the test checks.
type repeatLog struct{ leaked atomic.Bool }

func (l *repeatLog) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("fixture-private")) || bytes.Contains(p, []byte("kick")) {
		l.leaked.Store(true)
	}
	return len(p), nil
}

func repeatPipe(t *testing.T, local bool) (*Manager, net.Conn, *repeatLog) {
	t.Helper()
	client, game := net.Pipe()
	if err := game.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var ingest func(string, string, *state.Inbox)
	if local {
		ingest = func(_ string, _ string, inbox *state.Inbox) {
			if inbox != nil {
				inbox.HasPrompt = true
			}
		}
	}
	logs := new(repeatLog)
	m := NewManager(time.Millisecond, 60, slog.New(slog.NewTextHandler(logs, nil)), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil }, ingest)
	if _, err := m.Connect("localhost", 1); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { game.Close(); m.Disconnect() })
	return m, game, logs
}

func simulatedOutput(t *testing.T, m *Manager, game net.Conn, text string) Output {
	t.Helper()
	before, _ := m.Observe(0)
	if _, err := io.WriteString(game, text); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	out := m.ReadOutput(ctx, before.Cursor)
	if out.Cursor <= before.Cursor {
		t.Fatal("missing simulated output")
	}
	return out
}

func expectWrites(t *testing.T, game net.Conn, want string) {
	t.Helper()
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(game, buf); err != nil || string(buf) != want {
		t.Fatal("unexpected wire data", err)
	}
}

func TestRepeatWriterReservations(t *testing.T) {
	m, game, _ := repeatPipe(t, true)
	id := simulatedOutput(t, m, game, "prompt").Status.SessionID
	// Expand routes before checking the limit. Stall the last write in net.Pipe.
	r, err := m.EnqueueAgent(id, []string{strings.TrimSpace(strings.Repeat("n ", 44))})
	if err != nil || r.Queued != 44 || r.RepeatCount != 0 {
		t.Fatal(err, r.Queued, r.RepeatCount)
	}
	expectWrites(t, game, strings.Repeat("n\n", 43))
	<-r.Tickets[43].Left()
	if st := m.Status(); st.QueueDepth != 0 || st.RepeatCount != 43 {
		t.Fatal(st)
	}
	// A cancellable, different step cannot promise that a run will end.
	pending, err := m.EnqueueStep(id, "s", StepGuard{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnqueueBrowser(id, "N n s", false); !errors.Is(err, ErrRepeatLimit) {
		t.Fatal(err)
	}
	if !m.Withdraw(id, pending.Tickets[0]) {
		t.Fatal("not pending")
	}
	if _, err := m.EnqueueAgent(id, []string{"   ", "n", "s"}); !errors.Is(err, ErrRepeatLimit) {
		t.Fatal(err)
	}
	if _, err := m.EnqueueAgent(id, []string{"help"}); err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, "n\nhelp\n")
	if st := simulatedOutput(t, m, game, "done").Status; st.QueueDepth != 0 {
		t.Fatal(st)
	}
}

func TestRepeatPrivacyAndWarning(t *testing.T) {
	m, game, logs := repeatPipe(t, true)
	id := m.Status().SessionID
	const hidden = "fixture-private"
	if _, err := m.EnqueueBrowser(id, hidden, false); err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, hidden+"\n")
	if out := simulatedOutput(t, m, game, "prompt"); out.Status.RepeatCount != 0 {
		t.Fatal("counted login")
	}
	r, err := m.EnqueueAgent(id, slices.Repeat([]string{"kick"}, 29))
	if err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, strings.Repeat("kick\n", 29))
	<-r.Tickets[28].Left()
	if _, err := m.EnqueueBrowser(id, hidden, true); err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, hidden+"\n")
	out := simulatedOutput(t, m, game, "\nPassword: ")
	if !out.Status.PrivateInput || out.Status.RepeatCount != 0 || out.Unread.Through != 0 {
		t.Fatal(out.Status)
	}
	if _, err := m.EnqueueAgent(id, []string{"kick"}); !errors.Is(err, ErrPrivateInput) {
		t.Fatal(err)
	}
	if _, err := m.EnqueueBrowser(id, hidden, false); err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, hidden+"\n")
	if st := simulatedOutput(t, m, game, "\nprompt").Status; st.PrivateInput || st.RepeatCount != 29 {
		t.Fatal(st)
	}
	events, cancel := m.Subscribe()
	defer cancel()
	if _, err := m.EnqueueBrowser(id, "kick", false); err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, "kick\n")
	timer := time.After(time.Second)
	for {
		select {
		case e := <-events:
			if strings.Contains(e.Text, hidden) || strings.Contains(e.Text, "kick") {
				t.Fatal("warning leaked command")
			}
			if e.Event != "queue.repeat_warning" {
				continue
			}
			out, _ = m.Observe(0)
			if out.Status.RepeatCount != 30 || len(out.Unread.Events) != 1 || e.Text != out.Unread.Events[0].Text || strings.Contains(out.Text, e.Text) {
				t.Fatal("warning delivery")
			}
			m.Disconnect()
			if logs.leaked.Load() {
				t.Fatal("command in logs")
			}
			return
		case <-timer:
			t.Fatal("no warning")
		}
	}
}

func TestRepeatDisabledForPublicManager(t *testing.T) {
	m, game, _ := repeatPipe(t, false)
	id := simulatedOutput(t, m, game, "prompt").Status.SessionID
	if _, err := m.EnqueueBrowser(id, strings.TrimSpace(strings.Repeat("w ", 50)), false); err != nil {
		t.Fatal(err)
	}
	expectWrites(t, game, strings.Repeat("w\n", 50))
	if out, _ := m.Observe(0); out.Status.RepeatCount != 0 || out.Unread != nil {
		t.Fatal("public repeat state")
	}
}
