package state

import (
	"slices"
	"strings"
	"testing"
)

// Bold white marks a title in the live game. The first two variants have to
// manage without that colour, as a player can turn ANSI off.
func TestEventsBeforeRoomAreNotTheLocation(t *testing.T) {
	const want = "Ров вокруг Брыля."
	plain := loadFixture(t, "flee_events_before_room_ru.txt")
	noFlee := strings.Replace(plain, "Вы убегаете из битвы, потеряв 30 очков опыта.\n", "", 1)
	coloured := strings.Replace(noFlee, want, "\x1b[0m\x1b[0;1;37m"+want+"\x1b[0m", 1)
	// Only colour can tell this event from a title.
	coloured = strings.Replace(coloured, "Жаба уходит на юг.", "Жаба лениво квакает.", 1)
	for name, text := range map[string]string{"plain": plain, "movement only": noFlee, "coloured": coloured} {
		if got := NewParser().Parse(text).Location; got != want {
			t.Errorf("%s: location %q, want %q", name, got, want)
		}
	}
}

const (
	white   = "\x1b[0m\x1b[0;1;37m"
	magenta = "\x1b[0m\x1b[0;1;35m"
	yellow  = "\x1b[0m\x1b[0;1;33m"
	reset   = "\x1b[0m"
)

func describe(p *Parser) Snapshot {
	var s Snapshot
	p.describe(&s)
	return s
}

func TestRoomContentsAndChanges(t *testing.T) {
	const text = "\n<50/126зд 100/100ма 9/140дв 100оп> " + white + "'Зеркало и Посох'." + reset + "\n" +
		"Описание Комнаты может начинаться с большой буквы.\n" +
		"\x1b[0;1mВыходы: север юг [запад].\n" +
		yellow + "Кинжальчик с красноватым лезвием выглядит зловеще." + reset + " \x1b[0m(3)\n" +
		magenta + "Молодой волчонок скалит на вас свои клыки.\n" +
		magenta + "Молодой волчонок скалит на вас свои клыки.\n" +
		magenta + "Хозяин таверны приглашает вас отдохнуть с дороги\nи выпить пива.\n" +
		reset + "Привратник закрывает ворота.\n\n" +
		"<50/126зд 100/100ма 8/140дв 100оп> \nВолчонок пришел с юга.\n\n<50/126зд 100/100ма 8/140дв 100оп> "
	want := []RoomLine{
		{Text: "Кинжальчик с красноватым лезвием выглядит зловеще.", Count: 3, Kind: "item"},
		{Text: "Молодой волчонок скалит на вас свои клыки.", Count: 2, Kind: "creature"},
		{Text: "Хозяин таверны приглашает вас отдохнуть с дороги и выпить пива.", Count: 1, Kind: "creature"},
	}
	// A read can end anywhere, including inside a letter or an escape.
	for i := range len(text) {
		p := NewParser()
		first, second := p.Feed(text[:i]), p.Feed(text[i:])
		var snap Snapshot
		mergeSnapshot(&snap, first)
		mergeSnapshot(&snap, second)
		p.describe(&snap)
		room := snap.Room
		if snap.Location != "'Зеркало и Посох'." || room == nil || room.Title != snap.Location || room.Partial || !room.Stale || room.SeenAt == "" {
			t.Fatalf("split %d: %+v, room %+v", i, snap, room)
		}
		if !slices.Equal(room.Exits, []Exit{{"север", false}, {"юг", false}, {"запад", true}}) || !slices.Equal(room.Contents, want) ||
			!slices.Equal(room.Changes, []string{"Привратник закрывает ворота.", "Волчонок пришел с юга."}) {
			t.Fatalf("split %d: room %+v", i, room)
		}
	}
	p := NewParser()
	p.Feed("Пещера.\nВыходы: нет.\nСерая жаба сидит тут.\n")
	room := describe(p).Room
	if room == nil || len(room.Exits) != 0 || !room.Partial || room.Stale || !slices.Equal(room.Contents, []RoomLine{{Text: "Серая жаба сидит тут.", Count: 1}}) {
		t.Fatalf("partial plain room: %+v", room)
	}
	// A reader's copy must not change under it.
	p.Feed("Серая жаба сидит тут.\n")
	if room.Contents[0].Count != 1 {
		t.Fatal("snapshot shares memory with the parser")
	}
}

