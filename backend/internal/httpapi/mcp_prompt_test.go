package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const compactPrompt = ">245/245з 360/360м 207/207д 5132$ (ночь) 922288оп (...S)>"
const unsupported = ">245/245з 360/360м 207/207д 5132$ {бой} 922288оп неизвестно>"

func TestUnsupportedPromptStopsBeforeNextStep(t *testing.T) {
	a := newAgent(t)
	a.settle(restPrompt)
	a.upstream.SetResponse("встать", "Ответ.\n"+unsupported)
	out := a.call("send", args{"session_id": a.id, "commands": []string{"встать", "юг"}, "stop_on": args{}, "wait_ms": 1500})
	if out.PromptCount != 0 || out.State.Prompt != nil || out.PromptWarning == "" || strings.Contains(out.PromptWarning, "неизвестно") || !out.Batch.ReplyPending ||
		!slices.Equal(out.Batch.Reasons, []string{"unsupported_prompt"}) || !slices.Equal(out.Batch.Dropped, []string{"юг"}) || !slices.Equal(a.sent(), []string{"встать"}) {
		t.Fatalf("%+v %+v", out, out.Batch)
	}
	next := a.call("read", args{"after": out.Cursor})
	if next.PromptWarning == "" || next.Text != "" {
		t.Fatal("lost warning between reads")
	}
	a.settle("\n" + compactPrompt)
	if got := a.call("read", args{}); got.PromptWarning != "" || got.PromptDetails == nil || got.State.Prompt.EXP != 922288 {
		t.Fatal(got)
	}
}

func TestPacedAfterHelp(t *testing.T) {
	for _, tc := range []struct {
		name, initial, cmd, reply string
		ok                        bool
	}{
		{"stand", "спра тема", "встать", standReply, true},
		{"look", "справка тема", "смотреть", room("У камина.") + compactPrompt, true},
		{"late look", "смотреть", "смотреть", room("У камина.") + compactPrompt, false},
		{"move", "справка тема", "вверх", room("У камина.") + compactPrompt, true},
		{"old move", "север", "вверх", room("У камина.") + compactPrompt, false},
		{"old stand", "встать", "встать", standReply, false},
		{"tick", "спра тема", "встать", "\n" + compactPrompt, false},
		{"ambient", "спра тема", "вверх", "\n" + room("Двор.") + compactPrompt, false},
		{"no title", "спра тема", "вверх", "Выходы: вниз.\n" + compactPrompt, false},
		{"late kick", "пнуть", "встать", standReply, false},
		{"quote", "спра тема", "встать", "Гость говорит 'ТЯжело вздохнув, вы встаете.'\n" + compactPrompt, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle("Вы прилегли отдохнуть.\n" + compactPrompt)
			a.upstream.SetResponse(tc.initial, "\nСправка.\nТекст.\n"+compactPrompt)
			before := a.call("send", args{"session_id": a.id, "command": tc.initial, "wait_ms": 1200})
			if before.TimedOut || before.PromptCount != 1 {
				t.Fatalf("setup %+v", before)
			}
			a.upstream.SetResponse(tc.cmd, tc.reply)
			a.upstream.SetResponse("скан", "Осмотр.\n"+compactPrompt)
			wait := 350
			if tc.ok {
				wait = 1600
			}
			out := a.call("send", args{"session_id": a.id, "commands": []string{tc.cmd, "скан"}, "stop_on": args{"fight_starts": true}, "wait_ms": wait})
			want := []string{tc.initial, tc.cmd}
			if tc.ok {
				want = append(want, "скан")
			}
			if b := out.Batch; b.Completed != tc.ok || b.ReplyPending == tc.ok || !slices.Equal(a.sent(), want) {
				t.Fatalf("%+v", b)
			}
		})
	}
}

func TestCompactTickBeforeSplitAnswer(t *testing.T) {
	a := newAgent(t)
	a.settle("Вы прилегли отдохнуть.\n" + compactPrompt)
	a.upstream.SetResponse("встать", "\n"+compactPrompt)
	a.upstream.SetResponse("вниз", room("Подвал.")+compactPrompt)
	done := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "commands": []string{"встать", "вниз"}, "stop_on": args{}, "wait_ms": 2000})
		if err != nil {
			t.Error(err)
		}
		done <- out
	}()
	if a.upstream.WaitCommand(t, time.Second) != "встать" {
		t.Fatal("wrong command")
	}
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	a.push("ТЯжело вздохнув, вы встаете.\n" + compactPrompt[:18])
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	a.push(compactPrompt[18:])
	out := <-done
	if !out.Batch.Completed || out.State.Location != "Подвал." || out.State.Position != "standing" || out.PromptCount != 3 || out.PromptDetails.Coins != 5132 || !slices.Equal(a.sent(), []string{"вниз"}) {
		t.Fatal(out.Batch)
	}
}
