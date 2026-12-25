package httpapi

import (
	"slices"
	"strings"
	"testing"
)

const seatedMessage = "Вы не можете сделать этого в сидячем положении."
const ponyMessage = "Тот, на ком вы едете верхом, сильно утомлен."

func TestTravelStops(t *testing.T) {
	for _, message := range []string{
		ponyMessage, seatedMessage,
		"Въехать туда верхом? Даже и не пробуйте.",
		"Въехать верхом в помещение? Даже и не пробуйте.",
		"Вы не можете влезть туда.",
	} {
		t.Run(message, func(t *testing.T) {
			a := newAgent(t)
			calm := prompt(125, 70, "")
			a.settle(calm)
			// As on SMAUG, avoid sending a raw CP1251 IAC before ч.
			a.upstream.SetResponse("запад", strings.ReplaceAll(message, "я", "Я")+"\n"+calm)
			out := a.call("send", args{"session_id": a.id, "command": strings.TrimSpace(strings.Repeat("запад ", 13)),
				"stop_on": args{"move_blocked": true, "fight_starts": true}, "wait_ms": 3000})
			b := out.Batch
			if b == nil || b.Completed || !slices.Equal(b.Reasons, []string{"move_blocked"}) || b.Detail != message || b.ReplyPending || len(b.Dropped) != 12 ||
				!slices.Equal(b.Sent, []string{"запад"}) || !slices.Equal(a.sent(), b.Sent) {
				t.Fatalf("batch: %+v", b)
			}
			if message == ponyMessage {
				if len(out.Unread.Events) != 1 || out.Unread.Events[0].Kind != "fatigue" || out.Unread.Events[0].Text != message {
					t.Fatalf("missing mount fatigue: %+v", out.Unread)
				}
			} else if len(out.Unread.Events) != 0 {
				t.Fatalf("unexpected alert: %+v", out.Unread)
			}
		})
	}
}

func TestSeatedRefusalBelongsToItsStep(t *testing.T) {
	a := newAgent(t)
	calm := prompt(125, 70, "")
	a.settle(calm)
	seated := strings.ReplaceAll(seatedMessage, "я", "Я")
	a.upstream.SetResponse("тест", seated+"\n"+calm)
	a.upstream.SetResponse("с", "Гость говорит '"+ponyMessage+"'\nГость говорит '"+seated+"'\n"+calm)
	a.upstream.SetResponse("войти", seated+"\n"+calm)
	commands := []string{"тест", "с", "войти", "з"}
	out := a.call("send", args{"session_id": a.id, "commands": commands, "stop_on": args{"move_blocked": true}, "wait_ms": 2000})
	if b := out.Batch; b.Detail != seatedMessage || !slices.Equal(b.Sent, commands[:3]) || !slices.Equal(a.sent(), commands[:3]) || len(out.Unread.Events) != 0 {
		t.Fatalf("wrong step or chat matched: %+v %+v", b, out.Unread)
	}
	out = a.call("send", args{"session_id": a.id, "commands": []string{"войти", "с"}, "stop_on": args{}, "wait_ms": 2000})
	if !out.Batch.Completed {
		t.Fatalf("unrequested stop: %+v", out.Batch)
	}
}

func TestSeatedRefusalDoesNotBelongToFollowingReply(t *testing.T) {
	a := newAgent(t)
	calm := prompt(125, 70, "")
	a.settle(calm)
	a.upstream.SetResponse("тест", "")
	a.call("send", args{"session_id": a.id, "command": "тест"})
	// The earlier non-move and our step are answered in one TCP write.
	a.upstream.SetResponse("с", strings.ReplaceAll(seatedMessage, "я", "Я")+"\n"+calm+"Хорошо.\n"+calm)
	out := a.call("send", args{"session_id": a.id, "command": "с", "stop_on": args{"move_blocked": true}, "wait_ms": 2000})
	if !out.Batch.Completed {
		t.Fatalf("wrong answer: %+v", out.Batch)
	}
}
