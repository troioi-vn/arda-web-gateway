package httpapi

import (
	"slices"
	"testing"
)

const (
	climbCalm = "<271/271зд 302/380ма 36/259дв 1142381оп 4556мон 9ч> "
	climbHurt = "<261/271зд 302/380ма 33/259дв 1142381оп 4556мон 9ч> "
	climbTop  = "<206/271зд 283/380ма 199/259дв 1142061оп 4556мон 10ч> "
	climbLine = "Вы начали карабкаться, но поскользнулись и упали!"
	climbFall = climbLine + "\nБЛИН, КАК БОЛЬНО!\n"
	practice  = "Вы стали опытнее в умении 'лезть' (+160 опыта).\n"
	branches  = "\x1b[0;1;37mНижние ветви.\x1b[0m\nНижние ветви отходят от ствола во всех направлениях.\nВыходы: север восток юг запад вверх вниз.\n"
)

func TestClimbInBatch(t *testing.T) {
	for _, tc := range []struct {
		name, command, reply, reason, outcome string
		stop                                  args
		sent                                  int
	}{
		{"fall on a new line", "лезть вверх", "\n" + climbFall + climbHurt, "move_blocked", "climb_failed", args{"move_blocked": true}, 1},
		{"fall after the prompt", "вверх", climbFall + climbHurt, "move_blocked", "climb_failed", args{"move_blocked": true, "fight_starts": true}, 1},
		{"plain direction", "вверх", "\n" + climbFall + climbHurt, "move_blocked", "climb_failed", args{"move_blocked": true}, 1},
		{"practice and fall", "вверх", "\n" + practice + climbFall + climbHurt, "move_blocked", "climb_failed", args{"move_blocked": true}, 1},
		{"low health first", "вверх", "\n" + climbFall + climbHurt, "hp_below", "climb_failed", args{"move_blocked": true, "hp_below": 265}, 1},
		{"stop not requested", "вверх", "\n" + climbFall + climbHurt, "", "", args{"fight_starts": true}, 2},
		{"reached the top", "лезть вверх", branches + climbTop, "", "", args{"move_blocked": true}, 2},
		{"practice and room", "вверх", "\n" + practice + branches + climbTop, "", "", args{"move_blocked": true}, 2},
		{"practice alone", "вверх", practice + climbTop, "wait_expired", "", args{"move_blocked": true}, 1},
		{"cry alone", "вверх", "\nБЛИН, КАК БОЛЬНО!\n" + climbHurt, "wait_expired", "", args{"move_blocked": true}, 1},
		{"health alone", "вверх", climbHurt, "wait_expired", "", args{"move_blocked": true}, 1},
		{"quote", "вверх", "\nГость говорит '" + climbLine + "'\n" + climbHurt, "wait_expired", "", args{"move_blocked": true}, 1},
		{"someone else", "вверх", "\nГость начал карабкаться, но поскользнулся и упал!\n" + climbHurt, "wait_expired", "", args{"move_blocked": true}, 1},
		{"not a move", "скан", "\n" + climbFall + climbHurt, "wait_expired", "", args{"move_blocked": true}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(climbCalm)
			a.upstream.SetResponse(tc.command, tc.reply)
			a.upstream.SetResponse("осмотреться", "Тихо.\n"+climbTop)
			steps := []string{tc.command, "осмотреться"}
			wait := 1800
			if tc.reason == "wait_expired" {
				wait = 500
			}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": tc.stop, "wait_ms": wait})
			b := r.Batch
			var want []string
			if tc.reason != "" {
				want = []string{tc.reason}
			}
			if !slices.Equal(b.Reasons, want) || !slices.Equal(b.Sent, steps[:tc.sent]) || b.ReplyOutcome != tc.outcome ||
				b.ReplyPending != (tc.reason == "wait_expired") || !slices.Equal(a.sent(), steps[:tc.sent]) {
				t.Fatalf("%+v %+v", b, b.Timing)
			}
			if tc.reason == "move_blocked" && b.Detail != climbLine {
				t.Fatal(b.Detail)
			}
		})
	}
}

// The second attempt must own its own fall, and a fall leaves the room open.
func TestRepeatedClimbs(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Сосна.") + climbCalm)
	in := args{"session_id": a.id, "command": "вверх", "stop_on": args{"move_blocked": true}, "wait_ms": 1500}
	a.upstream.SetResponse("вверх", "\n"+climbFall+climbHurt)
	for range 2 {
		r := a.call("send", in)
		if !slices.Equal(r.Batch.Reasons, []string{"move_blocked"}) || r.Batch.ReplyPending || r.State.Room == nil || !r.State.Room.Stale {
			t.Fatalf("%+v %+v", r.Batch, r.State.Room)
		}
	}
	a.upstream.SetResponse("убить осина", "")
	a.call("send", args{"session_id": a.id, "command": "убить осина", "wait_ms": 100})
	if b := a.call("send", in).Batch; !slices.Equal(b.Reasons, []string{"move_blocked"}) {
		t.Fatalf("%+v", b)
	}
	// An unanswered move owns the fall, so the next one stays unresolved.
	a.upstream.SetResponse("север", "")
	a.call("send", args{"session_id": a.id, "command": "север", "wait_ms": 100})
	in["wait_ms"] = 500
	if b := a.call("send", in).Batch; !b.ReplyPending || b.Timing.Unmatched != "earlier_step" {
		t.Fatalf("%+v %+v", b, b.Timing)
	}
	if got := a.sent(); !slices.Equal(got, []string{"вверх", "вверх", "убить осина", "вверх", "север", "вверх"}) {
		t.Fatal(got)
	}
}
