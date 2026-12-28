package httpapi

import (
	"slices"
	"testing"
)

const (
	quiet     = "<147/271зд 77/380ма 200/259дв 1069854оп 4577мон 21ч> "
	began     = "Вы начали искать...\n" + quiet
	foundHorn = "\nВы нашли бронзовый рог!\n" + quiet
	foundNone = "\nВы ничего не нашли.\n" + quiet
)

func TestSearchDone(t *testing.T) {
	a := newAgent(t)
	a.settle(quiet)
	done := args{"search_done": true}
	a.upstream.SetResponse("искать", began)
	r := a.call("send", args{"session_id": a.id, "command": "искать", "stop_on": args{"fight_starts": true}, "wait_ms": 2000})
	if !r.Batch.Completed || r.Search == nil || r.Search.Status != "running" {
		t.Fatalf("%+v %+v", r.Batch, r.Search)
	}
	after := r.Search.After
	if r := a.call("read", args{"after": after, "wait_ms": 150, "until": done}); r.Wake != nil || !r.TimedOut {
		t.Fatal("the start is not the result")
	}
	end := a.settle(foundHorn)
	// The result is already behind the latest cursor, and still found.
	for _, in := range []args{{"after": after, "until": done}, {"until": done}} {
		r = a.call("read", in)
		if r.Wake == nil || !slices.Equal(r.Wake.Reasons, []string{"search_done"}) || r.Wake.Detail != "Вы нашли бронзовый рог!" || r.Search.Status != "found" {
			t.Fatalf("%+v %+v", r.Wake, r.Search)
		}
	}
	if r = a.call("read", args{"after": end, "wait_ms": 100, "until": done}); r.Wake != nil {
		t.Fatal("an old result woke a new wait")
	}
	// A new search is not finished by the old result, a quote or a stray find.
	a.upstream.SetResponse("искать", "\n"+began)
	r = a.call("send", args{"session_id": a.id, "command": "искать", "stop_on": args{"fight_starts": true}, "wait_ms": 2000})
	if !r.Batch.Completed {
		t.Fatalf("%+v", r.Batch)
	}
	a.settle("\nГость говорит 'Вы ничего не нашли.'\n" + quiet)
	if r = a.call("read", args{"until": done}); r.Wake != nil {
		t.Fatal(r.Wake)
	}
	// The late result does not answer the next step.
	a.upstream.SetResponse("скан", foundNone[len("\n"):])
	r = a.call("send", args{"session_id": a.id, "command": "скан", "stop_on": args{"fight_starts": true}, "wait_ms": 400})
	if !r.Batch.ReplyPending || r.Search == nil || r.Search.Status != "not_found" {
		t.Fatalf("%+v %+v", r.Batch, r.Search)
	}
	// A move during a search makes later finds ambiguous.
	a.upstream.SetResponse("искать", began)
	r = a.call("send", args{"session_id": a.id, "command": "искать", "wait_ms": 300})
	a.upstream.SetResponse("север", "")
	a.call("send", args{"session_id": a.id, "command": "север", "wait_ms": 100})
	a.settle(foundHorn)
	if r = a.call("read", args{"after": r.Search.After, "until": done}); r.Wake != nil || r.Search.Status != "uncertain" {
		t.Fatalf("%+v %+v", r.Wake, r.Search)
	}
}

// The stop line opens the answer to the step. Both have to arrive.
func TestSearchStoppedByStep(t *testing.T) {
	a := newAgent(t)
	a.settle(room("ПолЯна.") + quiet)
	done, stop := args{"search_done": true}, args{"fight_starts": true, "move_blocked": true}
	a.upstream.SetResponse("искать", began)
	after := act(a, 1000, stop, "искать").Search.After
	a.upstream.SetResponse("восток", "Вы прекратили искать.\n"+room("За сараем.")+quiet)
	r := act(a, 1000, stop, "восток")
	if !r.Batch.Completed || r.Batch.ReplyOutcome != "room_shown" || r.State.Location != "За сараем." || r.State.Room.Title != "За сараем." {
		t.Fatalf("%+v %+v", r.Batch, r.State)
	}
	end := a.settle("\nВы нашли бронзовый рог!\n" + quiet) // Not of this search.
	for _, in := range []args{{"after": after, "until": done}, {"until": done}} {
		r = a.call("read", in)
		if r.Wake == nil || !slices.Equal(r.Wake.Reasons, []string{"search_done"}) || r.Wake.Detail != "Вы прекратили искать." || r.Search.Status != "interrupted" {
			t.Fatalf("%+v %+v", r.Wake, r.Search)
		}
	}
	if r = a.call("read", args{"after": end, "wait_ms": 100, "until": done}); r.Wake != nil {
		t.Fatal(r.Wake)
	}
	if got := a.sent(); !slices.Equal(got, []string{"искать", "восток"}) {
		t.Fatal(got)
	}
}

func TestXPLossAndRecallAdvice(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Поляна.") + "<147/271зд 77/380ма 200/259дв 1069854оп Снага:ранен> ")
	if r := a.call("read", args{}); r.RecallRisk == nil || r.RecallRisk.Phase != "fighting" {
		t.Fatal(r.RecallRisk)
	}
	// A victory needs no waiting. The JSON field disappears.
	a.settle("\nСнага убит!\nСнага падает МЕРТВЫМ.\n" + quiet)
	if r := a.call("read", args{}); r.RecallRisk != nil {
		t.Fatal(r.RecallRisk)
	}
	a.settle("\n<147/271зд 77/380ма 200/259дв 1069854оп Снага:ранен> ")
	before := a.settle("\nВы убегаете из битвы, потеряв 905 очков опыта.\n" + quiet)
	r := a.call("read", args{"after": before - 1, "until": args{"fled": true, "fight_ends": true, "xp_loss": true}})
	if r.Wake == nil || slices.Contains(r.Wake.Reasons, "xp_loss") || !slices.Contains(r.Wake.Reasons, "fled") || r.RecallRisk == nil || r.RecallRisk.Phase != "after_flight" {
		t.Fatalf("%+v %+v", r.Wake, r.RecallRisk)
	}
	// Losing XP blind proves no travel, but nothing more will come.
	a.upstream.SetResponse("колд возврат", "Вы потерЯли 164320 опыта!\nВаши глаза ничего не видЯт!\n"+quiet)
	r = a.call("send", args{"session_id": a.id, "commands": []string{"колд возврат", "скан"}, "stop_on": args{"xp_loss": true}, "wait_ms": 1500})
	if !slices.Equal(r.Batch.Reasons, []string{"xp_loss"}) || r.Batch.ReplyPending || r.Batch.ReplyOutcome != "recall_unconfirmed" || len(r.Batch.Dropped) != 1 || !r.State.Room.Stale {
		t.Fatalf("%+v", r.Batch)
	}
	losses := 0
	for _, e := range r.Unread.Events {
		if e.Kind == "xp_loss" {
			losses++
			if e.Amount != 164320 {
				t.Fatal(e)
			}
		}
	}
	if losses != 1 {
		t.Fatal(r.Unread.Events)
	}
	// Only a new loss wakes or stops anything.
	if r = a.call("read", args{"until": args{"xp_loss": true}}); r.Wake != nil {
		t.Fatal(r.Wake)
	}
	if got := a.sent(); !slices.Equal(got, []string{"колд возврат"}) {
		t.Fatal(got)
	}
}
