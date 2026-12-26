package httpapi

import "testing"

func TestSpellTimersInReadsAndSends(t *testing.T) {
	a := newAgent(t)
	a.settle(restPrompt)
	if r := a.call("read", args{}); r.Spells != nil {
		t.Fatal(r.Spells)
	}
	a.upstream.SetResponse("колд плавать", "Ваша плавучесть повысилась.\n"+restPrompt)
	r := a.call("send", args{"session_id": a.id, "command": "колд плавать", "wait_ms": 900})
	if len(r.Spells) != 1 || r.Spells[0].Effect != "плавать" || !r.Spells[0].StartObserved || r.Unread.Through != 0 {
		t.Fatal(r.Spells, r.Unread)
	}
	since := r.Spells[0].Since
	a.settle("\nВы находитесь под действием эффектов:\nплавать\nдоспех\n" + restPrompt)
	r = a.call("read", args{})
	if len(r.Spells) != 2 || r.Spells[0].StartObserved || r.Spells[1].Since != since || r.Spells[1].ListedSeconds == nil {
		t.Fatal(r.Spells)
	}
	// Hidden input can hide an ending, so nothing carries over.
	a.settle("Password: ")
	if r := a.call("read", args{}); r.Spells != nil {
		t.Fatal(r.Spells)
	}
	a.settle("\n" + restPrompt)
	if r := a.call("read", args{}); r.Spells != nil {
		t.Fatal(r.Spells)
	}
}
