package httpapi

import (
	"slices"
	"testing"
)

const (
	digBegan = "Вы начали копать...\n" + quiet
	digSpoon = "\n(Вы ковырЯете землю лопатой.)\nВы выкопали серебрЯную ложку!\nВы стали опытнее в умении 'копать' (+160 опыта).\n" + quiet
	digNone  = "\n(Вы ковырЯете землю руками.)\nПохоже, вы впустую тратите свои силы.\n" + quiet
	keptWand = "Кладовщик вынес осиновый кол из комнаты, бормоча о том, что не может хранить так много вещей."
	keptBand = "Кладовщик вынес браслет из березовой коры из комнаты, бормоча о том, что не может хранить так много вещей."
)

func act(a *agent, wait int, stop args, commands ...string) readResult {
	return a.call("send", args{"session_id": a.id, "commands": commands, "stop_on": stop, "wait_ms": wait})
}

// A finished искать must not answer a wait for the копать that follows it.
func TestDigHasItsOwnResult(t *testing.T) {
	a := newAgent(t)
	a.settle(quiet)
	fights, done := args{"fight_starts": true}, args{"search_done": true}
	a.upstream.SetResponse("искать", began)
	act(a, 1000, fights, "искать")
	a.settle(foundNone)
	a.upstream.SetResponse("копать", digBegan)
	r := act(a, 1000, fights, "копать")
	if !r.Batch.Completed || r.Search == nil || r.Search.Action != "dig" || r.Search.Status != "running" {
		t.Fatalf("%+v %+v", r.Batch, r.Search)
	}
	after := r.Search.After
	if r = a.call("read", args{"until": done, "wait_ms": 100}); r.Wake != nil {
		t.Fatal("the old search answered", r.Wake)
	}
	a.settle(foundNone) // Not a result of digging.
	a.settle(digSpoon)
	r = a.call("read", args{"after": after, "until": done})
	if r.Wake == nil || r.Search.Status != "found" || r.Search.Text != "Вы выкопали серебряную ложку!" {
		t.Fatalf("%+v %+v", r.Wake, r.Search)
	}
	// A second копать interrupts the first, and only the new one counts.
	act(a, 1000, fights, "копать")
	a.upstream.SetResponse("копать", "Вы прекратили копать.\n"+digBegan)
	r = act(a, 1000, fights, "копать")
	if !r.Batch.Completed || r.Search.Status != "running" || r.Search.DoneCursor != 0 {
		t.Fatalf("%+v %+v", r.Batch, r.Search)
	}
	a.settle(digNone)
	if r = a.call("read", args{"until": done}); r.Wake == nil || r.Search.Status != "not_found" {
		t.Fatalf("%+v %+v", r.Wake, r.Search)
	}
	// Any other command can stop it as well.
	a.upstream.SetResponse("копать", digBegan)
	act(a, 1000, fights, "копать")
	a.upstream.SetResponse("север", "Вы прекратили копать.\nПолЯна.\nВыходы: юг.\n"+quiet)
	act(a, 1000, fights, "север")
	if r = a.call("read", args{"until": done}); r.Wake == nil || r.Search.Status != "interrupted" {
		t.Fatalf("%+v %+v", r.Wake, r.Search)
	}
	if n := len(a.sent()); n != 6 {
		t.Fatal(n)
	}
}

func TestStorageOverflow(t *testing.T) {
	a := newAgent(t)
	a.settle(quiet)
	a.settle("\nГость говорит '" + keptWand + "'\n" + quiet)
	if u := a.call("read", args{}).Unread; len(u.Events) != 0 {
		t.Fatal(u.Events)
	}
	put := "Вы положили рог в стеллаж.\n"
	a.upstream.SetResponse("положить рог", put+keptWand+"\n"+quiet)
	a.upstream.SetResponse("положить шишка", put+keptBand+"\n"+quiet)
	for i, step := range []string{"положить рог", "положить шишка"} {
		// The first item stays unread and doesn't block the second send.
		b := act(a, 1000, args{"storage_full": true}, step, "скан").Batch
		if !slices.Equal(b.Reasons, []string{"storage_full"}) || len(b.Dropped) != 1 || b.Detail != []string{keptWand, keptBand}[i] {
			t.Fatalf("%+v", b)
		}
	}
	u := a.call("read", args{}).Unread
	if len(u.Events) != 2 || u.Events[0].Text != keptWand || u.Events[1].Text != keptBand || u.Events[0].Kind != "storage_full" {
		t.Fatalf("%+v", u.Events)
	}
	if got := a.sent(); !slices.Equal(got, []string{"положить рог", "положить шишка"}) {
		t.Fatal(got)
	}
}

func TestStepAfterBurialIsLate(t *testing.T) {
	a := newAgent(t)
	a.settle(quiet)
	a.upstream.SetResponse("закопать труп", "Вы закопали труп волка в землю.\nМанвэ нравЯтсЯ ваши действиЯ.\nПокойсЯ в мире.\n"+quiet)
	a.upstream.SetResponse("север", "")
	b := act(a, 300, args{"fight_starts": true}, "закопать труп", "север").Batch
	if !b.ReplyPending || b.Timing.HeldBy != "закопать" || b.Timing.Step != 2 || b.ReplyToken == "" {
		t.Fatalf("%+v %+v", b, b.Timing)
	}
	a.sent()
}
