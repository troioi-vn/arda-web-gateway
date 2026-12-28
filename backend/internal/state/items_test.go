package state

import (
	"slices"
	"testing"
)

const (
	burst   = "ЗаплечнаЯ сумка замерзает и лопаетсЯ!"
	spilled = "Содержимое заплечной сумки упало к вашим ногам!"
	icy     = "ЛедЯное облако призрака нуменорца поражает вас!"
	dance   = "Хоровод острых льдинок леди-привидениЯ чуть задевает вас."
	atWar   = "<70/126зд 100/100ма 14/140дв 100оп Призрак нуменорца:ранен> "
	archive = "\nВы уклонились от выпада призрака нуменорца.\n" + burst + "\n" + spilled + "\n" + icy + "\n\n" + atWar
)

func itemsOf(texts ...string) *Inbox {
	p, q := NewParser(), &Inbox{}
	p.inbox = q
	for _, t := range texts {
		p.Feed(t)
	}
	return q
}

func TestBrokenItems(t *testing.T) {
	for i := 0; i <= len(archive); i++ {
		q := itemsOf(atWar, archive[:i], archive[i:])
		u := q.Snapshot()
		if len(u.Events) != 2 || u.Events[0].Text != burst || u.Events[0].Item != itemBurst || u.Events[1].Text != spilled || u.Events[1].Item != itemSpilled ||
			u.Events[0].Kind != "equipment_damage" || len(q.Hazards()) != 2 || q.WeaponCheck() != nil {
			t.Fatalf("split %d: %+v", i, u.Events)
		}
		if c := q.ItemCheck(); c == nil || !slices.Equal(c.Lines, []string{burst, spilled}) {
			t.Fatalf("split %d: %+v", i, c)
		}
	}
	for text, want := range map[string]int{
		"\nЧто-то замерзает и лопается!\n\n":                               1,
		"\nЧТО-ТО ЗАМЕРЗАЕТ И ЛОПАЕТСЯ!\n\n":                               1,
		"\nФляжка замерзает и лопается!\nКолчан замерзает и лопается!\n\n": 2,
		"\nНожны замерзают и лопаются!\n\n":                                1,
		// Auto-flight in the same block. The first line can pass for a title.
		"\nКто-то парировал вашу атаку.\n" + burst + "\nВы убегаете из битвы!\nДвор.\nТихо.\nВыходы: юг.\n\n":    1,
		"\nКто-то парировал вашу атаку.\n" + burst + "\n" + white + "Двор." + reset + "\nТихо.\nВыходы: юг.\n\n": 1,
		// The damage alone, somebody else's things and the same words elsewhere.
		"\n" + dance + "\n\n": 0,
		"\n" + icy + "\n\n":   0,
		"\nСодержимое волшебной дыры Гостя упало к его ногам.\n\n":                                               0,
		"\nСодержимое волшебной дыры Гостя упало к его ногам!\n\n":                                               0,
		"\nГость говорит 'Что-то замерзает и лопается!'\n\n":                                                     0,
		"\nГость сказал всем 'Заплечная сумка замерзает и лопается!'\n\n":                                        0,
		"\nСумка замерзает и лопается!'\n\n":                                                                     0,
		"\n*: Сумка замерзает и лопается!\n\n":                                                                   0,
		"\nСумка замерзает и лопается.\n\n":                                                                      0,
		"\nСумка почти замерзает и лопается от холода!\n\n":                                                      0,
		"\nСодержимое сумки упало к вашим ногам и разбилось!\n\n":                                                0,
		"\nИспользование:  колд 'ледяное дыхание' <цель>\n\nСумка замерзает и лопается!\n\n":                     0,
		"\nХолод может разрушить фляги, колчаны и зелья.\nСумка замерзает и лопается!\n\nСм. также: КИСЛОТА\n\n": 0,
		"Ледяной грот.\nСумка замерзает и лопается!\nТихо.\nВыходы: юг.\n\n":                                     0,
		white + "Ледяной грот." + reset + "\nЧто-то замерзает и лопается!\nВыходы: юг.\n\n":                      0,
		"В окне вы увидели...\n\nГрот.\nЧто-то замерзает и лопается!\nВыходы: юг.\n\n":                           0,
	} {
		n := 0
		for _, e := range itemsOf(atWar, text+atWar).Snapshot().Events {
			if e.Item != "" {
				n++
			}
		}
		if n != want {
			t.Errorf("%q: %d, want %d", text, n, want)
		}
	}
}

func TestItemCheckNeedsAPeacefulList(t *testing.T) {
	const carried = "Вы несете с собой:\n     сумка (2)\n     лопата\n\n"
	for name, tc := range map[string]struct {
		texts []string
		open  bool
	}{
		"after the fight":  {[]string{calmAfter, carried + calmAfter}, false},
		"during the fight": {[]string{carried + atWar}, true},
		"end of fight":     {[]string{"Призрак нуменорца убит!\n\n" + calmAfter}, true},
		"not our answer":   {[]string{calmAfter, "\n" + carried + calmAfter}, true},
		"quote":            {[]string{calmAfter, "Гость говорит 'Вы несете с собой:'\n\n" + calmAfter}, true},
		"new loss after":   {[]string{calmAfter, carried + calmAfter, archive}, true},
		"loss in the list": {[]string{calmAfter, "Вы несете с собой:\n     сумка\n" + burst + "\n\n" + calmAfter}, true},
	} {
		q := itemsOf(append([]string{atWar, archive}, tc.texts...)...)
		if (q.ItemCheck() != nil) != tc.open {
			t.Errorf("%s: %+v", name, q.ItemCheck())
		}
	}
	q := itemsOf(atWar, archive, archive)
	before := q.ItemCheck()
	if err := q.Ack(q.Snapshot().Through); err != nil || q.ItemCheck() == nil || len(before.Lines) != 2 {
		t.Fatal(err, q.ItemCheck())
	}
}

// Text cut off by a private prompt or the end of the session still counts.
func TestBrokenItemsAtABoundary(t *testing.T) {
	q := itemsOf(atWar, "\n"+burst+"\n")
	if q.Snapshot().Through != 0 {
		t.Fatal("published before the prompt")
	}
	q.EndSession()
	if u := q.Snapshot(); u.Through != 1 || u.Events[0].Item != itemBurst {
		t.Fatalf("%+v", u)
	}
}
