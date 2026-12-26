package state

import (
	"strings"
	"testing"
)

func TestHazardLines(t *testing.T) {
	for kind, lines := range map[string][]string{
		"effect_expired": {"Магический доспех, окружавший ваше тело, исчез.", "Ваше тело отЯжелело..."},
		"blinded":        {"Вы ослепли!", "Ваши глаза ничего не видЯт!", "Черная ольха ослепила вас!", "Гость ослепил вас!", "Лихо ослепило вас!", "Лихо ослепило вас своим заклЯтьем.", "Вас ослепило!"},
		"sight_restored": {"Вы излечились от слепоты.", "Вы прозрели."},
		"disarmed":       {"Липа выбила оружие у вас из рук!", "Черный пудинг выбил оружие у вас из рук!", "Лихо выбило оружие у вас из рук!", "Кто-то выбил оружие у вас из рук!"},
		"in_water":       {"Вы теряете силы в борьбе с волнами!", "Вы плюхнулись в воду и поплыли рядом со своим верховым животным."},
		"swimming":       {"Вы поплыли на юг.", "Вы поплыли на северо-восток."},
		"fled":           {"Вы убегаете из битвы, потеряв 55 очков опыта.", "Вы убегаете из битвы, потеряв 21 очко опыта!", "Вы убежали из битвы, потеряв 2 очка опыта."},
		"": {"Лихо ослепило Гостя своим заклЯтьем.", "Черная ольха ослепила Гостя!", "Вы ослепили Черную ольху!", "Гость говорит 'Черная ольха ослепила вас!'", "«Черная ольха ослепила вас!»",
			"Черная ольха ослепила вас! (цитата)", "Черная ольха ослепила вас?", "Черная ольха чуть не ослепила вас!", "Черная ольха почти ослепила вас!", "Черная ольха пытается ослепить вас!", "Черная ольха ослепила вас и убежала.",
			"Липа выбила оружие из рук у Гостя!", "Вы выбили оружие из рук Липы!", "Лихо попыталось выбить ваше оружие, но вы крепко держите его в руках.",
			"Гость говорит 'Липа выбила оружие у вас из рук!'", "«Липа выбила оружие у вас из рук!»", "Липа выбила оружие у вас из рук! (цитата)", "Липа выбила оружие у вас из рук и подняла его.",
			"Вы поплыли на помощь.", "Вы поплыли на север за лодкой.", "Гость говорит 'Вы поплыли на юг.'", "Вы теряете силы в борьбе с волнами! (цитата)", "Гость говорит 'Вы убегаете из битвы, потеряв 55 очков опыта.'", "Вы убегаете из битвы, потеряв кошелек."},
	} {
		for _, line := range lines {
			for i := 0; i <= len(line); i++ {
				p := NewParser()
				q := &Inbox{OutputCursor: 11}
				p.inbox = q
				p.Feed("\x1b[31m" + line[:i])
				q.OutputCursor++
				p.Feed(line[i:] + "\x1b[0m\n")
				if kind == "" {
					if len(q.Hazards()) != 0 || len(q.events) != 0 {
						t.Fatal(line)
					}
					continue
				}
				if len(q.events) != 1 || q.events[0].Kind != kind || q.events[0].Text != line || q.Hazards()[0].Cursor != 12 {
					t.Fatalf("%d: %q %+v", i, line, q.events)
				}
			}
		}
	}
}

func TestPublicHazardBoundaries(t *testing.T) {
	s := &Service{store: newMemoryStore()}
	q := &Inbox{OutputCursor: 2}
	feed := func(chunk string, inbox *Inbox) {
		t.Helper()
		if err := s.Ingest("test", chunk, inbox); err != nil {
			t.Fatal(err)
		}
	}
	feed("Вы ослепли!\nВы излечились от слепоты.\nВаше тело отЯже", nil)
	feed("лело...\n", q)
	feed("Вы поплыли на юг.\nВы теряете силы ", nil)
	feed("в борьбе с волнами!\n", q)
	if len(q.Hazards()) != 0 || q.Snapshot().Through != 0 {
		t.Fatal("private hazard")
	}
	feed("Вы поплыли на юг.\n", q)
	snap := q.Hazards()
	q.OutputCursor++
	feed("Вы поплыли на север.\n"+strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 24), q)
	if len(q.Hazards()) != 1 || q.Hazards()[0].Cursor != 3 || q.Snapshot().Dropped < 2 || snap[0].Cursor != 2 {
		t.Fatal("overwritten or lost observation")
	}
}

func TestArmourExpirationBoundaries(t *testing.T) {
	const line = "Магический доспех, окружавший ваше тело, исчез."
	for _, other := range []string{
		"Странник говорит вам ' " + line + "'", "Гость говорит '" + line + "'", "«" + line + "»",
		line + " (цитата)", "Магический доспех исчез.", "Магический доспех, окружавший его тело, исчез.",
		"Магический доспех,\nокружавший ваше тело, исчез.", "Магический доспех, окружавший ваше тело, исчезает.",
		"Светящаяся аура вокруг вашего тела исчезла.", "Вы находитесь под действием эффектов:\nдоспех",
	} {
		p := NewParser()
		q := &Inbox{}
		p.inbox = q
		p.Feed(other + "\n")
		if len(q.Hazards()) != 0 {
			t.Fatal(other)
		}
		if strings.HasPrefix(other, "Странник") && (len(q.events) != 1 || q.events[0].Kind != "tell") {
			t.Fatal(q.events)
		}
	}
	s := &Service{store: newMemoryStore()}
	q := &Inbox{}
	for _, part := range []struct {
		id, text string
		inbox    *Inbox
	}{
		{"a", line + "\nМагический доспех, ", nil},
		{"a", "окружавший ваше тело, исчез.\nМагический доспех, ", q},
		{"b", "окружавший ваше тело, исчез.\n", q},
	} {
		if err := s.Ingest(part.id, part.text, part.inbox); err != nil {
			t.Fatal(err)
		}
	}
	if q.Snapshot().Through != 0 || len(q.Hazards()) != 0 {
		t.Fatal("crossed a private or session boundary")
	}
}