func TestTwoRoomsBeforeOnePrompt(t *testing.T) {
	const first = "Грязная нора.\nВлажные стены.\nВыходы: запад.\n" +
		"Одна из вращающихся шестеренок больно зацепила вас и выкинула обратно в подвал.\n"
	const prompt = "<80/126зд 100/100ма 14/140дв 100оп> "
	for _, title := range []string{" \nПодвал.", white + "Подвал." + reset} {
		text := first + title + "\nВокруг темно.\nВыходы: север восток запад.\nФонарь.\n" + prompt
		for i := 0; i <= len(text); i++ {
			q := &Inbox{}
			s := &Service{store: newMemoryStore()}
			for _, chunk := range []string{text[:i], text[i:], "Хорошо.\n" + prompt} {
				q.OutputCursor++
				if err := s.Ingest("one", chunk, q); err != nil {
					t.Fatal(err)
				}
			}
			snap, ok, err := s.Snapshot()
			room := snap.Room
			if err != nil || !ok || snap.Location != "Подвал." || room == nil || room.Title != snap.Location ||
				room.Partial || !slices.Equal(room.Exits, []Exit{{Direction: "север"}, {Direction: "восток"}, {Direction: "запад"}}) ||
				len(room.Contents) != 1 || room.Contents[0].Text != "Фонарь." {
				t.Fatalf("split %d: location %q, room %+v, err %v", i, snap.Location, room, err)
			}
			if change := q.LastRoomChange(); change == nil || change.From != "Грязная нора." || change.To != "Подвал." {
				t.Fatalf("split %d: change %+v", i, change)
			}
		}
	}
}

func TestRoomTitleNeedsExitsAndPublicInput(t *testing.T) {
	const prompt = "<80/126зд 100/100ма 14/140дв 100оп> "
	s := &Service{store: newMemoryStore()}
	q := &Inbox{}
	feed := func(text string, inbox *Inbox) {
		t.Helper()
		if err := s.Ingest("one", text, inbox); err != nil {
			t.Fatal(err)
		}
	}
	feed("Зал.\nВыходы: юг.\n \nБелый кролик сидит здесь.\n"+prompt, q)
	if snap, _, _ := s.Snapshot(); snap.Location != "Зал." || len(snap.Room.Contents) != 1 {
		t.Fatalf("content became a title: %+v", snap)
	}
	feed("Выходы: запад.\n", q)
	if snap, _, _ := s.Snapshot(); snap.Location != "" || snap.Room.Title != "" || snap.Room.Exits[0].Direction != "запад" {
		t.Fatalf("new exits kept an old title: %+v", snap)
	}
	feed(prompt+"Зал.\nВыходы: юг.\n"+prompt, q)
	feed("Скрытая комната.\n", nil)
	feed("Выходы: запад.\n"+prompt+"Двор.\nВыходы: север.\n"+prompt, q)
	if change := q.LastRoomChange(); change != nil {
		t.Fatalf("private title crossed a boundary: %+v", change)
	}
}

func TestFightAndPosition(t *testing.T) {
	const calm = "\n<75/126зд 100/100ма 101/140дв 62251оп> "
	p := NewParser() // One stream, since each position depends on the last.
	for _, step := range []struct {
		text, position string
		fight          *Fight
	}{
		{calm, PositionUnknown, nil},
		{"Вы прилегли отдохнуть.\n" + calm, PositionResting, nil},
		{"\n<75/126зд 100/100ма 101/140дв 62251оп Сколопендра:почти мертвa> ", PositionFighting, &Fight{"Сколопендра", "почти мертвa"}},
		{"\n<74/126зд 100/100ма 101/140дв 62251оп Кто-то> ", PositionFighting, &Fight{"Кто-то", ""}},
		{calm, PositionStanding, nil},
		{"\n<74/126зд 100/100ма 101/140дв 62251оп 10550монет> ", PositionStanding, nil},
		{"Вы легли на землю и погрузились в сон.\n" + calm, PositionSleeping, nil},
		{"ТЯжело вздохнув, вы встаете.\n" + calm, PositionStanding, nil},
		{"Сложение : 17(17)  Вы отдыхаете       Вес вещей: 10\n" + calm, PositionResting, nil},
		{"\n<-7/126зд 100/100ма 101/140дв 62251оп Жук:УМИРАЕТ> ", PositionUnconscious, &Fight{"Жук", "УМИРАЕТ"}},
		{calm, PositionUnknown, nil},
	} {
		p.Feed(step.text)
		got := describe(p)
		if got.Position != step.position || (got.Fight == nil) != (step.fight == nil) || got.Fight != nil && *got.Fight != *step.fight {
			t.Fatalf("%q: %+v, fight %+v", step.text, got, got.Fight)
		}
	}
}

