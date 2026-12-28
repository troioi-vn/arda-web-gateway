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

// Synthetic hours/rounds layout using the reported description. The spell
// name, duration and presence in an item description are insufficient.
func TestExplicitVulnerability(t *testing.T) {
	const heading = "Вы находитесь под действием эффектов:\n|часов|раундов|\n"
	const row = "|  45 |  1080 | проклЯтье меча     дает уЯзвимость к рубЯщему оружию.\n"
	table := heading + row + calmPrompt
	for _, unrelated := range []string{
		row, "Гость говорит вам '" + strings.TrimSpace(row) + "'\n",
		heading + "проклятье меча\n", heading + "| 45 | 800 | проклятье меча изменяет силу на -2.\n",
		heading + "| 45 | 800 | проклятье меча не дает уязвимость к огню.\n",
		heading + "| 45 | 800 | проклятье меча     дает защиту от рубящего оружия.\n",
		heading + "| 45 | 800 | проклятье меча     дает уязвимость к\n",
		heading + "\n" + row, heading + "Гость говорит '" + strings.TrimSpace(row) + "'\n",
	} {
		p, q := NewParser(), &Inbox{}
		p.inbox = q
		p.Feed(unrelated + calmPrompt)
		if slices.Contains(kinds(q), "vulnerability") {
			t.Fatal(unrelated)
		}
	}
	for split := 0; split <= len(table); split++ {
		p, q := NewParser(), &Inbox{}
		p.inbox = q
		p.Feed(table[:split])
		p.Feed(table[split:])
		if got := q.Snapshot(); len(got.Events) != 1 || got.Events[0].Kind != "vulnerability" || got.Events[0].Text != strings.TrimSpace(row) {
			t.Fatal(split, got)
		}
		if err := q.Ack(1); err != nil {
			t.Fatal(err)
		}
		p.Feed(strings.Replace(table, "45", "44", 1))
		p.Feed(heading + "проклЯтье меча\n" + calmPrompt + table)
		p.Feed(cleanTable + "Волк рычит.\n" + calmPrompt + table)
		p.Feed(heading + "слепота\n" + calmPrompt + table)
		if got := q.Snapshot(); got.Through != 0 {
			t.Fatal("duplicate", split, got)
		}
		p.Feed(cleanList + calmPrompt + table + table)
		p.Feed(heading + "|  11 | 50 | туман даёт уязвимость к огню.\n" + calmPrompt)
		if !slices.Equal(kinds(q), []string{"vulnerability", "vulnerability"}) {
			t.Fatal(split, q.events)
		}
	}
}

func TestRecoveryEvidence(t *testing.T) {
	const table = "Вы находитесь под действием эффектов:\n|часов|раундов|\n|  45 |  1069 | проклятье меча         дает уязвимость к рубящему оружию.\n"
	const end = "Вы больше не боитесь мечей и топоров."
	const wasted = "Вы потратили заклинание впустую."
	const strength = "К вам вернулась былая сила."
	sample := table + calmPrompt + wasted + "\nГость говорит '" + end + "'\n" + calmPrompt + table + calmPrompt +
		end + "\n" + calmPrompt + table + calmPrompt + weakList + calmPrompt + strength + "\n" + calmPrompt + cleanList + calmPrompt
	for i := 0; i < len(sample); i += 7 {
		q, p, _ := liveInbox()
		p.Feed(sample[:i])
		p.Feed(sample[i:])
		u := q.Snapshot()
		if !slices.Equal(kinds(q), []string{"vulnerability", "effect_cleared", "vulnerability", "weakness", "spell"}) ||
			u.Events[1].Effect != swordCurse || u.Events[1].Text != end || u.Events[4].Effect != "слабость" || len(q.Hazards()) != 0 {
			t.Fatalf("split %d: %+v", i, u)
		}
	}
}

const weakCast = "Старый лох ослабил вас своими чарами."

func TestDirectWeakness(t *testing.T) {
	const row = "|  46 |  1089 | слабость           изменяет силу на -2."
	const table = effectsHeading + "\n|часов|раундов|\n" + row + "\n" + calmPrompt
	for split := 0; split <= len(weakCast); split++ {
		q, p, _ := liveInbox()
		p.Feed(weakCast[:split])
		p.Feed(weakCast[split:])
		if q.Snapshot().Through != 0 {
			t.Fatal("unterminated line produced an alert")
		}
		p.Feed("\n")
		u := q.Snapshot()
		if u.Through != 1 || len(u.Events) != 1 || u.Events[0].Kind != "weakness" || u.Events[0].Text != weakCast {
			t.Fatalf("split %d: %+v", split, u)
		}
		if err := q.Ack(u.Through); err != nil {
			t.Fatal(err)
		}
		p.Feed(calmPrompt + table + weakTable + weakList + calmPrompt + weakCast + "\n" + calmPrompt)
		if q.Snapshot().Through != 0 {
			t.Fatal("ack, changed hours or repeated cast rearmed weakness")
		}
	}
	q, p, _ := liveInbox()
	p.Feed(table + weakCast + "\n" + calmPrompt)
	if u := q.Snapshot(); u.Through != 1 || len(u.Events) != 1 || u.Events[0].Text != row {
		t.Fatal(u)
	}
}

