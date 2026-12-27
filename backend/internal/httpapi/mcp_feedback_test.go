package httpapi

import (
	"slices"
	"strings"
	"testing"
)

func TestLootRefusalStopsDependentSteps(t *testing.T) {
	const shoe = "Вы не можете удержать липовый лапоть в руках, положите что-нибудь в сумку."
	const flower = "Вы не можете удержать алый цветок розы в руках, положите что-нибудь в сумку."
	for _, tc := range []struct{ command, line string }{
		{"взять лапоть 2.сумка", shoe}, {"взять цветок сумка", flower},
		{"взять цветок труп", flower}, {"взять цветок", flower},
		{"взять все мешок", flower}, {"купить пирог", "В ваших карманах нет места."},
	} {
		t.Run(tc.command, func(t *testing.T) {
			a := newAgent(t)
			a.settle(restPrompt)
			a.upstream.SetResponse(tc.command, tc.line+"\n"+restPrompt)
			r := act(a, 1600, args{}, tc.command, "положить все сумка")
			if b := r.Batch; b.Completed || !slices.Equal(b.Reasons, []string{"loot_full"}) || b.Detail != tc.line ||
				!slices.Equal(b.Dropped, []string{"положить все сумка"}) || !strings.Contains(r.Text, tc.line) {
				t.Fatal(b)
			}
			a.upstream.SetResponse("смотреть", room("Зал.")+restPrompt)
			next := act(a, 1600, args{}, "смотреть")
			if !next.Batch.Completed || next.Unread.Through != 1 || next.Unread.Events[0].Kind != "loot_full" || !slices.Equal(a.sent(), []string{tc.command, "смотреть"}) {
				t.Fatal(next)
			}
		})
	}
}

// These are synthetic reply shapes. The actual heal line was filtered out.
// Both commands were dispatched before the room arrived. Its prompt may
// show full HP without confirming a second answer.
func TestLateMoveBeforeHealing(t *testing.T) {
	const refresh = "колд освежить"
	const heal = "колд исцеление"
	const north = "север"
	const full = "<306/306зд 300/400ма 120/170дв 100оп 31мон 8ч> "
	const partial = "<285/306зд 350/400ма 120/170дв 100оп 31мон 8ч> "
	for _, tc := range []struct {
		name, tail string
		matched    bool
	}{
		{"late room only", "", false},
		{"late room and ambient tick", "\n" + full, false},
		{"late room and separate direct reply", "Вам стало лучше.\n" + full, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Низина.") + partial)
			a.upstream.SetResponse(refresh, "Вы освежились.\n"+partial)
			a.call("send", args{"session_id": a.id, "command": refresh, "wait_ms": 900})
			a.upstream.SetResponse(north, "")
			step := act(a, 350, args{"fight_starts": true}, north, "юг", "юг", "запад")
			if b := step.Batch; !step.TimedOut || b.Timing == nil || b.Timing.Phase != "no_output" || len(b.Sent) != 1 || len(b.Dropped) != 3 {
				t.Fatal(b)
			}
			cursor := a.call("read", args{}).Cursor
			a.upstream.SetResponse(heal, room("Почти непроходимый лес.")+full+tc.tail)
			r := act(a, 550, args{"fight_starts": true}, heal)
			b := r.Batch
			if b.Completed != tc.matched || b.ReplyPending == tc.matched || r.State.Room.Title != "Почти непроходимый лес." || r.State.Prompt.HPCurrent != 306 {
				t.Fatal(b)
			}
			if !tc.matched && (!r.TimedOut || b.ReplyUnavailable != "unsupported_command" || b.Timing == nil || b.Timing.Phase != "unmatched_prompt" || b.Timing.Unmatched != "earlier_step" || b.Timing.DispatchCursor == nil || *b.Timing.DispatchCursor != cursor) {
				t.Fatal(b, b.Timing)
			}
			if !slices.Equal(a.sent(), []string{refresh, north, heal}) {
				t.Fatal("unexpected retry or extra step")
			}
		})
	}
}

func TestRecoveryDoesNotStopProtectionGuard(t *testing.T) {
	a := newAgent(t)
	a.settle(restPrompt)
	const strength = "К вам вернулась былая сила."
	const sword = "Вы больше не боитесь мечей и топоров."
	a.upstream.SetResponse("север", room("Зал.")+strength+"\n"+restPrompt)
	a.upstream.SetResponse("юг", room("Двор.")+sword+"\n"+restPrompt)
	r := act(a, 1800, args{"effect_expired": true}, "север", "юг")
	if !r.Batch.Completed || r.Unread.Through != 2 || r.Unread.Events[0].Effect != "слабость" || r.Unread.Events[1].Effect != "проклятье меча" || !slices.Equal(a.sent(), []string{"север", "юг"}) {
		t.Fatal(r.Batch, r.Unread)
	}
}
