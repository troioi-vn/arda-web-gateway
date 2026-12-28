package httpapi

import (
	"slices"
	"testing"
)

const (
	chargeLine = "Вы потерЯли 337120 опыта!\n"
	chargePair = chargeLine + blindLine
)

func TestRecallChargedWhileBlind(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Тропа.") + cancelPrompt)
	a.upstream.SetResponse(recallCmd, chargePair+"\n"+cancelPrompt)
	r := act(a, 1500, args{}, recallCmd, "юг")
	b := r.Batch
	if r.TimedOut || b.ReplyPending || b.ReplyOutcome != "recall_unconfirmed" || !slices.Equal(b.Reasons, []string{"recall_unconfirmed"}) || !slices.Equal(b.Dropped, []string{"юг"}) || !slices.Equal(a.sent(), []string{recallCmd}) {
		t.Fatalf("%+v", b)
	}
	var kinds []string
	for _, e := range r.Unread.Events {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Equal(kinds, []string{"xp_loss", "blinded"}) || r.Vision != "blinded" || r.State.Location != "" || r.State.Room.Title != "Тропа." || r.State.Room.StaleReason != "recall_unconfirmed" || len(r.State.Room.Exits) != 0 {
		t.Fatalf("%v %+v %+v", kinds, r, r.State.Room)
	}
	a.upstream.SetResponse("смотреть", room("Дом.")+cancelPrompt)
	if r = act(a, 1500, args{}, "смотреть"); r.State.Location != "Дом." || r.State.Room.Stale {
		t.Fatalf("%+v", r.State.Room)
	}
}

// The pair must be the whole direct answer, and the recall must be next in line.
func TestChargeAndBlindnessNeedTheirRecall(t *testing.T) {
	for name, tc := range map[string]struct{ before, reply string }{
		"charge alone":  {"", chargeLine},
		"two charges":   {"", chargeLine + chargePair},
		"reversed":      {"", blindLine + chargeLine},
		"empty between": {"", chargeLine + "\n" + blindLine},
		"empty before":  {"", "\n" + chargePair},
		"text before":   {"", "Гость машет рукой.\n" + chargePair},
		"text between":  {"", chargeLine + "Гость машет рукой.\n" + blindLine},
		"text after":    {"", chargePair + "Гость машет рукой.\n"},
		"refusal":       {"", "Не удалось! вы потерЯли 337120 опыта!\n" + blindLine},
		"quoted charge": {"", "Гость говорит '" + chargeLine[:len(chargeLine)-1] + "'\n" + blindLine},
		"quoted blind":  {"", chargeLine + "Гость говорит '" + blindLine[:len(blindLine)-1] + "'\n"},
		"older look":    {"смотреть", chargePair},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Тропа.") + cancelPrompt)
			if tc.before != "" {
				a.upstream.SetResponse(tc.before, "")
				act(a, 200, args{}, tc.before)
			}
			a.upstream.SetResponse(recallCmd, tc.reply+"\n"+cancelPrompt)
			if b := act(a, 300, args{}, recallCmd, "юг").Batch; !b.ReplyPending || b.ReplyOutcome != "" || !slices.Equal(b.Reasons, []string{"wait_expired"}) || !slices.Equal(b.Dropped, []string{"юг"}) {
				t.Fatalf("%+v", b)
			}
		})
	}
	a := newAgent(t)
	a.settle(room("Тропа.") + cancelPrompt)
	a.upstream.SetResponse("смотреть", chargePair+"\n"+cancelPrompt)
	if r := act(a, 300, args{}, "смотреть"); !r.Batch.ReplyPending || r.State.Room.StaleReason == "recall_unconfirmed" {
		t.Fatalf("%+v", r.Batch)
	}
}