func TestDirectWeaknessRecovery(t *testing.T) {
	const cast = weakCast + "\n" + calmPrompt
	for name, tc := range map[string]struct {
		between string
		want    []string
	}{
		"explicit":         {"К вам вернулась былая сила.\n" + calmPrompt + cleanTable + calmPrompt, []string{"weakness", "spell", "weakness"}},
		"list":             {cleanTable + calmPrompt + noList + calmPrompt, []string{"weakness", "effect_cleared", "weakness"}},
		"empty":            {noList + calmPrompt, []string{"weakness", "effect_cleared", "weakness"}},
		"heading":          {effectsHeading + "\n|часов|раундов|\n" + calmPrompt, []string{"weakness"}},
		"interrupted":      {cleanTable + "Волк рычит.\n" + calmPrompt, []string{"weakness"}},
		"cast during list": {cleanTable + cast, []string{"weakness"}},
		"blind":            {"Вы ослепли!\n" + calmPrompt + cleanTable + calmPrompt, []string{"weakness", "blinded"}},
		"blind listed":     {cleanList + "слепота\n" + calmPrompt, []string{"weakness"}},
		"unseen":           {cleanList + "<188/188зд 100/100ма 75/140дв 176189оп Кто-то> ", []string{"weakness"}},
		"quoted end":       {"Гость говорит 'К вам вернулась былая сила.'\n" + calmPrompt, []string{"weakness"}},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, _ := liveInbox()
			p.Feed(cast + tc.between + cast)
			if got := kinds(q); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if len(tc.want) == 3 && q.events[1].Effect != "слабость" {
				t.Fatal(q.events)
			}
		})
	}
}

func TestDirectWeaknessBoundaries(t *testing.T) {
	for _, line := range []string{
		"Гость говорит '" + weakCast + "'", "Гость говорит вам '" + weakCast + "'",
		"Гость сказал «" + weakCast + "»", "*: " + weakCast, "Старый лох ослабил гостя своими чарами.",
		"Не ослабил вас своими чарами.", "Старый лох не ослабил вас своими чарами.", "Старый лох ослабил вас своими чарами. Шутка.",
		"Старый лох ослабил вас.", "слабость", "Старый лох ослабил вас своими чарами?",
	} {
		q, p, _ := liveInbox()
		p.Feed(line + "\n" + calmPrompt)
		if slices.Contains(kinds(q), "weakness") {
			t.Fatal(line)
		}
		p.Feed(weakCast + "\n")
		if !slices.Contains(kinds(q), "weakness") {
			t.Fatal("ignored valid line after", line)
		}
	}
	s := &Service{store: newMemoryStore()}
	feed := func(id, text string, q *Inbox) {
		t.Helper()
		if err := s.Ingest(id, text, q); err != nil {
			t.Fatal(err)
		}
	}
	q := &Inbox{}
	feed("a", weakCast+"\nСтарый лох ", nil)
	feed("a", "ослабил вас своими чарами.\n"+calmPrompt, q)
	if q.Snapshot().Through != 0 {
		t.Fatal("private line leaked")
	}
	feed("a", weakCast+"\n"+calmPrompt+cleanList, q)
	if q.Snapshot().Through != 1 {
		t.Fatal("premature recovery")
	}
	q.EndBlock()
	feed("a", calmPrompt+weakCast+"\n", q)
	if q.Snapshot().Through != 1 {
		t.Fatal("interrupted list cleared weakness")
	}
	q.EndSession()
	next := &Inbox{}
	feed("b", weakCast+"\n", next)
	if next.Snapshot().Through != 1 || !slices.Equal(kinds(next), []string{"weakness"}) {
		t.Fatal(next.Snapshot())
	}
}

func TestWeaknessDuringClimb(t *testing.T) {
	q, p, _ := liveInbox()
	p.Feed(hpPrompt(322, 322, "") + "Вы начали карабкаться, но поскользнулись и упали!\n" + weakCast + "\n" + hpPrompt(317, 322, ""))
	if d := q.Danger(); d == nil || d.Lost != 5 || d.ClimbLossID != 0 || d.LastDropContext != "" {
		t.Fatal("mixed block attributed to the climb", d)
	}
	if !slices.Equal(kinds(q), []string{"weakness"}) {
		t.Fatal(q.events)
	}
}
