package state

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

const (
	peak = "\x1b[1;37mКруглаЯ горка.\x1b[0m\nУзкаЯ площадка на самом верху.\nВыходы: север восток <юг> <запад>.\n[ЦЕЛЬ] СоннаЯ сова сидит здесь.\n\n"
	// The side's own line, a gap and a whole room in the words of ours.
	river    = "В синеватом тумане виднеетсЯ далекий горный хребет.\n\n\x1b[1;37mБыстрое течение реки.\x1b[0m\nВолны плещут в крутые берега.\n(СераЯ Аура)Камень лежит на дне.\nВыходы: север <восток> юг <запад>.\n[ЦЕЛЬ] (СераЯ Аура)Водяной плывет здесь.\n\n"
	bend     = "БыстраЯ река течет на юг.\n\nПоворот реки Синей.\nОтсюда она течет прЯмо на юг.\nВыходы: <север> восток юг запад.\n\n"
	steppe   = "ЛедЯные степи у горизонта.\n\n"
	cliff    = "Скалистый уступ.\nТут ветрено.\nВыходы: юг <запад>.\n\n"
	pushedBy = "\nСтражник вытолкал вас за дверь.\n\n"
)

var (
	west  = Ask{Kind: AskLook, Side: "запад"}
	south = Ask{Kind: AskLook, Side: "юг"}
	north = Ask{Kind: AskLook, Side: "север"}
	thing = Ask{Kind: AskLook}
	step  = Ask{Kind: AskPlace, Moves: true}
	look  = Ask{Kind: AskPlace}
	quiet = Ask{Kind: AskQuiet}
	other = Ask{}
	enter = Ask{Kind: AskBlank}
)

type place struct {
	*testing.T
	s *Service
	q *Inbox
}

func newPlace(t *testing.T) *place {
	p := &place{t, NewService("", slog.New(slog.DiscardHandler)), &Inbox{}}
	p.game("\n" + calmAfter)
	p.ask(look)
	p.game(peak + calmAfter)
	if r := p.room(); r == nil || r.Title != "КруглаЯ горка." || !r.Contents[0].QuestTarget {
		t.Fatal(r)
	}
	return p
}

func (p *place) ask(asks ...Ask) {
	for _, a := range asks {
		if p.s.NoteAction("one", a.Moves, ""); true {
			p.s.NoteAsk("one", a)
		}
	}
}

func (p *place) game(text string) []RemotePrompt {
	p.Helper()
	if err := p.s.Ingest("one", text, p.q); err != nil {
		p.Fatal(err)
	}
	return p.q.Remotes
}

func (p *place) snap() Snapshot {
	s, _, err := p.s.Snapshot()
	if err != nil {
		p.Fatal(err)
	}
	return s
}

func (p *place) room() *Room { return p.snap().Room }

// Every split, both side by side and one at a time.
func TestViewKnownByItsCommand(t *testing.T) {
	text := river + calmAfter + bend + calmAfter + steppe + calmAfter
	for i := 0; i <= len(text); i++ {
		p := newPlace(t)
		before, tags := p.room(), p.snap().StatusTags
		p.ask(west, south, north)
		marks := len(p.game(text[:i])) + len(p.game(text[i:]))
		s := p.snap()
		if !reflect.DeepEqual(before, s.Room) || s.Location != "КруглаЯ горка." || marks != 2 || s.WindowView != nil || !reflect.DeepEqual(tags, s.StatusTags) {
			t.Fatalf("split %d: same %v, %d marks, %v, %q %q", i, reflect.DeepEqual(before, s.Room), marks, s.WindowView, tags, s.StatusTags)
		}
		if p.q.lastTitle != "КруглаЯ горка." || p.q.LastRoomChange() != nil || len(p.s.parser.evidence.asks) != 0 {
			t.Fatalf("split %d: %+v", i, p.s.parser.evidence)
		}
	}
	p := newPlace(t)
	for title, tc := range map[string]struct {
		ask  Ask
		text string
	}{"Быстрое течение реки.": {west, river}, "Поворот реки Синей.": {south, bend}} {
		p.ask(tc.ask)
		p.game(tc.text + calmAfter)
		if v := p.snap().WindowView; v == nil || v.Title != title {
			t.Fatalf("%s: %+v", title, v)
		}
	}
}

