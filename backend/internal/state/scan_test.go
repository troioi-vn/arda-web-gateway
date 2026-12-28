package state

import (
	"reflect"
	"strings"
	"testing"
)

func TestScanViewIsNotADeparture(t *testing.T) {
	seen := []string{"Дорога уходит в горы.", "Едва заметнаЯ тропинка уходит на карниз."}
	if len(seen) != len(scanViews) {
		t.Fatalf("%d lines seen in play, %d accepted", len(seen), len(scanViews))
	}
	for _, line := range seen {
		t.Run(line, func(t *testing.T) { testScanView(t, line+"\n") })
	}
}

// Everything the second scan showed below its sides, eyes included, is text and
// not an occupant, a title or a departure.
func TestScanBelowTheLedge(t *testing.T) {
	const prompt = "<449/449зд 410/487ма 315/356дв 2541472оп 11261мон 16ч> "
	p := NewParser()
	p.Feed("Площадка.\nСветло.\nВыходы: север восток запад.\n" + magenta + "Черный муравей ползает по земле." + reset + "\n\n" + prompt)
	before := *p.room.clone()
	p.Feed("Вы смотрите в разных направлениЯх и видите:\n===( север )===\nЕдва заметнаЯ тропинка уходит на карниз.\nТам кто-то есть!\n" +
		"===( восток )===\nУстье узкой долины.\nТам кто-то есть!\nТам сверкают чьи-то злобные глаза!\n" +
		"===( запад )===\nЛестница, вырубленнаЯ в скалах, ведет вниз.\nТам кто-то есть!\nТам кто-то есть!\n\n" + prompt)
	if after := *p.room.clone(); !reflect.DeepEqual(after, before) || after.Stale {
		t.Errorf("%+v, want %+v", after, before)
	}
}

func testScanView(t *testing.T, view string) {
	const (
		prompt = "<443/449зд 376/487ма 356/356дв 3174585оп 11152мон 14ч> "
		war    = "<443/449зд 376/487ма 356/356дв 3174585оп Волк:ранен> "
		look   = "Дорога у перевала.\nСветло.\nВыходы: восток юг запад.\n" + magenta + "Волк рычит." + reset + "\n" + magenta + "Черный муравей ползает по земле." + reset + "\n\n" + prompt
		head   = "Вы смотрите в разных направлениЯх и видите:\n"
		east   = "===( восток )===\n"
		rest   = "===( юг )===\nДорога.\n===( запад )===\nПредгорьЯ.\nТам кто-то есть!\n"
		leaves = "Черный муравей уходит на юг.\n"
		end    = "\n" + prompt
	)
	run := func(text ...string) *Parser {
		p := NewParser()
		p.Feed(look)
		for _, s := range text {
			p.Feed(s)
		}
		return p
	}
	room := func(text ...string) Room {
		r := *run(text...).room.clone()
		r.SeenAt = ""
		return r
	}
	same := func(name string, got, want Room) {
		t.Helper()
		expired := got.adjustUntil.IsZero() != want.adjustUntil.IsZero()
		got.adjustUntil = want.adjustUntil
		if expired || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	scan := head + east + view + rest
	lower := strings.ToLower(view[:2]) + view[2:]
	fresh, left := room(), room("\n"+leaves+end)
	if fresh.Stale || left.StaleReason != "departure" || len(left.Contents) != 1 {
		t.Fatalf("%+v %+v", fresh, left)
	}
	same("seen in play", room(scan+end), fresh)
	same("twice", room(scan+end, scan+end), fresh)
	same("after a newline", room("\n"+scan+end), fresh)
	same("last side", room(head+"===( юг )===\nДорога.\n===( северо-восток )===\n"+view+end), fresh)
	same("two sides", room(head+east+view+"===( юг )===\n"+view+end), fresh)
	for i := range len(scan) {
		same("split", room(scan[:i], scan[i:]+end), fresh)
	}
	// A look clears doubt. A scan neither clears it nor dates the room again.
	same("left, then scan", room("\n"+leaves+end, scan+end), left)
	p := run("\n" + leaves + end)
	seen := p.room.SeenAt
	if p.Feed(scan + end); p.room.SeenAt != seen {
		t.Error("a scan dated the room again")
	}
	// The line is no title, even if exits follow in the same block.
	if p := run(head + east + view); p.roomTitle != "" {
		t.Errorf("title %q", p.roomTitle)
	}

	// A real departure counts wherever it stands, and the view adds nothing.
	for name, text := range map[string]string{
		"before a side":       head + leaves + east + view + rest,
		"after the view":      head + east + view + leaves + rest,
		"in another side":     head + east + view + strings.Replace(rest, "Дорога.\n", "Дорога.\n"+leaves, 1),
		"below another side":  head + east + view + "===( юг )===\n" + leaves + "Дорога.\n",
		"at the end":          scan + leaves,
		"after an empty line": scan + "\n" + leaves,
	} {
		same(name, room(text+end), left)
	}
	same("after the prompt", room(scan+end, "\n"+leaves+end), left)

	// Without the full layout directly above it, the line keeps its meaning.
	for name, text := range map[string]string{
		"alone":              "\n" + view,
		"direct":             view,
		"no heading":         east + view,
		"no side":            head + view,
		"partial heading":    "Вы смотрите в разных направлениЯх\n" + east + view,
		"quoted heading":     "Гость говорит '" + head[:len(head)-1] + "'\n" + east + view,
		"heading not first":  "Гость машет рукой.\n" + head + east + view,
		"unfinished side":    head + "===( восток\n" + view,
		"unknown side":       head + "===( горы )===\n" + view,
		"other brackets":     head + "===[ восток ]===\n" + view,
		"text after side":    head + "===( восток )=== да\n" + view,
		"repeated side":      head + east + "Дорога.\n" + east + view,
		"broken side above":  head + "===( юг\n" + east + view,
		"second heading":     head + head + east + view,
		"empty line between": head + east + "\n" + view,
		"second line":        head + east + "Дорога.\n" + view,
		"after somebody":     head + east + leaves + view,
		"said twice":         head + east + view + view,
		"longer line":        head + east + "СтараЯ " + lower,
		"path to a ledge":    head + east + "Тропинка уходит на карниз.\n",
		"goblin to a ledge":  head + east + "Гоблин уходит на карниз.\n",
		"path by compass":    head + east + "Едва заметнаЯ тропинка уходит на север.\n",
		"path elsewhere":     head + east + "Едва заметнаЯ тропинка уходит в горы.\n",
		"traveller":          head + east + "Гоблин уходит в горы.\n",
		"road by compass":    head + east + "Дорога уходит на юг.\n",
	} {
		if r := room(text + end); r.StaleReason != "departure" {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// A prompt ends the scan, whichever half it cuts off.
	for name, cut := range map[string][]string{
		"after heading": {head + end, east + view + end},
		"after side":    {head + east + end, view + end},
		"one chunk":     {head + east + prompt + view + end},
		"unknown":       {head + east + "(10/10h 10/10m 10/10v)" + view + end},
	} {
		if r := room(cut...); !r.Stale {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// Danger in the same block is still reported.
	for line, reason := range map[string]string{
		"Вы поплыли на юг.\n": "swimming",
		"...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю.\n": forcedMove,
	} {
		for _, text := range []string{scan + line, head + east + view + line + rest, head + east + line + rest} {
			if r := room(text + end); r.StaleReason != reason {
				t.Errorf("%q: %+v", text, r)
			}
		}
	}
	if p := run(scan + "\n" + war); p.fight == nil || p.position != PositionFighting {
		t.Error("fight missed")
	}
}
