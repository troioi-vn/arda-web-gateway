package state

import (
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
