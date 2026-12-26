package state

import (
	"testing"
	"time"
)

func TestFightOutcome(t *testing.T) {
	enemy := func(name string) string {
		return "<147/271зд 77/380ма 200/259дв 1069854оп " + name + ":ранен> "
	}
	const (
		goose, bird = "Дикий гусь", "Быстрый поползень"
		gooseDead   = "Дикий гусь убит!\nВы получаете 9 очков опыта (90 за весь бой).\nДикий гусь падает МЕРТВЫМ.\n"
		birdDead    = "Быстрый поползень убит!\n"
		fled        = "Вы убегаете из битвы, потеряв 905 очков опыта.\n"
		compact     = ">147/271з 77/380м 200/259д 45$ (ночь) 1069854оп (стоя)>"
		wait        = "wait"
	)
	for name, tc := range map[string]struct {
		feed []string
		want string
	}{
		"no fight":               {[]string{calm}, ""},
		"active":                 {[]string{enemy(goose)}, phaseFighting},
		"active and blind":       {[]string{"<147/271зд 77/380ма 200/259дв 1069854оп Кто-то> "}, phaseFighting},
		"victory":                {[]string{enemy(goose), gooseDead + calm}, ""},
		"prompt omits adjective": {[]string{enemy("Гусь"), gooseDead + calm}, ""},
		"first of two dies":      {[]string{enemy(goose), enemy(bird), gooseDead + calm}, phaseUnclear},
		"fight goes on":          {[]string{enemy(goose), gooseDead + enemy(bird)}, phaseFighting},
		"both die":               {[]string{enemy(goose), gooseDead + enemy(bird), birdDead + calm}, ""},
		"unnamed second enemy":   {[]string{enemy(goose), "Ударом клюва быстрый поползень ранит вас!\n" + enemy(goose), gooseDead + calm}, phaseUnclear},
		"own enemy hits":         {[]string{enemy(goose), "Ударом клюва дикий гусь ранит вас!\nВы парировали выпад дикого гуся.\n" + enemy(goose), gooseDead + calm}, ""},
		"hit after the kill":     {[]string{enemy(goose), gooseDead + "Ударом клюва дикий гусь ранит вас!\n" + calm}, phaseUnclear},
		"scenery":                {[]string{enemy(goose), "Тепло и покой окутывают вас.\n" + gooseDead + calm}, ""},
		"no verdict":             {[]string{enemy(goose), "\n" + calm}, phaseUnclear},
		"somebody else dies":     {[]string{enemy(goose), "Серая крыса убита!\n" + calm}, phaseUnclear},
		"quoted verdict":         {[]string{enemy(goose), "Гость говорит 'Дикий гусь убит!'\n" + calm}, phaseUnclear},
		"late verdict":           {[]string{enemy(goose), "\n" + calm, "\n" + gooseDead + calm}, ""},
		"compact prompt":         {[]string{enemy(goose), gooseDead + compact}, phaseUnclear},
		"blind kill":             {[]string{enemy(goose), "Вы ослепли!\n" + gooseDead + calm}, phaseUnclear},
		"unseen enemy":           {[]string{"<147/271зд 77/380ма 200/259дв 1069854оп Кто-то> ", "Кто-то убит!\n" + calm}, phaseUnclear},
		"flight":                 {[]string{enemy(goose), fled + calm, "\n" + calm}, phaseFlight},
		"caught after flight":    {[]string{enemy(goose), fled + calm, enemy(goose)}, phaseFighting},
		"caught by one of two":   {[]string{enemy(goose), enemy(bird), fled + calm, enemy(goose), gooseDead + calm}, phaseUnclear},
		"kill after flight":      {[]string{enemy(goose), fled + calm, gooseDead + calm}, phaseFlight},
		"new fight after win":    {[]string{enemy(goose), gooseDead + calm, enemy(bird)}, phaseFighting},
		"old flight":             {[]string{enemy(goose), fled + calm, wait, enemy(bird), birdDead + calm}, ""},
		"advice leaves screen":   {[]string{enemy(goose), fled + calm, wait}, ""},
		"fight never expires":    {[]string{enemy(goose), wait}, phaseFighting},
		"own death":              {[]string{enemy(goose), "Чьи-то сильные руки волокут ваше безжизненное тело.\n" + calm}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, now := liveInbox()
			for _, text := range tc.feed {
				if text == wait {
					*now = now.Add(61 * time.Second)
					continue
				}
				*now = now.Add(2 * time.Second)
				p.Feed(text)
			}
			got := ""
			if r := q.RecallRisk(); r != nil {
				got = r.Phase
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q: %+v", got, tc.want, q.combat)
			}
		})
	}
	q, p, _ := liveInbox()
	p.Feed(enemy(goose))
	q.EndBlock()
	q.ForgetHidden()
	if r := q.RecallRisk(); r == nil || r.Phase != phaseUnclear {
		t.Fatal("hidden input can hide the end of a fight", r)
	}
}
