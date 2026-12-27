package gateway

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
	"golang.org/x/text/encoding/charmap"
)

// The kill arrives after the step was queued and before its turn. Nobody
// withdraws the step here, so only the writer can stop it.
func TestWriterFightGuard(t *testing.T) {
	const (
		war  = "\n<412/449зд 475/487ма 311/356дв 100оп Бук:ранен> "
		calm = "\n<412/449зд 475/487ма 311/356дв 90оп 60мон 5ч> "
	)
	for name, tc := range map[string]struct {
		late, refusal string
		guarded       bool
	}{
		"over":        {"\nБук мертв!" + calm, state.NotFighting, true},
		"half told":   {"\nБук мертв!\n", state.FightUnknown, true},
		"still on":    {"\nВы пнули бука." + war, "", true},
		"not guarded": {"\nБук мертв!" + calm, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			client, game := net.Pipe()
			defer game.Close()
			if err := game.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			svc := state.NewService("", slog.New(slog.DiscardHandler))
			m := NewManager(5*time.Millisecond, 5, slog.New(slog.DiscardHandler), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil },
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
			say := func(text string) {
				t.Helper()
				before := m.ReadOutput(t.Context(), 0).Cursor
				line, err := charmap.Windows1251.NewEncoder().String(text)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(game, line); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				if out := m.ReadOutput(ctx, before); out.Cursor == before {
					t.Fatal("not delivered")
				}
			}
			say(war)
			// net.Pipe has no buffer, so this write holds the queue until read.
			first, err := m.EnqueueAgent(st.SessionID, []string{"first"})
			if err != nil {
				t.Fatal(err)
			}
			<-first.Tickets[0].Left()
			step, err := m.EnqueueStep(st.SessionID, "kick", StepGuard{Fight: tc.guarded})
			if err != nil {
				t.Fatal(err)
			}
			say(tc.late)
			buffer := make([]byte, 64)
			if n, err := game.Read(buffer); err != nil || string(buffer[:n]) != "first\n" {
				t.Fatal(string(buffer[:n]), err)
			}
			ticket := step.Tickets[0]
			if tc.refusal == "" {
				if n, err := game.Read(buffer); err != nil || string(buffer[:n]) != "kick\n" {
					t.Fatal(string(buffer[:n]), err)
				}
			}
			<-ticket.Left()
			if ticket.Sent() != (tc.refusal == "") || ticket.Refusal() != tc.refusal {
				t.Fatalf("sent %v, refusal %q", ticket.Sent(), ticket.Refusal())
			}
		})
	}
}
