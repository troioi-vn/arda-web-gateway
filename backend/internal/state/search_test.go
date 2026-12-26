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
