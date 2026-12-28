package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	vargNear  = "<387/464зд 343/500ма 297/358дв 3426543оп Варг:почти мертв> "
	vargHurt  = "<387/464зд 343/500ма 297/358дв 3426543оп Варг:УМИРАЕТ> "
	heronNear = "<443/464зд 243/500ма 295/358дв 3384975оп СераЯ цаплЯ:абсолютно здоровa> "
	unseenFoe = "<443/464зд 243/500ма 295/358дв 3384975оп Кто-то> "
	vargDead  = "Варг убит!\nВы получаете 24965 очков опыта (109560 за весь бой).\nВарг падает МЕРТВЫМ.\n"
)

func strike(a *agent, token string, more args, commands ...string) readResult {
	in := args{"session_id": a.id, "commands": commands, "require_target": token, "wait_ms": 2000}
	for key, value := range more {
		in[key] = value
	}
	return a.call("send", in)
}

func TestRequireTarget(t *testing.T) {
	ends := args{"stop_on": args{"fight_ends": true, "fled": true}}
	for name, tc := range map[string]struct {
		before, between, answer string // The token comes from before.
		stop                    args
		sent                    int
		reason, detail          string
	}{
		"same one, new wounds":     {before: vargNear, between: "\nВарг ранит вас.\n" + vargHurt, answer: "Вы лЯгнули варга.\n" + vargHurt, stop: ends, sent: 2},
		"heron arrives":            {before: vargNear, between: "\nСераЯ цаплЯ пришла с запада.\n" + vargNear, answer: "Вы лЯгнули варга.\n" + vargHurt, sent: 2},
		"heron before the first":   {before: vargNear, between: "\n" + vargDead + heronNear, stop: ends, reason: "target_changed", detail: "Варг убит!"},
		"heron between the blows":  {before: vargNear, answer: vargDead + heronNear, stop: ends, sent: 1, reason: "target_changed", detail: "Варг убит!"},
		"namesake between":         {before: vargNear, answer: vargDead + vargNear, sent: 1, reason: "target_changed", detail: "Варг убит!"},
		"over before the first":    {before: vargNear, between: "\n" + vargDead + healthy, reason: "not_fighting"},
		"over between the blows":   {before: vargNear, answer: vargDead + healthy, sent: 1, reason: "not_fighting"},
		"unseen before the first":  {before: vargNear, between: "\n" + unseenFoe, reason: "target_unknown"},
		"kill not yet at a prompt": {before: vargNear, between: "\nВарг убит!\n", reason: "fight_unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(tc.before)
			foe := a.call("read", args{}).Target
			if foe == nil || foe.Opponent != "Варг" || foe.Token != a.id+":1" {
				t.Fatalf("%+v", foe)
			}
			if tc.between != "" {
				a.settle(tc.between)
			}
			a.upstream.SetResponse(kick, tc.answer)
			r := strike(a, foe.Token, tc.stop, kick, kick)
			b := r.Batch
			if b.Completed != (tc.reason == "") || len(b.Sent) != tc.sent || r.Queued != tc.sent || len(b.Dropped) != 2-tc.sent || b.ReplyPending ||
				tc.reason != "" && !slices.Equal(b.Reasons, []string{tc.reason}) || tc.detail != "" && b.Detail != tc.detail {
				t.Fatalf("%+v", b)
			}
			if got := a.sent(); len(got) != tc.sent {
				t.Fatal(got)
			}
		})
	}
}

// Everything that can be wrong with the token itself. Nothing leaves.
func TestRequireTargetToken(t *testing.T) {
	a := newAgent(t)
	a.settle(vargNear)
	old := a.call("read", args{}).Target.Token
	for token, reason := range map[string]string{
		a.id + ":2":                              "target_invalid",
		"00000000-0000-4000-8000-000000000000:1": "target_foreign",
	} {
		if b := strike(a, token, nil, kick).Batch; !slices.Equal(b.Reasons, []string{reason}) || len(b.Sent) != 0 || len(b.Dropped) != 1 {
			t.Fatalf("%s: %+v", token, b)
		}
	}
	for _, token := range []string{"1", a.id, a.id + ":", a.id + ":0", a.id + ":-1", a.id + ":x", ":1"} {
		if _, err := a.try("send", args{"session_id": a.id, "command": kick, "require_target": token}); err == nil || !strings.Contains(err.Error(), "require_target") {
			t.Fatal(token, err)
		}
	}
	if _, err := a.try("send", args{"session_id": a.id, "command": kick, "require_target": old, "stop_on": args{"fight_starts": true}}); err == nil {
		t.Fatal("accepted a start")
	}
	a.call("disconnect", args{"session_id": a.id})
	a.id = a.call("connect", args{}).SessionID
	a.settle(vargNear) // Same name, same number, another session.
	if b := strike(a, old, nil, kick).Batch; !slices.Equal(b.Reasons, []string{"target_foreign"}) || len(b.Sent) != 0 {
		t.Fatalf("%+v", b)
	}
	if got := a.sent(); len(got) != 0 {
		t.Fatal(got)
	}
}

// The token outlives the transcript, and a read without a known opponent has none.
func TestTargetInReads(t *testing.T) {
	a := newAgent(t)
	for _, text := range []string{healthy, unseenFoe} {
		a.settle(text)
		if foe := a.call("read", args{}).Target; foe != nil {
			t.Fatalf("%q: %+v", text, foe)
		}
	}
	a.settle("\n" + vargNear)
	first := a.call("read", args{}).Target
	a.push(strings.Repeat("\nВарг ранит вас.\n"+vargHurt, 600))
	r := a.call("read", args{"after": 1})
	for deadline := time.Now().Add(20 * time.Second); !r.Truncated && time.Now().Before(deadline); {
		r = a.call("read", args{"after": 1}) // A pause is not the end of the output.
	}
	if !r.Truncated || r.Target == nil || r.Target.Token != first.Token || r.Target.SinceCursor != first.SinceCursor || r.Target.Condition != "УМИРАЕТ" {
		t.Fatalf("%v %+v %+v", r.Truncated, r.Target, first)
	}
}
