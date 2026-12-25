package state

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTellAcrossReads(t *testing.T) {
	const one = "Торговец говорит вам 'Караул, помогите, спасите, сжальтесь надо мной!'"
	const two = "Торговец говорит вам 'Все, что добыто, нажито честным трудом - ведь все забрали!'"
	const three = "Торговец говорит вам 'Рассказать вам о моей беде?'"
	q := &Inbox{}
	s := &Service{store: newMemoryStore()}
	feed := func(text string) {
		t.Helper()
		if err := s.Ingest("session", text, q); err != nil {
			t.Fatal(err)
		}
	}
	feed(one + "\n" + two[:12])
	first := q.Snapshot()
	feed(two[12:] + "\nТорговец заплакал.\n")
	second := q.Snapshot()
	feed(three + "\n")
	full := q.Snapshot()
	if len(full.Events) != 1 || full.Events[0].Text != strings.Join([]string{one, two, three}, "\n") ||
		full.Through != 3 || full.Events[0].Count != 1 || full.Dropped != 0 {
		t.Fatalf("merchant: %+v", full)
	}
	if first.Events[0].Text != one || second.Events[0].Text != one+"\n"+two {
		t.Fatal("later lines mutated a reviewed snapshot")
	}
	for _, ack := range []struct {
		id   int64
		want string
	}{{first.Through, two + "\n" + three}, {first.Through, two + "\n" + three}, {second.Through, three}} {
		if err := q.Ack(ack.id); err != nil {
			t.Fatal(err)
		}
		got := q.Snapshot()
		if len(got.Events) != 1 || got.Events[0].Text != ack.want || got.Dropped != 0 || got.Through != full.Through {
			t.Fatalf("ack %d: %+v", ack.id, got)
		}
	}
	if err := q.Ack(full.Through); err != nil || len(q.Snapshot().Events) != 0 {
		t.Fatal("final ack failed")
	}
}

func TestTellBoundaries(t *testing.T) {
	const line = "Путник говорит вам 'Привет!'"
	for name, split := range map[string]func(*Inbox){
		"prompt or private input": func(q *Inbox) { q.EndBlock() },
		"new command":             func(q *Inbox) { q.EndSpeech() },
		"gap":                     func(q *Inbox) { q.speech.started = time.Now().Add(-3 * time.Second) },
		"other line":              func(q *Inbox) { q.record("Гость заплакал.", nil) },
		"blank":                   func(q *Inbox) { q.record("", nil) },
	} {
		q := &Inbox{}
		q.record(line, nil)
		split(q)
		q.record(line, nil)
		if len(q.events) != 2 {
			t.Errorf("%s joined separate conversations: %+v", name, q.events)
		}
	}
	q := &Inbox{}
	for _, raw := range []string{line, "Путник шепчет вам 'Привет!'", "Старый путник говорит вам 'Привет!'",
		"Вам хочется есть!", line} {
		q.record(raw, nil)
	}
	if len(q.events) != 5 || q.events[3].Kind != "hunger" || q.events[4].ID != 5 {
		t.Fatalf("speaker or event order: %+v", q.events)
	}
}

func TestTellBoundsAndOverflow(t *testing.T) {
	q := &Inbox{}
	for i := 0; i < (maxAlerts+1)*maxTellLines; i++ {
		q.record(fmt.Sprintf("Гость говорит вам '%d'", i), nil)
	}
	u := q.Snapshot()
	if len(u.Events) != maxAlerts || u.Dropped != maxTellLines || u.Events[0].occurrences() != maxTellLines {
		t.Fatal("bad tell retention", u.Dropped, len(u.Events))
	}
	if err := q.Ack(maxTellLines + 1); err != nil || q.Snapshot().Dropped != 0 || q.events[0].occurrences() != maxTellLines-1 {
		t.Fatal("ack after overflow")
	}
	q = &Inbox{}
	long := "Гость говорит вам '" + strings.Repeat("ю", 270) + "'"
	q.record(long, nil)
	q.record(long, nil)
	if len(q.events) != 2 || q.events[1].Text != long || utf8.RuneCountInString(q.events[0].Text) > maxAlertRunes {
		t.Fatal("long lines merged or truncated")
	}
}

func TestTellCannotBecomeRoomTitle(t *testing.T) {
	p := NewParser()
	got := p.Parse(white + "Гость шепчет вам 'Привет'" + reset + "\nВыходы: юг.\n")
	if got.Location != "" {
		t.Fatal("tell became a persistent location")
	}
}
