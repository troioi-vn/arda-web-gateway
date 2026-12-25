package state

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	moat        = "Ров вокруг Брыля.\nВыходы: север юг.\n"
	spider      = "Тарантул резво бежит на своих восьми ногах."
	calmAfter   = "<209/212зд 120/120ма 118/148дв 333881оп 7мон 1ч> "
	spiderFight = "<209/212зд 120/120ма 118/148дв 333881оп Тарантул:ранен> "
	spiderDeath = "Тарантул убит!\n"
)

func TestOneDeathAcrossChunks(t *testing.T) {
	const remains = "Труп тарантула лежит тут."
	const player = "Странник стоит здесь."
	const centipede = "Гигантская сколопендра шуршит своими кольцами, мерзко извиваясь."
	const look = moat + yellow + remains + reset + "\n" + magenta + spider + reset + "\n" + centipede + "\n" + player + "\n" + calmAfter
	const end = "\n" + spiderDeath + "Вы получаете 213 очков опыта (1238 за весь бой).\n" + calmAfter
	for i := 0; i <= len(end); i++ {
		p := NewParser()
		p.Feed(look + spiderFight)
		before := describe(p).Room
		p.Feed(end[:i])
		p.Feed(end[i:])
		got := describe(p).Room
		want := []RoomLine{{Text: remains, Count: 1, Kind: "item"}, {Text: centipede, Count: 1}, {Text: player, Count: 1}}
		if !got.Stale || got.Partial || got.SeenAt != before.SeenAt || !slices.Equal(got.Contents, want) ||
			before.Stale || len(before.Contents) != 4 || before.Contents[1].Text != spider {
			t.Fatalf("split %d: before %+v after %+v", i, before, got)
		}
	}
	for _, tc := range []struct{ description, name, death string }{
		{spider, "Тарантул", spiderDeath},
		{"(Прячется)(Красная Аура)Черная ольха", "Черная ольха", "Черная ольха убита!\n"},
		{centipede, "Сколопендра", "Сколопендра убита!\n"},
		{"[ЦЕЛЬ] (В полете)Альбатрос парит над вашей головой.", "Альбатрос", "Альбатрос убит!\n"},
		{"(Розовая Аура)Серая жаба скорчилась в комочек, стараясь сделаться незаметной.", "Жаба", "Жаба убита!\n"},
		{"Маленькая змея с шипением поднимает свою треугольную голову.", "Маленькая змея", "Маленькая змея убита!\n"},
		{"Молодой волчонок скалит на вас свои клыки.", "Волчонок", "Волчонок убит!\n"},
		{magenta + "Серый волк рычит." + reset, "Серый волк", "Серый волк убит!\n"},
	} {
		p := NewParser()
		p.Feed(moat + tc.description + " (2)\n" + calmAfter + strings.Replace(spiderFight, "Тарантул", tc.name, 1) + tc.death)
		if r := describe(p).Room; !r.Stale || r.Contents[0].Count != 2 {
			t.Fatalf("unconfirmed death %+v", r)
		}
		p.Feed(tc.death + "Лужица крови вытекла из чьего-то трупа.\n" + calmAfter +
			"Отрубленная нога тарантула валяется здесь.\n" + remains + "\n" + tc.death + calmAfter)
		if r := describe(p).Room; !r.Stale || len(r.Contents) != 1 || r.Contents[0].Count != 1 {
			t.Errorf("%s: %+v", tc.name, r)
		}
	}
}

