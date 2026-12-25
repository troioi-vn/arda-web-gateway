package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

func TestMCPRoomEvidence(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Таверна.") + cancelPrompt)
	const marked = "[ЦЕЛЬ] (Серая Аура)(Пьян)Пьяный хоббит присел пропустить кружечку."
	look := room("Около очага.") + "\x1b[33m" + strings.ReplaceAll(marked, "я", "Я") + "\x1b[0m\n" + cancelPrompt
	send := func(cmd, answer string) *state.Room {
		t.Helper()
		a.upstream.SetResponse(cmd, answer)
		r := a.call("send", args{"session_id": a.id, "command": cmd, "wait_ms": 1800})
		if r.State == nil || r.State.Room == nil || r.TimedOut {
			t.Fatal(cmd, r)
		}
		return r.State.Room
	}
	checkHTTP := func(want *state.Room) {
		t.Helper()
		res, err := http.Get(a.url + "/api/v0/state/snapshot")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var data struct{ Data state.Snapshot }
		if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		if r := data.Data.Room; r == nil || !slices.Equal(r.Contents, want.Contents) || r.SeenAt != want.SeenAt || r.StaleReason != want.StaleReason || r.Stale != want.Stale {
			t.Fatal(r, want)
		}
	}
	if r := send("задание получить", "Вы попросили у Маслютика дать вам задание.\nМаслютик говорит 'Ищите хоббита в месте под названием Около очага.!'\n"+cancelPrompt); r.Stale || r.StaleReason != "" {
		t.Fatal(r)
	}
	fresh := send("север", look)
	if fresh.Stale || fresh.StaleReason != "" || len(fresh.Contents) != 1 || !fresh.Contents[0].QuestTarget || fresh.Contents[0].Text != marked {
		t.Fatal(fresh)
	}
	checkHTTP(fresh)
	blocked := send("восток", "Вы не можете идти в этом направлении.\n"+cancelPrompt)
	if !blocked.Stale || blocked.StaleReason != "movement_command" || blocked.SeenAt != fresh.SeenAt || blocked.Contents[0].QuestTarget {
		t.Fatal(blocked)
	}
	checkHTTP(blocked)
	send("смотреть", look)
	after := a.settle("ПьЯный хоббит уходит на юг.\n" + cancelPrompt)
	a.settle("\n" + cancelPrompt)
	old := a.call("read", args{"after": after}).State.Room
	if !old.Stale || old.StaleReason != "departure" || old.Contents[0].QuestTarget || old.Contents[0].Text != marked {
		t.Fatal(old)
	}
	checkHTTP(old)
	send("смотреть", look)
	a.settle("Password: ")
	r := a.call("read", args{})
	if !r.PrivateInput || r.State.Room.Contents[0].QuestTarget {
		t.Fatal(r.State.Room)
	}
	checkHTTP(r.State.Room)
	a.call("disconnect", args{"session_id": a.id})
	r = a.call("read", args{})
	if r.Connected || r.State.Room.Contents[0].QuestTarget {
		t.Fatal(r.State.Room)
	}
	checkHTTP(r.State.Room)
}
