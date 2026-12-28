package httpapi

import (
	"slices"
	"strings"
	"testing"
)

const (
	kick     = "лягнуть"
	tooLate  = "НепонЯтно, в кого вы целите 'лЯгнуть'." // The game sends Я, since я is a Telnet byte.
	thiefHit = "Удар ноги повреждает вороватого человека!\n"
)

func fightOn(a *agent, more args, commands ...string) readResult {
	in := args{"session_id": a.id, "commands": commands, "require_fight": true, "wait_ms": 2000}
	for key, value := range more {
		in[key] = value
	}
	return a.call("send", in)
}

func TestRequireFight(t *testing.T) {
	ends := args{"stop_on": args{"fight_ends": true}}
	for name, tc := range map[string]struct {
		before, answer string
		stop           args
		commands       []string
		sent           int
		reasons        []string
		detail         string
	}{
		"over before the first":       {before: healthy, commands: []string{kick, kick}, reasons: []string{"not_fighting"}},
		"single, already over":        {before: healthy, stop: ends, commands: []string{kick}, reasons: []string{"not_fighting"}},
		"half told":                   {before: thiefNear + "\nВороватый человек убит!\n", commands: []string{kick}, reasons: []string{"fight_unknown"}},
		"all hits land":               {before: thiefNear, answer: thiefHit + thiefNear, stop: ends, commands: []string{kick, kick}, sent: 2},
		"killed by the first":         {before: thiefNear, answer: thiefHit + "Вороватый человек убит!\n" + healthy, commands: []string{kick, kick}, sent: 1, reasons: []string{"not_fighting"}},
		"killed, both conditions":     {before: thiefNear, answer: thiefHit + "Вороватый человек убит!\n" + healthy, stop: ends, commands: []string{kick, kick}, sent: 1, reasons: []string{"fight_ends"}},
		"crossed with the kill":       {before: thiefNear, answer: tooLate + "\n\n" + healthy, commands: []string{kick}, sent: 1, reasons: []string{"not_fighting"}, detail: tooLate},
		"an attack never starts here": {before: healthy, commands: []string{"убить вор"}, reasons: []string{"not_fighting"}},
		"low health comes first":      {before: healthy, stop: args{"stop_on": args{"hp_below": 300}}, commands: []string{kick}, reasons: []string{"hp_below"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(tc.before)
			for _, command := range tc.commands {
				a.upstream.SetResponse(command, tc.answer)
			}
			r := fightOn(a, tc.stop, tc.commands...)
			b := r.Batch
			if !slices.Equal(b.Reasons, tc.reasons) || b.Completed != (tc.reasons == nil) || len(b.Sent) != tc.sent || r.Queued != tc.sent ||
				len(b.Dropped) != len(tc.commands)-tc.sent || b.ReplyPending || tc.detail != "" && !strings.EqualFold(b.Detail, tc.detail) {
				t.Fatalf("%+v", b)
			}
			if got := a.sent(); !slices.Equal(got, tc.commands[:tc.sent]) && tc.sent+len(got) != 0 {
				t.Fatal(got)
			}
		})
	}
}

// Without the option nothing changes, not even for a line that comes too late.
func TestWithoutRequireFight(t *testing.T) {
	a := newAgent(t)
	a.settle(healthy)
	a.upstream.SetResponse(kick, tooLate+"\n\n"+healthy)
	if b := act(a, 2000, args{"fight_ends": true, "target_gone": true}, kick, kick).Batch; !b.Completed || len(b.Sent) != 2 {
		t.Fatalf("%+v", b)
	}
	a.upstream.SetResponse("убить вор", "Вы напали на вора!\n"+thiefNear)
	if b := act(a, 2000, args{"fight_ends": true}, "убить вор").Batch; !b.Completed {
		t.Fatalf("%+v", b)
	}
}

func TestRequireFightRejectsAStart(t *testing.T) {
	a := newAgent(t)
	a.settle(thiefNear)
	_, err := a.try("send", args{"session_id": a.id, "command": kick, "require_fight": true, "stop_on": args{"fight_starts": true}})
	if err == nil || !strings.Contains(err.Error(), "fight_starts") || len(a.sent()) != 0 {
		t.Fatal(err)
	}
}
