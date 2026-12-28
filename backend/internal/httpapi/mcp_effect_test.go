package httpapi

import (
	"slices"
	"strings"
	"testing"
)

const armourLine = "Магический доспех, окружавший ваше тело, исчез."

func TestEffectExpiryBetweenPrompts(t *testing.T) {
	a := newAgent(t)
	const calm = "<271/271зд 184/380ма 239/259дв 1000оп 31мон 9ч> "
	cond := args{"effect_expired": true}
	start := a.settle(calm + "\r\nМагический доспех, окружавший ")
	a.settle("ваше тело, исчез.")
	wait := args{"after": start, "until": cond}
	if r := a.call("read", wait); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal("partial line woke reader")
	}
	end := a.settle("\r\n\r\n" + calm)
	for range 2 {
		r := a.call("read", wait)
		a.wantWake(r, false, "effect_expired")
		if r.Wake.Detail != armourLine || r.Unread.Through != 1 || len(r.Unread.Events) != 1 {
			t.Fatal(r.Wake, r.Unread)
		}
		e := r.Unread.Events[0]
		if e.Kind != "effect_expired" || e.Effect != "доспех" || e.Text != armourLine || e.Count != 1 {
			t.Fatal(e)
		}
	}
	r := a.call("read", args{"after": end, "until": cond})
	if r.Wake != nil || r.Text != "" || r.Unread.Through != 1 {
		t.Fatal(r.Wake, r.Unread)
	}
	a.wantWake(a.call("read", args{"until": cond}), true, "effect_expired")
	a.settle("\n" + armourLine + "\n" + calm)
	if u := a.call("read", args{}).Unread; len(u.Events) != 1 || u.Events[0].Count != 2 {
		t.Fatal(u)
	}
	left := a.call("ack", args{"session_id": a.id, "through": 1}).Unread
	if left.Through != 2 || left.Events[0].Count != 1 || left.Events[0].Effect != "доспех" {
		t.Fatal(left)
	}
	a.call("ack", args{"session_id": a.id, "through": 2})
	a.wantWake(a.call("read", wait), false, "effect_expired")
	if r := a.call("read", args{"until": cond}); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal("old alert resurfaced")
	}
}

func TestEffectExpiryAdmissionAndSession(t *testing.T) {
	a := newAgent(t)
	start := a.settle(restPrompt)
	before := a.call("read", args{})
	a.settle("\n" + armourLine + "\n" + strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 18) + restPrompt)
	cond := args{"effect_expired": true}
	in := args{"session_id": a.id, "commands": []string{"где", "скан"}, "stop_on": cond, "wait_ms": 1500}
	check := func() readResult {
		t.Helper()
		r := a.call("send", in)
		if b := r.Batch; b.Completed || len(b.Sent) != 0 || len(b.Dropped) != 2 || !slices.Equal(b.Reasons, []string{"effect_expired"}) || b.Detail != armourLine || len(b.Water) != 0 {
			t.Fatal(b)
		}
		return r
	}
	u := check().Unread
	if u.Dropped == 0 || u.EvictedEffect == nil || u.EvictedEffect.Effect != "доспех" || u.EvictedEffect.Line != armourLine || len(u.EvictedWater) != 0 {
		t.Fatal(u)
	}
	a.call("ack", args{"session_id": a.id, "through": u.Through})
	in["water_ack"] = *before.WaterAck
	if check().Unread.EvictedEffect != nil {
		t.Fatal("ack left an evicted warning")
	}
	a.settle("\n" + armourLine + "\n" + prompt(25, 50, ""))
	a.wantWake(a.call("read", args{"after": start, "until": args{"effect_expired": true, "hp_below": 30}}), false, "hp_below", "effect_expired")
	a.call("disconnect", args{"session_id": a.id})
	next := a.call("connect", args{}).SessionID
	if _, err := a.try("ack", args{"session_id": a.id, "through": 1}); err == nil {
		t.Fatal("stale ack accepted")
	}
	a.settle(restPrompt)
	if r := a.call("read", args{"until": cond}); r.Unread.Through != 0 || r.Wake != nil {
		t.Fatal(r.Wake, r.Unread)
	}
	a.upstream.SetResponse("скан", "Хорошо.\n"+restPrompt)
	r := a.call("send", args{"session_id": next, "command": "скан", "stop_on": cond, "wait_ms": 1500})
	if !r.Batch.Completed || !slices.Equal(a.sent(), []string{"скан"}) {
		t.Fatal(r.Batch)
	}
}

func TestStoneExpiryWithOtherSpells(t *testing.T) {
	const stone = "Ваша кожа перестала быть твердой, как камень."
	a := newAgent(t)
	watch := args{"effect_expired": true}
	a.settle(restPrompt + "Гость говорит '" + stone + "'\nВаша кожа почти перестала быть твердой, как камень.\n" + stone + " Заметка.\n" + restPrompt)
	start := a.settle(stone)
	if r := a.call("read", args{"until": watch}); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal("quote, similar or incomplete line triggered expiration", r.Unread)
	}
	end := a.settle("\r\n")
	wait := args{"after": start, "until": watch}
	r := a.call("read", wait)
	a.wantWake(r, false, "effect_expired")
	if r.Wake.Detail != stone || r.Unread.Through != 1 || r.Unread.Events[0].Effect != "закаменеть" {
		t.Fatal(r.Wake, r.Unread)
	}
	if r := a.call("read", args{"after": end, "until": watch}); r.Wake != nil || r.Unread.Through != 1 {
		t.Fatal(r.Wake, r.Unread)
	}
	a.settle(armourLine + "\nВаше тело отяжелело...\n" + restPrompt)
	r = a.call("read", wait)
	a.wantWake(r, false, "effect_expired")
	if r.Unread.Through != 3 || len(r.Unread.Events) != 3 {
		t.Fatal(r.Unread)
	}
	for i, name := range []string{"закаменеть", "доспех", "плавать"} {
		if e := r.Unread.Events[i]; e.Kind != "effect_expired" || e.Effect != name || e.Count != 1 {
			t.Fatal(e)
		}
	}
	a.settle(strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 18) + restPrompt)
	u := a.call("read", args{}).Unread
	if u.EvictedEffect == nil || u.EvictedEffect.Effect != "доспех" || len(u.EvictedAlerts) != 2 || u.EvictedAlerts[0].Effect != "закаменеть" || u.EvictedAlerts[1].Effect != "плавать" {
		t.Fatal(u)
	}
	left := a.call("ack", args{"session_id": a.id, "through": 1}).Unread
	if len(left.EvictedAlerts) != 1 || left.EvictedAlerts[0].Effect != "плавать" || left.EvictedEffect == nil {
		t.Fatal(left)
	}
	a.call("ack", args{"session_id": a.id, "through": u.Through})
	if r := a.call("read", args{"until": watch}); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal(r.Wake, r.Unread)
	}
	a.wantWake(a.call("read", wait), false, "effect_expired")
	if len(a.sent()) != 0 {
		t.Fatal(a.sent())
	}
}
