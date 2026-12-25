package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const noFightReply = "Это умение пригодится вам во время боя."

// Stop a kick on an unsolicited end-of-combat prompt. Its actual answer
// arrives only after the next attack has left the queue.
func TestLateKickBetweenBatches(t *testing.T) {
	calm := prompt(118, 82, "")
	strike := "Выпадом меча вы перерезаете сколопендру!" + prompt(118, 82, "Сколопендра:серьезно поцарапанa")
	for _, tc := range []struct {
		name, late, own string
		reasons         []string
		pending         bool
	}{
		{"same write", noFightReply + calm, strike, nil, false},
		{"missing attack", noFightReply + calm, "\n" + tickPrompt, []string{"wait_expired"}, true},
		{"danger on old answer", noFightReply + prompt(40, 82, ""), "", []string{"hp_below"}, true},
		{"fight starts", noFightReply + calm, strike, []string{"fight_starts"}, false},
		{"real refusal", noFightReply + calm, noFightReply + calm, []string{"fight_ends", "target_gone"}, false},
		{"gone", noFightReply + calm, "Здесь таких нет." + calm, []string{"target_gone"}, false},
		{"older target gone", "Здесь таких нет." + calm, strike, nil, false},
		{"unconscious", noFightReply + calm, "Невозможно, вас сильно оглушило!\n", []string{"incapacitated"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(prompt(118, 82, "МаленькаЯ змеЯ:раненa"))
			a.upstream.SetResponse("пнуть", "\nМаленькаЯ змеЯ убита!"+calm)
			stop := args{"fight_ends": true, "target_gone": true, "hp_below": 95}
			first := a.call("send", args{"session_id": a.id, "command": "пнуть", "stop_on": stop, "wait_ms": 1000})
			if b := first.Batch; !b.ReplyPending || !slices.Equal(b.Reasons, []string{"fight_ends"}) {
				t.Fatalf("first: %+v", b)
			}
			if tc.name == "fight starts" {
				stop = args{"fight_starts": true, "target_gone": true}
			}
			const attack = "убить сколопендра"
			a.upstream.SetResponse(attack, tc.late+tc.own)
			a.upstream.SetResponse("пнуть", "Удар."+prompt(118, 82, "Сколопендра:ранена"))
			wait := 1200
			if tc.name == "missing attack" {
				wait = 300
			}
			out := a.call("send", args{"session_id": a.id, "commands": []string{attack, "пнуть"}, "stop_on": stop, "wait_ms": wait})
			want := []string{"пнуть", attack}
			if tc.reasons == nil {
				want = append(want, "пнуть")
			}
			if b := out.Batch; b.Completed != (tc.reasons == nil) || b.ReplyPending != tc.pending || !slices.Equal(b.Reasons, tc.reasons) ||
				!slices.Equal(b.Sent, want[1:]) || !strings.Contains(out.Text, tc.late) {
				t.Fatalf("second: %+v, text %q", b, out.Text)
			}
			if !slices.Equal(a.sent(), want) {
				t.Fatal("unexpected sends")
			}
		})
	}
}

func TestTickBeforeSplitAnswer(t *testing.T) {
	a := newAgent(t)
	a.settle("Вы прилегли отдохнуть.\n" + restPrompt)
	a.upstream.SetResponse("встать", "")
	a.upstream.SetResponse("юг", "Хорошо.\n"+tickPrompt)
	result := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "commands": []string{"встать", "юг"}, "stop_on": args{}, "wait_ms": 2000})
		if err != nil {
			a.Error(err)
		}
		result <- out
	}()
	if a.upstream.WaitCommand(t, time.Second) != "встать" {
		t.Fatal("wrong first command")
	}
	a.settle("\n" + tickPrompt + "ТЯжело взд")
	a.upstream.AssertNoCommand(t, 60*time.Millisecond)
	a.settle("охнув, вы встаете.\n" + tickPrompt[:20])
	a.upstream.AssertNoCommand(t, 60*time.Millisecond)
	a.push(tickPrompt[20:])
	if out := <-result; !out.Batch.Completed || !slices.Equal(a.sent(), []string{"юг"}) {
		t.Fatalf("split answer: %+v", out.Batch)
	}
}

func TestInstantKillBeforeFirstCombatPrompt(t *testing.T) {
	const attack = "убить человечек"
	const verdict = "Кривоногий человечек убит!"
	for _, tc := range []struct {
		name, line string
		end        bool
		want       []string
	}{
		{"instant", verdict, true, []string{"fight_ends"}},
		{"unrelated", "Другой убит!", true, []string{"fight_ends", "target_gone"}},
		{"quote", "Гость говорит 'Кривоногий человечек убит!'", true, []string{"fight_ends", "target_gone"}},
		{"only target gone", verdict, false, []string{"target_gone"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			calm := prompt(100, 80, "")
			a.settle(calm)
			a.upstream.SetResponse(attack, tc.line+calm)
			a.upstream.SetResponse("пнуть", noFightReply+calm)
			lines := []string{attack, "пнуть", "пнуть"}
			out := a.call("send", args{"session_id": a.id, "commands": lines, "stop_on": args{"fight_ends": tc.end, "target_gone": true}, "wait_ms": 1500})
			n := 2
			if tc.name == "instant" {
				n = 1
				if out.Batch.Detail != verdict {
					t.Fatal(out.Batch)
				}
			}
			if b := out.Batch; b.ReplyPending || !slices.Equal(b.Reasons, tc.want) || !slices.Equal(b.Dropped, lines[n:]) || !slices.Equal(a.sent(), lines[:n]) {
				t.Fatalf("unexpected stop: %+v", b)
			}
		})
	}
}
