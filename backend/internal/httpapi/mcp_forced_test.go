package httpapi

import (
	"slices"
	"testing"
)

const (
	hill      = "Вершина кургана.\nВокруг пусто.\nВыходы: юг запад.\nДва камня образуют арку.\n"
	sinking   = "...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю."
	wightNear = "<245/270зд 19/372ма 182/190дв 3312783оп Умертвие:абсолютно здорово> "
	nowhere   = "Вам некуда бежать!"
)

func TestForcedMoveInBatch(t *testing.T) {
	a := newAgent(t)
	a.settle(quiet)
	a.upstream.SetResponse("север", hill+sinking+"\nЧерный камень, черный лед\n"+wightNear)
	r := act(a, 1500, args{"forced_move": true}, "север", "юг")
	b := r.Batch
	if !slices.Equal(b.Reasons, []string{"forced_move"}) || b.Detail != sinking || !slices.Equal(b.Dropped, []string{"юг"}) {
		t.Fatalf("%+v", b)
	}
	room := r.State.Room
	if !room.Stale || room.StaleReason != "forced_move" || len(room.Exits) != 0 || r.State.Location != "" {
		t.Fatalf("%+v %q", room, r.State.Location)
	}
	// An unread fall does not block the next line, but a new refusal stops it.
	a.upstream.SetResponse("бежать", nowhere+"\n"+wightNear)
	b = act(a, 1500, args{"flee_impossible": true, "forced_move": true}, "бежать", "бежать").Batch
	if !slices.Equal(b.Reasons, []string{"flee_impossible"}) || len(b.Dropped) != 1 || b.Detail != nowhere {
		t.Fatalf("%+v", b)
	}
	from := a.settle("\nПинок умертвия ранит вас!\n" + wightNear)
	a.settle("\n" + nowhere + "\n" + wightNear)
	if r = a.call("read", args{"after": from, "until": args{"flee_impossible": true}}); r.Wake == nil || !slices.Equal(r.Wake.Reasons, []string{"flee_impossible"}) {
		t.Fatalf("%+v", r.Wake)
	}
	if room = r.State.Room; room.StaleReason != "forced_move" || len(room.Exits) != 0 {
		t.Fatalf("%+v", room)
	}
	a.upstream.SetResponse("смотреть", "Гробница.\nТемно и тесно.\nВыходы: вверх.\n"+wightNear)
	if room = act(a, 1500, args{"disarmed": true}, "смотреть").State.Room; room.Stale || room.Title != "Гробница." || len(room.Exits) != 1 {
		t.Fatalf("%+v", room)
	}
	if got := a.sent(); !slices.Equal(got, []string{"север", "бежать", "смотреть"}) {
		t.Fatal(got)
	}
}
