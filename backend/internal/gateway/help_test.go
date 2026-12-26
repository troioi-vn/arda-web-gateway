package gateway

import (
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// A page for a request that timed out long ago must not answer the next one,
// even though it mentions the new topic.
func TestLateHelpPage(t *testing.T) {
	now := time.Now()
	ticket := func(topic string, age time.Duration, cursor int64) *Ticket {
		return &Ticket{help: true, info: true, topic: state.NewHelpQuery(topic), sentAt: now.Add(-age), cursor: cursor}
	}
	page := func(start int64, text string) Answer {
		events := state.NewParser().Feed(text + "<1/1зд 1/1ма 1/1дв 1оп> ").Events
		return Answer{Start: start, Page: events[len(events)-1].Page}
	}
	const style = "\nИспользование:  стиль <стиль>\n                style <style>\n\nСмотрите также: ЗАЩИТА, ОПЫТ\n\n"
	const level = "\nИспользование:  уровни\n                level\n\nТак растет опыт. Стиль неважен.\n\n"
	const guard = "\nИспользование:  стиль защита\n                style defensive\n\nМеньше повреждений.\n\n"
	old := ticket("стиль", 20*time.Second, 1)
	for _, tc := range []struct {
		name    string
		sends   []*Ticket
		answers []Answer
		want    int
	}{
		{"late page mentions the new topic", []*Ticket{old, ticket("опыт", 0, 5)}, []Answer{page(6, style)}, -1},
		{"then the real page", []*Ticket{old, ticket("опыт", 0, 5)}, []Answer{page(6, style), page(8, level)}, 1},
		{"lost request does not shift titled pages", []*Ticket{old, ticket("защита", 0, 5)}, []Answer{page(6, guard)}, 0},
		{"answered before", []*Ticket{old, ticket("опыт", 0, 5)}, []Answer{page(2, style), page(6, level)}, 1},
		{"forgotten after a minute", []*Ticket{ticket("стиль", 2*time.Minute, 1), ticket("опыт", 0, 5)}, []Answer{page(6, level)}, 0},
		{"missing", []*Ticket{old, ticket("цирк", 0, 5)}, []Answer{{Start: 6, Confirmation: state.MissingHelp}}, 0},
	} {
		out := Output{sends: tc.sends}
		if got := out.AnswerIndex(tc.sends[len(tc.sends)-1], 10*time.Second, tc.answers); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}
