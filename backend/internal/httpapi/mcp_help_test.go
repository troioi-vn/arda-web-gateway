package httpapi

import (
	"slices"
	"testing"
	"time"
)

func TestPacedPushHelp(t *testing.T) {
	const usage = "Использование:  толкать <персонаж>  <направление>\n"
	const footer = "Толкать можно также мобов, принадлежащих вам."
	const help = "спра толкать"
	for _, tc := range []struct {
		name, command, page string
		ok                  bool
	}{
		{"page", help, "\n" + usage + footer, true},
		{"only heading", help, "\n" + usage, false},
		{"only footer", help, "\n" + footer, false},
		{"tick", help, "\n", false},
		{"quote", help, "\nГость говорит '" + footer + "'", false},
		{"unrelated", "север", "\n" + usage + footer, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(restPrompt)
			a.upstream.SetResponse(tc.command, tc.page+"\n"+restPrompt)
			a.upstream.SetResponse("встать", standReply)
			wait := 260
			if tc.ok {
				wait = 1600
			}
			lines := []string{tc.command, "встать"}
			out := a.call("send", args{"session_id": a.id, "commands": lines, "stop_on": args{"fight_starts": true}, "wait_ms": wait})
			want := lines
			if !tc.ok {
				want = lines[:1]
			}
			if b := out.Batch; b.Completed != tc.ok || b.ReplyPending == tc.ok || !slices.Equal(a.sent(), want) {
				t.Fatalf("report: %+v", b)
			}
		})
	}
}

const (
	lairCommand   = "спра разбойничье логово"
	lairHeading   = "Разбойничье логово (Bandit's lair)"
	lairEnd       = "бандитов рекомендуется группам игроков не ниже 25 уровня."
	lairPage      = "\n                " + lairHeading + "\nОписание области.\n" + lairEnd + "\n\n"
	repairHeading = "Использование:  починить <вещь>"
	repairEnd     = "дороже, чем починить каждую вещь по отдельности."
	repairPage    = "\n" + repairHeading + "\n                repair   <object>\nИспользование:  починить все\n                repair   all\nПОЧИНИТЬ ВСЕ - чинит все вещи в вашем инвентаре, но стоит это на 10% \n" + repairEnd + "\n"
	healPage      = "\nИспользование:  лечиться\n                heal\nИспользование:  лечиться <от чего>\n                heal <what>\n\nЭта команда позволяет воспользоваться помощью лекаря.\nесли у вас хватит денег. Например, команда ЛЕЧИТЬСЯ УСТАЛОСТИ добавит вам\nдвижения, а HEAL POISON излечит от Яда.\n\n" + healEnd + "\n\n"
	healEnd       = "Про заклинание ИСЦЕЛЕНИЯ(HEAL) читайте СПРА ИСЦЕЛЕНИЕ (HELP HEAL SPELL)."
	sightHead     = "\nИспользование:  колд 'лечение слепоты' <персонаж>\n                cast 'cure blindness' <character>\nЭто заклинание возвращает зрение ослепленному.\n Тип          ПовреждениЯ      Сфера     Cпасбросок\n Защитное     -                -         -\n\n"
	sightRow      = "   Волшебник:  7 ур.| 95% | 1 практику       Лекарь:  5 ур.| 95% | 1 практику\n"
	sightEnd      = "    Следопыт: 18 ур.| 90% | 6 практик  "
	noHint        = "На это слово нет подсказки.\n"
)

