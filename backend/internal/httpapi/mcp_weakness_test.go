package httpapi

import (
	"slices"
	"testing"
	"time"
)

func TestWeaknessPendingReply(t *testing.T) {
	const cast = "Старый лох ослабил вас своими чарами.\n"
	for name, text := range map[string]string{
		"direct": cast, "ambient": "\n" + cast, "repeated": cast + cast,
		"with other noise": cast + "Волк рычит.\n",
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Лес.") + cancelPrompt)
			a.upstream.SetResponse("скан", text+cancelPrompt)
			r := a.call("send", args{"session_id": a.id, "commands": []string{"скан", "восток"}, "stop_on": args{}, "wait_ms": 450})
			if b := r.Batch; b.Completed || !b.ReplyPending || !slices.Equal(b.Dropped, []string{"восток"}) || !slices.Equal(a.sent(), []string{"скан"}) {
				t.Fatal(b)
			}
			if u := r.Unread; u.Through != 1 || len(u.Events) != 1 || u.Events[0].Kind != "weakness" {
				t.Fatal(u)
			}
			a.push("Вы смотрите в разных направлениях и видите:\n===( восток )===\nЛес.\n" + cancelPrompt)
			a.upstream.AssertNoCommand(t, 80*time.Millisecond)
		})
	}
}

func TestWeaknessWithActualReply(t *testing.T) {
	const cast = "Старый лох ослабил вас своими чарами.\n"
	a := newAgent(t)
	a.settle(room("Лес.") + cancelPrompt)
	a.upstream.SetResponse("восток", cast+room("Поле.")+cancelPrompt)
	a.upstream.SetResponse("эффекты", "Вы находитесь под действием эффектов:\nслабость\n"+cancelPrompt)
	steps := []string{"восток", "эффекты"}
	r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{}, "wait_ms": 1700})
	if !r.Batch.Completed || !slices.Equal(a.sent(), steps) || r.Unread.Through != 1 || r.State.Room.Title != "Поле." {
		t.Fatal(r.Batch, r.Unread)
	}
}
