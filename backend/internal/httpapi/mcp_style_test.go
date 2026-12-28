package httpapi

import (
	"slices"
	"testing"
)

const (
	evade     = "стиль уклонение"
	evadeOK   = "Вы приготовились по возможности уклонЯтьсЯ от боЯ.\n"
	evadeFail = "Вы еще плохо помните, как дратьсЯ в позиции уклонениЯ. Попробуйте еще раз.\n"
	usualOK   = "Вы приготовились к обычному бою.\n"
	// The page never repeats the requested name in its first line, so nothing
	// proves that it answers the request. Shortened from the game.
	tunnelPage = "\nОб этом туннеле ходЯт самые невероЯтные слухи. Многие сходЯтсЯ на том, что\nэто гномскаЯ шахта. Устроен ветрЯной туннель в недрах большого холма.\n"
)

func TestStyleAfterUnprovenHelp(t *testing.T) {
	for name, tc := range map[string]struct {
		answer, outcome, unmatched string
		late                       string // Sent after the timeout.
		lateOutcome                string
	}{
		"success":           {answer: evadeOK, outcome: "style_set"},
		"failure":           {answer: evadeFail, outcome: "style_failed"},
		"success, later":    {late: evadeOK, lateOutcome: "style_set"},
		"failure, later":    {late: evadeFail, lateOutcome: "style_failed"},
		"another style":     {answer: usualOK, unmatched: "incompatible_reply", late: evadeOK, lateOutcome: "style_set"},
		"quoted":            {answer: "\nГость говорит '" + evadeOK[:len(evadeOK)-1] + "'\n", unmatched: "no_reply_block", late: "Хорошо.\n"},
		"after a tick":      {answer: "\nСветает.\n" + evadeOK, unmatched: "no_reply_block", late: "\n"},
		"something unknown": {answer: "Хорошо.\n", unmatched: "earlier_step", late: evadeOK, lateOutcome: "style_set"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(healthy)
			a.upstream.SetResponse("справка ветряной туннель", tunnelPage+healthy)
			a.call("send", args{"session_id": a.id, "command": "справка ветряной туннель", "wait_ms": 700})
			answer := ""
			if tc.answer != "" {
				answer = tc.answer + healthy
			}
			a.upstream.SetResponse(evade, answer)
			r := a.call("send", args{"session_id": a.id, "commands": []string{evade, "север"}, "wait_ms": 900, "stop_on": args{"fight_starts": true}})
			if tc.outcome != "" {
				// The second line leaves only after the first is answered.
				if b := r.Batch; !slices.Equal(b.Sent, []string{evade, "север"}) || b.Timing != nil && b.Timing.Step != 2 {
					t.Fatalf("%+v %+v", b, b.Timing)
				}
				return
			}
			b := r.Batch
			if b.Completed || !b.ReplyPending || !slices.Equal(b.Dropped, []string{"север"}) || b.ReplyToken == "" || b.Timing.Unmatched != tc.unmatched {
				t.Fatalf("%+v %+v", b, b.Timing)
			}
			a.push(tc.late + healthy)
			want := "matched"
			if tc.lateOutcome == "" {
				want = "pending"
			}
			late := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 500})
			if late.ReplyStatus != want || late.ReplyOutcome != tc.lateOutcome {
				t.Fatalf("%s %s", late.ReplyStatus, late.ReplyOutcome)
			}
			if got := a.sent(); len(got) != 2 {
				t.Fatal("a late answer must not release the rest", got)
			}
		})
	}
}

func TestStyleOutcome(t *testing.T) {
	for name, tc := range map[string]struct {
		answer, outcome string
		reasons         []string
	}{
		"set":     {evadeOK + healthy, "style_set", nil},
		"failed":  {evadeFail + healthy, "style_failed", nil},
		"unknown": {"Сейчас нельзЯ.\n" + healthy, "", nil},
		"fight":   {evadeOK + thiefNear, "style_set", []string{"fight_starts"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(healthy)
			a.upstream.SetResponse(evade, tc.answer)
			b := a.call("send", args{"session_id": a.id, "commands": []string{evade}, "wait_ms": 2000, "stop_on": args{"fight_starts": true}}).Batch
			if b.ReplyOutcome != tc.outcome || b.ReplyPending || !slices.Equal(b.Reasons, tc.reasons) || b.Completed != (tc.reasons == nil) {
				t.Fatalf("%+v", b)
			}
		})
	}
}
