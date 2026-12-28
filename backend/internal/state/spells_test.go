package state

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSpellTimers(t *testing.T) {
	const (
		swim   = "Ваша плавучесть повысилась.\n"
		armour = "Брыльский лекарь произносит 'тасбиф'.\nВаше тело окружилось подобием магического доспеха.\n"
		sunk   = "Ваше тело отЯжелело...\n"
		both   = "Вы находитесь под действием эффектов:\nплавать           \nдоспех            \n"
		dry    = "Вы находитесь под действием эффектов:\nдоспех            \n"
	)
	const (
		stone    = "Вы находитесь под действием эффектов:\nзакаменеть        \n"
		stoneEnd = "Ваша кожа перестала быть твердой, как камень.\n"
	)
	type want struct {
		effect   string
		observed bool
		minutes  int64
		listed   int64 // -1 if never listed.
	}
	// Each step arrives ten minutes after the previous one, and the timers
	// are read five minutes after the last.
	for name, tc := range map[string]struct {
		steps []string
		want  []want
	}{
		"stone listed":        {[]string{stone, stone}, []want{{"закаменеть", false, 15, 5}}},
		"stone ended":         {[]string{stone, stoneEnd}, nil},
		"stone relisted":      {[]string{stone, stoneEnd, stone}, []want{{"закаменеть", false, 5, 5}}},
		"stone end missed":    {[]string{stone, dry}, []want{{"доспех", false, 5, 5}}},
		"stone broken list":   {[]string{stone, dry + "Липа бьет вас.\n"}, []want{{"доспех", false, 5, 5}, {"закаменеть", false, 15, 15}}},
		"stone quoted":        {[]string{"Гость говорит 'закаменеть'\nзакаменеть\n"}, nil},
		"stone death":         {[]string{stone, "Чьи-то сильные руки волокут ваше безжизненное тело.\n"}, nil},
		"nothing seen":        {[]string{"Роща.\n"}, nil},
		"observed start":      {[]string{swim}, []want{{"плавать", true, 5, -1}}},
		"both":                {[]string{armour, swim}, []want{{"доспех", true, 15, -1}, {"плавать", true, 5, -1}}},
		"list keeps start":    {[]string{swim, both, both}, []want{{"доспех", false, 15, 5}, {"плавать", true, 25, 5}}},
		"unknown start":       {[]string{both, both}, []want{{"доспех", false, 15, 5}, {"плавать", false, 15, 5}}},
		"start after unknown": {[]string{both, sunk + swim}, []want{{"доспех", false, 15, 15}, {"плавать", true, 5, -1}}},
		"recast":              {[]string{swim, swim}, []want{{"плавать", true, 5, -1}}},
		"failed cast":         {[]string{swim, "Не удалось.\n", "Вы не смогли сконцентрироваться.\n"}, []want{{"плавать", true, 25, -1}}},
		"ended":               {[]string{swim, sunk}, nil},
		"end missed":          {[]string{swim + armour, dry}, []want{{"доспех", true, 15, 5}}},
		"no effects":          {[]string{swim, noList}, nil},
		"broken list":         {[]string{swim, dry + "Липа бьет вас.\n"}, []want{{"доспех", false, 5, 5}, {"плавать", true, 15, -1}}},
		"blind list":          {[]string{swim, "Вы ослепли!\n", dry}, []want{{"доспех", false, 5, 5}, {"плавать", true, 25, -1}}},
		"someone else":        {[]string{"Тело Гостя окружилось подобием магического доспеха.\n", "Гость говорит 'Ваша плавучесть повысилась.'\n"}, nil},
		"death":               {[]string{swim, "Чьи-то сильные руки волокут ваше безжизненное тело.\n"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			clock := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
			p, q := NewParser(), &Inbox{clock: func() time.Time { return clock }}
			p.inbox = q
			for i, step := range tc.steps {
				if i > 0 {
					clock = clock.Add(10 * time.Minute)
				}
				p.Feed(step + calmPrompt)
			}
			clock = clock.Add(5 * time.Minute)
			got := q.Spells()
			if len(got) != len(tc.want) {
				t.Fatalf("%+v", got)
			}
			for i, w := range tc.want {
				g := got[i]
				listed := int64(-1)
				if g.ListedSeconds != nil {
					listed = *g.ListedSeconds / 60
				}
				if g.Effect != w.effect || g.StartObserved != w.observed || g.ElapsedSeconds != w.minutes*60 || listed != w.listed {
					t.Errorf("got %+v listed %d, want %+v", g, listed, w)
				}
			}
			q.ForgetSpells()
			if (&Inbox{}).Spells() != nil || q.Spells() != nil {
				t.Fatal("timers survived")
			}
		})
	}
}

