package httpapi

import (
	"slices"
	"testing"
	"time"
)

const (
	lashCast  = "колд электрокнут"
	lashCalm  = "<249/271зд 353/380ма 168/259дв 1358062оп 4556мон 20ч> "
	lashFight = "<249/271зд 353/380ма 168/259дв 1358062оп Корявая осина:абсолютно здоровa> "
	lashTick  = "<246/271зд 353/380ма 165/259дв 1349568оп Корявая осина:серьезно поцарапанa> "
	lashAfter = "<246/271зд 338/380ма 165/259дв 1348782оп Корявая осина:серьезно поцарапанa> "
	lashRound = "\nВетка осины больно бьет вас по руке.\nУдаром лезвия вы разрезаете корявую осину!\n\n"
	lashHit   = "Электрокнут царапает корявую осину.\n\n"
)

// The attack and the cast are separate sends, as in play.
func TestCastAfterSeparateAttack(t *testing.T) {
	for _, tc := range []struct {
		name, attack, cast string
		between            []string // Ordinary sends after the attack, without a reply.
		matched            bool
		why                string
	}{
		{"attack and round recognized", "Ударом лезвия вы распарываете корявую осину!\n\n" + lashFight, lashRound + lashTick + lashHit + lashAfter, nil, true, ""},
		{"bare attack", lashFight, lashHit + lashAfter, nil, true, ""},
		{"bare attack then a round", lashFight, lashRound + lashTick + lashHit + lashAfter, nil, true, ""},
		{"bare attack, failed cast", lashFight, "Вы не смогли сконцентрироваться.\n" + lashTick, nil, true, ""},
		{"two attacks", lashFight, lashHit + lashAfter, []string{"убить осина"}, true, ""},
		{"round only", lashFight, lashRound + lashAfter, nil, false, ""},
		{"prompt and mana only", lashFight, lashAfter, nil, false, "no_reply_block"},
		{"late attack reply", lashFight, "Ударом лезвия вы распарываете корявую осину!\n" + lashAfter, nil, false, "earlier_step"},
		{"someone else's whip", lashFight, "Электрокнут Гостя царапает корявую осину.\n" + lashAfter, nil, false, "earlier_step"},
		{"ambient whip", lashFight, "\n" + lashHit + lashAfter, nil, false, ""},
		{"another skill in between", lashFight, lashHit + lashAfter, []string{"пнуть"}, false, ""},
		{"earlier cast unanswered", lashFight, lashHit + lashAfter, []string{lashCast}, false, "earlier_step"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(lashCalm)
			a.upstream.SetResponse("убить осина", tc.attack)
			a.call("send", args{"session_id": a.id, "command": "убить осина", "wait_ms": 300})
			sent := []string{"убить осина"}
			for _, line := range tc.between {
				a.upstream.SetResponse(line, "")
				a.call("send", args{"session_id": a.id, "command": line, "wait_ms": 100})
				sent = append(sent, line)
			}
			a.upstream.SetResponse(lashCast, tc.cast)
			b := a.call("send", args{"session_id": a.id, "commands": []string{lashCast}, "stop_on": args{"fled": true, "blinded": true}, "wait_ms": 700}).Batch
			if b.Completed != tc.matched || b.ReplyPending == tc.matched || len(b.Sent) != 1 {
				t.Fatalf("%+v %+v", b, b.Timing)
			}
			if tc.why != "" && (b.Timing == nil || b.Timing.Unmatched != tc.why) {
				t.Fatalf("%+v", b.Timing)
			}
			if got := a.sent(); !slices.Equal(got, append(sent, lashCast)) {
				t.Fatal(got)
			}
		})
	}
}

// Each repeated cast needs its own reply, and stops still come first.
func TestRepeatedCastsAfterBareAttack(t *testing.T) {
	start := func(t *testing.T) *agent {
		a := newAgent(t)
		a.settle(lashCalm)
		a.upstream.SetResponse("убить осина", lashFight)
		a.call("send", args{"session_id": a.id, "command": "убить осина", "wait_ms": 300})
		a.upstream.SetResponse(lashCast, "")
		return a
	}
	run := func(a *agent) chan *batchReport {
		done := make(chan *batchReport, 1)
		go func() {
			r, err := a.try("send", args{"session_id": a.id, "commands": []string{lashCast, lashCast, lashCast}, "stop_on": args{"fled": true, "hp_below": 110}, "wait_ms": 1600})
			if err != nil {
				a.Error(err)
			}
			done <- r.Batch
		}()
		a.upstream.WaitCommand(a.T, time.Second) // The attack.
		a.upstream.WaitCommand(a.T, time.Second)
		return done
	}
	t.Run("one reply per cast", func(t *testing.T) {
		a := start(t)
		done := run(a)
		a.push(lashHit + lashAfter)
		a.upstream.WaitCommand(t, time.Second)
		a.push(lashRound + lashTick) // A round cannot release the third cast.
		b := <-done
		if len(b.Sent) != 2 || len(b.Dropped) != 1 || !b.ReplyPending {
			t.Fatalf("%+v", b)
		}
	})
	t.Run("low health", func(t *testing.T) {
		a := start(t)
		done := run(a)
		a.push(lashHit + "<90/271зд 338/380ма 165/259дв 1348782оп Корявая осина:серьезно поцарапанa> ")
		b := <-done
		if len(b.Sent) != 1 || len(b.Dropped) != 2 || !slices.Equal(b.Reasons, []string{"hp_below"}) {
			t.Fatalf("%+v", b)
		}
	})
}
