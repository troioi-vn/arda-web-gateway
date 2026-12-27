package httpapi

import (
	"slices"
	"testing"
)

const (
	woods  = "Чагрый бор.\nДубы закрывают солнце.\nВыходы: север северо-восток.\n"
	ronins = "Вход в помещение Братства Ронинов.\nВысокий зал.\nВыходы: север вниз юго-запад.\n"
	pushed = "Страж вытолкал вас за дверь."
)

func TestGuardPushStopsRoute(t *testing.T) {
	for name, reply := range map[string]string{
		"before the prompt": ronins + pushed + "\n \n" + woods + healthy,
		"after the prompt":  ronins + healthy + "\n" + pushed + "\n" + woods + healthy,
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			from := a.settle(woods + healthy)
			a.upstream.SetResponse("северо-восток", reply)
			r := act(a, 2000, args{"forced_move": true}, "северо-восток", "север")
			if b := r.Batch; !slices.Equal(b.Reasons, []string{"forced_move"}) || b.Detail != pushed || !slices.Equal(b.Dropped, []string{"север"}) {
				t.Fatalf("%+v", b)
			}
			if room := r.State.Room; room.Stale || room.Title != "Чагрый бор." || len(room.Exits) != 2 || r.State.Location != "Чагрый бор." {
				t.Fatalf("%+v %q", room, r.State.Location)
			}
			if r = a.call("read", args{"after": from, "until": args{"forced_move": true}}); r.Wake == nil || r.Wake.Detail != pushed {
				t.Fatalf("%+v", r.Wake)
			}
			if got := a.sent(); !slices.Equal(got, []string{"северо-восток"}) {
				t.Fatal(got)
			}
		})
	}
}