// The four rows and the cast line are from play. The ending is synthetic:
// none has been observed, so only a catalog row could supply it.
func TestBreathFromTableOnly(t *testing.T) {
	const (
		head  = effectsHeading + "\n|часов|раундов|\n"
		three = "|   8 |   206 | плавать                повышает вашу плавучесть.\n" +
			"|   4 |   115 | закаменеть             понижает класс доспехов на 40.\n" +
			"|   4 |   114 | доспех                 понижает класс доспехов на 20.\n"
		row   = "|  22 |   533 | подводное дыхание      позволЯет вам дышать под водой.\n"
		gills = "На вашей шее выросли жабры.\n"
		xp    = "Вы стали опытнее в заклинании 'подводное дыхание' (+720 опыта).\n"
	)
	names := func(q *Inbox) (list []string) {
		for _, s := range q.Spells() {
			list = append(list, s.Effect)
		}
		return
	}
	all := []string{"доспех", "плавать", "закаменеть", "подводное дыхание"}
	page := head + three + row
	for split := range len(page) {
		q, p, now := liveInbox()
		p.Feed(gills + clockPrompt(10))
		if len(q.Spells()) != 0 || len(kinds(q)) != 0 {
			t.Fatal("the cast line alone started a timer", q.Spells())
		}
		p.Feed(page[:split])
		p.Feed(page[split:] + clockPrompt(10))
		*now = now.Add(3 * time.Minute)
		p.Feed(gills + clockPrompt(12)) // A recast without a table keeps the lower estimate.
		s := q.Spells()
		if !slices.Equal(names(q), all) || s[3].StartObserved || *s[3].HoursLeft != (SpellHours{Min: 19, Max: 21, Listed: 22, Passed: 2}) ||
			s[1].HoursLeft.Listed != 8 || s[2].HoursLeft.Listed != 4 || s[0].HoursLeft.Listed != 4 {
			t.Fatal(split, s)
		}
		p.Feed(strings.Replace(page, "22 |   533", "24 |   574", 1) + clockPrompt(12))
		if h := q.Spells()[3].HoursLeft; h.Listed != 24 || h.Passed != 0 {
			t.Fatal(split, h)
		}
		p.Feed(head + three + "Волк рычит.\n" + clockPrompt(12)) // Interrupted: proves nothing.
		if !slices.Equal(names(q), all) {
			t.Fatal(split, names(q))
		}
		p.Feed(head + three + clockPrompt(12))
		if !slices.Equal(names(q), all[:3]) || len(kinds(q)) != 0 {
			t.Fatal(split, names(q), kinds(q))
		}
	}
	// Reported renewal with 20 hours left. Only the new table replaces the
	// reading. Until then its age keeps growing.
	q, p, now := liveInbox()
	p.Feed(head + strings.Replace(row, "22 |   533", "20 |   480", 1) + clockPrompt(10))
	for _, text := range []string{xp, gills + xp} {
		*now = now.Add(20 * time.Second)
		p.Feed(text + clockPrompt(10))
	}
	if s := q.Spells(); len(s) != 1 || s[0].HoursLeft.Listed != 20 || *s[0].ListedSeconds != 40 {
		t.Fatal(s)
	}
	p.Feed(head + strings.Replace(row, "22 |   533", "24 |   574", 1) + clockPrompt(10))
	if s := q.Spells(); *s[0].HoursLeft != (SpellHours{Min: 23, Max: 25, Listed: 24}) || *s[0].ListedSeconds != 0 || len(kinds(q)) != 0 {
		t.Fatal(s, kinds(q))
	}
	for _, text := range []string{
		xp, row, "Гость говорит '" + strings.TrimSpace(row) + "'\n", head + "Гость говорит '" + strings.TrimSpace(row) + "'\n",
		head + "|  22 |   533 | водное дыхание         позволяет вам дышать под водой.\n",
		head + "|  22 |   533 | подводное дыхание не позволяет вам дышать под водой.\n", head + "|  22 |   533 | подводное ды\n",
	} {
		q, p, _ := liveInbox()
		p.Feed(text + clockPrompt(10))
		if len(q.Spells()) != 0 {
			t.Fatal(text, q.Spells())
		}
	}
	set := extended(t, "notice|подводное дыхание|Жабры на вашей шее сморщились и отвалились.|fixture")
	if err := CheckCatalog(set); err != nil {
		t.Fatal(err)
	}
	s, q := &Service{store: newMemoryStore()}, &Inbox{}
	if err := s.IngestWithCatalog("a", page+clockPrompt(10)+"Жабры на вашей шее сморщились и отвалились.\n"+clockPrompt(10)+head+three+clockPrompt(10), q, set); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(q), all[:3]) || !slices.Equal(kinds(q), []string{"effect_expired"}) {
		t.Fatal(names(q), kinds(q))
	}
}