func TestEvents(t *testing.T) {
	const prompt = "\n<50/126зд 100/100ма 9/140дв 100оп> "
	for text, want := range map[string][]Event{
		"Вы не можете идти в этом направлении.\n":                    {{Kind: MoveBlocked}, {Kind: Prompted, Reply: true}},
		"Выход в ворота закрыт.\n":                                   {{Kind: MoveBlocked}, {Kind: Prompted, Reply: true}},
		"Вы слишком устали.\n":                                       {{Kind: TooTired}, {Kind: Prompted, Reply: true}},
		"Вы слишком расслабились - встаньте на ноги.\n":              {{Kind: NotStanding}, {Kind: Prompted, Reply: true}},
		"Здесь таких нет.\n":                                         {{Kind: TargetGone}, {Kind: Prompted, Reply: true}},
		"Это умение пригодится вам во время боя.\n":                  {{Kind: NoFight}, {Kind: Prompted, Reply: true}},
		"Вам очень плохо, и вы не в состоянии этого сделать.\n":      {{Kind: Incapacitated}, {Kind: Prompted, Reply: true}},
		"\n|перестали тревожить вас. Ваша душа устремилась на запад": {{Kind: Dead}, {Kind: Prompted}},
		"\nВолчонок пришел с юга.\n":                                 {{Kind: Prompted}},
		"\nСтранник.\nСложение : 17(17)  Вы стоите\n":                {{Kind: Prompted, Reply: true}},
		"\nСтранник говорит 'Сложение : 17'\n":                       {{Kind: Prompted}},
		"": {{Kind: Prompted, Reply: true}}, // The answer to a bare Enter.
		// Chat cannot fake a failure or a prompt.
		"\nСтранник говорит 'Вы слишком устали.'\nСтранник говорит '<1/1зд 1/1ма 1/1дв 1оп>'\n": {{Kind: Prompted}},
	} {
		p := NewParser()
		p.Feed(prompt)
		got := p.Feed(text + prompt).Events
		same := slices.EqualFunc(got, want, func(a, b Event) bool { return a.Kind == b.Kind && a.Reply == b.Reply })
		if !same {
			t.Errorf("%q: %+v", text, got)
		}
	}
}

