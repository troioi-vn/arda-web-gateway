package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// Fictional zone, names and locations. Neither the alert queue nor the
// structured state should acquire the list.
const zoneHeader = "В зоне Дольн (Rivendell) сейчас находЯтсЯ:"
const zoneRow = "Пример                               ОдинокаЯ сосна."
const zonePage = "\n" + zoneHeader + "\n" + zoneRow + "\n"

func TestZoneListInRoute(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Берег.") + cancelPrompt)
	a.upstream.SetResponse("где", zonePage+cancelPrompt)
	a.upstream.SetResponse("есть пирог", "Вы съели пирог с грибами.\n"+cancelPrompt)
	a.upstream.SetResponse("где поползень", "Вокруг нет никого, похожего на поползнЯ.\n"+cancelPrompt)
	steps := []string{"где", "есть пирог", "где поползень", "где"}
	r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"move_blocked": true}, "wait_ms": 1800})
	if r.State.Zone == nil || r.State.Zone.Name != "Дольн" || !r.Batch.Completed || r.Batch.ReplyOutcome != "zone_list" || !slices.Equal(a.sent(), steps) || !strings.Contains(r.Text, "В зоне Дольн (Rivendell) сейчас находятся:") {
		t.Fatal(r.Batch)
	}
	r.Text = ""
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "Пример") || strings.Contains(string(data), "сосна") || r.State.Room.Title != "Берег." {
		t.Fatal("list leaked into metadata or changed the room")
	}
}

func TestZoneListRecovery(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"встать", "где", "скан"}, []string{"Вы уже стоите.\n"}, "\n"+zoneHeader+"\n")
	if b.ReplyToken == "" || b.Timing.Phase != "no_prompt" {
		t.Fatal(b)
	}
	in := args{"reply_token": b.ReplyToken, "wait_ms": 100}
	a.settle(zoneRow + "\n" + cancelPrompt[:10])
	if r := a.call("read", in); r.ReplyStatus != "pending" || r.ReplyOutcome != "" {
		t.Fatal(r.ReplyStatus)
	}
	a.push(cancelPrompt[10:])
	r := a.call("read", in)
	if r.ReplyStatus != "matched" || r.ReplyOutcome != "zone_list" || !strings.Contains(r.Text, "Одинокая сосна.") || strings.Contains(r.Text, "стоите") {
		t.Fatal(r.ReplyStatus)
	}
	a.upstream.AssertNoCommand(t, 90*time.Millisecond)
}

func TestZoneListNeedsOwnHeaderAndPrompt(t *testing.T) {
	for _, tc := range []struct{ name, cmd, before, reply string }{
		{"untranslated, short column", "где", "", arnHeader + "\nПример  Поле.\n" + cancelPrompt},
		{"untranslated, trailing chat", "где", "", arnPage + "Гость говорит 'да'\n" + cancelPrompt},
		{"untranslated, split old list", "где", arnHeader + "\n", zoneRow + "\n" + cancelPrompt},
		{"quoted untranslated", "где", "", "Гость говорит '" + arnHeader + "'\n" + zoneRow + "\n" + cancelPrompt},
		{"apostrophe beside space", "где", "", strings.Replace(lairList, "Bandit's", "Bandit' ", 1) + cancelPrompt},
		{"apostrophe at end", "где", "", strings.Replace(lairList, "lair", "lair'", 1) + cancelPrompt},
		{"double quote", "где", "", strings.Replace(lairList, "Bandit's", "Bandit''s", 1) + cancelPrompt},
		{"quoted lair", "где", "", "Гость говорит '" + lairZoneHeading + "'\n" + zoneRow + "\n" + cancelPrompt},
		{"short lair column", "где", "", lairZoneHeading + "\nПример  Ход.\n" + cancelPrompt},
		{"tick", "где", "", "\n" + cancelPrompt},
		{"header only", "где", "", "\n" + zoneHeader + "\n" + cancelPrompt},
		{"bad padding", "где", "", "\n" + zoneHeader + "\nПример  Сосна.\n" + cancelPrompt},
		{"row only", "где", "", zoneRow + "\n" + cancelPrompt},
		{"quote", "где", "", "Гость говорит '" + zoneHeader + "'\n" + zoneRow + "\n" + cancelPrompt},
		{"wrong heading", "где", "", "В зоне Дольн (Rivendell) сейчас находитсЯ:\n" + zoneRow + "\n" + cancelPrompt},
		{"partial prompt", "где", "", zonePage + cancelPrompt[:10]},
		{"prior header", "где", zoneHeader + "\n", zoneRow + "\n" + cancelPrompt},
		{"prior partial prompt", "где", zonePage + cancelPrompt[:10], cancelPrompt[10:]},
		{"named query", "где поползень", "", zonePage + cancelPrompt},
		{"different command", "скан", "", zonePage + cancelPrompt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(cancelPrompt + tc.before)
			a.upstream.SetResponse(tc.cmd, tc.reply)
			r := a.call("send", args{"session_id": a.id, "commands": []string{tc.cmd, "вниз"}, "stop_on": args{}, "wait_ms": 350})
			if b := r.Batch; r.State.Zone != nil || !b.ReplyPending || b.ReplyOutcome != "" || !slices.Equal(b.Dropped, []string{"вниз"}) || !slices.Equal(a.sent(), []string{tc.cmd}) {
				t.Fatal(b)
			}
		})
	}
}

