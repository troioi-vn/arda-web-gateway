package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
)

func TestBatchProgressLabelsAndScope(t *testing.T) {
	var p pacedBatches
	update := p.track("one", []string{" С ", "убить цель", "сказать привет", "пароль", "пнутьсекрет", ""})
	queued := p.snapshot("one")
	update(1, true)
	waiting := p.snapshot("one")
	if queued.Sent != 0 || queued.ReplyPending || queued.Remaining != 6 || !waiting.ReplyPending ||
		!slices.Equal(waiting.Actions, []string{"север", "убить", "…", "…", "…", "Enter"}) {
		t.Fatalf("queued %+v, waiting %+v", queued, waiting)
	}
	if p.snapshot("two") != nil {
		t.Fatal("previous session visible")
	}
	for _, st := range []gateway.Status{
		{SessionID: "one", Connected: true, PrivateInput: true},
		{SessionID: "two", Connected: true},
		{SessionID: "one"},
	} {
		if err := p.busyError("one", st); strings.Contains(err.Error(), "север") {
			t.Fatal("exposed batch", err)
		}
	}
}

func TestReadAndRejectDuringBatch(t *testing.T) {
	a := newAgent(t)
	calm := prompt(85, 50, "")
	cursor := a.settle(calm)
	const first = "пнуть цель"
	const chat = "говорить приватная-фраза"
	const unknown = "скрытое-значение"
	for _, line := range []string{first, chat, unknown, "с", "в"} {
		a.upstream.SetResponse(line, "")
	}
	done := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "commands": []string{first, chat, unknown, "с в"}, "stop_on": args{"move_blocked": true}, "wait_ms": 8000})
		if err != nil {
			a.Error(err)
		}
		done <- out
	}()
	check := func(sent int) {
		t.Helper()
		out := a.call("read", args{"after": cursor})
		b := out.ActiveBatch
		if out.QueueDepth != 0 || b == nil || b.Sent != sent || b.Remaining != 5-sent || b.Total != 5 || !b.ReplyPending ||
			!slices.Equal(b.Actions, []string{"пнуть", "…", "…", "север", "восток"}) {
			t.Fatalf("queue %d, progress %+v", out.QueueDepth, b)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.try("send", args{"session_id": a.id, "command": "отклонено", "stop_on": args{}})
		if err == nil || !strings.Contains(err.Error(), "awaiting reply") || !strings.Contains(err.Error(), "пнуть") ||
			!strings.Contains(err.Error(), "восток") {
			t.Fatal("missing progress", err)
		}
		if sent == 1 && (!strings.Contains(err.Error(), "sent 1/5") || !strings.Contains(err.Error(), "4 remaining")) {
			t.Fatal(err)
		}
		for _, secret := range []string{"цель", "говорить", "приватная-фраза", unknown, "отклонено"} {
			if strings.Contains(string(raw), secret) || strings.Contains(err.Error(), secret) {
				t.Fatal("input leaked to read or conflict")
			}
		}
	}
	if got := a.upstream.WaitCommand(t, time.Second); got != first {
		t.Fatal(got)
	}
	check(1)
	// An ambient prompt doesn't answer the first command.
	cursor = a.settle("\nКто-то уходит на север.\n" + calm)
	check(1)
	if _, err := a.try("send", args{"session_id": "wrong", "command": "в", "stop_on": args{}}); err == nil || strings.Contains(err.Error(), "пнуть") {
		t.Fatal("stale request saw progress", err)
	}
	a.push("Хорошо.\n" + calm)
	if got := a.upstream.WaitCommand(t, time.Second); got != chat {
		t.Fatal(got)
	}
	check(2)
	a.push("Вы не можете идти в этом направлении.\n" + calm)
	out := <-done
	if out.Batch == nil || out.Batch.Completed || len(out.Batch.Sent) != 2 || len(out.Batch.Dropped) != 3 ||
		a.call("read", args{}).ActiveBatch != nil {
		t.Fatalf("stopped: %+v", out.Batch)
	}
	a.upstream.AssertNoCommand(t, 60*time.Millisecond)
}

func TestProgressWhileCollectingFinalOutput(t *testing.T) {
	a := newAgent(t)
	calm := prompt(85, 50, "")
	a.settle(calm)
	a.upstream.SetResponse("пнуть", "")
	done := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "command": "пнуть", "stop_on": args{}, "wait_ms": 3000})
		if err != nil {
			a.Error(err)
		}
		done <- out
	}()
	a.upstream.WaitCommand(t, time.Second)
	if b := a.call("read", args{}).ActiveBatch; b == nil || b.Remaining != 0 || !b.ReplyPending {
		t.Fatalf("last line: %+v", b)
	}
	a.push("Хорошо.\n" + calm)
	for {
		b := a.call("read", args{}).ActiveBatch
		if b == nil {
			t.Fatal("missed quiet period")
		}
		if !b.ReplyPending && b.Sent == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := a.try("send", args{"session_id": a.id, "command": "в", "stop_on": args{}}); err == nil || !strings.Contains(err.Error(), "collecting final output") {
		t.Fatal(err)
	}
	if out := <-done; out.Batch == nil || !out.Batch.Completed || a.call("read", args{}).ActiveBatch != nil {
		t.Fatalf("completed: %+v", out.Batch)
	}
	a.upstream.AssertNoCommand(t, 50*time.Millisecond)
}
