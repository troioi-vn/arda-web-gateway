package reply

import (
	"slices"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// A page for a request that timed out long ago must not answer the next one,
// even though it mentions the new topic.
func TestLateHelpPage(t *testing.T) {
	now := time.Now()
	ticket := func(topic string, age time.Duration, cursor int64) *Intent {
		return &Intent{help: true, info: true, topic: state.NewHelpQuery(topic), SentAt: now.Add(-age), Cursor: cursor}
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
		sends   []*Intent
		answers []Answer
		want    int
	}{
		{"late page mentions the new topic", []*Intent{old, ticket("опыт", 0, 5)}, []Answer{page(6, style)}, -1},
		{"then the real page", []*Intent{old, ticket("опыт", 0, 5)}, []Answer{page(6, style), page(8, level)}, 1},
		{"lost request does not shift titled pages", []*Intent{old, ticket("защита", 0, 5)}, []Answer{page(6, guard)}, 0},
		{"answered before", []*Intent{old, ticket("опыт", 0, 5)}, []Answer{page(2, style), page(6, level)}, 1},
		{"forgotten after a minute", []*Intent{ticket("стиль", 2*time.Minute, 1), ticket("опыт", 0, 5)}, []Answer{page(6, level)}, 0},
		{"missing", []*Intent{old, ticket("цирк", 0, 5)}, []Answer{{Start: 6, Confirmation: state.MissingHelp}}, 0},
	} {
		out := History{Sends: tc.sends}
		if got := out.AnswerIndex(tc.sends[len(tc.sends)-1], 10*time.Second, tc.answers); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestAnswersMatchLinesInOrder(t *testing.T) {
	t.Parallel()
	now := time.Now()
	at := func(ago time.Duration, cursor int64) *Intent { return &Intent{SentAt: now.Add(-ago), Cursor: cursor} }
	forgotten, player, mine := at(time.Minute, 5), at(time.Second, 10), at(0, 10)
	out := History{Sends: []*Intent{forgotten, player, mine}}
	for _, c := range []struct {
		answers []int64
		want    bool
	}{{nil, false}, {[]int64{8, 10}, false}, {[]int64{11}, false}, {[]int64{11, 11}, true}, {[]int64{9, 12, 14}, true}} {
		var answers []Answer
		for _, cursor := range c.answers {
			answers = append(answers, Answer{Start: cursor})
		}
		if got := out.AnswerIndex(mine, 10*time.Second, answers) >= 0; got != c.want {
			t.Errorf("answers %v: %v", c.answers, got)
		}
	}
	// The answer to the player's line has left the transcript.
	player.Cursor, out.Start = 3, 10
	if out.AnswerIndex(mine, 10*time.Second, []Answer{{Start: 11}}) != 0 {
		t.Error("an unmatched old line blocks new ones")
	}
}

func TestSaveKeepsOlderAttemptsBeyondTimeout(t *testing.T) {
	now := time.Now()
	earlier := &Intent{SentAt: now.Add(-time.Minute), Cursor: 10, confirmation: state.Saved}
	later := &Intent{SentAt: now, Cursor: 11, confirmation: state.Saved}
	out := History{Sends: []*Intent{earlier, later}}
	answers := []Answer{{Start: 12, Confirmation: state.Saved}, {Start: 12, Confirmation: state.Saved}}
	if out.AnswerIndex(later, 10*time.Second, answers[:1]) != -1 || out.AnswerIndex(later, 10*time.Second, answers) != 1 {
		t.Fatal("a late save confirmation advanced the wrong ticket")
	}
}

func TestOldHelpOwnsItsPage(t *testing.T) {
	now := time.Now()
	old := &Intent{SentAt: now.Add(-time.Minute), Cursor: 10, help: true, confirmation: state.LairHelp}
	current := &Intent{SentAt: now, Cursor: 11, help: true, confirmation: state.LairHelp}
	out := History{Sends: []*Intent{old, current}}
	page := Answer{Start: 12, Confirmation: state.LairHelp}
	if out.AnswerIndex(current, 10*time.Second, []Answer{page}) != -1 ||
		out.AnswerIndex(current, 10*time.Second, []Answer{page, page}) != 1 {
		t.Fatal("late page advanced the wrong request")
	}
	out.Sends = []*Intent{current}
	out.PrivateThrough = 12
	if out.AnswerIndex(current, 10*time.Second, []Answer{page}) != -1 {
		t.Fatal("matched across private input")
	}
}

// The game answers in order, so a refused spell proves that every earlier
// command is over. An unknown command may itself be a shortened cast.
func TestRefusedSpellPassesUnansweredEscape(t *testing.T) {
	now := time.Now()
	for command, want := range map[string]int{"бежать": 0, "лягнуть": 0, "запад": 0, "смотреть": 0, "к исцеление": -1, "колд доспех": -1} {
		earlier, spell := Classify(command, false), Classify("колд возврат", true)
		earlier.SentAt, earlier.Cursor, spell.SentAt, spell.Cursor = now.Add(-time.Second), 1, now, 5
		out := History{Sends: []*Intent{&earlier, &spell}}
		if got := out.AnswerIndex(&spell, 10*time.Second, []Answer{{Start: 6, SpellFailed: true}}); got != want {
			t.Errorf("%s: got %d, want %d", command, got, want)
		}
	}
}

// The game was silent for more than the usual timeout. What it sends next
// belongs to the lines it still owes, oldest first.
func TestSilentGameStillOwesAnswers(t *testing.T) {
	now := time.Now()
	line := func(command string, seq, cursor int64, ago time.Duration, owed int64) *Intent {
		in := Classify(command, false)
		in.Seq, in.Cursor, in.SentAt, in.OwedFrom = seq, cursor, now.Add(-ago), owed
		return &in
	}
	block := func(start int64, room bool) Answer { return Answer{Start: start, RoomShown: room} }
	for name, tc := range map[string]struct {
		before  []*Intent
		owed    int64
		answers []Answer
		want    int
	}{
		"nothing owed":   {[]*Intent{line("запад", 1, 5, 40*time.Second, 0)}, 0, []Answer{block(10, true)}, 0},
		"late room":      {[]*Intent{line("запад", 1, 5, 40*time.Second, 0)}, 1, []Answer{block(10, true)}, -1},
		"then its own":   {[]*Intent{line("запад", 1, 5, 40*time.Second, 0)}, 1, []Answer{block(10, true), block(11, false)}, 1},
		"a tick between": {[]*Intent{line("запад", 1, 5, 40*time.Second, 0)}, 1, []Answer{{Start: 10, Empty: true}, block(11, true), block(12, false)}, 2},
		"three lines": {[]*Intent{line("запад", 1, 5, 40*time.Second, 0), line("смотреть", 2, 5, 30*time.Second, 1), line("скан", 3, 5, 29*time.Second, 1)}, 1,
			[]Answer{block(10, true), block(11, true), block(12, false), block(13, false)}, 3},
		// The step was answered in time. Its block must not count again for the look.
		"one in time": {[]*Intent{line("запад", 1, 5, 40*time.Second, 0), line("смотреть", 2, 5, 30*time.Second, 1), line("скан", 3, 5, 29*time.Second, 1)}, 2,
			[]Answer{block(6, true), block(10, true), block(11, false), block(12, false)}, 3},
		"too long ago": {[]*Intent{line("запад", 1, 5, 61*time.Second, 0)}, 1, []Answer{block(10, true)}, 0},
		"left history": {[]*Intent{line("запад", 1, 1, 40*time.Second, 0)}, 1, []Answer{block(10, true)}, 0},
	} {
		mine := line("очки", 4, 9, 0, tc.owed)
		h := History{Sends: append(slices.Clone(tc.before), mine), Start: 2}
		if got := h.AnswerIndex(mine, 10*time.Second, tc.answers); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestMealPassesHelpAndLooks(t *testing.T) {
	now := time.Now()
	for before, want := range map[string]int{
		"справка взять": 0, "смотреть под 2.кровать": 0, "смотреть": 0,
		"есть хлеб": -1, "взять хлеб": -1, "ес хлеб": -1, "запад": -1, "сохранить": -1,
	} {
		old, eat := Classify(before, false), Classify("есть пирог 3.сумка", true)
		old.Cursor, old.SentAt, eat.Cursor, eat.SentAt = 3, now.Add(-2*time.Second), 5, now
		h := History{Sends: []*Intent{&old, &eat}}
		if got := h.AnswerIndex(&eat, 10*time.Second, []Answer{{Start: 6, Ate: true}}); got != want {
			t.Errorf("%s: %d, want %d", before, got, want)
		}
		if want == 0 {
			if got := h.AnswerIndex(&eat, 10*time.Second, []Answer{{Start: 6}}); got != -1 {
				t.Errorf("%s: any text ended the meal", before)
			}
		}
	}
}

// A list of equipment belongs to экипировка even while an attack is still open.
func TestKitPassesAttacks(t *testing.T) {
	now := time.Now()
	for before, want := range map[string]int{
		"убить подлый": 0, "лягнуть": 0, "скан": 0, "смотреть": 0, "справка взять": 0,
		"запад": -1, "колд исцеление": -1, "экипировка": -1, "экип": -1, "умения": -1, "ск": -1, "сохранить": -1, "бежать": -1,
	} {
		old, kit := Classify(before, false), Classify("экипировка все", true)
		old.Cursor, old.SentAt, kit.Cursor, kit.SentAt = 3, now.Add(-5*time.Second), 5, now
		h := History{Sends: []*Intent{&old, &kit}}
		if got := h.AnswerIndex(&kit, 10*time.Second, []Answer{{Start: 6, Kit: true}}); got != want {
			t.Errorf("%s: %d, want %d", before, got, want)
		}
		// Any other text still goes to the oldest open line, and a list printed before the request is nobody's.
		for _, a := range []Answer{{Start: 6}, {Start: 5, Kit: true}} {
			if got := h.AnswerIndex(&kit, 10*time.Second, []Answer{a}); got != -1 {
				t.Errorf("%s: %+v accepted", before, a)
			}
		}
	}
	// The list cannot confirm an attack that stands before the request.
	attack, kit := Classify("убить подлый", false), Classify("экипировка", false)
	attack.Cursor, attack.SentAt, kit.Cursor, kit.SentAt = 3, now, 3, now
	h := History{Sends: []*Intent{&attack, &kit}}
	if got := h.AnswerIndex(&attack, 10*time.Second, []Answer{{Start: 6, Kit: true}}); got != -1 {
		t.Error("a list confirmed an attack")
	}
}
