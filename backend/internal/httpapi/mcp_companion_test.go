package httpapi

import (
	"slices"
	"strings"
	"testing"
)

func TestCompanionStopIsOptionalAndScopedToBatch(t *testing.T) {
	const last = "Дорога у моста."
	for _, mode := range []string{"stop", "continue", "fight", "private", "reconnect"} {
		t.Run(mode, func(t *testing.T) {
			a := newAgent(t)
			calm := prompt(100, 80, "")
			a.settle("Пони начал следовать за вами." + calm + room(last) + "Пони пришел с запада." + calm)
			if mode == "private" {
				a.settle("Password: ")
				a.settle("\n" + calm)
			}
			if mode == "reconnect" {
				a.call("disconnect", args{"session_id": a.id})
				a.id = a.call("connect", args{}).SessionID
			}
			end := calm
			if mode == "fight" {
				end = prompt(95, 68, "Жаба:ранена")
			}
			a.upstream.SetResponse("восток", room("Брендидуинский мост.")+end)
			a.upstream.SetResponse("юг", room("Берег.")+calm)
			commands := []string{"восток", "юг"}
			stop := args{"fight_starts": true, "companion_lost": mode != "continue"}
			out := a.call("send", args{"session_id": a.id, "commands": commands, "wait_ms": 2000, "stop_on": stop})
			b, events := out.Batch, out.Unread.Events
			if mode == "private" || mode == "reconnect" {
				if len(events) != 0 || !b.Completed {
					t.Fatalf("trail survived reset: %+v, %+v", b, events)
				}
				return
			}
			if len(events) != 1 || events[0].Kind != "companion_lost" || events[0].LastRoom != last {
				t.Fatalf("missing event %+v", events)
			}
			if mode == "continue" {
				if !b.Completed || !slices.Equal(a.sent(), commands) {
					t.Fatalf("stopped without opt-in: %+v", b)
				}
				return
			}
			if mode == "fight" {
				if !slices.Equal(b.Reasons, []string{"fight_starts"}) {
					t.Fatalf("hidden combat: %+v", b)
				}
				return
			}
			if b.ReplyPending || !slices.Equal(b.Reasons, []string{"companion_lost"}) || !strings.Contains(b.Detail, last) ||
				!slices.Equal(a.sent(), commands[:1]) || !slices.Equal(b.Dropped, commands[1:]) {
				t.Fatalf("route: %+v", b)
			}
			next := a.call("send", args{"session_id": a.id, "command": "юг", "wait_ms": 2000, "stop_on": stop})
			if !next.Batch.Completed || !slices.Equal(events, next.Unread.Events) {
				t.Fatalf("old warning stopped a new batch or was lost: %+v", next)
			}
		})
	}
}
