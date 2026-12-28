package httpapi

import (
	"slices"
	"testing"
)

const breath = "У вас кончился воздух в легких, и вы с шумом перевели дыхание"

// The whole line as the game prints it, and the order of words in older logs.
const (
	breathAgain    = breath + ". Попробуйте еще раз."
	oldBreathAgain = "У вас кончилсЯ в легких воздух, и вы с шумом перевели дыхание. Попробуйте еще раз."
)

func TestBreathFailureThenRecall(t *testing.T) {
	for _, line := range []string{breath + ".", breath, "У вас кончился воздух в легких, и вы с шумом перевели ды", breathAgain, oldBreathAgain} {
		t.Run(line, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Двор.") + cancelPrompt)
			a.upstream.SetResponse(recallCmd, line+"\n"+cancelPrompt)
			first := act(a, 400, args{}, recallCmd, "юг").Batch
			if first.ReplyOutcome != "recall_fizzled" || first.ReplyPending || !slices.Equal(first.Reasons, []string{"move_blocked"}) || !slices.Equal(a.sent(), []string{recallCmd}) {
				t.Errorf("first: %+v", first)
			}
			a.upstream.SetResponse(recallCmd, room("Зал.")+cancelPrompt)
			next := act(a, 400, args{}, recallCmd).Batch
			if next.ReplyOutcome != "recall_room" || !next.Completed || !slices.Equal(a.sent(), []string{recallCmd}) {
				t.Errorf("next: %+v", next)
			}
		})
	}
}

// A complete, direct reply is required. The room that comes later still
// answers the original ticket; token reads must never replay the cast.
func TestBreathNeedsStandaloneEvidence(t *testing.T) {
	for _, line := range []string{"Вы переводите дыхание.", "Гость говорит '" + breath + ".'", "\n" + breath + ".", breath + ".\nНе удалось.", "У вас кончился воздух в легких",
		"Гость говорит '" + breathAgain + "'", "\n" + breathAgain, breathAgain + "\nГость пришел с юга.", breathAgain + " Ура!",
		breath + ". Попробуйте еще", breath + ".\nПопробуйте еще раз.", breath + ". Попробуйте еще\nраз.", "Гость с шумом перевел дыхание. Попробуйте еще раз."} {
		t.Run(line, func(t *testing.T) {
			a := newAgent(t)
			a.settle(cancelPrompt)
			token := timedStep(a, recallCmd, line+"\n"+cancelPrompt, "unmatched_prompt")
			a.settle(room("Зал.") + cancelPrompt)
			r := a.call("read", args{"reply_token": token})
			if r.ReplyStatus != "matched" || r.ReplyOutcome != "recall_room" || !slices.Equal(a.sent(), []string{recallCmd}) {
				t.Fatal(r)
			}
		})
	}
}

func TestBreathSplitAcrossReads(t *testing.T) {
	a := newAgent(t)
	a.settle(cancelPrompt)
	token := timedStep(a, recallCmd, "У вас кончился воздух в легких, и вы с шумом перевели ды", "no_prompt")
	if got := a.call("read", args{"reply_token": token}); got.ReplyStatus != "pending" {
		t.Fatal(got)
	}
	a.settle("хание.\n" + cancelPrompt)
	r := a.call("read", args{"reply_token": token})
	if r.ReplyStatus != "matched" || r.ReplyOutcome != "recall_fizzled" || !slices.Equal(a.sent(), []string{recallCmd}) {
		t.Fatal(r)
	}
}
