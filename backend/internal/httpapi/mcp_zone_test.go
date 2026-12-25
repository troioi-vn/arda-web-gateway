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
	if !r.Batch.Completed || r.Batch.ReplyOutcome != "zone_list" || !slices.Equal(a.sent(), steps) || !strings.Contains(r.Text, "В зоне Дольн (Rivendell) сейчас находятся:") {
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
			if b := r.Batch; !b.ReplyPending || b.ReplyOutcome != "" || !slices.Equal(b.Dropped, []string{"вниз"}) || !slices.Equal(a.sent(), []string{tc.cmd}) {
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
