package httpapi

import (
	"strings"
	"testing"
)

const readyLine = "Вы можете получить очередное задание."

func TestQuestReadyCursor(t *testing.T) {
	a := newAgent(t)
	wait := func(after int64) readResult {
		return a.call("read", args{"after": after, "wait_ms": 40, "until": args{"quest_ready": true}})
	}
	old := a.settle(prompt(90, 60, "") + readyLine + "\n")
	for _, line := range []string{"Вы получили новое задание.", "Ваше задание отменено.",
		"Маслютик говорит 'В награду я даю вам 30 QP и золото.'", "Гость говорит вам '" + readyLine + "'",
		"Вы можете получить очередное задание через 2 минуты.", "Вы можете получить очередное за"} {
		a.push(line + "\n")
	}
	part := a.settle("Вы можете получить очередное ")
	for _, after := range []int64{0, old, part} {
		if got := wait(after); got.Wake != nil || !got.TimedOut || got.Unread.Through < 5 {
			t.Fatalf("false wake or lost events: %+v", got)
		}
	}
	a.push("задание.\n")
	r := a.call("read", args{"after": part, "wait_ms": 2000, "until": args{"quest_ready": true}})
	a.wantWake(r, false, "quest_ready")
	if r.Wake.Detail != readyLine || r.Unread.Events[len(r.Unread.Events)-1].Kind != "quest" {
		t.Fatal(r)
	}
	a.call("ack", args{"session_id": a.id, "through": r.Unread.Through})
	a.wantWake(wait(part), false, "quest_ready")
	a.settle(readyLine + "\n" + readyLine + "\n" + strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 20))
	overflow := wait(r.Cursor)
	a.wantWake(overflow, false, "quest_ready")
	if overflow.Unread.Dropped == 0 {
		t.Fatal("expected inbox eviction")
	}
	for _, after := range []int64{overflow.Cursor, 0} {
		if got := wait(after); got.Wake != nil || !got.TimedOut {
			t.Fatalf("old availability: %+v", got)
		}
	}
	if len(a.sent()) != 0 {
		t.Fatal("a passive wait sent a command")
	}
}

func TestQuestReadyPrivateBoundary(t *testing.T) {
	a := newAgent(t)
	start := a.settle(prompt(90, 60, ""))
	a.settle(readyLine + "\n")
	a.settle("Password: ")
	a.settle("\n" + prompt(90, 60, ""))
	if r := a.call("read", args{"after": start, "until": args{"quest_ready": true}}); r.Wake != nil {
		t.Fatal(r.Wake)
	}
	a.call("disconnect", args{"session_id": a.id})
	a.wantWake(a.call("read", args{"until": args{"quest_ready": true}}), true, "disconnected")
}
