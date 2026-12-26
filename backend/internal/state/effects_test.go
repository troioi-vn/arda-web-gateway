package state

import (
	"slices"
	"strings"
	"testing"
)

const (
	calmPrompt = "<188/188зд 100/100ма 75/140дв 176189оп 31мон 7ч> "
	weakList   = "Вы находитесь под действием эффектов:\nплавать           \nдоспех            \nслабость          \n"
	cleanList  = "Вы находитесь под действием эффектов:\nплавать           \nдоспех            \n"
	noList     = "Вы не находитесь под действием какой-либо магии.\n"
	weakTable  = "Вы находитесь под действием эффектов:\n|часов|раундов|\n|  36 |   844 | выносливость троллЯ изменЯет привлекательность на -1.\n|  30 |   718 | слабость           изменЯет силу на -2.\n"
	cleanTable = "Вы находитесь под действием эффектов:\n|часов|раундов|\n|  36 |   844 | выносливость троллЯ изменЯет привлекательность на -1.\n"
)

func kinds(q *Inbox) []string {
	var list []string
	for _, e := range q.events {
		for range e.Count {
			list = append(list, e.Kind)
		}
	}
	return list
}

func TestListedWeaknessChanges(t *testing.T) {
	const back = "К вам вернулась былаЯ сила.\n"
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"repeats":          {strings.Repeat(weakList+calmPrompt, 4), []string{"weakness"}},
		"cleared":          {weakList + calmPrompt + strings.Repeat(cleanList+calmPrompt, 3), []string{"weakness", "effect_cleared"}},
		"no effects":       {weakList + calmPrompt + noList + calmPrompt + noList + calmPrompt, []string{"weakness", "effect_cleared"}},
		"table":            {weakTable + calmPrompt + weakTable + calmPrompt + cleanTable + calmPrompt, []string{"weakness", "effect_cleared"}},
		"explicit end":     {weakList + calmPrompt + back + calmPrompt + cleanList + calmPrompt, []string{"weakness", "spell"}},
		"returns":          {weakList + calmPrompt + back + calmPrompt + weakList + calmPrompt, []string{"weakness", "spell", "weakness"}},
		"trailing blank":   {weakList + calmPrompt + cleanList + "\n" + calmPrompt, []string{"weakness", "effect_cleared"}},
		"never weak":       {cleanList + calmPrompt + noList + calmPrompt, nil},
		"heading only":     {weakList + calmPrompt + "Вы находитесь под действием эффектов:\n" + calmPrompt, []string{"weakness"}},
		"other command":    {weakList + calmPrompt + "Вы несете с собой:\nлампа\n" + calmPrompt, []string{"weakness"}},
		"interrupted page": {weakList + calmPrompt + "Вы находитесь под действием эффектов:\nплавать\nЛипа бьет вас.\n" + calmPrompt, []string{"weakness"}},
		"after blank":      {weakList + calmPrompt + cleanList + "\nЛипа бьет вас.\n" + calmPrompt, []string{"weakness"}},
		"chat in page":     {weakList + calmPrompt + "Вы находитесь под действием эффектов:\nплавать\nГость говорит вам 'слабость'\n" + calmPrompt, []string{"weakness", "tell"}},
		"quoted list":      {weakList + calmPrompt + "Гость говорит 'Вы не находитесь под действием какой-либо магии.'\n" + calmPrompt, []string{"weakness"}},
		"blind":            {weakList + calmPrompt + "Вы ослепли!\n" + calmPrompt + cleanList + calmPrompt + noList + calmPrompt, []string{"weakness", "blinded"}},
		"blind listed":     {weakList + calmPrompt + "Вы находитесь под действием эффектов:\nслепота\n" + calmPrompt, []string{"weakness"}},
		"unseen opponent":  {weakList + calmPrompt + cleanList + "<194/271зд 187/380ма 204/259дв 2252707оп Кто-то> ", []string{"weakness"}},
		"sight returns":    {weakList + calmPrompt + "Вы ослепли!\nВы прозрели.\n" + calmPrompt + cleanList + calmPrompt, []string{"weakness", "blinded", "sight_restored", "effect_cleared"}},
	} {
		t.Run(name, func(t *testing.T) {
			// Every split of the stream must produce the same events.
			for i := 0; i <= len(tc.text); i += 7 {
				p, q := NewParser(), &Inbox{}
				p.inbox = q
				p.Feed(tc.text[:i])
				p.Feed(tc.text[i:])
				if got := kinds(q); !slices.Equal(got, tc.want) {
					t.Fatalf("split %d: got %v, want %v", i, got, tc.want)
				}
			}
		})
	}
}

func TestWeaknessAfterAckAndBrokenPages(t *testing.T) {
	s := &Service{store: newMemoryStore()}
	q := &Inbox{}
	feed := func(id, text string, inbox *Inbox) {
		t.Helper()
		if err := s.Ingest(id, text, inbox); err != nil {
			t.Fatal(err)
		}
	}
	feed("a", weakList+calmPrompt, q)
	if err := q.Ack(1); err != nil {
		t.Fatal(err)
	}
	feed("a", weakList+calmPrompt, q)
	if q.Snapshot().Through != 0 {
		t.Fatal("acknowledged weakness returned")
	}
	// The manager calls EndBlock before each private chunk.
	feed("a", "Вы находитесь под действием эффектов:\nплавать\n", q)
	q.EndBlock()
	feed("a", "слабость\n", nil)
	feed("a", "доспех\n"+calmPrompt, q)
	// The socket closes halfway through a page.
	feed("a", "Вы находитесь под действием эффектов:\nплавать\n", q)
	q.EndSession()
	if q.Snapshot().Through != 0 {
		t.Fatal("a broken page cleared weakness")
	}
	next := &Inbox{}
	feed("b", cleanList+calmPrompt, next)
	if next.Snapshot().Through != 0 {
		t.Fatal("weakness crossed a session")
	}
	feed("b", weakList+calmPrompt+cleanList+calmPrompt, next)
	events := next.Snapshot().Events
	if len(events) != 2 || events[1].Kind != "effect_cleared" || events[1].Effect != "слабость" {
		t.Fatalf("%+v", events)
	}
}
