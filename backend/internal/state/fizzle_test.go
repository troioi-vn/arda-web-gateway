package state

import (
	"strings"
	"testing"
)

func TestFizzleBesideExpiredSpell(t *testing.T) {
	const (
		fizzlePrompt = "<421/461зд 403/489ма 358/358дв 2541423оп 1705мон 10ч> "
		cough        = "Вы закашлЯлись на середине фразы, заклинание сорвано...\n"
		sunk         = "Ваше тело отЯжелело...\n"
		armour       = "Магический доспех, окружавший ваше тело, исчез.\n"
		breath       = "У вас кончилсЯ воздух в легких, и вы с шумом перевели дыхание. Попробуйте еще раз.\n"
		oldBreath    = "У вас кончилсЯ в легких воздух, и вы с шумом перевели дыхание. Попробуйте еще раз.\n"
	)
	for name, tc := range map[string]struct {
		text   string
		failed bool
	}{
		"alone":              {cough, true},
		"expired after":      {cough + sunk, true},
		"two expired after":  {cough + sunk + armour, true},
		"blank between":      {cough + "\n" + sunk, true},
		"known failure":      {"Вы не смогли сконцентрироватьсЯ.\n" + sunk, true},
		"breath":             {breath, true},
		"breath in old logs": {oldBreath, true},
		"breath and expired": {breath + sunk, true},
		"breath wrapped":     {strings.Replace(breath, "еще раз", "еще\nраз", 1), false},
		"breath quoted":      {"Гость говорит '" + strings.TrimSpace(breath) + "'\n", false},
		"breath twice":       {breath + breath, false},
		"breath and speech":  {breath + "Гость говорит 'Привет.'\n", false},
		"expired before":     {sunk + cough, false},
		"expired alone":      {sunk, false},
		"after a blank line": {"\n" + cough, false},
		"speech":             {"Гость говорит '" + strings.TrimSpace(cough) + "'\n", false},
		"own speech":         {"Вы говорите '" + strings.TrimSpace(cough) + "'\n", false},
		"somebody else":      {"Гость закашлЯлсЯ на середине фразы, заклинание сорвано...\n", false},
		"cut short":          {"Вы закашлЯлись на середине фразы, заклинание сорвано\n", false},
		"longer":             {strings.TrimSpace(cough) + " Ура!\n", false},
		"speech after":       {cough + "Гость говорит 'Привет.'\n", false},
		"quoted end after":   {cough + "Гость говорит 'Ваше тело отЯжелело...'\n", false},
		"arrival after":      {cough + "Гость пришел с юга.\n", false},
		"mixed after":        {cough + sunk + "Гость пришел с юга.\n", false},
		"started after":      {cough + "Ваша плавучесть повысилась.\n", false},
		"failed twice":       {cough + cough, false},
		"room after":         {cough + sunk + "Двор.\nОписание.\nВыходы: север.\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			text := tc.text + "\n" + fizzlePrompt
			for cut := range len(text) + 1 {
				p, q := NewParser(), &Inbox{}
				p.inbox = q
				p.Feed(fizzlePrompt)
				events := p.Feed(text[:cut]).Events
				events = append(events, p.Feed(text[cut:]).Events...)
				last := events[len(events)-1]
				failed := last.Kind == Prompted && last.Reply && last.SpellFailure != "" && last.Confirmation == NoConfirmation && !last.RoomShown
				if failed != tc.failed {
					t.Fatalf("cut %d: %+v", cut, last)
				}
			}
		})
	}
}