func TestEarlierListGetsFirstReply(t *testing.T) {
	a := newAgent(t)
	a.settle(cancelPrompt)
	a.upstream.SetResponse("где", "")
	a.call("send", args{"session_id": a.id, "command": "где"})
	if a.upstream.WaitCommand(t, time.Second) != "где" {
		t.Fatal("prior command missing")
	}
	token := timedStep(a, "где", zonePage+cancelPrompt, "unmatched_prompt")
	if r := a.call("read", args{"reply_token": token}); r.ReplyStatus != "pending" {
		t.Fatal(r.ReplyStatus)
	}
	a.push(zonePage + cancelPrompt)
	if r := a.call("read", args{"reply_token": token, "wait_ms": 900}); r.ReplyStatus != "matched" || r.ReplyOutcome != "zone_list" {
		t.Fatal(r.ReplyStatus)
	}
}

const arnHeader = "В зоне Западный Арнор сейчас находЯтсЯ:"
const arnPage = "\n" + arnHeader + "\n" + zoneRow + "\n"

func TestZoneObservationLifetime(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Лес.") + cancelPrompt)
	a.push(arnPage + cancelPrompt + "Вы услышали шорох в древесных кронах, будто злобные голоса смеютсЯ над вами.\n" + cancelPrompt)
	a.settle(cancelPrompt)
	if a.call("read", args{}).State.Zone != nil {
		t.Fatal("unsolicited list or zone reset established a zone")
	}
	a.upstream.SetResponse("где", arnPage+cancelPrompt)
	r := act(a, 1200, args{}, "где")
	z := r.State.Zone
	if !r.Batch.Completed || r.Batch.ReplyOutcome != "zone_list" || z == nil || z.Name != "Западный Арнор" {
		t.Fatal(r.Batch, z)
	}
	if _, err := time.Parse(time.RFC3339Nano, z.ReceivedAt); err != nil {
		t.Fatal(err)
	}
	a.upstream.SetResponse("смотреть", room("Лес.")+cancelPrompt)
	if next := act(a, 1200, args{}, "смотреть").State.Zone; next == nil || *next != *z {
		t.Fatal(next)
	}
	a.upstream.SetResponse("юг", "")
	if next := act(a, 350, args{}, "юг").State.Zone; next != nil {
		t.Fatal("zone survived an unanswered step")
	}
}

func TestZoneListCannotSuppressFight(t *testing.T) {
	a := newAgent(t)
	a.settle(cancelPrompt)
	a.upstream.SetResponse("где", arnPage+"<333/352зд 296/440ма 209/285дв 5199491оп Подлый человек:сильно ранен> ")
	r := act(a, 1200, args{"fight_starts": true}, "где", "юг")
	if !slices.Contains(r.Batch.Reasons, "fight_starts") || !slices.Equal(a.sent(), []string{"где"}) {
		t.Fatal(r.Batch)
	}
}

func TestZoneClearsAtPrivateBoundary(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Лес.") + cancelPrompt)
	a.upstream.SetResponse("где", arnPage+cancelPrompt)
	if z := act(a, 1200, args{}, "где").State.Zone; z == nil {
		t.Fatal("missing public zone")
	}
	a.settle("Password: ")
	if r := a.call("read", args{}); !r.PrivateInput || r.State != nil && r.State.Zone != nil {
		t.Fatal("private boundary retained a zone")
	}
}

const lairZoneHeading = "В зоне Разбойничье логово (Bandit's lair) сейчас находЯтсЯ:"
const lairList = lairZoneHeading + "\n" + zoneRow + "\n"

func TestLairListRecovery(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"смотреть", "скан", "где"}, []string{room("Тропа."), "Пусто.\n"}, "В зоне Разбойничье логово (Bandit'")
	if b.ReplyToken == "" || b.Timing.Phase != "no_prompt" {
		t.Fatal(b)
	}
	in := args{"reply_token": b.ReplyToken, "wait_ms": 100}
	a.settle("s lair) сейчас находЯтсЯ:\n" + zoneRow + "\n" + cancelPrompt[:10])
	if r := a.call("read", in); r.ReplyStatus != "pending" || r.State.Zone != nil {
		t.Fatal(r.ReplyStatus, r.State.Zone)
	}
	a.settle(cancelPrompt[10:])
	r := a.call("read", in)
	if r.ReplyStatus != "matched" || r.ReplyOutcome != "zone_list" || r.State.Zone == nil || r.State.Zone.Name != "Разбойничье логово" {
		t.Fatal(r.ReplyStatus, r.ReplyOutcome, r.State.Zone)
	}
	r.Text = ""
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "Пример") || strings.Contains(string(data), "сосна") || strings.Contains(string(data), "Bandit") {
		t.Fatal("roster or translation leaked")
	}
	a.upstream.AssertNoCommand(t, time.Millisecond*100)
}
