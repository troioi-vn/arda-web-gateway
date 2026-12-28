package gateway

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
	"github.com/athanasius/arda-web-gateway/backend/internal/testgame"
	"golang.org/x/text/encoding/charmap"
)

// Stall one write with net.Pipe so a warning can arrive and be acknowledged
// after enqueue but before the guarded step reaches the writer. No waiter
// withdraws the step here. The writer itself must refuse it.
func TestWriterWarningGuard(t *testing.T) {
	for _, tc := range testgame.Hazards() {
		t.Run(tc.Kind, func(t *testing.T) { testWriterGuard(t, tc) })
	}
}

func testWriterGuard(t *testing.T, tc testgame.HazardCase) {
	guard := StepGuard{Hazards: ^state.HazardSet(0)}
	client, game := net.Pipe()
	defer game.Close()
	if err := game.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	svc := state.NewService("", slog.Default())
	m := NewManager(5*time.Millisecond, 5, slog.Default(), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil },
		func(id string, chunk Chunk, q *state.Inbox) {
			if err := svc.IngestWithCatalog(id, chunk.Text, q, chunk.Rules); err != nil {
				t.Error(err)
			}
		})
	st, err := m.Connect("localhost", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	r, err := m.EnqueueAgent(st.SessionID, []string{"first"})
	if err != nil {
		t.Fatal(err)
	}
	<-r.Tickets[0].Left()
	_, plan, err := m.PlanAgent(st.SessionID, []string{"north"}, nil)
	if err != nil || len(plan.PendingStops) != 0 {
		t.Fatal(err)
	}
	guard.After = plan.Cursor
	step, err := m.EnqueueStep(st.SessionID, "north", guard)
	if err != nil {
		t.Fatal(err)
	}
	text := tc.Text + "\n"
	if tc.Text == testgame.ItemBurst {
		text += "<1/1зд 1/1ма 1/1дв 1оп> " // The line counts once its prompt has come.
	}
	line, err := charmap.Windows1251.NewEncoder().String(text)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(game, line); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	out := m.ReadOutput(ctx, plan.Cursor)
	if out.Unread.Through != 1 || out.Status.QueueDepth != 1 {
		t.Fatal(out)
	}
	_, blocked, err := m.PlanAgent(st.SessionID, []string{"north"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ack(st.SessionID, 1); err != nil {
		t.Fatal(err)
	}
	if (len(blocked.PendingStops) != 0) != tc.AdmitStop || tc.AdmitStop && (len(blocked.PendingStops) != 1 || blocked.PendingStops[0].ID != 1) {
		t.Fatal("ack mutated an admitted snapshot")
	}
	if _, err := m.EnqueueAgent(st.SessionID, []string{"help"}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("first\nhelp\n"))
	if _, err := io.ReadFull(game, buf); err != nil || string(buf) != "first\nhelp\n" {
		t.Fatalf("unexpected writes %q %v", buf, err)
	}
	<-step.Tickets[0].Left()
	if step.Tickets[0].Sent() || m.metrics.Snapshot().QueueDroppedTotal != 1 {
		t.Fatal("blocked write counted as sent")
	}
}
