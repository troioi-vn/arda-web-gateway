package state

import (
	"slices"
	"testing"
)

const (
	hilltop  = "Вершина кургана.\nВокруг пусто и жутко.\nВыходы: юг запад.\nДва камня образуют арку.\n"
	fallLine = "...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю.\n"
	wight    = "<245/270зд 19/372ма 182/190дв 3312783оп Умертвие:абсолютно здорово> "
	tomb     = "Гробница.\nТемно и тесно.\nВыходы: нет.\nУмертвие смотрит на вас.\n"
)

func unreadKinds(q *Inbox) []string {
	var list []string
	for _, e := range q.Snapshot().Events {
		list = append(list, e.Kind)
	}
	return list
}

func TestForcedMoveDropsTheOldRoom(t *testing.T) {
	calm := clockPrompt(5)
	for name, feed := range map[string][]string{
		"same block as the room": {hilltop + "Мрачный голос произнес:\n" + fallLine + " \nУмертвие шепчет:\nЧерный камень, черный лед\nОстрыми ногтями умертвие ранит вас!\n" + wight},
		"next block":             {hilltop + calm, "\n" + fallLine + "Черный камень, черный лед\n" + wight},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, _ := liveInbox()
			for _, text := range feed {
				p.Feed(text)
			}
			check := func(when string) {
				t.Helper()
				r := p.room
				if r == nil || !r.Stale || r.StaleReason != "forced_move" || len(r.Exits) != 0 || r.Exits == nil || len(r.Contents) != 0 {
					t.Fatalf("%s: %+v", when, r)
				}
			}
			check("fall")
			p.Feed("\nПинок умертвия ранит вас!\n" + wight)
			check("combat round")
			p.Feed("Вам некуда бежать!\n" + wight)
			p.Feed("\nГость уходит на север.\n" + calm) // The fight ends, somebody leaves.
			check("calm")
			if got := unreadKinds(q); !slices.Equal(got, []string{"forced_move", "flee_impossible"}) {
				t.Fatal(got)
			}
			if delta := p.Feed(tomb + wight); p.room.Stale || p.room.Title != "Гробница." || len(p.room.Contents) != 1 || delta.Location != "Гробница." {
				t.Fatalf("%+v", p.room)
			}
		})
	}
	q, p, _ := liveInbox()
	p.Feed(hilltop + calm + "\nГость говорит '" + fallLine[:len(fallLine)-1] + "'\nГость говорит 'Вам некуда бежать!'\n" + calm)
	if p.room.Stale || len(p.room.Exits) != 2 || len(unreadKinds(q)) != 0 {
		t.Fatalf("a quote moved us: %+v %v", p.room, unreadKinds(q))
	}
}

func TestResetWarnings(t *testing.T) {
	calm := clockPrompt(16)
	rustle := "Какой-то шорох раздалсЯ невдалеке. Может, разбойники идут?"
	for line, want := range map[string]string{
		rustle: "zone_reset",
		"Издали слышен шум голосов.":         "zone_reset",
		"К вам вернулась былая сила.":        "spell",
		"Гость говорит '" + rustle + "'":     "",
		"Какой-то шорох раздался невдалеке.": "",
		"Может, разбойники идут?":            "",
	} {
		q, p, _ := liveInbox()
		p.Feed("Роща.\nТихо.\nВыходы: юг.\nГном стоит здесь.\n" + calm + "\n" + line + "\n" + calm)
		got := q.Snapshot().Events
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || got[0].Kind != want) {
			t.Fatalf("%q: %+v", line, got)
		}
		// The old creatures stay listed, only marked as unreliable.
		if stale := p.room.StaleReason == "zone_reset_warning"; stale != (want == "zone_reset") || len(p.room.Contents) != 1 {
			t.Fatalf("%q: %+v", line, p.room)
		}
	}
}
