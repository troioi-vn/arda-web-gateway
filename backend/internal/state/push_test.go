package state

import (
	"slices"
	"testing"
)

const (
	meadow   = "Опушка.\nТут тихо.\nВыходы: север восток северо-восток.\n"
	clubDoor = "Дверь клуба.\nВысокий зал.\nВыходы: север вниз юго-запад.\n(Серая Аура)Страж клуба бдительно осматривает каждого входящего.\n"
	glade    = "Садик.\nЦветут яблони.\nВыходы: север вниз северо-восток юго-запад.\nКаменный гном возвышается над вами.\n"
	gazebo   = "Старая беседка.\nСкамейка пуста.\nВыходы: север восток юг вверх северо-восток юго-запад куда-то.\n(Серая Аура)Сердитый гусь охраняет беседку.\n"
)

func TestGuardPushesUsOut(t *testing.T) {
	t.Run("clan", func(t *testing.T) { testPush(t, "Страж", meadow, clubDoor, "Опушка.", 3, 0) })
	t.Run("guard", func(t *testing.T) {
		testPush(t, "Стражник", glade, gazebo, "Садик.", 4, 1)
	})
}

func testPush(t *testing.T, guard, outside, inside, title string, exits, contents int) {
	calm := clockPrompt(14)
	pushedNow := guard + " вытолкал вас за дверь.\n"
	reply := inside + pushedNow + " \n" + outside + calm
	split := len(inside + guard + " вытолкал")
	for name, feed := range map[string][]string{
		"one piece":           {reply},
		"split in the line":   {reply[:split], reply[split:]},
		"split before return": {inside + pushedNow, " \n" + outside + calm},
		"after the prompt":    {inside + calm, "\n" + pushedNow, outside + calm},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, _ := liveInbox()
			p.Feed(outside + calm)
			var last Delta
			for _, text := range feed {
				last = p.Feed(text)
			}
			if r := p.room; r.Stale || r.Title != title || len(r.Exits) != exits || len(r.Contents) != contents || last.Location != title {
				t.Fatalf("%+v %q", r, last.Location)
			}
			if got := unreadKinds(q); !slices.Equal(got, []string{"forced_move"}) {
				t.Fatal(got)
			}
			if c := q.LastRoomChange(); c == nil || c.To != title {
				t.Fatalf("%+v", c)
			}
		})
	}
	t.Run("no room follows", func(t *testing.T) {
		q, p, _ := liveInbox()
		p.Feed(inside + calm + "\n" + pushedNow + calm)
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
		"Гость говорит '" + guard + " вытолкал вас за дверь.'",
		"Гость говорит вам '" + guard + " вытолкал вас за дверь.'",
		guard + " говорит 'Стражник вытолкал вас за дверь.'",
		guard + " вытолкал Гостя за дверь.",
		guard + " чуть не вытолкал вас за дверь.",
		guard + " вытолкал вас за дверь",
		guard + " вытолкал вас за дверь!",
		guard + " вытолкал вас за ворота.",
		"Старый " + guard + " вытолкал вас за дверь.",
		"Стражница вытолкала вас за дверь.",
		"Охранник вытолкал вас за дверь.",
		"Вы вытолкали Гостя.",
	} {
		q, p, _ := liveInbox()
		p.Feed(outside + calm + "\n" + line + "\n" + calm)
		if p.room.StaleReason == forcedMove || len(p.room.Exits) != exits || slices.Contains(unreadKinds(q), "forced_move") {
			t.Fatalf("%q: %+v %v", line, p.room, unreadKinds(q))
		}
	}
}
