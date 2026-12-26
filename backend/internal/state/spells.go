package state

import "time"

// Only these lines prove when a spell began. A list of effects proves that
// it is active, never for how long.
var spellStarts = map[string]string{
	"ваше тело окружилось подобием магического доспеха.": "доспех",
	"ваша плавучесть повысилась.":                        "плавать",
}

// Report spells in a fixed order.
var timedSpells = []string{"доспех", "плавать"}

type spell struct {
	since, listed time.Time
	observed      bool // since is the start itself, not merely the first sighting.
	table         *hoursReading
}

// SpellTimer keeps real time since the start apart from game hours left. Only
// a table of effects can support the latter, never the elapsed time.
type SpellTimer struct {
	Effect         string      `json:"effect"`
	StartObserved  bool        `json:"start_observed" jsonschema:"True if the game line that starts the spell was seen. If false, the start is unknown and elapsed_seconds is only a lower bound."`
	Since          string      `json:"since" jsonschema:"UTC time of the observed start, or of the first list of effects that showed the spell."`
	ElapsedSeconds int64       `json:"elapsed_seconds"`
	ListedSeconds  *int64      `json:"listed_seconds_ago,omitempty" jsonschema:"Age of the last list of effects that showed the spell. Omitted if it has not been listed since the start."`
	HoursLeft      *SpellHours `json:"hours_left,omitempty" jsonschema:"Estimated GAME hours left, from the last table of effects and the hours shown in prompts since. Omitted when hours_unknown is set."`
	HoursUnknown   string      `json:"hours_unknown,omitempty" jsonschema:"Why there is no estimate. not_listed: no table with hours since the spell started or was recast. no_clock: the prompt shows no game hour, as in combat or the compact format. outdated: the last game hour was seen too long ago."`
}

func (q *Inbox) now() time.Time {
	if q.clock != nil {
		return q.clock()
	}
	return time.Now()
}

// startSpell also covers a recast. A failed cast says something else and
// leaves the running spell alone.
func (q *Inbox) startSpell(lower string) {
	if name := spellStarts[lower]; name != "" {
		q.setSpell(name, spell{since: q.now(), observed: true})
	}
}

// listSpell keeps the original start, however often the list is repeated.
func (q *Inbox) listSpell(name string) {
	if name != "доспех" && name != "плавать" {
		return
	}
	s, known := q.spells[name]
	if !known {
		s.since = q.now()
	}
	s.listed = q.now()
	q.setSpell(name, s)
}

func (q *Inbox) setSpell(name string, s spell) {
	if q.spells == nil {
		q.spells = map[string]spell{}
	}
	q.spells[name] = s
}

// ForgetSpells drops timers when an ending could have been missed.
func (q *Inbox) ForgetSpells() { q.spells = nil }

// ForgetHidden runs at private input, which can hide any of these endings.
func (q *Inbox) ForgetHidden() {
	q.ForgetSpells()
	q.search = nil
	if q.combat.phase == phaseFighting || q.combat.phase == phaseVictory {
		q.setCombat(phaseUnclear)
	}
	q.combat.alive, q.combat.hits = map[string]time.Time{}, nil
}

func (q *Inbox) Spells() []SpellTimer {
	var list []SpellTimer
	now := q.now()
	for _, name := range timedSpells {
		s, known := q.spells[name]
		if !known {
			continue
		}
		t := SpellTimer{Effect: name, StartObserved: s.observed, Since: s.since.UTC().Format(time.RFC3339),
			ElapsedSeconds: int64(now.Sub(s.since).Seconds())}
		if !s.listed.IsZero() {
			ago := int64(now.Sub(s.listed).Seconds())
			t.ListedSeconds = &ago
		}
		t.HoursLeft, t.HoursUnknown = q.hoursLeft(s.table)
		list = append(list, t)
	}
	return list
}
