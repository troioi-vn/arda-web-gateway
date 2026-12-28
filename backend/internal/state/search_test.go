package state

import (
	"testing"
	"time"
)

const calm = "<147/271зд 77/380ма 200/259дв 1069854оп 4577мон 21ч> "

func liveInbox() (*Inbox, *Parser, *time.Time) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	q := &Inbox{clock: func() time.Time { return now }}
	return q, &Parser{inbox: q}, &now
}

func TestSearch(t *testing.T) {
	const start, none, horn = "Вы начали искать...\n" + calm, "\nВы ничего не нашли.\n" + calm, "\nВы нашли бронзовый рог!\n" + calm
	q, p, now := liveInbox()
	feed := func(want, text string) {
		t.Helper()
		q.OutputCursor++
		p.Feed(text)
		got := ""
		if s := q.LastSearch(); s != nil {
			got = s.Status
		}
		if got != want {
			t.Fatalf("%q: got %q, want %q", text, got, want)
		}
	}
	feed("", horn) // Somebody else's or a dug-up find.
	q.NoteSearch(q.OutputCursor, "search")
	feed("sent", none)
	feed("running", start)
	feed("running", "\nГость говорит 'Вы ничего не нашли.'\nГость нашел бронзовый рог!\nВы нашли способ.\n"+calm)
	feed("found", horn)
	if s := q.LastSearch(); s.Text != "Вы нашли бронзовый рог!" || s.DoneCursor != q.OutputCursor || s.After != 1 {
		t.Fatalf("%+v", s)
	}
	feed("found", none)
	// Two overlapping searches: the first result is not for the second.
	q.NoteSearch(q.OutputCursor, "search")
	q.NoteSearch(q.OutputCursor, "search")
	feed("sent", start)
	feed("sent", none)
	feed("running", start)
	feed("not_found", none)
	// Another action could have found it.
	q.NoteSearch(q.OutputCursor, "search")
	feed("running", start)
	q.InterruptSearch()
	feed("uncertain", horn)
	// Silence.
	q.NoteSearch(q.OutputCursor, "search")
	*now = now.Add(11 * time.Second)
	feed("not_started", calm)
	q.NoteSearch(q.OutputCursor, "search")
	feed("running", start)
	*now = now.Add(31 * time.Second)
	feed("uncertain", horn)
	feed("running", start) // An abbreviation typed by the player.
	feed("not_found", none)
	q.ForgetHidden()
	feed("", none)
}

func TestSearchResultAnswersNoCommand(t *testing.T) {
	reply := func(p *Parser, text string) bool {
		events := p.Feed(text).Events
		return events[len(events)-1].Reply
	}
	p := NewParser()
	if !reply(p, "Вы нашли червяка!\n"+calm) || !reply(p, "\nВы начали искать...\n"+calm) {
		t.Fatal("a direct answer or a start was lost")
	}
	if reply(p, "Вы ничего не нашли.\n"+calm) || !reply(p, "Вы ничего не нашли.\n"+calm) {
		t.Fatal("only the delayed result must be skipped")
	}
}

