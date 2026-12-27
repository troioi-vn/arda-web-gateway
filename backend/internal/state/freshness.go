package state

import (
	"strings"
	"time"
)

// This bounds corrections to counts, never the lifetime of an observation.
const adjustmentWindow = time.Minute

func (p *Parser) now() time.Time {
	if p.inbox != nil {
		return p.inbox.now()
	}
	return time.Now()
}

func (q *Inbox) now() time.Time {
	if q.clock != nil {
		return q.clock()
	}
	return time.Now()
}

// A command can make the room unreliable before an answer arrives.
// Keep the short adjustment window for a confirmed kill only.
func (r *Room) markStale(reason string) {
	switch reason {
	case "movement_command", "fled", "swimming", "unsupported_prompt", forcedMove:
		r.moves++
	}
	if r.StaleReason == forcedMove {
		return // Nothing that follows makes the old room any more current.
	}
	r.Stale, r.StaleReason = true, reason
}

func (r *Room) invalidate(reason string) {
	r.markStale(reason)
	r.adjustUntil = time.Time{}
}

func (r *Room) change(line, reason string) {
	if r.StaleReason == "movement_command" {
		reason = r.StaleReason // The doubt about our own place outweighs a passer-by.
	}
	r.invalidate(reason)
	r.Changes = append(r.Changes, line)
	if extra := len(r.Changes) - maxRoomChanges; extra > 0 {
		r.Changes = r.Changes[extra:]
	}
}

func (r *Room) observeChange(line, lower, change string, uncontested bool, now time.Time) {
	// A departure is the last adjustment we can make from a
	// fresh look. In combat we cannot tell which creature left.
	if !r.Stale && !r.Partial && r.Title != "" &&
		uncontested && now.Before(r.adjustUntil) {
		if name, _, ok := strings.Cut(lower, " уходит "); ok && name != "кто-то" {
			r.removeOne(name)
		}
	}
	r.change(line, change)
}

func (r *Room) closeDescription(facts promptFacts, previous *Fight, death deathEvidence, target string, now time.Time) {
	// New exits replace the old room, even in the same block.
	ended := previous != nil && facts.fight == nil && !r.Partial
	if death.name != "" {
		// scanDeath already marked the room stale at the verdict.
		confirmed := facts.fight == nil && facts.localized && death.confirmed(previous, target)
		if !confirmed || !now.Before(r.adjustUntil) || !r.removeOne(death.name) {
			r.adjustUntil = time.Time{}
		}
	} else if ended {
		// A calm prompt must not hide a more specific verdict or flight.
		if !r.Stale || r.StaleReason == "attack_command" {
			r.markStale("fight_ended")
		}
		r.adjustUntil = time.Time{}
	}
	r.Partial = false
}
