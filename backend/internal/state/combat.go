package state

import (
	"maps"
	"regexp"
	"strings"
	"time"
)

const (
	phaseFighting = "fighting"
	phaseVictory  = "victory" // Internal. It calls for no advice.
	phaseFlight   = "after_flight"
	phaseUnclear  = "unclear"
)

// How long advice stays on screen once a fight has stopped. This is a display
// choice. The game has no known penalty timer.
const adviceShown = time.Minute

// RecallRisk is advice to show before anyone decides to recall. It never
// delays or blocks a command.
type RecallRisk struct {
	Phase      string `json:"phase" jsonschema:"fighting: a recall now costs XP. after_flight: an enemy may have followed. unclear: the prompt is calm but nothing shows that every enemy is dead."`
	SecondsAgo int64  `json:"seconds_ago" jsonschema:"Age of the observation behind phase. Not a countdown."`
}

// combat remembers how the last fight ended. Killing one enemy is not a
// victory while another one is known, and a flight leaves them all alive.
type combat struct {
	phase  string
	at     time.Time
	alive  map[string]time.Time // Opponents from prompts by last sign of life, zero once dead.
	unseen bool                 // The last opponent was "Кто-то".
	hits   []string             // Hits on us by nobody known so far.

	// The current block only.
	slain        []string
	blockHits    []string
	hitAfterKill bool
}

// Blows start with their means: "Ударом хвоста", "Острыми зубами", "Своим
// укусом". Other lines ending in "вас" are often scenery or spells.
var hitOnUs = regexp.MustCompile(`^(?:(?:удар|своим |своей |острыми |хлестким |укус)[^'"«»:]+ вас[.!]+|вы (?:парировали|увернулись|уклонились)[^'"«»:]*)$`)

func (q *Inbox) combatLine(line, lower string) {
	c := &q.combat
	if m := deathLine.FindStringSubmatch(line); m != nil {
		c.slain, c.hitAfterKill = append(c.slain, strings.ToLower(m[1])), false
		return
	}
	if len(c.blockHits) < 16 && hitOnUs.MatchString(lower) {
		c.blockHits = append(c.blockHits, strings.Clone(lower))
		c.hitAfterKill = c.hitAfterKill || len(c.slain) > 0
	}
}

func (c *combat) endBlock() { c.slain, c.blockHits, c.hitAfterKill = nil, nil, false }

// sameCreature allows a prompt to omit an adjective from the full name.
func sameCreature(a, b string) bool {
	return strings.HasSuffix(" "+a, " "+b) || strings.HasSuffix(" "+b, " "+a)
}

// hitBy looks for an inflected name: "Удар когтей тощей крысы".
func hitBy(line, name string) bool {
	words := strings.Fields(name)
	noun := []rune(words[len(words)-1])
	return strings.Contains(" "+line, " "+string(noun[:min(len(noun), max(3, len(noun)-2))]))
}

func (q *Inbox) setCombat(phase string) { q.combat.phase, q.combat.at = phase, q.now() }

// finishCombat runs at each public prompt. calm means a prompt format that
// would have named an opponent. The compact one never does.
func (q *Inbox) finishCombat(fight *Fight, calm, roomShown bool) {
	c := &q.combat
	defer c.endBlock()
	if c.phase == "" || c.phase == phaseVictory || c.phase != phaseFighting && q.now().Sub(c.at) > adviceShown {
		if fight == nil {
			if c.phase == phaseVictory && len(c.blockHits) > 0 {
				q.setCombat(phaseUnclear) // Somebody else is still around.
			}
			return
		}
		c.alive, c.hits = map[string]time.Time{}, nil
	}
	for name := range c.alive {
		for _, dead := range c.slain {
			if sameCreature(name, dead) {
				c.alive[name] = time.Time{}
			}
		}
	}
	// An enemy left behind long ago says nothing about the present fight.
	maps.DeleteFunc(c.alive, func(_ string, seen time.Time) bool { return !seen.IsZero() && q.now().Sub(seen) > adviceShown })
	if fight != nil {
		name := strings.ToLower(fight.Opponent)
		if c.unseen = unseen(name); !c.unseen && name != "" {
			c.alive[strings.Clone(name)] = q.now()
		}
	}
	if c.phase != phaseFighting {
		c.hits = nil // Known enemies carry over to a new fight, stray blows do not.
	}
	c.hits = append(c.hits, c.blockHits...)
	unknown := c.hits[:0]
	for _, line := range c.hits {
		known := false
		for name, seen := range c.alive {
			if hitBy(line, name) {
				known = true
				if !seen.IsZero() {
					c.alive[name] = q.now()
				}
			}
		}
		for _, name := range c.slain {
			known = known || hitBy(line, name)
		}
		if !known && len(unknown) < 16 {
			unknown = append(unknown, line)
		}
	}
	c.hits = unknown
	switch {
	case fight != nil:
		q.setCombat(phaseFighting)
	case c.phase == phaseFighting && q.wonFight(calm):
		q.setCombat(phaseVictory)
	case c.phase == phaseFighting:
		q.setCombat(phaseUnclear)
	case c.phase == phaseUnclear && len(c.slain) > 0 && !roomShown && q.wonFight(calm):
		q.setCombat(phaseVictory) // The verdict came one prompt late.
	}
}

func (q *Inbox) wonFight(calm bool) bool {
	c := &q.combat
	if !calm || q.impaired() || c.unseen || c.hitAfterKill || len(c.hits) > 0 || len(c.alive) == 0 {
		return false
	}
	for _, seen := range c.alive {
		if !seen.IsZero() {
			return false
		}
	}
	return true
}

func (q *Inbox) RecallRisk() *RecallRisk {
	c := &q.combat
	ago := q.now().Sub(c.at)
	if c.phase == "" || c.phase == phaseVictory || c.phase != phaseFighting && ago > adviceShown {
		return nil
	}
	return &RecallRisk{Phase: c.phase, SecondsAgo: int64(ago.Seconds())}
}
