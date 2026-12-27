package state

import (
	"slices"
	"testing"
)

const (
	pineWood  = "Чагрый бор.\nДубы закрывают солнце.\nВыходы: север восток северо-восток.\n"
	clanHall  = "Вход в помещение Братства Ронинов.\nВысокий зал.\nВыходы: север вниз юго-запад.\n(Серая Аура)Страж Братства Ронинов бдительно осматривает каждого входящего.\n"
	pushedNow = "Страж вытолкал вас за дверь.\n"
)

func TestGuardPushesUsOut(t *testing.T) {
	calm := clockPrompt(14)
	reply := clanHall + pushedNow + " \n" + pineWood + calm
	split := len(clanHall + "Страж вытолкал")
	for name, feed := range map[string][]string{
		"one piece":           {reply},
		"split in the line":   {reply[:split], reply[split:]},
		"split before return": {clanHall + pushedNow, " \n" + pineWood + calm},
		"after the prompt":    {clanHall + calm, "\n" + pushedNow, pineWood + calm},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, _ := liveInbox()
			p.Feed(pineWood + calm)
			var last Delta
			for _, text := range feed {
				last = p.Feed(text)
			}
			if r := p.room; r.Stale || r.Title != "Чагрый бор." || len(r.Exits) != 3 || len(r.Contents) != 0 || last.Location != "Чагрый бор." {
				t.Fatalf("%+v %q", r, last.Location)
			}
			if got := unreadKinds(q); !slices.Equal(got, []string{"forced_move"}) {
				t.Fatal(got)
			}
			if c := q.LastRoomChange(); c == nil || c.To != "Чагрый бор." {
				t.Fatalf("%+v", c)
			}
		})
	}
	t.Run("no room follows", func(t *testing.T) {
		q, p, _ := liveInbox()
		p.Feed(clanHall + calm + "\n" + pushedNow + calm)
		if r := p.room; r.StaleReason != forcedMove || len(r.Exits) != 0 || len(r.Contents) != 0 {
			t.Fatalf("%+v", r)
		}
		// Unlike the two lines of a summons, a second push is a second move.
		first := q.Snapshot().Through
		p.Feed("\n" + pushedNow + calm)
		if q.Snapshot().Through == first {
			t.Fatal("the second push was swallowed")
		}
	})
	for _, line := range []string{
		"Гость говорит 'Страж вытолкал вас за дверь.'",
		"Гость говорит вам 'Страж вытолкал вас за дверь.'",
		"Страж вытолкал Гостя за дверь.",
		"Страж чуть не вытолкал вас за дверь.",
		"Страж вытолкал вас за дверь",
		"Вы вытолкали Гостя.",
	} {
		q, p, _ := liveInbox()
		p.Feed(pineWood + calm + "\n" + line + "\n" + calm)
		if p.room.StaleReason == forcedMove || len(p.room.Exits) != 3 || slices.Contains(unreadKinds(q), "forced_move") {
			t.Fatalf("%q: %+v %v", line, p.room, unreadKinds(q))
		}
	}
}
