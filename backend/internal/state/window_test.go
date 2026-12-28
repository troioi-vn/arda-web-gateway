package state

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	yardLook = "Лужайка с флюгером.\nТрава подстрижена.\nВыходы: север юг <запад>.\n(Белая Аура)Сторож дремлет на скамье.\n\n"
	study    = "Повсюду банки(jars)! Вдоль стены стоит высокая полка.\nполу(floor). Через окно(window) на востоке видна лужайка.\nВыходы: <восток> запад.\n[ЦЕЛЬ] (Серая Аура)Повар пробует варенье.\n\n"
	view     = "В окне вы увидели...\n\nКладовая.\n" + study
	ansiView = "В окне вы увидели...\n\n\x1b[1;37mКладовая.\x1b[0m\n" + study
	yardScan = "Вы смотрите в разных направлениях и видите:\n===( север )===\nДвор продолжается на север.\n===( юг )===\nДвор продолжается на юг.\nВ окне вы увидели...\nТам кто-то есть!\n\n"
)

func TestWindowViewIsNotOurRoom(t *testing.T) {
	for _, text := range []string{view, ansiView} {
		whole := text + calmAfter
		for i := 0; i <= len(whole); i++ {
			p := NewParser()
			p.inbox = &Inbox{}
			p.Feed(yardLook + calmAfter)
			before := describe(p)
			a := p.Feed(whole[:i])
			b := p.Feed(whole[i:])
			after := describe(p)
			if !reflect.DeepEqual(before.Room, after.Room) || after.WindowView == nil || after.WindowView.Title != "Кладовая." || p.inbox.LastRoomChange() != nil || p.inbox.lastTitle != "Лужайка с флюгером." {
				t.Fatalf("split %d: %+v %+v", i, after.Room, after.WindowView)
			}
			for _, d := range []Delta{a, b} {
				if d.Location != "" || d.clearLocation || len(d.StatusTags)+len(d.Equipment) != 0 {
					t.Fatalf("split %d: %+v", i, d)
				}
			}
			e := append(a.Events, b.Events...)
			if len(e) != 1 || e[0].RoomShown || !e[0].Window || !e[0].Reply {
				t.Fatalf("split %d: %+v", i, e)
			}
		}
	}
}

func TestWindowViewFlag(t *testing.T) {
	for name, tc := range map[string]struct {
		text   string
		marked bool
		title  string
	}{
		"view":            {view + calmAfter, true, "Кладовая."},
		"tick":            {view + calmAfter + "\n" + calmAfter, true, "Кладовая."},
		"passer-by":       {view + calmAfter + "\nГость говорит 'Привет.'\n" + calmAfter, true, "Кладовая."},
		"no description":  {"В окне вы увидели...\nТам кто-то есть!\n\n" + calmAfter, true, ""},
		"dark inside":     {"В окне вы увидели...\n\nТемно хоть глаз выколи...\n\n" + calmAfter, true, ""},
		"next answer":     {view + calmAfter + "Успешно сохранен.\n\n" + calmAfter, false, ""},
		"next look":       {view + calmAfter + yardLook + calmAfter, false, ""},
		"scan":            {yardScan + calmAfter, false, ""},
		"scan after chat": {"\nГость говорит 'Привет.'\n" + yardScan + calmAfter, false, ""},
		"scan after view": {view + calmAfter + yardScan + calmAfter, false, ""},
		"quote":           {"\nГость говорит 'В окне вы увидели...'\n" + calmAfter, false, ""},
		"longer line":     {"В окне вы увидели... кота.\n" + calmAfter, false, ""},
	} {
		p := NewParser()
		p.Feed(yardLook + calmAfter + tc.text)
		s := describe(p)
		if (s.WindowView != nil) != tc.marked || tc.marked && s.WindowView.Title != tc.title {
			t.Errorf("%s: %+v", name, s.WindowView)
		}
		if s.Room == nil || s.Room.Title != "Лужайка с флюгером." || len(s.Room.Contents) != 1 || s.Room.Stale {
			t.Errorf("%s: %+v", name, s.Room)
		}
	}
	p := NewParser()
	p.Feed(calmAfter + view + calmAfter)
	if s := describe(p); s.Room != nil || s.WindowView == nil {
		t.Errorf("a place was made up: %+v", s.Room)
	}
	p.Feed("Темно хоть глаз выколи...\n\n" + calmAfter)
	if describe(p).WindowView != nil {
		t.Error("the flag outlived darkness")
	}
}

// What happens to us in the same block outranks the view.
func TestWindowViewKeepsRealMoves(t *testing.T) {
	const lane = "Сад за домом.\nТихо.\nВыходы: юг.\n\n"
	for name, tc := range map[string]struct{ text, title, reason string }{
		"pushed out":        {view + "Стражник вытолкал вас за дверь.\n\n" + calmAfter, "Лужайка с флюгером.", forcedMove},
		"pushed out mid":    {"В окне вы увидели...\n\nКладовая.\nСтражник вытолкал вас за дверь.\n\n" + lane + calmAfter, "Сад за домом.", ""},
		"pushed, new place": {view + "Стражник вытолкал вас за дверь.\n\n" + lane + calmAfter, "Сад за домом.", ""},
		"fled":              {view + "Вы убегаете из битвы!\n" + lane + calmAfter, "Сад за домом.", ""},
		"a second place":    {view + lane + calmAfter, "Сад за домом.", ""},
		"somebody left":     {"В окне вы увидели...\n\nСторож уходит на юг.\n\n" + calmAfter, "Лужайка с флюгером.", "departure"},
	} {
		p := NewParser()
		p.inbox = &Inbox{}
		p.Feed(yardLook + calmAfter)
		p.Feed(tc.text)
		s := describe(p)
		if s.Room == nil || s.Room.Title != tc.title || s.Room.StaleReason != tc.reason {
			t.Errorf("%s: %+v", name, s.Room)
		}
		if tc.reason != "departure" && s.WindowView != nil {
			t.Errorf("%s: still marked", name)
		}
	}
}

func TestWindowViewKeepsFightAndHealth(t *testing.T) {
	p := NewParser()
	p.inbox = &Inbox{clock: func() time.Time { return time.Unix(0, 0) }}
	p.Feed(yardLook + calmAfter)
	p.Feed(view + "<70/126зд 100/100ма 14/140дв 100оп Волк:ранен> ")
	s := describe(p)
	if s.Fight == nil || s.Position != PositionFighting || p.inbox.Resources.HPCurrent != 70 || s.Room.Title != "Лужайка с флюгером." {
		t.Fatalf("%+v", s)
	}
	if strings.Contains(s.Location, "Кладовая") {
		t.Fatal(s.Location)
	}
}