func TestXPLossAndRecallRisk(t *testing.T) {
	q, p, now := liveInbox()
	phase := func(want string) {
		t.Helper()
		got := ""
		if r := q.RecallRisk(); r != nil {
			got = r.Phase
		}
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	p.Feed(calm)
	phase("")
	p.Feed("\n<147/271зд 77/380ма 200/259дв 1069854оп Снага:ранен> ")
	phase("fighting")
	p.Feed("\nВы убегаете из битвы, потеряв 905 очков опыта.\n" + calm)
	phase("after_flight")
	*now = now.Add(3 * time.Second)
	p.Feed("Вы потерЯли 164320 опыта!\nВаши глаза ничего не видЯт!\n" + calm)
	events := q.Snapshot().Events
	if len(events) != 3 || events[0].Kind != "fled" || events[1].Kind != "xp_loss" || events[1].Amount != 164320 || events[2].Kind != "blinded" || events[0].Amount != 0 {
		t.Fatalf("%+v", events)
	}
	if r := q.RecallRisk(); r.SecondsAgo != 3 {
		t.Fatal(r)
	}
	for line, want := range map[string]int64{
		"Вы потеряли 1092 опыта.": 1092, "Не удалось! Вы потеряли 546 опыта.": 546,
		"Гость говорит 'Вы потеряли 5 опыта!'": 0, "Гость потерял 5 опыта!": 0, "Вы потеряли 5 опыта! Да.": 0, "Вы потеряли много опыта!": 0,
	} {
		q, p, _ := liveInbox()
		p.Feed(line + "\n" + calm)
		var got int64
		for _, e := range q.Snapshot().Events {
			got += e.Amount
		}
		if got != want {
			t.Errorf("%q: %d", line, got)
		}
	}
}

// The stop line is a result only for a search whose own start was seen.
func TestSearchStopped(t *testing.T) {
	const start, digStart, stop, digStop = "Вы начали искать...\n", "Вы начали копать...\n", "Вы прекратили искать.\n", "Вы прекратили копать.\n"
	const none, horn, yard = "\nВы ничего не нашли.\n", "\nВы нашли бронзовый рог!\n", "Двор с флюгером.\nС запада доноситсЯ запах.\nВыходы: [север] восток юг запад.\n\n"
	for name, tc := range map[string]struct {
		steps string // s and d send a search or a dig, m a move. The rest is output in order.
		text  []string
		want  string
	}{
		"moved away":             {"s.m.", []string{start, stop + yard}, "interrupted"},
		"other command":          {"s..", []string{start, stop + yard}, "interrupted"},
		"start after the move":   {"sm..", []string{start, stop + yard}, "interrupted"},
		"stop alone":             {"s.m.", []string{start, stop}, "interrupted"},
		"dig moved away":         {"d.m.", []string{digStart, digStop + yard}, "interrupted"},
		"moved, no stop":         {"s.m.", []string{start, yard}, "uncertain"},
		"moved, then a find":     {"s.m..", []string{start, yard, horn}, "uncertain"},
		"moved, then nothing":    {"s.m..", []string{start, yard, none}, "uncertain"},
		"never started":          {"s.", []string{stop + yard}, "sent"},
		"never started, moved":   {"sm.", []string{stop + yard}, "uncertain"},
		"finished first":         {"s..m.", []string{start, none, stop + yard}, "not_found"},
		"found first":            {"s..m.", []string{start, horn, stop + yard}, "found"},
		"stopped, then a find":   {"s.m..", []string{start, stop + yard, horn}, "interrupted"},
		"speech":                 {"s.m.", []string{start, "Гость говорит 'Вы прекратили искать.'\n" + yard}, "uncertain"},
		"own speech":             {"s..", []string{start, "Вы говорите 'Вы прекратили искать.'\n"}, "running"},
		"echo":                   {"s..", []string{start, "Гость: Вы прекратили искать.\n* Вы прекратили искать.\nвы прекратили искать\nВы прекратили искать. Да.\nГость прекратил искать.\n"}, "running"},
		"stop of the other":      {"s.m.", []string{start, digStop + yard}, "uncertain"},
		"dig, stop of a search":  {"d.", []string{stop + digStart}, "running"},
		"dig during a search":    {"s.d.", []string{start, stop + digStart}, "running"},
		"new search":             {"s.s.", []string{start, stop + start}, "running"},
		"moved, late stop, new":  {"s.ms.", []string{start, stop + yard}, "sent"},
		"moved, new runs":        {"s.ms..", []string{start, stop + yard, start}, "running"},
		"moved, new found":       {"s.ms...", []string{start, stop + yard, start, horn}, "found"},
		"new sent, moved":        {"s.sm.", []string{start, stop}, "uncertain"},
		"new sent, moved, start": {"s.sm..", []string{start, stop, start}, "uncertain"},
		"new sent, moved, stop":  {"s.sm...", []string{start, stop, start, stop + yard}, "interrupted"},
		"two sent, moved":        {"ssm..", []string{start, stop}, "uncertain"},
		"two sent, moved, both":  {"ssm...", []string{start, stop + start, stop + yard}, "interrupted"},
		"typed by the player":    {"..", []string{start, stop + yard}, "interrupted"},
		"nobody searched":        {".", []string{stop + yard}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			all := ""
			for _, x := range tc.text {
				all += x + calm
			}
			first := 0
			if len(tc.text) > 0 {
				first = len(tc.text[len(tc.text)-1] + calm)
			}
			for cut := 0; cut <= first; cut++ { // Every split of the last answer.
				q, p, _ := liveInbox()
				i := 0
				for _, step := range tc.steps {
					switch step {
					case 's':
						q.NoteSearch(q.OutputCursor, "search")
					case 'd':
						q.NoteSearch(q.OutputCursor, "dig")
					case 'm':
						q.InterruptSearch()
					default:
						if i == len(tc.text) {
							t.Fatal("no text for a step")
						}
						text := tc.text[i] + calm
						i++
						if i < len(tc.text) {
							q.OutputCursor++
							p.Feed(text)
							continue
						}
						for _, part := range []string{text[:cut], text[cut:]} {
							q.OutputCursor++
							p.Feed(part)
						}
					}
				}
				if i != len(tc.text) {
					t.Fatal("unused text")
				}
				got, s := "", q.LastSearch()
				if s != nil {
					got = s.Status
				}
				if got != tc.want || s != nil && s.Done() != (got == "interrupted" || got == "found" || got == "not_found") {
					t.Fatalf("cut %d: %+v", cut, s)
				}
			}
		})
	}
}
