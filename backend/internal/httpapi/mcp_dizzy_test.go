package httpapi

import (
	"slices"
	"testing"
)

const (
	dizzyLine  = "Голова кружится, вы не можете вспомнить нужных слов."
	battleLine = "В этой безумной битве вы не смогли вспомнить нужных слов."
)

// Neither line is a stun. The spell alone failed, so the place is as known as
// it was, however many times the player tries.
func TestForgottenWords(t *testing.T) {
	for _, line := range []string{dizzyLine, battleLine} {
		t.Run(line, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Поле.") + cancelPrompt)
			a.upstream.SetResponse(recallCmd, line+"\n"+cancelPrompt)
			for range 2 {
				r := a.call("send", args{"session_id": a.id, "command": recallCmd, "wait_ms": 1500})
				if r.ReplyOutcome != "recall_fizzled" || r.Batch != nil || r.State.Location != "Поле." || r.State.Room.StaleReason != "movement_command" || r.State.Stunned != nil {
					t.Fatalf("%+v %+v", r, r.State.Room)
				}
				b := act(a, 1200, args{}, recallCmd, "юг").Batch
				if b.ReplyOutcome != "recall_fizzled" || b.ReplyPending || len(b.Helpless) != 0 || !slices.Equal(b.Reasons, []string{"move_blocked"}) || !slices.Equal(b.Dropped, []string{"юг"}) {
					t.Fatalf("%+v", b)
				}
			}
			// The next answer belongs to the next command.
			a.upstream.SetResponse("смотреть", room("Поле.")+cancelPrompt)
			if b := act(a, 1200, args{}, "смотреть").Batch; !b.Completed || b.ReplyOutcome != "room_shown" {
				t.Fatalf("%+v", b)
			}
		})
	}
}

// A refusal takes back its own doubt, never an earlier one.
func TestRefusedRecallKeepsOlderDoubt(t *testing.T) {
	for name, before := range map[string]string{
		"flight without a room": "\nВы убегаете из битвы!\n",
		"fall":                  "\n...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю.\n",
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Поле.") + cancelPrompt)
			a.settle(before + cancelPrompt)
			a.upstream.SetResponse(recallCmd, dizzyLine+"\n"+cancelPrompt)
			r := a.call("send", args{"session_id": a.id, "command": recallCmd, "wait_ms": 1500})
			if r.ReplyOutcome != "recall_fizzled" || r.State.Location != "" || !r.State.Room.Stale || len(r.State.Room.Exits) != 0 {
				t.Fatalf("%+v %+v", r, r.State.Room)
			}
		})
	}
}
