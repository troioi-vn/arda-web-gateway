package state

import (
	"slices"
	"strings"
	"testing"
)

const (
	windWeak = "Поток воздуха недостаточно силен, чтобы удержать вас - вы падаете в колодец!"
	windFall = "Вы проваливаетесь в глубину колодца!"
	windHurl = "Ветер швырнул вас в темноту!"
	windToss = "Ветер швырнул вас вверх!"
	windLift = "Ветер несет вас вверх по колодцу!"
	wellText = "Вас вдруг посетило кошмарное \nвидение, будто внезапно напор воздуха ослабевает, и вы с криком падаете вглубь \nколодца, навстречу ужасной смерти...\n"
)

func shaft(exits string) string {
	return " \nКолодец.\n" + wellText + "Выходы: " + exits + ".\n"
}

func TestWindCarriesTheCharacter(t *testing.T) {
	calm := clockPrompt(5)
	chain := "Колодец.\n" + wellText + "Выходы: вверх вниз.\n" + windWeak + "\n" + shaft("юг вверх вниз") + windFall + "\n" + shaft("вверх вниз") + windFall + "\n" +
		shaft("запад вверх вниз") + "Вы говорите 'Снова этот ветер!'\nМощный восходЯщий поток воздуха остановил ваше падение.\n\n" + calm
	count := func(q *Inbox) (list []string, total int64) {
		for _, e := range q.Snapshot().Events {
			list, total = append(list, e.Kind+" "+e.Text), total+e.Count
		}
		return list, total
	}
	for i := 0; i < len(chain); i += 7 {
		q, p, _ := liveInbox()
		p.Feed(chain[:i])
		p.Feed(chain[i:])
		if got, n := count(q); n != 3 || !slices.Equal(got, []string{"forced_move " + windWeak, "forced_move " + windFall}) {
			t.Fatalf("split at %d: %v %d", i, got, n)
		}
		if r := p.room; r.Stale || r.Partial || r.Title != "Колодец." || len(r.Exits) != 3 || r.Exits[0].Direction != "запад" {
			t.Fatalf("split at %d: %+v", i, r)
		}
	}
	for _, line := range []string{windWeak, windFall, windHurl, windToss, windLift} {
		q, p, _ := liveInbox()
		p.Feed(hilltop + calm + "\n" + line + "\n" + calm)
		if got := unreadKinds(q); !slices.Equal(got, []string{"forced_move"}) || p.room.StaleReason != "forced_move" || len(p.room.Exits) != 0 {
			t.Errorf("%s: %v %+v", line, got, p.room)
		}
		// A last description without exits is no place, and neither is the room before it.
		p.Feed(hilltop + line + "\n \nКолодец.\n" + wellText + calm)
		if p.room.StaleReason != "forced_move" || len(p.room.Exits) != 0 {
			t.Errorf("%s: %+v", line, p.room)
		}
		for _, other := range []string{"Гость говорит '" + line + "'", "Вы говорите '" + line + "'", "Гость помечтал '" + line + "'", line + " Шутка.", strings.TrimSuffix(line, "!"), "Вдруг " + line} {
			q, p, _ := liveInbox()
			p.Feed(hilltop + calm + "\n" + other + "\n" + calm)
			if p.room.Stale || len(unreadKinds(q)) != 0 {
				t.Errorf("%s: %+v %v", other, p.room, unreadKinds(q))
			}
		}
	}
	q, p, _ := liveInbox()
	p.Feed("Колодец.\n" + wellText + "Выходы: вверх вниз.\nМощный восходЯщий поток воздуха остановил ваше падение.\nВосходЯщий поток воздуха удерживает вас на этом уровне.\n\n" + calm)
	if p.room.Stale || len(unreadKinds(q)) != 0 {
		t.Errorf("%+v %v", p.room, unreadKinds(q))
	}
	// Two moves by the wind stay two even beside a summons and the guard.
	q, p, _ = liveInbox()
	p.Feed(windHurl + "\n" + windLift + "\n" + windLift + "\nПризрак призвал вас к себе!\nВолшебные невидимые руки схватили вас и потащили...\nСтраж вытолкал вас за дверь.\n\n" + calm)
	if _, n := count(q); n != 5 {
		t.Errorf("%d moves: %+v", n, q.Snapshot().Events)
	}
}