func TestExitNames(t *testing.T) {
	for line, want := range map[string][]Exit{
		"Выходы: <восток> запад.":                 {{"запад", false}},
		"Выходы: север запад куда-то.":            {{"север", false}, {"запад", false}, {"куда-то", false}},
		"Выходы: [куда-то].":                      {{"куда-то", true}},
		"Выходы: юго-запад [северо-восток] вниз.": {{"юго-запад", false}, {"северо-восток", true}, {"вниз", false}},
	} {
		if got, _ := parseExits(line); !slices.Equal(got, want) {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

func TestWindowsAreNotExits(t *testing.T) {
	for line, want := range map[string]struct{ exits, windows string }{
		"Выходы: север восток <юг> <запад>.":                {"север восток", "юг запад"},
		"Выходы: <север> юг запад.":                         {"юг запад", "север"},
		"Выходы: <вверх>.":                                  {"", "вверх"},
		"Выходы: [север] <юго-восток> <северо-запад> вниз.": {"север* вниз", "юго-восток северо-запад"},
		"Выходы: [<юг>] <[запад]> восток.":                  {"восток", "юг запад"},
		"Выходы: <юг запад> восток [север вниз].":           {"восток север* вниз", "юг запад"},
		"Выходы: нет.":                                      {"", ""},
	} {
		exits, windows := parseExits(line)
		var names []string
		for _, e := range exits {
			if e.Closed {
				e.Direction += "*"
			}
			names = append(names, e.Direction)
		}
		if exits == nil || strings.Join(names, " ") != want.exits || strings.Join(windows, " ") != want.windows {
			t.Errorf("%s: %v %v", line, exits, windows)
		}
	}
	p := NewParser()
	p.Feed("Скала.\nВыходы: север <юг>.\n<50/126зд 100/100ма 9/140дв 100оп> ")
	c := p.room.clone()
	c.Windows[0] = "изменено"
	if p.room.Windows[0] != "юг" {
		t.Error("a reader shares the parser's windows")
	}
	p.Feed("Двор.\nВыходы: юг.\n<50/126зд 100/100ма 9/140дв 100оп> ")
	if p.room.Windows != nil {
		t.Error("windows followed us")
	}
}

func TestDoorsMakeTheRoomStale(t *testing.T) {
	const prompt = "\n<50/126зд 100/100ма 9/140дв 100оп> "
	for line, stale := range map[string]bool{
		"Вы открываете дверь.":                    true,
		"Вы открываете ворота.":                   true,
		"Вы закрываете дверь.":                    true,
		"Вы закрываете ворота.":                   true,
		"Брыльский привратник открывает ворота.":  true,
		"Кто-то открыл дверь с обратной стороны.": true,
		"Здесь уже закрыто.":                      false,
		"Локтар закрыл глаза и заснул.":           false,
		"Странник говорит 'Вы открываете дверь.'": false,
	} {
		p := NewParser()
		p.Feed(prompt + "Перед дверью.\nВыходы: [север] восток юг запад.\n" + prompt)
		if describe(p).Room.Stale {
			t.Fatal("a fresh room is stale")
		}
		p.Feed(line + "\n" + prompt)
		if room := describe(p).Room; room.Stale != stale || stale && !slices.Equal(room.Changes, []string{line}) {
			t.Errorf("%s: stale %v, changes %q", line, room.Stale, room.Changes)
		}
		p.Feed("Перед дверью.\nВыходы: север восток юг запад.\n" + prompt)
		if room := describe(p).Room; room.Stale || len(room.Changes) != 0 || room.Exits[0].Closed {
			t.Errorf("%s: a new look must replace the old room: %+v", line, room)
		}
	}
}

func TestSocialsLeaveDescriptionsAndAlertsIntact(t *testing.T) {
	const nanny = "Старая няня с улыбкой вспоминает проказы своей юности."
	const trader = "Торговец с криком бежит к вам."
	const similar = "Старик недоуменно смотрит на ворота."
	const tell = "Торговец говорит вам 'Помогите!'"
	p := NewParser()
	q := &Inbox{}
	p.inbox = q
	p.Feed(moat + nanny + "\nНЯня недоуменно смотрит на вас.\n" +
		"Старая няня говорит 'Роберт? Иди к бабушке.'\nСтарая няня улыбнулась вам.\n" +
		"Старая няня презрительно отвернулась от вас.\n" +
		trader + "\nТорговец заплакал.\n" + tell + "\n" + trader + "\n" +
		"Гость спрашивает 'Темно хоть глаз выколи...'\n" + similar + " (3)\n" + calmAfter)
	want := []RoomLine{{Text: nanny, Count: 1}, {Text: trader, Count: 2}, {Text: similar, Count: 3}}
	if r := describe(p).Room; r.Stale || !slices.Equal(r.Contents, want) {
		t.Fatalf("contents: %+v", r)
	}
	if got := q.Snapshot().Events; len(got) != 1 || got[0].Text != tell {
		t.Fatalf("alerts: %+v", got)
	}
}

func TestFirstDarkRoomClearsLocation(t *testing.T) {
	const dark = "Темно хоть глаз выколи...\n"
	for i := 0; i <= len(dark); i++ {
		s := &Service{store: newMemoryStore()}
		q := &Inbox{}
		for _, text := range []string{moat + calmAfter + "Ворота.\nВыходы: вниз.\n" + calmAfter + dark[:i], dark[i:] + calmAfter} {
			if err := s.Ingest("one", text, q); err != nil {
				t.Fatal(err)
			}
		}
		snap, ok, err := s.Snapshot()
		if err != nil || !ok || snap.Location != "" || snap.Room != nil || q.LastRoomChange() != nil || q.Snapshot().Through != 1 || q.Snapshot().Events[0].Kind != "light" {
			t.Fatalf("split %d: %+v, %+v, %v", i, snap, q.Snapshot(), err)
		}
	}
}