func TestWhosePlace(t *testing.T) {
	const speech, tick = "\nГость говорит 'Привет.'\n\n", "\n"
	type part struct {
		asks []Ask
		text string
	}
	for name, tc := range map[string]struct {
		parts []part
		title string // Our own room at the end, or empty if the place is unknown.
		view  bool
	}{
		"no command":             {[]part{{nil, cliff}}, "Скалистый уступ.", false},
		"plain look":             {[]part{{[]Ask{look}, cliff}}, "Скалистый уступ.", false},
		"unknown command":        {[]part{{[]Ask{other}, cliff}}, "Скалистый уступ.", false},
		"step":                   {[]part{{[]Ask{step}, cliff}}, "Скалистый уступ.", false},
		"view":                   {[]part{{[]Ask{west}, river}}, "КруглаЯ горка.", true},
		"view of a thing":        {[]part{{[]Ask{thing}, river}}, "КруглаЯ горка.", true},
		"exit text":              {[]part{{[]Ask{north}, steppe}}, "КруглаЯ горка.", false},
		"room for an exit":       {[]part{{[]Ask{north}, cliff}}, "", false},
		"view, then step":        {[]part{{[]Ask{west, step}, river}, {nil, cliff}}, "Скалистый уступ.", false},
		"view, then look":        {[]part{{[]Ask{west}, river}, {[]Ask{look}, peak}}, "КруглаЯ горка.", false},
		"step, then view":        {[]part{{[]Ask{step, west}, cliff}, {nil, river}}, "Скалистый уступ.", true},
		"step, then no window":   {[]part{{[]Ask{step, south}, cliff}, {nil, bend}}, "", false},
		"lost step, then view":   {[]part{{[]Ask{step, west}, river}, {nil, cliff}, {[]Ask{look}, peak}}, "КруглаЯ горка.", false},
		"lost step":              {[]part{{[]Ask{step, west}, river}}, "", false},
		"refused step":           {[]part{{[]Ask{step, west}, "Вы не можете идти в этом направлении.\n\n"}, {nil, river}}, "КруглаЯ горка.", true},
		"failed recall":          {[]part{{[]Ask{step, west}, "Вы не смогли сконцентрироваться.\n\n"}, {nil, river}}, "КруглаЯ горка.", true},
		"step without a room":    {[]part{{[]Ask{step, west}, "Дверь заперта.\n\n"}, {nil, river}}, "", false},
		"list, then view":        {[]part{{[]Ask{quiet, west}, "\nСписок.\n\n"}, {nil, river}}, "КруглаЯ горка.", true},
		"unknown, then view":     {[]part{{[]Ask{other, west}, "Хорошо.\n\n"}, {nil, river}}, "КруглаЯ горка.", true},
		"unknown, unclear":       {[]part{{[]Ask{other, west}, "\nСписок.\n\n"}, {nil, river}}, "", false},
		"tick, then view":        {[]part{{[]Ask{west}, tick}, {nil, river}}, "КруглаЯ горка.", true},
		"speech, then view":      {[]part{{[]Ask{west}, speech}, {nil, river}}, "КруглаЯ горка.", true},
		"blank Enter, then view": {[]part{{[]Ask{enter, west}, tick}, {nil, river}}, "КруглаЯ горка.", true},
		"glued to speech":        {[]part{{[]Ask{west}, "\nГость говорит 'Привет.'\n" + river}}, "", false},
		"speech, then step":      {[]part{{[]Ask{west, step}, speech}, {nil, cliff}}, "Скалистый уступ.", false},
		"speech, view or step":   {[]part{{[]Ask{west, step}, speech}, {nil, "Вы поднЯлись наверх.\n\n" + cliff}}, "", false},
		"text only, then step":   {[]part{{[]Ask{west, step}, steppe}, {nil, cliff}}, "Скалистый уступ.", false},
		"text only, then view":   {[]part{{[]Ask{west, south}, steppe}, {nil, bend}, {[]Ask{step}, cliff}}, "Скалистый уступ.", false},
		"late view":              {[]part{{[]Ask{west}, steppe}, {nil, river}}, "КруглаЯ горка.", true},
		"pushed first":           {[]part{{[]Ask{west}, pushedBy + cliff}, {nil, river}}, "Скалистый уступ.", true},
		"pushed, place unknown":  {[]part{{[]Ask{west}, pushedBy}, {nil, river}}, "", false},
		"pushed after a view":    {[]part{{[]Ask{west}, river + "Стражник вытолкал вас за дверь.\n\n" + cliff}}, "Скалистый уступ.", false},
		"known heading, step":    {[]part{{[]Ask{thing}, view}, {[]Ask{step}, cliff}}, "Скалистый уступ.", false},
		"dark behind it":         {[]part{{[]Ask{west}, "В синеватом тумане.\n\nТемно хоть глаз выколи...\n\n"}}, "", false},
		"dark here":              {[]part{{[]Ask{west}, "Темно хоть глаз выколи...\n\n"}}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlace(t)
			for _, part := range tc.parts {
				p.ask(part.asks...)
				p.game(part.text + calmAfter)
			}
			s := p.snap()
			title := ""
			if s.Room != nil {
				title = s.Room.Title
			}
			if title != tc.title || s.Location != tc.title || (s.WindowView != nil) != tc.view {
				t.Fatalf("%q %q %+v", title, s.Location, s.WindowView)
			}
			if title == "КруглаЯ горка." && len(s.Room.Windows) != 2 {
				t.Fatal(s.Room)
			}
			p.ask(look) // The way out of any doubt.
			p.game(peak + calmAfter)
			if r := p.room(); r == nil || r.Title != "КруглаЯ горка." || r.Stale {
				t.Fatal(r)
			}
		})
	}
}