func TestUncertainDeathPreservesContents(t *testing.T) {
	for name, tc := range map[string]struct{ contents, fight, end string }{
		"blind alder":        {"(Прячется)(Красная Аура)Черная ольха", strings.Replace(spiderFight, "Тарантул", "Кто-то", 1), "Кто-то убит!\n"},
		"ambiguous alder":    {"(Прячется)(Красная Аура)Черная ольха\nЧерная ольха стоит здесь.", strings.Replace(spiderFight, "Тарантул", "Черная ольха", 1), "Черная ольха убита!\n"},
		"unknown marker":     {"[Чужой] " + spider, spiderFight, spiderDeath},
		"chat":               {spider, spiderFight, "Гость говорит 'Тарантул убит!'\nГость говорит вам 'Тарантул убит!'\n"},
		"other opponent":     {spider, strings.Replace(spiderFight, "Тарантул", "Жук", 1), spiderDeath},
		"no fight":           {spider, "", spiderDeath},
		"ambiguous":          {spider + "\n" + magenta + "Огромный тарантул ползает тут." + reset, spiderFight, spiderDeath},
		"same name player":   {spider + "\nТарантул стоит здесь.", spiderFight, spiderDeath},
		"player":             {magenta + "Тарантул стоит здесь." + reset, spiderFight, spiderDeath},
		"item":               {yellow + spider + reset, spiderFight, spiderDeath},
		"substring":          {magenta + "Тарантулёнок рычит." + reset, spiderFight, spiderDeath},
		"already stale":      {spider, "Тарантул уходит на восток.\n" + spiderFight, spiderDeath},
		"dark room":          {spider, "Темно хоть глаз выколи...\n" + calmAfter + spiderFight, spiderDeath},
		"unidentified":       {magenta + "Кто-то рычит." + reset, strings.Replace(spiderFight, "Тарантул:ранен", "Кто-то", 1), "Кто-то убит!\n"},
		"change after death": {spider, spiderFight, spiderDeath + "Тарантул пришел с юга.\n"},
		"continued combat":   {spider, spiderFight, spiderDeath + spiderFight},
		"old combat":         {spider, spiderFight, calmAfter + spiderDeath},
		"secondary text":     {spider, spiderFight, "Труп тарантула лежит тут.\nОтрубленная нога тарантула валяется здесь.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			p := NewParser()
			p.Feed(moat + tc.contents + "\n" + calmAfter + tc.fight)
			before := describe(p).Room
			p.Feed(tc.end + calmAfter)
			got := describe(p).Room
			if name == "dark room" {
				if before != nil || got != nil {
					t.Fatalf("darkness retained a room: %+v", got)
				}
				return
			}
			if !got.Stale || !slices.Equal(before.Contents, got.Contents) {
				t.Fatalf("unexpected adjustment: %+v", got)
			}
		})
	}
}

func TestNewRoomSupersedesDeath(t *testing.T) {
	for _, room := range []string{moat, "Мост.\nВыходы: запад.\n"} {
		for _, between := range []string{"", calmAfter} {
			p := NewParser()
			p.Feed(moat + spider + "\n" + spiderFight + spiderDeath + between + room + spider + "\n" + calmAfter)
			r := describe(p).Room
			if r.Stale || !strings.HasPrefix(room, r.Title+"\n") || len(r.Contents) != 1 || r.Contents[0].Count != 1 {
				t.Fatalf("old verdict leaked to %+v", r)
			}
			p.Feed(spiderDeath + calmAfter)
			if got := describe(p).Room; !got.Stale || !slices.Equal(got.Contents, r.Contents) {
				t.Fatalf("delayed verdict changed %+v", got)
			}
		}
	}
}

func TestDelayedSkillIsNotATitle(t *testing.T) {
	for _, divider := range []string{"", calmAfter} {
		p := NewParser()
		p.Feed("Это умение пригодится вам во время боя.\n" + divider)
		d := p.Feed(moat + calmAfter)
		if d.Location != "Ров вокруг Брыля." || describe(p).Room.Title != d.Location {
			t.Fatalf("delayed skill became location: %+v", d)
		}
	}
}

func TestDepartureDuringFightKeepsUncertainCount(t *testing.T) {
	const two = "Гигантская сколопендра шуршит своими кольцами, мерзко извиваясь. (2)\n"
	const departure = "Сколопендра уходит на восток."
	fight := strings.Replace(spiderFight, "Тарантул", "Сколопендра", 1)
	p := NewParser()
	p.Feed(moat + two + calmAfter + fight + departure + "\n" + fight + "Сколопендра убита!\n" + calmAfter)
	r := describe(p).Room
	if !r.Stale || !slices.Equal(r.Changes, []string{departure}) || len(r.Contents) != 1 || r.Contents[0].Count != 2 {
		t.Fatalf("guessed which centipede left: %+v", r)
	}
}

func TestSecondKillNeedsUninterruptedRoom(t *testing.T) {
	const frog = "(Розовая Аура)Серая жаба скорчилась в комочек, стараясь сделаться незаметной."
	const cub = "Молодой волчонок скалит на вас свои клыки."
	const delayed = "Это умение пригодится вам во время боя.\n"
	fight := strings.Replace(spiderFight, "Тарантул:ранен", "Жаба:корчится от боли", 1)
	for name, between := range map[string]string{
		"confirmed":         delayed + calmAfter,
		"departure":         "Сколопендра уходит на восток.\n",
		"arrival":           "Тарантул пришел с запада.\n",
		"reset":             "Издали слышен шум голосов.\n",
		"dark":              "Темно хоть глаз выколи...\n",
		"flee":              "Вы убегаете из битвы, потеряв 30 очков опыта.\n",
		"door":              "Вы открываете дверь.\n",
		"unconfirmed fight": fight + calmAfter,
		"unmatched death":   fight + "Жаба убита!\n" + calmAfter,
		"expired":           "",
	} {
		t.Run(name, func(t *testing.T) {
			p := NewParser()
			p.Feed(moat + frog + "\n" + spider + "\n" + cub + "\n" + calmAfter + fight + "\nЖаба убита!\n" + calmAfter)
			one := describe(p).Room
			if !one.Stale || len(one.Contents) != 2 || one.Contents[0].Text != spider {
				t.Fatalf("first kill %+v", one)
			}
			if name == "expired" {
				p.room.adjustUntil = time.Now().Add(-time.Second)
			}
			p.Feed(between)
			p.Feed(spiderFight + spiderDeath + calmAfter)
			two := describe(p).Room
			if name == "dark" {
				if two != nil {
					t.Fatalf("old room in darkness: %+v", two)
				}
				return
			}
			want := one.Contents
			if name == "confirmed" {
				want = want[1:]
			}
			if !two.Stale || two.SeenAt != one.SeenAt || !slices.Equal(two.Contents, want) || len(one.Contents) != 2 {
				t.Fatalf("second kill: %+v", two)
			}
			p.Feed(moat + spider + "\n" + calmAfter)
			if next := describe(p).Room; next.Stale || len(next.Contents) != 1 {
				t.Fatalf("new look: %+v", next)
			}
		})
	}
}

