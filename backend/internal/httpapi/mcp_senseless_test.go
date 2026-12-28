package httpapi

import (
	"testing"
	"time"
)

const senselessLine = "Это лишено смысла.\n"

// The same words refuse many commands. Only a копать that they answer is over.
func TestSenselessDig(t *testing.T) {
	done := args{"search_done": true}
	send := func(a *agent, command, answer string) readResult {
		a.upstream.SetResponse(command, answer)
		return a.call("send", args{"session_id": a.id, "command": command, "wait_ms": 1500})
	}
	status := func(a *agent, want string) {
		t.Helper()
		if r := a.call("read", args{"after": 1}); r.Search == nil || r.Search.Status != want {
			t.Fatalf("got %+v, want %s", r.Search, want)
		}
	}
	t.Run("direct", func(t *testing.T) {
		a := newAgent(t)
		a.settle(quiet)
		r := send(a, "копать вверх", senselessLine+quiet)
		if r.Search == nil || r.Search.Status != "refused" || r.Search.Text != "Это лишено смысла." || r.Search.DoneCursor <= r.Search.After {
			t.Fatalf("%+v", r.Search)
		}
		// A read that comes later still sees it, at once.
		if r = a.call("read", args{"after": r.Search.After, "until": done, "wait_ms": 5000}); r.Wake == nil || r.TimedOut {
			t.Fatalf("%+v", r)
		}
		if n := len(a.sent()); n != 1 {
			t.Fatal(n)
		}
	})
	t.Run("not a direct answer", func(t *testing.T) {
		a := newAgent(t)
		a.settle(quiet)
		for _, text := range []string{"\n" + senselessLine, "Гость говорит 'Это лишено смысла.'\n", "\nГость говорит вам 'Это лишено смысла.'\n", "Это лишено смысла, дружище.\n"} {
			a.upstream.SetResponse("копать", "")
			a.call("send", args{"session_id": a.id, "command": "копать"})
			a.upstream.WaitCommand(t, time.Second)
			a.settle(text + quiet)
			status(a, "sent")
			a.settle("Нет смысла копать в этом направлении.\n" + quiet)
			status(a, "refused")
		}
	})
	t.Run("another command", func(t *testing.T) {
		a := newAgent(t)
		a.settle(quiet)
		// An earlier line owns the words, then the dig starts.
		a.upstream.SetResponse("смеяться", "")
		a.upstream.SetResponse("копать", "")
		a.call("send", args{"session_id": a.id, "commands": []string{"смеяться", "копать"}})
		a.upstream.WaitCommand(t, time.Second)
		a.upstream.WaitCommand(t, 2*time.Second)
		a.settle(senselessLine + quiet)
		status(a, "sent")
		a.settle(digBegan)
		status(a, "running")
		// Words about a later line leave the dig running.
		send(a, "смеяться", senselessLine+quiet)
		status(a, "running")
		a.settle(digSpoon)
		status(a, "found")
		// The dig has had an answer nobody knows, so the words are not for it.
		send(a, "копать", "У вас устали руки.\n"+quiet)
		send(a, "смеяться", senselessLine+quiet)
		status(a, "sent")
		// искать keeps its own answers.
		send(a, "искать", senselessLine+quiet)
		status(a, "sent")
	})
	t.Run("two digs", func(t *testing.T) {
		a := newAgent(t)
		a.settle(quiet)
		a.upstream.SetResponse("копать", "")
		a.call("send", args{"session_id": a.id, "commands": []string{"копать", "копать"}})
		a.upstream.WaitCommand(t, time.Second)
		a.upstream.WaitCommand(t, 2*time.Second)
		a.settle(senselessLine + quiet)
		status(a, "sent")
		a.settle(digBegan)
		status(a, "running")
	})
}