// A line sent into an unfinished block did not cause it.
func TestViewSentTooLate(t *testing.T) {
	p := newPlace(t)
	p.ask(step)
	p.game(cliff[:len(cliff)/2])
	p.ask(west)
	p.game(cliff[len(cliff)/2:] + calmAfter)
	if r := p.room(); r == nil || r.Title != "Скалистый уступ." {
		t.Fatal(r)
	}
	p.game(river + calmAfter)
	if s := p.snap(); s.Room.Title != "Скалистый уступ." || s.WindowView == nil {
		t.Fatal(s)
	}
}

func TestViewAfterPrivateInput(t *testing.T) {
	p := newPlace(t)
	if err := p.s.Ingest("one", "Password: ", nil); err != nil {
		t.Fatal(err)
	}
	p.game("\n" + calmAfter)
	p.ask(west)
	p.game(river + calmAfter)
	if s := p.snap(); s.Room != nil || s.Location != "" || s.WindowView != nil {
		t.Fatalf("%+v", s)
	}
}

// A replay starts anywhere, so it takes the verdict from the live parser.
func TestReplayKeepsVerdict(t *testing.T) {
	p := newPlace(t)
	p.ask(west, step, north)
	text := river + calmAfter + cliff + calmAfter + cliff + calmAfter
	pins := p.game(text)
	events := PinRemote(NewParser().Feed(text).Events, pins)
	if len(events) != 3 || events[0].RoomShown || !events[0].Window || !events[1].RoomShown || events[1].Window || events[2].RoomShown || events[2].Window {
		t.Fatalf("%+v %+v", pins, events)
	}
	// The first prompt of the chunk may have lost its beginning.
	events = PinRemote(NewParser().Feed(text[strings.Index(text, "Скалистый"):]).Events, pins)
	if len(events) != 2 || !events[0].RoomShown || events[1].RoomShown {
		t.Fatalf("%+v", events)
	}
}
