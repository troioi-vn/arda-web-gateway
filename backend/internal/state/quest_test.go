package state

import (
	"strings"
	"testing"
)

const deadlineLine = "Маслютик говорит 'У вас есть 19 минут на выполнение задания, потом будет поздно!'"

func TestQuestOffer(t *testing.T) {
	for _, hints := range [][]string{
		{"Маслютик говорит 'Ищите Ясень в месте под названием ЯсеневаЯ роща.!'",
			"Маслютик говорит 'Это где-то в районе Древлепуща (Old Forest).'"},
		{"Маслютик говорит 'Кто-то украл у менЯ серебрЯную ложку !'",
			"Маслютик говорит 'С помощью магии мне удалось определить что воры спрЯтали'",
			"Маслютик говорит ' эту вещь где-то в районе Брыль (Bree)'",
			"Маслютик говорит ' в месте под названием Магазин подержанных доспехов.!'"},
		nil, // Even if the target is unknown, the deadline is useful.
	} {
		q := &Inbox{}
		s := &Service{parser: NewParser(), store: newMemoryStore()}
		feed := func(text string) {
			t.Helper()
			if err := s.Ingest("one", text, q); err != nil {
				t.Fatal(err)
			}
		}
		feed("Вы попросили у Маслютика дать вам задание.\n")
		for _, line := range hints {
			feed("\x1b[3")
			feed("2m" + line[:12])
			feed(line[12:] + "\x1b[0m\n")
		}
		feed("Вы можете получить очередное задание.\n")
		seen := q.Snapshot()
		if len(seen.Events) != 1 || seen.Events[0].Text != "Вы можете получить очередное задание." {
			t.Fatal(seen)
		}
		feed(deadlineLine + "\n<10/30зд 10/20ма 5/6дв 100оп> ")
		if err := q.Ack(seen.Through); err != nil {
			t.Fatal(err)
		}
		got := q.Snapshot()
		want := strings.Join(append(hints, deadlineLine), " | ")
		if len(got.Events) != 1 || got.Events[0].Kind != "quest" || got.Events[0].Text != want {
			t.Fatalf("got %+v, want %s", got, want)
		}
	}
}

func TestQuestBoundaries(t *testing.T) {
	var q Inbox
	const target = "Маслютик говорит 'Ищите колли в месте под названием Фойе.'"
	for _, line := range []string{"Гость попросил у Маслютика дать ему задание.", target, "Вам хочется есть!", deadlineLine,
		"Гость говорит '" + target + "'", "Вы отказались от задания!", "Вы сообщили Маслютику о выполненном задании."} {
		q.record(line, nil)
	}
	if got := q.Snapshot(); len(got.Events) != 1 || got.Events[0].Kind != "hunger" {
		t.Fatal(got)
	}
	q.record(target, nil)
	q.EndBlock()
	q.record(deadlineLine, nil)
	got := q.Snapshot()
	if len(got.Events) != 3 || got.Events[1].Text != target || got.Events[2].Text != deadlineLine {
		t.Fatal(got)
	}
}
