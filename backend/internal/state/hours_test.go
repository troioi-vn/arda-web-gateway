package state

import (
	"fmt"
	"testing"
	"time"
)

func clockPrompt(hour int) string {
	return fmt.Sprintf("<308/308зд 405/405ма 265/265дв 2682299оп 5713мон %dч> ", hour)
}

func table(hours int, name string) string {
	return fmt.Sprintf("Вы находитесь под действием эффектов:\n|часов|раундов|\n|  %d |   %d | %s                повышает вашу плавучесть.\n", hours, hours*24, name)
}

func TestSpellHoursLeft(t *testing.T) {
	const (
		swim  = "Ваша плавучесть повысилась.\n"
		fight = "<308/308зд 405/405ма 265/265дв 2682299оп Снага:ранен> "
	)
	type step struct {
		after time.Duration
		text  string
	}
	m := time.Minute
	for name, tc := range map[string]struct {
		steps    []step
		wait     time.Duration
		min, max int64
		low      bool
		unknown  string
	}{
		"cast alone":     {[]step{{0, swim + clockPrompt(3)}, {m, clockPrompt(4)}}, 0, 0, 0, false, "not_listed"},
		"long since":     {[]step{{0, swim + clockPrompt(3)}, {19 * m, clockPrompt(4)}, {19 * m, clockPrompt(5)}}, 0, 0, 0, false, "not_listed"},
		"just listed":    {[]step{{0, table(21, "плавать") + clockPrompt(0)}}, 0, 20, 22, false, ""},
		"seen in play":   {[]step{{0, table(21, "плавать") + clockPrompt(0)}, {9 * m, clockPrompt(7)}, {13 * m, clockPrompt(18)}}, 0, 2, 4, true, ""},
		"past midnight":  {[]step{{0, table(9, "плавать") + clockPrompt(22)}, {5 * m, clockPrompt(2)}}, 0, 4, 6, false, ""},
		"overdue":        {[]step{{0, table(2, "плавать") + clockPrompt(1)}, {5 * m, clockPrompt(5)}}, 0, 0, 1, true, ""},
		"listed again":   {[]step{{0, table(5, "плавать") + clockPrompt(1)}, {2 * m, table(4, "плавать") + clockPrompt(3)}, {m, clockPrompt(4)}}, 0, 2, 4, true, ""},
		"recast":         {[]step{{0, table(5, "плавать") + clockPrompt(1)}, {m, swim + clockPrompt(2)}}, 0, 0, 0, false, "not_listed"},
		"failed cast":    {[]step{{0, table(9, "плавать") + clockPrompt(1)}, {m, "Не удалось.\n" + clockPrompt(2)}}, 0, 7, 9, false, ""},
		"no hour at all": {[]step{{0, table(9, "плавать") + fight}, {m, clockPrompt(2)}}, 0, 0, 0, false, "no_clock"},
		"short fight":    {[]step{{0, table(9, "плавать") + clockPrompt(1)}, {m, fight}}, 0, 8, 10, false, ""},
		"long fight":     {[]step{{0, table(9, "плавать") + clockPrompt(1)}, {m, fight}, {m, fight}}, 0, 0, 0, false, "outdated"},
		"fight is over":  {[]step{{0, table(9, "плавать") + clockPrompt(1)}, {2 * m, fight}, {m, clockPrompt(4)}}, 0, 5, 7, false, ""},
		"silence":        {[]step{{0, table(9, "плавать") + clockPrompt(1)}}, 2 * m, 0, 0, false, "outdated"},
		"day lost":       {[]step{{0, table(30, "плавать") + clockPrompt(1)}, {31 * m, clockPrompt(3)}}, 0, 0, 0, false, "outdated"},
		"broken table":   {[]step{{0, table(9, "плавать") + "Липа бьет вас.\n" + clockPrompt(1)}}, 0, 0, 0, false, "not_listed"},
		"quote":          {[]step{{0, swim + clockPrompt(1)}, {0, "Гость говорит '|  9 |   200 | плавать'\n" + clockPrompt(1)}}, 0, 0, 0, false, "not_listed"},
		"no numbers":     {[]step{{0, "Вы находитесь под действием эффектов:\nплавать           \n" + clockPrompt(1)}}, 0, 0, 0, false, "not_listed"},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, now := liveInbox()
			for _, s := range tc.steps {
				*now = now.Add(s.after)
				p.Feed(s.text)
			}
			*now = now.Add(tc.wait)
			list := q.Spells()
			if len(list) != 1 {
				t.Fatalf("%+v", list)
			}
			got := list[0]
			if got.HoursUnknown != tc.unknown || (got.HoursLeft == nil) != (tc.unknown != "") {
				t.Fatalf("%+v %+v", got, got.HoursLeft)
			}
			if h := got.HoursLeft; h != nil && (h.Min != tc.min || h.Max != tc.max || h.Low != tc.low) {
				t.Fatalf("%+v", h)
			}
		})
	}
	// The live table pads names to 22 characters. A copied row can lose that.
	const stoneEnd = "Ваша кожа перестала быть твердой, как камень.\n"
	for _, row := range []string{
		"|  19 |   457 | закаменеть             понижает класс доспехов на 40.\n",
		"| 19 | 457 | закаменеть понижает класс доспехов на 40.\n",
		"|  19 |   457 | закаменеть         изменЯет армор класс на -40.\n",
	} {
		page := effectsHeading + "\n|часов|раундов|\n|   8 |   200 | доспех                 понижает класс доспехов на 20.\n" + row
		for split := range len(page) {
			q, p, now := liveInbox()
			p.Feed(page[:split])
			p.Feed(page[split:] + clockPrompt(21))
			*now = now.Add(time.Minute)
			p.Feed(clockPrompt(22))
			s := q.Spells()
			if len(s) != 2 || s[0].HoursLeft == nil || s[0].HoursLeft.Listed != 8 || s[1].Effect != "закаменеть" || s[1].StartObserved ||
				s[1].HoursLeft == nil || *s[1].HoursLeft != (SpellHours{Min: 17, Max: 19, Listed: 19, Passed: 1}) {
				t.Fatal(split, row, s)
			}
			p.Feed(stoneEnd + clockPrompt(22) + cleanList + clockPrompt(22))
			if s := q.Spells(); len(s) != 2 || s[1].Effect != "плавать" || len(kinds(q)) != 1 || kinds(q)[0] != "effect_expired" {
				t.Fatal(split, s, kinds(q))
			}
		}
	}
	// Expiry removes the estimate together with the timer.
	q, p, _ := liveInbox()
	p.Feed(table(1, "плавать") + clockPrompt(1) + "\nВаше тело отЯжелело...\n" + clockPrompt(2))
	if s := q.Spells(); len(s) != 0 {
		t.Fatal(s)
	}
}
