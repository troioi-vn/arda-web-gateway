package gateway

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// Every prompt retires one unanswered line. Without prompts the next line
// remembers from which one the game still owes answers.
func TestLinesOwedBySilentGame(t *testing.T) {
	svc := state.NewService("", slog.New(slog.DiscardHandler))
	client, upstream := net.Pipe()
	defer upstream.Close()
	m := NewManager(time.Millisecond, 5, slog.New(slog.DiscardHandler), NewMetrics(), func(context.Context, string, string) (net.Conn, error) { return client, nil }, func(id string, chunk Chunk, inbox *state.Inbox) {
		if err := svc.IngestWithCatalog(id, chunk.Text, inbox, chunk.Rules); err != nil {
			t.Error(err)
		}
	})
	st, err := m.Connect("localhost", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	written := bufio.NewReader(upstream)
	send := func(line string, seq, owed int64) {
		t.Helper()
		if _, err := m.EnqueueBrowser(st.SessionID, line, false); err != nil {
			t.Fatal(err)
		}
		if _, err := written.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		m.mu.Lock() // The writer holds the lock until the line is recorded.
		defer m.mu.Unlock()
		last := m.output.sends[len(m.output.sends)-1]
		if last.intent.Seq != seq || last.intent.OwedFrom != owed {
			t.Fatalf("%s: %d from %d, want %d from %d", line, last.intent.Seq, last.intent.OwedFrom, seq, owed)
		}
	}
	game := func(text string) {
		t.Helper()
		cursor := m.ReadOutput(ctx, 0).Cursor
		if _, err := upstream.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
		if out := m.ReadOutput(ctx, cursor); out.Cursor == cursor || ctx.Err() != nil {
			t.Fatal("no output")
		}
	}
	const prompt = "\n<100/100zd 100/100ma 100/100dv 10op 10mon 12h>"
	const real = "\n<449/449\xe7\xe4 477/487\xec\xe0 356/356\xe4\xe2 1526636\xee\xef 11797\xec\xee\xed 14\xf7>"
	send("north", 1, 0)
	send("look", 2, 1)
	send("scan", 3, 1)
	game("a line without a prompt" + prompt) // Not a prompt this game prints.
	send("score", 4, 1)
	game(real)
	send("score", 5, 2)
	game(real + real)
	send("score", 6, 4)
	game(real + real + real + real) // Ticks cannot retire a line not yet sent.
	send("score", 7, 0)
	game("\nPassword: ")
	game("\nWelcome")
	send("score", 8, 0)
}
