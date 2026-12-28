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

func TestProbableBlindnessStops(t *testing.T) {
	const known = "<216/271зд 127/380ма 148/259дв 1561490оп Снага:имеет несколько глубоких ран> "
	const blow = "\nУдаром лезвия снага разрезает вас!\nУдар в глаз снаги повреждает вас!\n<191/271зд 127/380ма 146/259дв 1561490оп Кто-то> "
	a := newAgent(t)
	start := a.settle(known)
	cond := args{"blinded": true}
	in := args{"session_id": a.id, "commands": []string{"пнуть", "пнуть"}, "stop_on": cond, "wait_ms": 1500}
	a.upstream.SetResponse("пнуть", blow)
	b := a.call("send", in).Batch
	if !slices.Equal(b.Sent, []string{"пнуть"}) || len(b.Dropped) != 1 || !slices.Equal(b.Reasons, []string{"maybe_blinded"}) || !strings.HasPrefix(b.Detail, "Возможна слепота") {
		t.Fatal(b)
	}
	a.wantWake(a.call("read", args{"after": start, "until": cond}), false, "maybe_blinded")
	a.wantWake(a.call("read", args{"until": cond}), true, "maybe_blinded")
	if b := a.call("send", in).Batch; len(b.Sent) != 0 || !slices.Equal(b.Reasons, []string{"maybe_blinded"}) {
		t.Fatal(b)
	}
	a.settle("\nВы излечились от слепоты.\n" + strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 18) + known)
	r := a.call("read", args{"until": cond})
	a.wantWake(r, true, "maybe_blinded")
	if u := r.Unread; len(u.EvictedAlerts) != 2 || u.EvictedAlerts[0].Kind != "maybe_blinded" {
		t.Fatal(u)
	}
	a.call("ack", args{"session_id": a.id, "through": r.Unread.Through})
	if r := a.call("read", args{"until": cond}); r.Wake != nil {
		t.Fatal(r.Wake)
	}
	if sent := a.sent(); !slices.Equal(sent, []string{"пнуть"}) {
		t.Fatal(sent)
	}
}

// Blindness and the killing blow share one prompt, so "Кто-то" never appears.
func TestBlindedAsTheFightEnds(t *testing.T) {
	const known = "<200/271зд 298/380ма 158/259дв 1284274оп Черная ольха:УМИРАЕТ> "
	const last = "\nЧерная ольха ослепила вас!\nУдаром лезвия вы <-уродуете-> кого-то!\nКто-то убита!\nВы получаете 1198 очков опыта (7671 за весь бой).\nВы слышите предсмертный крик кого-то.\n<200/271зд 298/380ма 158/259дв 1282301оп 4556мон 21ч> "
	a := newAgent(t)
	start := a.settle(known)
	until := args{"hp_below": 130, "fight_ends": true, "blinded": true, "disarmed": true}
	stop := args{"fight_ends": true, "blinded": true}
	a.upstream.SetResponse("пнуть", last)
	r := a.call("send", args{"session_id": a.id, "commands": []string{"пнуть", "север"}, "stop_on": stop, "wait_ms": 1500})
	if b := r.Batch; !slices.Equal(b.Sent, []string{"пнуть"}) || !slices.Equal(b.Dropped, []string{"север"}) || !slices.Equal(b.Reasons, []string{"fight_ends", "blinded"}) {
		t.Fatal(b)
	}
	a.wantWake(a.call("read", args{"after": start, "until": until}), false, "fight_ends", "blinded")
	if u := a.call("read", args{}).Unread; len(u.Events) != 1 || u.Events[0].Kind != "blinded" || u.Events[0].Text != "Черная ольха ослепила вас!" {
		t.Fatal(u)
	}
	// Still blind and out of combat. The next step must not leave.
	if b := a.call("send", args{"session_id": a.id, "command": "север", "stop_on": args{"blinded": true}, "wait_ms": 900}).Batch; len(b.Sent) != 0 || !slices.Equal(b.Reasons, []string{"blinded"}) {
		t.Fatal(b)
	}
}

