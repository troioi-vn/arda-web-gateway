package httpapi

import (
	"slices"
	"testing"
	"time"
)

const (
	leopard  = "Снежный барс:ранен"
	stunned  = "\nСнежный барс оглушил вас своим мощным ударом!\n"
	helpless = "Вы беспомощны!\n"
	awake    = "\nВы пришли в сознание.\n"
)

func TestStunEndsWakesOnANewLineOnly(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(stunned + prompt(100, 50, leopard))
	if out := a.call("read", args{}); out.State.Stunned == nil || !*out.State.Stunned || out.State.Position != "fighting" {
		t.Fatalf("%+v", out.State)
	}
	until := args{"stun_ends": true}
	result := make(chan readResult, 1)
	go func() {
		out, err := a.try("read", args{"after": cursor, "wait_ms": 8000, "until": until})
		if err != nil {
			t.Error(err)
		}
		result <- out
	}()
	for _, other := range []string{
		"\nВ небе сверкнуло, и раскат грома оглушил вас.\n", "\nГость говорит 'Вы пришли в сознание.'\n",
		"\nБарс кусает вас!\n" + prompt(90, 50, leopard), helpless + prompt(90, 50, leopard),
	} {
		a.push(other)
	}
	select {
	case out := <-result:
		t.Fatalf("woke early: %+v", out.Wake)
	case <-time.After(100 * time.Millisecond):
	}
	a.push(awake + prompt(85, 50, leopard))
	out := <-result
	a.wantWake(out, false, "stun_ends")
	after := out.Cursor
	// The recovery between the refusal and the read is not lost.
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 3000, "until": until}), false, "stun_ends")
	// A standing loop does not spin on the old recovery.
	out = a.call("read", args{"wait_ms": 60, "until": until})
	if out.Wake != nil || !out.TimedOut || out.State.Stunned == nil || *out.State.Stunned {
		t.Fatalf("%+v %+v", out.Wake, out.State)
	}
	if out = a.call("read", args{"after": after, "wait_ms": 60, "until": until}); out.Wake != nil {
		t.Fatalf("%+v", out.Wake)
	}
}

func TestStunIsNotIncapacitation(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(prompt(100, 50, leopard))
	a.push(stunned + prompt(90, 50, leopard) + helpless + prompt(80, 50, leopard))
	out := a.call("read", args{"after": cursor, "wait_ms": 80, "until": args{"incapacitated": true}})
	if out.Wake != nil {
		t.Fatalf("%+v", out.Wake)
	}
	// Damage and thresholds stay audible during the stun.
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 3000, "until": args{"stun_ends": true, "hp_below": 85, "hp_drops": true}}), false, "hp_drops", "hp_below")
	if out.Danger == nil || out.Danger.Kind != "fight" {
		t.Fatalf("%+v", out.Danger)
	}
	a.push("\n" + prompt(0, 50, leopard))
	out = a.call("read", args{"after": cursor, "wait_ms": 3000, "until": args{"incapacitated": true}})
	a.wantWake(out, false, "incapacitated")
	if out.State.Stunned != nil {
		t.Fatal("still called a stun at zero health")
	}
}

func TestHelplessStepsAreReported(t *testing.T) {
	fight, calm := prompt(80, 50, leopard), prompt(80, 50, "")
	for name, c := range map[string]struct {
		start           string
		lines, helpless []string
		stop            args
		sent            int
		reason, outcome string
	}{
		// The next line can be the one that saves the character.
		"heal":           {fight, []string{"колд исцеление", "лягнуть"}, []string{"колд исцеление"}, args{"fight_ends": true, "fled": true, "move_blocked": true}, 2, "", ""},
		"last":           {fight, []string{"лягнуть", "колд исцеление"}, []string{"колд исцеление"}, args{"fight_ends": true}, 2, "", ""},
		"route":          {calm, []string{"север", "юг"}, []string{"север"}, args{"move_blocked": true}, 1, "move_blocked", "helpless"},
		"route, no stop": {calm, []string{"север", "лягнуть"}, []string{"север"}, args{}, 2, "", ""},
		"recall":         {calm, []string{"колд возврат", "север"}, []string{"колд возврат"}, args{}, 1, "move_blocked", "helpless"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(c.start)
			for _, line := range c.lines {
				a.upstream.SetResponse(line, "Хорошо.\n"+c.start)
			}
			a.upstream.SetResponse(c.helpless[0], helpless+c.start)
			out := a.call("send", args{"session_id": a.id, "commands": c.lines, "stop_on": c.stop, "wait_ms": 6000})
			b := out.Batch
			if !slices.Equal(b.Helpless, c.helpless) || !slices.Equal(b.Sent, c.lines[:c.sent]) || b.ReplyPending || b.ReplyOutcome != c.outcome {
				t.Fatalf("%+v", b)
			}
			if b.Completed != (c.reason == "") || c.reason != "" && (!slices.Equal(b.Reasons, []string{c.reason}) || b.Detail != "Вы беспомощны!") {
				t.Fatalf("%+v", b)
			}
			if out.State.Stunned == nil || !*out.State.Stunned {
				t.Fatalf("%+v", out.State)
			}
			// Nothing holds back the next command, even while stunned.
			a.upstream.SetResponse("бежать", "Вы убегаете из битвы!\n"+calm)
			if out = a.call("send", args{"session_id": a.id, "command": "бежать", "wait_ms": 2000}); out.Queued != 1 || !slices.Contains(a.sent(), "бежать") {
				t.Fatalf("%+v", out)
			}
		})
	}
}
