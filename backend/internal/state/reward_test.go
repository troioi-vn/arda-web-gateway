package state

import (
	"slices"
	"testing"
)

func TestRewardOwner(t *testing.T) {
	const (
		weReport   = "Вы сообщили Маслютику о выполненном задании.\n"
		report     = "Другой сообщил Маслютику о выполненном задании.\n"
		item       = "Другой отдал Маслютику золотой шар.\n"
		thanksUs   = "Маслютик говорит 'Спасибо за прекрасную работу, ЯрЯ!'\n"
		thanksThem = "Маслютик говорит 'Спасибо за прекрасную работу, Другой!'\n"
		thanksNone = "Маслютик говорит 'Спасибо за прекрасную работу, Кто-то!'\n"
		ours       = "Маслютик говорит 'В награду Я даю вам 18 QP и 136 монет.'"
		theirs     = "Маслютик говорит 'В награду Я даю вам 12 QP и 94 монеты.'"
		quoted     = "Гость говорит 'Маслютик говорит 'Спасибо за прекрасную работу, ЯрЯ!''\n"
	)
	calm := "\n" + clockPrompt(14)
	foreign := "\n" + report + item + thanksThem + theirs + "\n"
	own := weReport + thanksUs + ours + "\n"
	unsure := func(line string) string { return unknownPayee + line }
	for name, tc := range map[string]struct {
		text     string
		want     []string // With the configured name яря.
		nameless []string // Without one.
	}{
		"own":                      {own, []string{ours}, []string{ours}},
		"foreign":                  {foreign, nil, nil},
		"foreign, old spelling":    {"Другой сообщила Маслютику о выполненом задании.\n" + thanksThem + theirs + "\n", nil, nil},
		"foreign, then own":        {foreign + own, []string{ours}, []string{ours}},
		"own, then foreign":        {own + foreign, []string{ours}, []string{ours}},
		"across a prompt":          {weReport + thanksUs + calm + ours + "\n", []string{unsure(ours)}, []string{unsure(ours)}},
		"foreign across a prompt":  {report + thanksThem + calm + theirs + "\n", []string{unsure(theirs)}, []string{unsure(theirs)}},
		"no context":               {ours + "\n", []string{unsure(ours)}, []string{unsure(ours)}},
		"only our thanks":          {thanksUs + ours + "\n", []string{ours}, []string{unsure(ours)}},
		"only their thanks":        {thanksThem + theirs + "\n", nil, []string{unsure(theirs)}},
		"only our report":          {weReport + ours + "\n", []string{ours}, []string{ours}},
		"only their report":        {report + theirs + "\n", []string{unsure(theirs)}, []string{unsure(theirs)}},
		"we are unseen":            {weReport + thanksNone + ours + "\n", []string{ours}, []string{ours}},
		"nobody is seen":           {"Кто-то сообщил Маслютику о выполненном задании.\n" + thanksNone + theirs + "\n", []string{unsure(theirs)}, []string{unsure(theirs)}},
		"our report, their thanks": {weReport + thanksThem + theirs + "\n", []string{unsure(theirs)}, []string{theirs}},
		"their report, our thanks": {report + thanksUs + ours + "\n", []string{unsure(ours)}, []string{unsure(ours)}},
		"second reward":            {own + theirs + "\n", []string{ours, unsure(theirs)}, []string{ours, unsure(theirs)}},
		"a line in between":        {weReport + thanksUs + "Светает.\n" + ours + "\n", []string{unsure(ours)}, []string{unsure(ours)}},
		"quoted thanks":            {quoted + ours + "\n", []string{unsure(ours)}, []string{unsure(ours)}},
		"quoted after theirs":      {report + thanksThem + quoted + theirs + "\n", []string{unsure(theirs)}, []string{unsure(theirs)}},
		"quoted reward":            {weReport + thanksUs + "Гость говорит '" + ours + "'\n", nil, nil},
		"similar name":             {"Маслютик говорит 'Спасибо за прекрасную работу, ЯрЯн!'\n" + theirs + "\n", nil, []string{unsure(theirs)}},
	} {
		for me, want := range map[string][]string{"яря": tc.want, "": tc.nameless} {
			runes := []rune(tc.text)
			for cut := 0; cut <= len(runes); cut += 7 {
				q, p, _ := liveInbox()
				q.CharacterName = me
				p.Feed(clockPrompt(14))
				p.Feed(string(runes[:cut]))
				p.Feed(string(runes[cut:]) + calm)
				var got []string
				for _, e := range q.Snapshot().Events {
					if e.Kind != "quest" {
						t.Fatalf("%s: %+v", name, e)
					}
					got = append(got, e.Text)
				}
				if !slices.Equal(got, want) {
					t.Fatalf("%s, name %q, cut %d: %q", name, me, cut, got)
				}
			}
		}
	}
}

func TestForeignRewardKeepsTheOffer(t *testing.T) {
	q, p, _ := liveInbox()
	q.CharacterName = "Яря"
	p.Feed("Вы попросили у Маслютика дать вам задание.\nМаслютик говорит 'Ищите волка в месте под названием Поле.'\n" +
		"Другой сообщил Маслютику о выполненном задании.\nМаслютик говорит 'Спасибо за прекрасную работу, Другой!'\nМаслютик говорит 'В награду Я даю вам 12 QP и 94 монеты.'\n" +
		"Маслютик говорит 'У вас есть 20 минут на выполнение задания, потом будет поздно.'\n\n" + clockPrompt(14))
	events := q.Snapshot().Events
	if len(events) != 1 || events[0].Kind != "quest" || events[0].Text != "Маслютик говорит 'Ищите волка в месте под названием Поле.' | Маслютик говорит 'У вас есть 20 минут на выполнение задания, потом будет поздно.'" {
		t.Fatalf("%+v", events)
	}
}