const redSnake = "(Красная Аура)Маленькая змея с шипением поднимает свою треугольную голову."
const grayCub = "(Серая Аура)Молодой волчонок скалит на вас свои клыки."
const redCentipede = "(Красная Аура)Гигантская сколопендра шуршит своими кольцами, мерзко извиваясь."
const snakeKilled = "Маленькая змея убита!\n"
const snakeFell = "Маленькая змея падает МЕРТВОЙ.\n"

func TestInstantKillAcrossReads(t *testing.T) {
	const hit = "Своим страшным оружием вы #:#:# ПРЕВРАЩАЕТЕ В НИЧТО #:#:# маленькую змею!\n"
	const death = hit + snakeKilled + "Вы получаете 0 очков опыта (0 за весь бой).\n" + snakeFell
	for i := 0; i <= len(death); i++ {
		s := &Service{store: newMemoryStore()}
		q := &Inbox{}
		feed := func(text string) {
			t.Helper()
			if err := s.Ingest("one", text, q); err != nil {
				t.Fatal(err)
			}
		}
		feed(moat + redSnake + " (2)\n" + grayCub + "\n" + calmAfter)
		s.NoteAction("one", false, AttackTarget("убить змея"))
		feed(death[:i])
		feed(death[i:] + snakeKilled + snakeFell)
		if r := describe(s.parser).Room; !r.Stale || r.Contents[0].Count != 2 {
			t.Fatalf("split %d premature %+v", i, r)
		}
		feed(calmAfter + "Вы закопали труп маленькой змеи в землю.\nПокойся в мире.\n" + calmAfter)
		if r := describe(s.parser).Room; !r.Stale || !slices.Equal(r.Contents, []RoomLine{{Text: redSnake, Count: 1}, {Text: grayCub, Count: 1}}) {
			t.Fatalf("split %d %+v", i, r)
		}
		s.NoteAction("one", false, AttackTarget("убить волчонок"))
		feed("Волчонок убит!\nВолчонок падает МЕРТВЫМ.\n" + calmAfter)
		feed(death + calmAfter) // A replay without a new attack cannot decrement again.
		if r := describe(s.parser).Room; !r.Stale || !slices.Equal(r.Contents, []RoomLine{{Text: redSnake, Count: 1}}) {
			t.Fatalf("second kill %+v", r)
		}
	}
}

