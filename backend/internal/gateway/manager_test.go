package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

func TestPrivatePromptBlocksAgentAndRecovers(t *testing.T) {
	client, upstream := net.Pipe()
	defer upstream.Close()
	m := NewManager(time.Hour, 3, slog.Default(), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil }, nil)
	st, err := m.Connect("localhost", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	out := m.ReadOutput(ctx, 0)
	for _, part := range []string{"Pass", "word: "} {
		if _, err := upstream.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
		out = m.ReadOutput(ctx, out.Cursor)
	}
	if !out.Status.PrivateInput {
		t.Fatal("missed split password prompt")
	}
	if _, err := m.EnqueueAgent(st.SessionID, []string{"look"}); !errors.Is(err, ErrPrivateInput) {
		t.Fatalf("private prompt: %v", err)
	}
	if _, err := m.EnqueueBrowser(st.SessionID, "secret", true); err != nil {
		t.Fatal(err)
	}
	if _, err := upstream.Write([]byte("\nWelcome")); err != nil {
		t.Fatal(err)
	}
	out = m.ReadOutput(ctx, out.Cursor)
	if out.Status.PrivateInput || strings.Contains(out.Text, "secret") {
		t.Fatal("private prompt persisted")
	}
}

func TestBoundedReplayAndSlowReader(t *testing.T) {
	m := NewManager(time.Hour, 3, slog.Default(), NewMetrics(), nil, nil)
	slow, remove := m.Subscribe()
	for i := 0; i < 100; i++ {
		m.mu.Lock()
		m.output.append(Chunk{Text: strings.Repeat("x", 1024)})
		m.publishLocked("terminal.output", "x")
		m.mu.Unlock()
	}
	remove()
	for range slow {
	}
	result := m.ReadOutput(t.Context(), 1)
	if !result.Truncated || len(result.Text) != maxOutputBytes {
		t.Fatalf("history length=%d truncated=%v", len(result.Text), result.Truncated)
	}
	if m.metrics.Snapshot().WSConnections != 0 {
		t.Fatal("subscriber leaked")
	}
}

func TestRoutesAndBatchAdmission(t *testing.T) {
	client, upstream := net.Pipe()
	defer upstream.Close()
	m := NewManager(time.Hour, 5, slog.Default(), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil }, nil)
	st, err := m.Connect("localhost", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	if _, err := m.EnqueueBrowser(st.SessionID, "с с с", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnqueueAgent(st.SessionID, []string{"в ю", "очки"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("overflow: %v", err)
	}
	if _, err := m.EnqueueAgent(st.SessionID, []string{"с", "нельзя\nдважды"}); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("invalid: %v", err)
	}
	if _, err := m.EnqueueBrowser(st.SessionID, "с в", true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnqueueBrowser(st.SessionID, "справка перерождение", false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"с", "с", "с", "с в", "справка перерождение"} {
		if got, ok := m.session.queue.pop(); !ok || got.command != want {
			t.Fatalf("got %+v, want %q", got, want)
		}
	}
}

func TestPasswordStopsPendingRoute(t *testing.T) {
	client, upstream := net.Pipe()
	defer upstream.Close()
	m := NewManager(time.Hour, 5, slog.Default(), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil }, nil)
	st, err := m.Connect("localhost", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	r, err := m.EnqueueAgent(st.SessionID, []string{"n e s"})
	if err != nil || r.Queued != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := upstream.Write([]byte("Password: ")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	out := m.ReadOutput(ctx, r.Cursor)
	if !out.Status.PrivateInput || out.Status.QueueDepth != 0 || m.metrics.Snapshot().QueueDroppedTotal != 3 {
		t.Fatalf("%+v", out)
	}
}

func TestReadWindowCollectsLateOutputAndDisconnectWakesReader(t *testing.T) {
	client, upstream := net.Pipe()
	defer upstream.Close()
	m := NewManager(time.Hour, 5, slog.Default(), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil }, nil)
	if _, err := m.Connect("localhost", 1); err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	cursor := m.ReadOutput(ctx, 0).Cursor
	seen := make(chan struct{}, 1)
	result := make(chan Output, 1)
	go func() {
		result <- m.ReadWindow(ctx, cursor, 100*time.Millisecond, func(o Output) bool {
			if o.Text == "a" {
				seen <- struct{}{}
			}
			return o.Text != ""
		})
	}()
	if _, err := upstream.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-ctx.Done():
		t.Fatal("missing first response")
	}
	if _, err := upstream.Write([]byte("b")); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.Text != "ab" || ctx.Err() != nil {
		t.Fatalf("expected a burst: %+v", got)
	}
	go func() { result <- m.ReadWindow(ctx, got.Cursor, time.Second, nil) }()
	upstream.Close()
	if out := <-result; out.Status.Connected || ctx.Err() != nil {
		t.Fatalf("missed disconnect: %+v", out)
	}
}
