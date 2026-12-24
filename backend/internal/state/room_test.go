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
		{"Кинжальчик с красноватым лезвием выглядит зловеще.", 3, "item"},
		{"Молодой волчонок скалит на вас свои клыки.", 2, "creature"},
		{"Хозяин таверны приглашает вас отдохнуть с дороги и выпить пива.", 1, "creature"},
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
	if room == nil || len(room.Exits) != 0 || !room.Partial || room.Stale || !slices.Equal(room.Contents, []RoomLine{{"Серая жаба сидит тут.", 1, ""}}) {
		t.Fatalf("partial plain room: %+v", room)
	}
	// A reader's copy must not change under it.
	p.Feed("Серая жаба сидит тут.\n")
	if room.Contents[0].Count != 1 {
		t.Fatal("snapshot shares memory with the parser")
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
		"Выходы: север запад куда-то.":            {{"север", false}, {"запад", false}, {"куда-то", false}},
		"Выходы: [куда-то].":                      {{"куда-то", true}},
		"Выходы: юго-запад [северо-восток] вниз.": {{"юго-запад", false}, {"северо-восток", true}, {"вниз", false}},
		// Nobody has documented the angle brackets, so they make no claim.
		"Выходы: <восток> запад.": {{"восток", false}, {"запад", false}},
	} {
		if got := parseExits(line); !slices.Equal(got, want) {
			t.Errorf("%s: %+v", line, got)
		}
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
