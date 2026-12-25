package httpapi

import (
	"slices"
	"testing"
	"time"
)

const (
	restPrompt = "<145/202зд 115/115ма 133/133дв 414197оп 21мон 12ч> "
	tickPrompt = "<159/202зд 115/115ма 133/133дв 414197оп 21мон 13ч> "
	standReply = "ТЯжело вздохнув, вы встаете.\n" + restPrompt
)

// The menu, private input and pager produce five sends but only one game
// prompt. The first in-game batch can start well inside the answer timeout.
func TestBatchAfterEntry(t *testing.T) {
	a := newAgent(t)
	a.settle("Меню: ")
	for _, step := range []struct{ command, response string }{
		{"1", "Имя: "}, {"тест", "Пароль: "}, {"fixture", "\nМеню: "},
		{"A", "Нажмите [ВВОД]\n"}, {"", "Вы прилегли отдохнуть.\n" + restPrompt[:20]},
	} {
		a.upstream.SetResponse(step.command, "")
		if postJSON(t, a.url+"/api/v0/commands/enqueue", args{"command": step.command}) != 200 {
			t.Fatal("menu command rejected")
		}
		if a.upstream.WaitCommand(t, time.Second) != step.command {
			t.Fatal("out of order setup")
		}
		a.settle(step.response)
	}
	a.settle(restPrompt[20:])
	if s := a.call("read", args{}).State; s.Prompt == nil || s.Prompt.HPCurrent != 145 || s.Position != "resting" {
		t.Fatal("missing first game prompt")
	}
	a.upstream.SetResponse("встать", standReply+"\n"+tickPrompt)
	a.upstream.SetResponse("юг", "Дорога.\nВыходы: север.\n"+tickPrompt)
	commands := []string{"встать", "юг", "юг", "юг", "юг", "юг"}
	out := a.call("send", args{"session_id": a.id, "commands": commands, "stop_on": args{}, "wait_ms": 1200})
	if b := out.Batch; !b.Completed || b.ReplyPending || !slices.Equal(b.Sent, commands) || !slices.Equal(a.sent(), commands) {
		t.Fatalf("after menu: %+v, position %s, text %q", b, out.State.Position, out.Text)
	}
}

func TestTickDoesNotAdvanceBatch(t *testing.T) {
	for name, tick := range map[string]string{"tick": "\n" + tickPrompt, "adjacent": tickPrompt, "ambient": "\nЖаба пришла с юга.\n" + tickPrompt} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle("Вы прилегли отдохнуть.\n" + restPrompt)
			a.upstream.SetResponse("встать", tick)
			a.upstream.SetResponse("юг", "Хорошо.\n"+tickPrompt)
			out := a.call("send", args{"session_id": a.id, "commands": []string{"встать", "юг"}, "stop_on": args{}, "wait_ms": 250})
			if b := out.Batch; !slices.Equal(b.Reasons, []string{"wait_expired"}) || !b.ReplyPending || !slices.Equal(b.Sent, []string{"встать"}) || !slices.Equal(b.Dropped, []string{"юг"}) {
				t.Fatalf("tick counted as an answer: %+v", b)
			}
			if a.upstream.WaitCommand(t, time.Second) != "встать" {
				t.Fatal("wrong command")
			}
			a.settle(standReply)
			a.upstream.AssertNoCommand(t, 80*time.Millisecond)
		})
	}
}

func TestBlankEnterStillAcceptsEmptyAnswer(t *testing.T) {
	a := newAgent(t)
	a.settle(restPrompt)
	a.upstream.SetResponse("", "\n"+restPrompt)
	a.upstream.SetResponse("встать", standReply)
	lines := []string{"", "встать"}
	out := a.call("send", args{"session_id": a.id, "commands": lines, "stop_on": args{}, "wait_ms": 1200})
	if b := out.Batch; !b.Completed || !slices.Equal(a.sent(), lines) {
		t.Fatalf("Enter: %+v", b)
	}
}