func TestCurrentVisionSurvivesReview(t *testing.T) {
	a := newAgent(t)
	known := prompt(90, 60, "Бук:ранен")
	hidden := prompt(90, 60, "Кто-то")
	calm := prompt(90, 60, "")
	const strike = "Удар в глаз бука повреждает вас!\n"
	const cure = "Вы излечились от слепоты.\n"
	check := func(want string, through int64) {
		t.Helper()
		r := a.call("read", args{})
		if r.Vision != want || r.Unread.Through != through {
			t.Fatalf("want %s through %d, got %s %+v", want, through, r.Vision, r.Unread)
		}
	}
	ack := func(n int64) { a.call("ack", args{"session_id": a.id, "through": n}) }
	a.settle(calm + hidden)
	check("unknown", 0)
	a.settle(known + "Удар в глаз бука не попадает в вас.\n" + hidden)
	check("unknown", 0)
	a.settle(known + cure)
	check("clear", 1)
	ack(1) // Before the next prompt, without losing the baseline.
	a.settle(strike + hidden)
	check("maybe_blinded", 2)
	ack(2)
	a.settle(hidden + calm)
	check("maybe_blinded", 0)
	if r := a.call("read", args{"reply_token": "expired"}); r.Vision != "maybe_blinded" || r.ReplyStatus != "unavailable" {
		t.Fatal(r)
	}
	a.upstream.SetResponse("проверка", "")
	if r := a.call("send", args{"session_id": a.id, "command": "проверка"}); r.Vision != "maybe_blinded" {
		t.Fatal(r)
	}
	if !slices.Equal(a.sent(), []string{"проверка"}) {
		t.Fatal("unexpected writes")
	}
	a.settle(cure + known)
	check("clear", 3)
	a.settle(strike + cure + hidden)
	check("clear", 4) // A prior strike cannot undo a subsequent cure.
	a.settle(known + strike + hidden + "Вы ослепли!\n")
	check("blinded", 6)
	ack(6)
	a.settle(hidden + calm)
	check("blinded", 0)
	a.settle(known)
	check("clear", 0)
	a.settle("Вы ослепли!\n" + calm + strings.Repeat("Вам хочется пить!\nВам хочется есть!\n", 20))
	check("blinded", 47)
	ack(47)
	check("blinded", 0)
	a.settle("Password: ")
	if r := a.call("read", args{}); !r.PrivateInput || r.Vision != "unknown" {
		t.Fatal(r)
	}
	a.settle("\n" + calm)
	check("unknown", 0)
	a.settle(known + strike + hidden)
	check("maybe_blinded", 48)
	a.call("disconnect", args{"session_id": a.id})
	check("unknown", 48)
	a.upstream.connMu.Lock()
	a.upstream.conn = nil
	a.upstream.connMu.Unlock()
	a.id = a.call("connect", args{}).SessionID
	a.settle(hidden)
	check("unknown", 0)
	if len(a.sent()) != 0 {
		t.Fatal("unexpected auto action")
	}
}

func TestVisionAfterReviewingCureAndStrikeTogether(t *testing.T) {
	a := newAgent(t)
	known, hidden := prompt(90, 60, "Бук:ранен"), prompt(85, 60, "Кто-то")
	const cure = "Вы излечились от слепоты.\n"
	a.settle(known + cure + known + "Удар в глаз бука повреждает вас!\n" + hidden)
	r := a.call("read", args{})
	if r.Vision != "maybe_blinded" || r.Unread.Through != 2 || len(r.Unread.Events) != 2 || r.Unread.Events[0].Kind != "sight_restored" || r.Unread.Events[1].Kind != "maybe_blinded" {
		t.Fatal(r.Vision, r.Unread)
	}
	a.call("ack", args{"session_id": a.id, "through": r.Unread.Through})
	if r = a.call("read", args{}); r.Vision != "maybe_blinded" || r.Unread.Through != 0 {
		t.Fatal(r.Vision, r.Unread)
	}
	a.settle(cure + known)
	if r = a.call("read", args{}); r.Vision != "clear" || r.Unread.Through != 3 {
		t.Fatal(r.Vision, r.Unread)
	}
}
