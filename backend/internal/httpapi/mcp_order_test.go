package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const (
	orderHeader = "В комнатах ордена Семилистника сейчас находЯтсЯ:"
	orderZone   = "Комнаты ордена Семилистника"
)

func TestOrderRoomsList(t *testing.T) {
	calm := "\n" + cancelPrompt
	for name, tc := range map[string]struct {
		command, reply string
		known          bool
	}{
		"as in play":       {"где", orderHeader + "\n" + zoneRow + "\n" + calm, true},
		"blank line first": {"где", "\n" + orderHeader + "\n" + zoneRow + "\n" + calm, true},
		"several people":   {"где", orderHeader + "\n" + zoneRow + "\n" + zoneTitle("Бочонки!") + calm, true},
		"quoted":           {"где", "Гость говорит '" + orderHeader + "'\n" + zoneRow + "\n" + calm, false},
		"no rows":          {"где", orderHeader + "\n" + calm, false},
		"short column":     {"где", orderHeader + "\nПример  Сосна.\n" + calm, false},
		"stranger":         {"где", orderHeader + "\n" + zoneRow + "\nГость машет рукой.\n" + calm, false},
		"line before":      {"где", "Гость машет рукой.\n" + orderHeader + "\n" + zoneRow + "\n" + calm, false},
		"two headings":     {"где", orderHeader + "\n" + zoneRow + "\n" + arnHeader + "\n" + zoneRow + "\n" + calm, false},
		"zone, then order": {"где", arnHeader + "\n" + zoneRow + "\n" + orderHeader + "\n" + zoneRow + "\n" + calm, false},
		"another order":    {"где", strings.Replace(orderHeader, "Семилистника", "Лилии", 1) + "\n" + zoneRow + "\n" + calm, false},
		"singular":         {"где", strings.Replace(orderHeader, "находЯтсЯ", "находитсЯ", 1) + "\n" + zoneRow + "\n" + calm, false},
		"no colon":         {"где", strings.TrimSuffix(orderHeader, ":") + "\n" + zoneRow + "\n" + calm, false},
		"translated":       {"где", strings.Replace(orderHeader, " сейчас", " (Order rooms) сейчас", 1) + "\n" + zoneRow + "\n" + calm, false},
		"lower case":       {"где", strings.Replace(orderHeader, "В", "в", 1) + "\n" + zoneRow + "\n" + calm, false},
		"partial prompt":   {"где", orderHeader + "\n" + zoneRow + "\n\n" + cancelPrompt[:10], false},
		"named query":      {"где поползень", "\n" + orderHeader + "\n" + zoneRow + "\n" + calm, false},
		"another command":  {"скан", "\n" + orderHeader + "\n" + zoneRow + "\n" + calm, false},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Лавка.") + cancelPrompt)
			a.upstream.SetResponse(tc.command, tc.reply)
			wait := 300
			if tc.known {
				wait = 1500
			}
			r := act(a, wait, args{}, tc.command)
			if (r.Batch.ReplyOutcome == "zone_list") != tc.known || r.Batch.ReplyPending == tc.known || (r.State.Zone != nil) != tc.known {
				t.Fatalf("%+v", r.Batch)
			}
			if tc.known && r.State.Zone.Name != orderZone {
				t.Fatal(r.State.Zone)
			}
			r.Text = ""
			data, err := json.Marshal(r)
			if err != nil || strings.Contains(string(data), "Пример") || strings.Contains(string(data), "сосна") || r.State.Room.Title != "Лавка." || len(r.Unread.Events) != 0 {
				t.Fatalf("%s", data)
			}
		})
	}
}

func TestOrderLabelLeavesWithTheRoom(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Лавка.") + cancelPrompt)
	a.push(orderHeader + "\n" + zoneRow + "\n\n" + cancelPrompt)
	a.settle(cancelPrompt)
	if a.call("read", args{}).State.Zone != nil {
		t.Fatal("a list nobody asked for set the zone")
	}
	a.upstream.SetResponse("где", orderHeader+"\n"+zoneRow+"\n\n"+cancelPrompt)
	a.upstream.SetResponse("юг", room("Двор.")+cancelPrompt)
	r := act(a, 1500, args{}, "где", "юг")
	if !r.Batch.Completed || !slices.Equal(a.sent(), []string{"где", "юг"}) || r.State.Room.Title != "Двор." || r.State.Zone != nil {
		t.Fatalf("%+v", r.State)
	}
}

func TestOrderListRecovery(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"смотреть", "где"}, []string{room("Лавка.")}, orderHeader[:39])
	if b.ReplyToken == "" || b.Timing.Phase != "no_prompt" {
		t.Fatal(b)
	}
	in := args{"reply_token": b.ReplyToken, "wait_ms": 100}
	a.settle(orderHeader[39:] + "\n" + zoneRow + "\n\n" + cancelPrompt[:10])
	if r := a.call("read", in); r.ReplyStatus != "pending" || r.State.Zone != nil {
		t.Fatal(r.ReplyStatus, r.State.Zone)
	}
	a.settle(cancelPrompt[10:])
	if r := a.call("read", in); r.ReplyStatus != "matched" || r.ReplyOutcome != "zone_list" || r.State.Zone == nil || r.State.Zone.Name != orderZone {
		t.Fatal(r.ReplyStatus, r.ReplyOutcome, r.State.Zone)
	}
}
