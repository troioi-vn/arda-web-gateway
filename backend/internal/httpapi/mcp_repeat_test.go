package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const repeatedLookup = "где поползень"

func repeatAgent(t *testing.T) *agent {
	a := newAgent(t)
	a.settle(cancelPrompt)
	a.upstream.SetResponse(repeatedLookup, "Вокруг нет никого, похожего на поползнЯ.\n"+cancelPrompt)
	return a
}

// Use multiple calls and drain the simulator's bounded wire log between them.
func (a *agent) repeatLookup(n int) readResult {
	a.Helper()
	for n > 0 {
		commands := slices.Repeat([]string{repeatedLookup}, min(n, 20))
		r := a.call("send", args{"session_id": a.id, "commands": commands})
		if r.Queued != len(commands) || r.RepeatBlocked {
			a.Fatalf("admission %+v", r)
		}
		for range commands {
			if a.upstream.WaitCommand(a.T, 2*time.Second) != repeatedLookup {
				a.Fatal("unexpected wire command")
			}
		}
		n -= len(commands)
	}
	return a.call("read", args{})
}

func TestRepeatAcrossBrowserAndMCP(t *testing.T) {
	a := repeatAgent(t)
	url := a.url + "/api/v0/commands/enqueue"
	if r := a.repeatLookup(29); r.RepeatCount != 29 || r.Unread.Through != 0 {
		t.Fatal(r)
	}
	browser := args{"session_id": a.id, "command": "  ГДЕ   Поползень "}
	if postJSON(t, url, browser) != 200 || a.upstream.WaitCommand(t, time.Second) != "ГДЕ   Поползень" {
		t.Fatal("browser line 30")
	}
	r := a.call("read", args{})
	if r.RepeatCount != 30 || r.Unread.Through != 1 || len(r.Unread.Events) != 1 {
		t.Fatal(r)
	}
	event := r.Unread.Events[0]
	if event.Kind != "repeat_warning" || event.Count != 1 || strings.Contains(strings.ToLower(event.Text), "поползень") || !strings.Contains(event.Text, "30") || !strings.Contains(event.Text, "45") {
		t.Fatal(event)
	}
	if r = a.repeatLookup(14); r.RepeatCount != 44 || r.Unread.Through != 1 || len(r.Unread.Events) != 1 || r.Unread.Events[0] != event {
		t.Fatal(r)
	}
	a.call("ack", args{"session_id": a.id, "through": 1})
	// A read, time passing, and an explicit blank Enter do not clear the limit.
	r = a.call("read", args{"after": r.Cursor, "wait_ms": 60})
	if len(r.Unread.Events) != 0 || r.RepeatCount != 44 {
		t.Fatal(r)
	}
	a.call("send", args{"session_id": a.id, "command": ""})
	if got := a.upstream.WaitCommand(t, time.Second); got != "" {
		t.Fatal(got)
	}
	data, _ := json.Marshal(browser)
	res, err := http.Post(url, "application/json", strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 429 || !strings.Contains(string(body), "REPEAT_LIMIT") || strings.Contains(strings.ToLower(string(body)), "поползень") {
		t.Fatal(res.StatusCode, string(body))
	}
	for _, paced := range []bool{false, true} {
		cmds := []string{repeatedLookup, "запад"}
		in := args{"session_id": a.id, "commands": cmds, "wait_ms": 900}
		if paced {
			in["stop_on"] = args{}
		}
		r = a.call("send", in)
		if !r.RepeatBlocked || r.RepeatCount != 44 || r.Queued != 0 || r.TimedOut || len(r.Unread.Events) != 0 {
			t.Fatal(r)
		}
		if paced && (!slices.Equal(r.Batch.Reasons, []string{"repeat_limit"}) || !slices.Equal(r.Batch.Dropped, cmds) || r.Batch.ReplyPending || len(r.Batch.Sent) != 0) {
			t.Fatal(r.Batch)
		}
	}
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	a.call("disconnect", args{"session_id": a.id})
	a.id = a.call("connect", args{}).SessionID
	if r = a.call("read", args{}); r.RepeatCount != 0 || r.Unread.Through != 0 {
		t.Fatal(r)
	}
	// Wait for a new public prompt on the replacement connection.
	a.upstream.SetResponse("1", cancelPrompt)
	a.call("send", args{"session_id": a.id, "command": "1", "wait_ms": 600})
	if a.upstream.WaitCommand(t, time.Second) != "1" || a.repeatLookup(1).RepeatCount != 1 {
		t.Fatal("session did not reset")
	}
}

func TestRepeatBatchAtomicOrPaced(t *testing.T) {
	a := repeatAgent(t)
	a.repeatLookup(43)
	steps := []string{repeatedLookup, repeatedLookup, "запад"}
	in := args{"session_id": a.id, "commands": steps, "wait_ms": 2000}
	if r := a.call("send", in); !r.RepeatBlocked || r.RepeatCount != 43 || r.Queued != 0 {
		t.Fatal(r)
	}
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	in["stop_on"] = args{"move_blocked": true}
	r := a.call("send", in)
	if !r.RepeatBlocked || r.RepeatCount != 44 || r.Queued != 1 || r.Batch.ReplyPending || !slices.Equal(r.Batch.Sent, steps[:1]) || !slices.Equal(r.Batch.Dropped, steps[1:]) || !slices.Equal(r.Batch.Reasons, []string{"repeat_limit"}) || !slices.Equal(a.sent(), steps[:1]) {
		t.Fatal(r.Batch, r.RepeatCount)
	}
	a.upstream.SetResponse(recallCmd, room("Дом.")+cancelPrompt)
	r = a.call("send", args{"session_id": a.id, "command": recallCmd, "stop_on": args{}, "wait_ms": 1800})
	if r.RepeatBlocked || r.RepeatCount != 1 || !r.Batch.Completed || r.Batch.ReplyOutcome != "recall_room" || !slices.Equal(a.sent(), []string{recallCmd}) {
		t.Fatal(r.Batch, r.RepeatCount)
	}
	if r = a.repeatLookup(1); r.RepeatCount != 1 {
		t.Fatal(r)
	}
}

func TestConcurrentRepeatAdmission(t *testing.T) {
	a := repeatAgent(t)
	a.repeatLookup(43)
	start := make(chan struct{})
	results := make(chan readResult, 12)
	for range cap(results) {
		go func() {
			<-start
			r, err := a.try("send", args{"session_id": a.id, "command": repeatedLookup})
			if err != nil {
				a.Error(err)
			}
			results <- r
		}()
	}
	close(start)
	admitted := 0
	for range cap(results) {
		r := <-results
		if r.RepeatBlocked != (r.Queued == 0) || r.RepeatCount < 43 || r.RepeatCount > 44 {
			t.Error(r)
		}
		admitted += r.Queued
	}
	if admitted != 1 || !slices.Equal(a.sent(), []string{repeatedLookup}) || a.call("read", args{}).RepeatCount != 44 {
		t.Fatal(admitted)
	}
}