func TestHelpOnlyAdvancesItsOwnStep(t *testing.T) {
	for _, tc := range []struct{ name, command, before, response, outcome string }{
		{"lair", lairCommand, "", lairPage + restPrompt, "help_page"},
		{"repair", "справка починить", "", repairPage + compactPrompt, "help_page"},
		{"heal", "спра лечить", "", healPage + restPrompt, "help_page"},
		{"heal full topic", "справка лечиться", "", healPage + compactPrompt, "help_page"},
		{"sight", "спра лечение слепоты", "", sightHead + sightRow + sightEnd + "\n\n" + restPrompt, "help_page"},
		{"sight one row", "спра лечение слепоты", "", sightHead + sightEnd + "\n" + restPrompt, "help_page"},
		{"sight two columns", "спра лечение слепоты", "", sightHead + sightRow + restPrompt, "help_page"},
		{"heal without its end", "спра лечить", "", healPage[:120] + "\n" + restPrompt, ""},
		{"heal quoted", "спра лечить", "", "\nГость говорит 'Использование:  лечиться'\n" + healEnd + "\n" + restPrompt, ""},
		{"heal wrong topic", "спра лечить", "", sightHead + sightEnd + "\n" + restPrompt, ""},
		{"sight without rows", "спра лечение слепоты", "", sightHead + restPrompt, ""},
		{"sight rows alone", "спра лечение слепоты", "", "\n" + sightEnd + "\n" + restPrompt, ""},
		{"sight cut row", "спра лечение слепоты", "", sightHead + "    Следопыт: 18 ур.| 9\n" + restPrompt, ""},
		{"sight then other text", "спра лечение слепоты", "", sightHead + sightEnd + "\nГость пришел с юга.\n" + restPrompt, ""},
		{"direct missing", "спра цирк", "", noHint + restPrompt, "help_missing"},
		{"known missing", lairCommand, "", noHint + restPrompt, "help_missing"},
		{"ambient miss", lairCommand, "", "\n" + noHint + restPrompt, ""},
		{"unrelated direct", "спра цирк", "", "Другое сообщение.\n" + restPrompt, ""},
		{"tick", lairCommand, "", "\n" + restPrompt, ""},
		{"other answer", lairCommand, "", "Ответ.\n" + restPrompt, ""},
		{"wrong topic", lairCommand, "", repairPage + restPrompt, ""},
		{"other action", "скан", "", lairPage + restPrompt, ""},
		{"quoted", lairCommand, "", "Гость говорит '" + lairHeading + "'\n" + lairEnd + "\n" + restPrompt, ""},
		{"mixed", lairCommand, "", lairHeading + "\n" + repairEnd + "\n" + restPrompt, ""},
		{"trailing", lairCommand, "", lairPage + "Чужой ответ.\n" + restPrompt, ""},
		{"another prompt", lairCommand, "", lairHeading + "\n" + restPrompt + lairEnd + "\n" + restPrompt, ""},
		{"old prefix", lairCommand, lairPage[:25], lairPage[25:] + restPrompt, ""},
		{"old prompt", lairCommand, lairPage + restPrompt[:10], restPrompt[10:], ""},
		{"no prompt", lairCommand, "", lairPage, ""},
		{"earlier attempt", lairCommand, "", lairPage + restPrompt, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(restPrompt + tc.before)
			if tc.name == "earlier attempt" {
				a.upstream.SetResponse(lairCommand, "")
				a.call("send", args{"session_id": a.id, "command": lairCommand})
				if a.upstream.WaitCommand(t, time.Second) != lairCommand {
					t.Fatal("older request missing")
				}
			}
			a.upstream.SetResponse(tc.command, tc.response)
			steps := []string{tc.command}
			wait := 1500
			if tc.outcome == "" {
				steps = append(steps, "восток")
				wait = 300
			}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fight_starts": true}, "wait_ms": wait})
			b := r.Batch
			if b.Completed != (tc.outcome != "") || b.ReplyOutcome != tc.outcome || b.ReplyPending == b.Completed ||
				!slices.Equal(b.Dropped, steps[1:]) || !slices.Equal(a.sent(), steps[:1]) {
				t.Fatalf("wrong help ownership: %+v", b)
			}
		})
	}
}

func TestHelpAfterTimeout(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"говорить привет", lairCommand, "где разбойник"}, []string{"Собеседник кивает.\n"}, lairPage+cancelPrompt[:15])
	if b.ReplyToken == "" || b.ReplyUnavailable != "" {
		t.Fatal(b)
	}
	in := args{"reply_token": b.ReplyToken, "wait_ms": 90}
	if r := a.call("read", in); r.ReplyStatus != "pending" {
		t.Fatal(r.ReplyStatus)
	}
	a.settle(cancelPrompt[15:])
	if r := a.call("read", in); r.ReplyStatus != "matched" || r.ReplyOutcome != "help_page" {
		t.Fatal(r.ReplyStatus, r.ReplyOutcome)
	}
	a.upstream.AssertNoCommand(t, 100*time.Millisecond)
	a.settle("Password: ")
	if r := a.call("read", in); r.ReplyStatus != "unavailable" || r.ReplyOutcome != "" || r.Text != "" {
		t.Fatal("private boundary")
	}
}

func TestHelpStillChecksDanger(t *testing.T) {
	for _, tc := range []struct{ name, response string }{
		{"fight_starts", lairPage + prompt(170, 120, cub)},
		{"hp_below", lairPage + prompt(25, 120, "")},
		{"effect_expired", lairPage + restPrompt + "\n" + armourLine + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(prompt(170, 120, ""))
			a.upstream.SetResponse(lairCommand, tc.response)
			b := a.call("send", args{"session_id": a.id, "commands": []string{lairCommand, "где бандит"}, "stop_on": args{"fight_starts": true, "hp_below": 80, "effect_expired": true}, "wait_ms": 1500}).Batch
			if b.Completed || b.ReplyPending || !slices.Equal(b.Reasons, []string{tc.name}) || !slices.Equal(a.sent(), []string{lairCommand}) {
				t.Fatal(b)
			}
		})
	}
}
