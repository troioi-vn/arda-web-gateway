package httpapi

import (
	"slices"
	"testing"
)

const (
	woods  = "Опушка.\nТут тихо.\nВыходы: север северо-восток.\n"
	club   = "Дверь клуба.\nВысокий зал.\nВыходы: север вниз юго-запад.\n"
	pushed = "Страж вытолкал вас за дверь."
)

func TestGuardPushStopsRoute(t *testing.T) {
	guard := "Стражник вытолкал вас за дверь."
	for name, c := range map[string]struct{ pushed, reply string }{
		"before the prompt":       {pushed, club + pushed + "\n \n" + woods + healthy},
		"after the prompt":        {pushed, club + healthy + "\n" + pushed + "\n" + woods + healthy},
		"guard before the prompt": {guard, club + guard + "\n \n" + woods + healthy},
		"guard after the prompt":  {guard, club + healthy + "\n" + guard + "\n" + woods + healthy},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			from := a.settle(woods + healthy)
			a.upstream.SetResponse("северо-восток", c.reply)
			r := act(a, 2000, args{"forced_move": true}, "северо-восток", "север")
			if b := r.Batch; !slices.Equal(b.Reasons, []string{"forced_move"}) || b.Detail != c.pushed || !slices.Equal(b.Dropped, []string{"север"}) {
				t.Fatalf("%+v", b)
			}
			if room := r.State.Room; room.Stale || room.Title != "Опушка." || len(room.Exits) != 2 || r.State.Location != "Опушка." {
				t.Fatalf("%+v %q", room, r.State.Location)
			}
			if r = a.call("read", args{"after": from, "until": args{"forced_move": true}}); r.Wake == nil || r.Wake.Detail != c.pushed {
				t.Fatalf("%+v", r.Wake)
			}
			if got := a.sent(); !slices.Equal(got, []string{"северо-восток"}) {
				t.Fatal(got)
			}
		})
	}
}
