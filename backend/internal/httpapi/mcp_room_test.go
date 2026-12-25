package httpapi

import (
	"strings"
	"testing"
)

func TestRoomChangeAtSendBoundary(t *testing.T) {
	for _, mode := range []string{"immediate", "ordinary", "paced"} {
		t.Run(mode, func(t *testing.T) {
			a := newAgent(t)
			start := a.settle(room("Вход в подвал.") + prompt(80, 18, "") + "Вы не можете туда войти.\n" + prompt(80, 18, ""))
			if got := a.call("read", args{}).LastRoomChange; got != nil {
				t.Fatalf("initial room or refusal: %+v", got)
			}
			a.settle("Подвал.\nВыходы: юг ")
			if got := a.call("read", args{}).LastRoomChange; got != nil {
				t.Fatalf("incomplete exits: %+v", got)
			}
			cursor := a.settle("запад куда-то.\n" + prompt(80, 14, ""))
			a.settle(room("Подвал.") + prompt(80, 14, ""))
			a.upstream.SetResponse("тест", room("Двор.")+prompt(80, 10, ""))
			in := args{"session_id": a.id, "command": "тест"}
			if mode != "immediate" {
				in["wait_ms"] = 2000
			}
			if mode == "paced" {
				in["stop_on"] = args{}
			}
			out := a.call("send", in)
			move := out.LastRoomChange
			if move == nil || move.Cursor != cursor || move.Cursor <= start || move.From != "Вход в подвал." || move.To != "Подвал." {
				t.Fatalf("wrong transition: %+v", move)
			}
			if strings.Contains(out.Text, "Подвал.") || len(out.Unread.Events) != 0 {
				t.Fatal("transition leaked into text or inbox")
			}
			if mode != "immediate" && (out.State.Location != "Двор." || !strings.Contains(out.Text, "Двор.")) {
				t.Fatal("send did not return the new room")
			}
			if mode == "immediate" {
				out = a.call("read", args{"after": out.Cursor, "wait_ms": 2000, "quiet_ms": 40})
			}
			last := a.call("read", args{"after": out.Cursor}).LastRoomChange
			if last == nil || last.Cursor != out.Cursor || last.From != "Подвал." || last.To != "Двор." {
				t.Fatalf("latest transition: %+v", last)
			}
			a.settle("Password: ")
			if got := a.call("read", args{}).LastRoomChange; got != nil {
				t.Fatal("transition during private input")
			}
		})
	}
}
