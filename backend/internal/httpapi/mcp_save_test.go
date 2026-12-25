package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const savedLine = "Успешно сохранен."
const recallDenied = "Ничего не произошло. Видимо, в этом странном месте подобнаЯ магиЯ не действует."
const recallCmd = "колд возврат"

func TestSaveAfterQuestAndHelp(t *testing.T) {
	a := newAgent(t)
	a.settle(cancelPrompt)
	before := []string{cancelQuest, "задание время", "следы", "справка выследить"}
	for i, line := range []string{cancelLine, "Осталось 5 минут.", "Следов нет.", "\nСправка.\nТекст."} {
		a.upstream.SetResponse(before[i], line+"\n"+cancelPrompt)
	}
	if r := a.call("send", args{"session_id": a.id, "commands": before, "wait_ms": 1800}); r.TimedOut || r.PromptCount != 4 {
		t.Fatal(r)
	}
	steps := []string{"сохранить", "запад", "запад", "запад", "вниз", "север"}
	for _, step := range steps[1:] {
		a.upstream.SetResponse(step, room("Двор.")+cancelPrompt)
	}
	a.upstream.SetResponse(steps[0], "\n"+savedLine+"\n"+cancelPrompt)
	r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fight_starts": true, "move_blocked": true, "in_water": true}, "wait_ms": 2500})
	if !r.Batch.Completed || !slices.Equal(r.Batch.Sent, steps) || !slices.Equal(a.sent(), append(before, steps...)) {
		t.Fatalf("%+v", r.Batch)
	}
}

func TestPacedActionNeedsItsOwnReply(t *testing.T) {
	const save = "сохранить"
	const saved = savedLine + "\n" + cancelPrompt
	const denied = recallDenied + "\n" + cancelPrompt
	for _, tc := range []struct{ name, first, prior, cmd, reply string }{
		{"old save", save, "", save, saved},
		{"split line", "", "Успешно сох", save, "ранен.\n" + cancelPrompt},
		{"split prompt", "", savedLine + "\n" + cancelPrompt[:8], save, cancelPrompt[8:]},
		{"already saved", "", saved, save, "\n" + cancelPrompt},
		{"quoted", "", "", save, "Гость говорит '" + savedLine + "'\n" + cancelPrompt},
		{"missing prompt", "", "", save, savedLine + "\n"},
		{"conflict", "", "", save, cancelLine + "\n" + saved},
		{"unrelated", "", "", "запад", saved},
		{"old recall", recallCmd, "", recallCmd, denied},
		{"other skill", "пнуть", "", recallCmd, denied},
		{"generic", "", "", recallCmd, "Ничего не произошло.\n" + cancelPrompt},
		{"tick", "", "", recallCmd, "\n" + cancelPrompt},
		{"quote", "", "", recallCmd, "Гость говорит '" + recallDenied + "'\n" + cancelPrompt},
		{"unsolicited", "", "", recallCmd, "\n" + room("Двор.") + cancelPrompt},
		{"late failure", "", "", "юг", denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(cancelPrompt + tc.prior)
			if tc.first != "" {
				a.upstream.SetResponse(tc.first, "")
				a.call("send", args{"session_id": a.id, "command": tc.first})
				if a.upstream.WaitCommand(t, time.Second) != tc.first {
					t.Fatal("earlier command missing")
				}
			}
			a.upstream.SetResponse(tc.cmd, tc.reply)
			r := a.call("send", args{"session_id": a.id, "commands": []string{tc.cmd, "север"}, "stop_on": args{}, "wait_ms": 350})
			if b := r.Batch; !b.ReplyPending || !slices.Equal(b.Reasons, []string{"wait_expired"}) || !slices.Equal(b.Dropped, []string{"север"}) || !slices.Equal(a.sent(), []string{tc.cmd}) {
				t.Fatalf("%+v", b)
			}
		})
	}
}

func TestRecallOutcome(t *testing.T) {
	for _, success := range []bool{true, false} {
		t.Run(map[bool]string{true: "room", false: "blocked"}[success], func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Палисадник.") + cancelPrompt)
			reply := "\n" + recallDenied + "\n" + cancelPrompt + "\n" + cancelPrompt
			if success {
				reply = room("Двор.") + cancelPrompt
			}
			a.upstream.SetResponse(recallCmd, reply)
			a.upstream.SetResponse("юг", room("Зал.")+cancelPrompt)
			steps := []string{recallCmd, "юг"}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fight_starts": true}, "wait_ms": 1800})
			b := r.Batch
			if b.Completed != success || b.ReplyPending || !slices.Equal(a.sent(), b.Sent) {
				t.Fatal(b)
			}
			if success {
				if !slices.Equal(b.Sent, steps) || r.State.Room.Stale {
					t.Fatal(b)
				}
			} else if !slices.Equal(b.Sent, steps[:1]) || !slices.Equal(b.Dropped, steps[1:]) || !slices.Equal(b.Reasons, []string{"move_blocked"}) || !strings.EqualFold(b.Detail, recallDenied) {
				t.Fatal(b)
			}
		})
	}
}

func TestMovementWithoutAnswerInvalidatesOldRoom(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Ров.") + "Волчонок рычит.\n" + cancelPrompt)
	a.upstream.SetResponse("запад", "")
	r := a.call("send", args{"session_id": a.id, "command": "запад", "stop_on": args{}, "wait_ms": 350})
	if !r.Batch.ReplyPending || !r.State.Room.Stale || len(r.State.Room.Contents) != 1 {
		t.Fatal(r)
	}
	a.settle(room("Площадь.") + cancelPrompt)
	if r := a.call("read", args{}).State.Room; r.Stale || len(r.Contents) != 0 || r.Title != "Площадь." {
		t.Fatal(r)
	}
}
