package httpapi

import (
	"slices"
	"strings"
	"testing"
)

func TestVisionEvidenceAndReview(t *testing.T) {
	a := newAgent(t)
	start := a.settle(restPrompt + "\n<194/271зд 187/380ма 204/259дв 2252707оп Кто-то> \n" +
		"Вы выпили снадобье 'лечение слепоты'.\nГость говорит 'Вы ослепли!'\nТемно.\n" +
		"Ваша плавучесть повысилась.\nВаше тело отяжелело.\nВы находитесь под действием эффектов:\nслепота\n" + restPrompt)
	vision := args{"blinded": true, "sight_restored": true}
	if r := a.call("read", args{"until": vision}); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal(r.Wake, r.Unread)
	}
	end := a.settle("\nВаши глаза ничего не видЯт!\nВы излечились от слепоты.\n" + restPrompt)
	wait := args{"after": start, "until": vision}
	a.wantWake(a.call("read", wait), false, "blinded", "sight_restored")
	a.wantWake(a.call("read", args{"until": vision}), true, "blinded")
	if r := a.call("read", args{"after": end, "until": vision}); r.Wake != nil || r.Unread.Through != 2 {
		t.Fatal(r.Wake, r.Unread)
	}
	in := args{"session_id": a.id, "commands": []string{"север", "юг"}, "stop_on": vision, "wait_ms": 1200}
	blocked := func() {
		t.Helper()
		if b := a.call("send", in).Batch; len(b.Sent) != 0 || len(b.Dropped) != 2 || !slices.Equal(b.Reasons, []string{"blinded"}) {
			t.Fatal(b)
		}
	}
	blocked()
	a.call("ack", args{"session_id": a.id, "through": 2})
	a.wantWake(a.call("read", wait), false, "blinded", "sight_restored")
	if r := a.call("read", args{"until": vision}); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal(r.Wake, r.Unread)
	}
	a.upstream.SetResponse("север", "\nВы ослепли!\n"+restPrompt)
	r := a.call("send", in)
	if b := r.Batch; !slices.Equal(b.Sent, []string{"север"}) || !slices.Equal(b.Dropped, []string{"юг"}) || !b.ReplyPending || !slices.Equal(b.Reasons, []string{"blinded"}) {
		t.Fatal(b)
	}
	a.settle("\nВы прозрели.\nВы ослепли!\n" + restPrompt)
	a.call("ack", args{"session_id": a.id, "through": r.Unread.Through})
	blocked()
	if sent := a.sent(); !slices.Equal(sent, []string{"север"}) {
		t.Fatal(sent)
	}
}

func TestVisionAndSpellsAfterOverflow(t *testing.T) {
	a := newAgent(t)
	a.settle(restPrompt + "\nВы ослепли!\nВы прозрели.\n" + armourLine + "\nВаше тело отЯжелело...\n" +
		strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 18) + restPrompt)
	cond := args{"blinded": true, "effect_expired": true}
	r := a.call("read", args{"until": cond})
	a.wantWake(r, true, "blinded", "effect_expired")
	u := r.Unread
	if u.EvictedEffect == nil || u.EvictedEffect.Effect != "доспех" || len(u.EvictedAlerts) != 3 || u.EvictedAlerts[0].Kind != "blinded" || u.EvictedAlerts[1].Kind != "sight_restored" || u.EvictedAlerts[2].Effect != "плавать" {
		t.Fatal(u)
	}
	a.call("ack", args{"session_id": a.id, "through": 3})
	b := a.call("send", args{"session_id": a.id, "command": "север", "stop_on": cond, "wait_ms": 1200}).Batch
	if !slices.Equal(b.Reasons, []string{"effect_expired"}) || b.Detail != "Ваше тело отяжелело..." || len(a.sent()) != 0 {
		t.Fatal(b)
	}
	a.call("ack", args{"session_id": a.id, "through": u.Through})
	if r := a.call("read", args{"until": cond}); r.Wake != nil || len(r.Unread.EvictedAlerts) != 0 {
		t.Fatal(r.Wake, r.Unread)
	}
}
