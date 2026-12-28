package reply

import (
	"testing"
	"time"
)

func TestEmptyAuctionAnswersOnlyItsCommand(t *testing.T) {
	now := time.Now()
	type sent struct {
		command string
		age     time.Duration
		cursor  int64
	}
	empty, list, tick := func(start int64) Answer { return Answer{Start: start, NoLots: true} },
		func(start int64) Answer { return Answer{Start: start} }, func(start int64) Answer { return Answer{Start: start, Empty: true} }
	for name, tc := range map[string]struct {
		sends   []sent
		answers []Answer
		want    int
	}{
		"bare":                 {[]sent{{"аукцион", 0, 5}}, []Answer{empty(6)}, 0},
		"case and spaces":      {[]sent{{" Аукцион ", 0, 5}}, []Answer{empty(6)}, 0},
		"before it was sent":   {[]sent{{"аукцион", 0, 5}}, []Answer{empty(5)}, -1},
		"after a tick":         {[]sent{{"аукцион", 0, 5}}, []Answer{tick(6), empty(7)}, 1},
		"a direct list":        {[]sent{{"аукцион", 0, 5}}, []Answer{list(6)}, 0}, // As before.
		"with a lot":           {[]sent{{"аукцион пирог", 0, 5}}, []Answer{empty(6)}, -1},
		"with a bid":           {[]sent{{"аукцион ставка 100", 0, 5}}, []Answer{empty(6)}, -1},
		"shortened":            {[]sent{{"аук", 0, 5}}, []Answer{empty(6)}, -1},
		"another command":      {[]sent{{"задание время", 0, 5}}, []Answer{empty(6)}, -1},
		"a step":               {[]sent{{"север", 0, 5}}, []Answer{empty(6)}, -1},
		"a cast":               {[]sent{{"колд доспех", 0, 5}}, []Answer{empty(6)}, -1},
		"after help":           {[]sent{{"справка аукцион", time.Second, 1}, {"справка базар", time.Second, 2}, {"аукцион", 0, 5}}, []Answer{empty(6)}, 0},
		"after looks":          {[]sent{{"смотреть", time.Second, 1}, {"скан", time.Second, 2}, {"аукцион", 0, 5}}, []Answer{empty(6)}, 0},
		"after a step":         {[]sent{{"север", time.Second, 1}, {"аукцион", 0, 5}}, []Answer{empty(6)}, -1},
		"after an unknown one": {[]sent{{"аук", time.Second, 1}, {"аукцион", 0, 5}}, []Answer{empty(6)}, -1},
		"after one with a lot": {[]sent{{"аукцион пирог", time.Second, 1}, {"аукцион", 0, 5}}, []Answer{empty(6)}, -1},
		"both answered":        {[]sent{{"аукцион пирог", time.Second, 1}, {"аукцион", 0, 5}}, []Answer{list(3), empty(6)}, 1},
		"next, not its own":    {[]sent{{"аукцион", time.Second, 1}, {"задание время", 0, 5}}, []Answer{empty(6)}, -1},
		"next, its own":        {[]sent{{"аукцион", time.Second, 1}, {"задание время", 0, 5}}, []Answer{empty(6), list(7)}, 1},
		"late, asked twice":    {[]sent{{"аукцион", 20 * time.Second, 1}, {"аукцион", 0, 5}}, []Answer{empty(6)}, -1},
		"late, then its own":   {[]sent{{"аукцион", 20 * time.Second, 1}, {"аукцион", 0, 5}}, []Answer{empty(6), empty(7)}, 1},
		"forgotten":            {[]sent{{"аукцион", 2 * time.Minute, 1}, {"аукцион", 0, 5}}, []Answer{empty(6)}, 0},
	} {
		var out History
		for _, s := range tc.sends {
			in := Classify(s.command, true)
			in.SentAt, in.Cursor = now.Add(-s.age), s.cursor
			out.Sends = append(out.Sends, &in)
		}
		last := out.Sends[len(out.Sends)-1]
		if got := out.AnswerIndex(last, 10*time.Second, tc.answers); got != tc.want {
			t.Errorf("%s: got %d, want %d", name, got, tc.want)
		}
		if last.Followable() != (tc.sends[len(tc.sends)-1].command == "север") {
			t.Errorf("%s: a token appeared or vanished", name)
		}
	}
}
