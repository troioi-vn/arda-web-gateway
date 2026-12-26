package state

import (
	"regexp"
	"strconv"
	"time"
)

// A game hour is about 72 seconds, and a calm prompt can show it.
const (
	hourFresh = 80 * time.Second // The hour on screen can't be older by more than one.
	hourWrap  = 20 * time.Minute // Later the same hour could belong to another day.
	hoursLow  = 3
)

var promptHour = regexp.MustCompile(`оп[ \t]+\d+мон[ \t]+(\d|1\d|2[0-3])ч>$`)

// gameClock counts game hours seen to pass on this connection.
type gameClock struct {
	hour   int64
	at     time.Time // Zero until a prompt has shown the hour.
	passed int64
	lost   int64 // Bumped when an unknown number of hours went by.
}

// hoursReading ties a row of the table to the clock at that moment.
type hoursReading struct {
	listed, passed, lost int64
	clocked              bool
}

// SpellHours is an estimate in game hours. The table and the clock can each
// be a tick apart, so it is a range.
type SpellHours struct {
	Min    int64 `json:"min"`
	Max    int64 `json:"max"`
	Listed int64 `json:"listed" jsonschema:"Hours in the last table of effects."`
	Passed int64 `json:"passed" jsonschema:"Game hours since that table."`
	Low    bool  `json:"low,omitempty" jsonschema:"Fewer than 3 game hours may be left."`
}

func (q *Inbox) noteHour(prompt string) {
	m := promptHour.FindStringSubmatch(prompt)
	if m == nil {
		return
	}
	hour, _ := strconv.ParseInt(m[1], 10, 64)
	c, now := &q.hours, q.now()
	switch {
	case c.at.IsZero():
	case now.Sub(c.at) > hourWrap:
		c.lost++
	default:
		c.passed += (hour - c.hour + 24) % 24
	}
	c.hour, c.at = hour, now
}

func (q *Inbox) clockFresh() bool {
	return !q.hours.at.IsZero() && q.now().Sub(q.hours.at) <= hourFresh
}

// anchorHours runs at the prompt that closes an uninterrupted table.
func (q *Inbox) anchorHours(rows map[string]int64) {
	for name, hours := range rows {
		if s, known := q.spells[name]; known {
			s.table = &hoursReading{listed: hours, passed: q.hours.passed, lost: q.hours.lost, clocked: q.clockFresh()}
			q.spells[name] = s
		}
	}
}

func (q *Inbox) hoursLeft(r *hoursReading) (*SpellHours, string) {
	switch {
	case r == nil:
		return nil, "not_listed"
	case !r.clocked:
		return nil, "no_clock"
	case r.lost != q.hours.lost || !q.clockFresh():
		return nil, "outdated"
	}
	passed := q.hours.passed - r.passed
	left := r.listed - passed
	return &SpellHours{Min: max(0, left-1), Max: max(1, left+1), Listed: r.listed, Passed: passed, Low: left-1 < hoursLow}, ""
}