func TestInstantKillNeedsOneClearTarget(t *testing.T) {
	const pair = snakeKilled + snakeFell
	for name, tc := range map[string]struct{ extra, prior, command, reply string }{
		"no attack":      {"", "", "смотреть", pair},
		"unrelated":      {"", "", "убить волчонок", pair},
		"fall only":      {"", "", "убить змея", snakeFell},
		"verdict only":   {"", "", "убить змея", snakeKilled},
		"two victims":    {"", "", "убить змея", snakeKilled + "Волчонок падает МЕРТВЫМ.\n"},
		"two rows":       {"Маленькая змея стоит здесь.\n", "", "убить змея", pair},
		"split old line": {"", "Маленькая ", "убить змея", "змея убита!\n" + snakeFell},
		"tick":           {"", "", "убить змея", "\n" + calmAfter + pair},
		"arrival":        {"", "", "убить змея", "Волчонок пришел с севера.\n" + pair},
		"other fight":    {"", spiderFight, "убить змея", pair},
		"another room":   {"", moat + redSnake + "\n" + calmAfter, "убить змея", pair + moat + redSnake + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &Service{store: newMemoryStore()}
			q := &Inbox{}
			if err := s.Ingest("one", moat+redSnake+"\n"+tc.extra+calmAfter+tc.prior, q); err != nil {
				t.Fatal(err)
			}
			s.NoteAction("one", false, AttackTarget(tc.command))
			if err := s.Ingest("one", tc.reply+calmAfter, q); err != nil {
				t.Fatal(err)
			}
			if r := describe(s.parser).Room; r.Stale != (name != "another room") || len(r.Contents) == 0 || r.Contents[0].Text != redSnake {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestNamedDepartureAndFall(t *testing.T) {
	const left = "Сколопендра уходит на восток.\n"
	for name, line := range map[string]string{
		"departure": left + left,
		"arrival":   "Тарантул пришел с запада.\n" + left,
		"anonymous": "Кто-то уходит на северо-запад.\n",
		"combat":    strings.Replace(spiderFight, "Тарантул", "Сколопендра", 1) + "Сколопендра падает МЕРТВОЙ.\n",
		"quote":     "Гость говорит 'Сколопендра падает МЕРТВОЙ.'\n",
	} {
		p := NewParser()
		p.Feed(moat + redCentipede + " (2)\n" + calmAfter + line + calmAfter)
		want := 2
		if name == "departure" || name == "combat" {
			want = 1
		}
		if r := describe(p).Room; r.Stale != (name != "quote") || !slices.Equal(r.Contents, []RoomLine{{Text: redCentipede, Count: want}}) {
			t.Fatalf("%s %+v", name, r)
		}
	}
}

func TestRemainsAndHalo(t *testing.T) {
	const blood = "Лужица крови вытекла из чьего-то трупа."
	const leg = "Отрубленная нога сколопендры валяется здесь."
	const turtle = "Черепашка медленно ползет к воде."
	const halo = "Черепашка окружена светящимся ореолом."
	const sword = "Серебряный меч лежит тут."
	for _, color := range []string{"", magenta} {
		p := NewParser()
		p.Feed(moat + color + blood + "\n" + leg + " (2)\n" + turtle + "\n" + halo + "\n" + yellow + sword + reset + "\n" + calmAfter)
		kind := ""
		if color != "" {
			kind = "creature"
		}
		want := []RoomLine{{Text: blood, Count: 1, Kind: "item"}, {Text: leg, Count: 2, Kind: "item"}, {Text: turtle, Count: 1, Kind: kind}, {Text: sword, Count: 1, Kind: "item"}}
		if r := describe(p).Room; r.Stale || !slices.Equal(r.Contents, want) {
			t.Fatalf("%+v", r)
		}
	}
}

func TestInstantKillEvidenceExpires(t *testing.T) {
	for _, boundary := range []string{"private", "other session", "new command", "missing target"} {
		t.Run(boundary, func(t *testing.T) {
			s := &Service{store: newMemoryStore()}
			q := &Inbox{}
			feed := func(text string, inbox *Inbox) {
				t.Helper()
				if err := s.Ingest("one", text, inbox); err != nil {
					t.Fatal(err)
				}
			}
			feed(moat+redSnake+"\n"+calmAfter, q)
			id := "one"
			if boundary == "other session" {
				id = "other"
			}
			s.NoteAction(id, false, AttackTarget("убить змея"))
			switch boundary {
			case "private":
				feed("Скрытый ввод.\n", nil)
			case "new command":
				s.NoteAction("one", false, "")
			case "missing target":
				feed("Здесь таких нет.\n"+calmAfter, q)
				s.NoteAction("one", false, AttackTarget("убить змея"))
			}
			feed(snakeKilled+snakeFell+calmAfter, q)
			if r := describe(s.parser).Room; !r.Stale || len(r.Contents) != 1 {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestBlindDeathInvalidatesBeforePrompt(t *testing.T) {
	const alder = "(Прячется)(Красная Аура)Черная ольха внезапно оживает, и подобие злобного лица смотрит на вас."
	const fight = "Черная ольха ослепила вас!\n<226/240зд 147/329ма 137/187дв 1593739оп Кто-то>"
	const death = "Кто-то убита!\n"
	for i := 0; i <= len(death); i++ {
		p := NewParser()
		p.Feed(moat + alder + "\n" + calmAfter + fight)
		p.Feed(death[:i])
		p.Feed(death[i:])
		want := []RoomLine{{Text: alder, Count: 1}}
		if r := describe(p).Room; !r.Stale || !slices.Equal(r.Contents, want) {
			t.Fatalf("split %d before prompt: %+v", i, r)
		}
		p.Feed("Вы получаете 3257 очков опыта (25509 за весь бой).\n<214/240зд 132/329ма 133/187дв 1574244оп 4467мон 17ч>")
		if r := describe(p).Room; !r.Stale || !slices.Equal(r.Contents, want) {
			t.Fatalf("guessed the victim %+v", r)
		}
		p.Feed(moat + calmAfter)
		if r := describe(p).Room; r.Stale || len(r.Contents) != 0 {
			t.Fatalf("fresh look %+v", r)
		}
	}
}
