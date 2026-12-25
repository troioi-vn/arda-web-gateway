package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const cancelQuest = "задание отменить"
const cancelLine = "Вы отказались от задания!"
const cooldown = "Можете получить очередное задание через 12 минут."
const cancelPrompt = "<202/202зд 115/115ма 137/138дв 394417оп 5мон 0ч> "

func TestCancellationAfterOrdinarySend(t *testing.T) {
	for _, tc := range []struct{ name, helpPrefix, cancelPrefix string }{
		{"ordinary", "", ""}, {"help page", "\n", ""}, {"cancellation", "", "\n"}, {"both", "\n", "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(cancelPrompt)
			a.upstream.SetResponse("спра область", tc.helpPrefix+"Область.\nОписание.\n"+cancelPrompt)
			a.upstream.SetResponse("где пиявка", "Вокруг нет никого, похожего на пиявка.\n"+cancelPrompt)
			info := []string{"спра область", "где пиявка"}
			before := a.call("send", args{"session_id": a.id, "commands": info, "wait_ms": 1500})
			if before.PromptCount != 2 || before.TimedOut {
				t.Fatal("missing setup replies")
			}
			a.upstream.SetResponse(cancelQuest, tc.cancelPrefix+cancelLine+"\n"+cooldown+"\n"+cancelPrompt)
			a.upstream.SetResponse("запад", "Хорошо.\n"+cancelPrompt)
			steps := []string{cancelQuest, "запад", "запад"}
			out := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fight_starts": true}, "wait_ms": 1500})
			if b := out.Batch; !b.Completed || b.ReplyPending || !slices.Equal(b.Sent, steps) || b.ReadAfter != nil ||
				!strings.Contains(out.Text, cooldown) || !slices.Equal(a.sent(), append(info, steps...)) {
				t.Fatalf("unexpected batch: %+v", b)
			}
		})
	}
}

func TestCancellationNeedsFreshEvidence(t *testing.T) {
	for _, tc := range []struct{ name, prior, response string }{
		{"tick", "", "\n" + cancelPrompt},
		{"old reply", cancelLine + "\n" + cancelPrompt, "\n" + cancelPrompt},
		{"old partial line", "Вы отказались", " от задания!" + "\n" + cooldown + "\n" + cancelPrompt},
		{"old partial prompt", cancelLine + "\n" + cancelPrompt[:8], cancelPrompt[8:]},
		{"cooldown alone", "", cooldown + "\n" + cancelPrompt},
		{"quote", "", "Гость говорит '" + cancelLine + "'\n" + cancelPrompt},
		{"no prompt", "", cancelLine + "\n" + cooldown + "\n"},
		{"previous cancellation", "", cancelLine + "\n" + cancelPrompt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			cursor := a.settle(cancelPrompt + tc.prior)
			if tc.name == "previous cancellation" {
				a.upstream.SetResponse(cancelQuest, "")
				a.call("send", args{"session_id": a.id, "command": cancelQuest})
				if a.upstream.WaitCommand(t, time.Second) != cancelQuest {
					t.Fatal("missing earlier command")
				}
			}
			a.upstream.SetResponse(cancelQuest, tc.response)
			out := a.call("send", args{"session_id": a.id, "commands": []string{cancelQuest, "запад"}, "stop_on": args{}, "wait_ms": 280})
			b := out.Batch
			if !b.ReplyPending || !slices.Equal(b.Reasons, []string{"wait_expired"}) || !slices.Equal(b.Dropped, []string{"запад"}) ||
				b.ReadAfter == nil || *b.ReadAfter != cursor || !slices.Equal(a.sent(), []string{cancelQuest}) {
				t.Fatalf("unsafe match: %+v", b)
			}
			a.settle(cancelLine + "\n" + cancelPrompt)
			a.upstream.AssertNoCommand(t, 50*time.Millisecond)
			if read := a.call("read", args{"after": *b.ReadAfter}); !strings.Contains(read.Text, tc.response) || !strings.Contains(read.Text, cancelLine) {
				t.Fatal("recovery cursor omitted output")
			}
		})
	}
}

func TestSplitCancellationWithDanger(t *testing.T) {
	a := newAgent(t)
	a.settle(cancelPrompt)
	a.upstream.SetResponse(cancelQuest, "")
	result := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "commands": []string{cancelQuest, "запад"}, "stop_on": args{"hp_below": 75}, "wait_ms": 2000})
		if err != nil {
			t.Error(err)
		}
		result <- out
	}()
	if a.upstream.WaitCommand(t, time.Second) != cancelQuest {
		t.Fatal("missing cancellation")
	}
	for _, part := range []string{"\n" + cancelPrompt + "\nВы отказались", " от задания!\n" + cooldown + "\n<40/202зд "} {
		a.settle(part)
		a.upstream.AssertNoCommand(t, 50*time.Millisecond)
	}
	a.push("115/115ма 137/138дв 394417оп 5мон 0ч> ")
	if b := (<-result).Batch; b.ReplyPending || !slices.Equal(b.Reasons, []string{"hp_below"}) || len(b.Dropped) != 1 {
		t.Fatalf("danger: %+v", b)
	}
	a.upstream.AssertNoCommand(t, 50*time.Millisecond)
}
