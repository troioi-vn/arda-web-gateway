package state

import "time"

const (
	// A loss of health stays worth a warning for this long after the last drop.
	lossShown = time.Minute
	// Combat rounds print a prompt every few seconds. An older one is history.
	freshPrompt = 30 * time.Second
)

// Danger repeats, on every result, what somebody who has stopped reading would
// miss. It is an observation. It never delays, blocks or sends a command.
type Danger struct {
	Kind            string `json:"kind" jsonschema:"fight: the last public prompt named an opponent. hp_loss: health fell between two prompts without an opponent."`
	Opponent        string `json:"opponent,omitempty"`
	Lost            int    `json:"lost,omitempty" jsonschema:"Health lost outside combat, summed over drops. Only for hp_loss."`
	Drops           int    `json:"drops,omitempty" jsonschema:"Number of separate drops. Only for hp_loss."`
	LastDrop        int    `json:"last_drop,omitempty" jsonschema:"Size of the most recent measured HP loss only."`
	LastDropContext string `json:"last_drop_context,omitempty" jsonschema:"climb_fall means the last drop coincided with an isolated failed climb. It does not explain earlier drops or establish causation."`
	ClimbLossID     int64  `json:"climb_loss_id,omitempty" jsonschema:"Session-local display ID for the latest drop only when all accumulated losses coincide with isolated failed climbs. Never an acknowledgement or output cursor."`
	LossPattern     string `json:"loss_pattern,omitempty" jsonschema:"latest_drop or consecutive for drops at the last prompt, steady for a later unchanged prompt, partial_recovery for a later increase. These observations do not predict further damage."`
	FightHidden     bool   `json:"fight_hidden,omitempty" jsonschema:"This prompt format never shows combat, so the loss may belong to a fight."`
	HP              int    `json:"hp_current"`
	HPMax           int    `json:"hp_max"`
	SecondsAgo      int64  `json:"seconds_ago" jsonschema:"Age of the prompt for fight, of the last drop for hp_loss."`
	Stale           bool   `json:"stale,omitempty" jsonschema:"No prompt has confirmed the fight for 30 seconds. Check before acting on it."`
}

// health compares each public prompt with the one before it.
type health struct {
	seen     time.Time // Zero until the first prompt.
	hp, max  int
	fighting bool
	opponent string
	hidden   bool // The compact prompt has no opponent field.

	from, lost, drops            int
	lastDrop                     int
	climbLossID                  int64
	lastDropContext, lossPattern string
	dropped                      time.Time // Zero while there is nothing to warn about.
}

func (q *Inbox) noteHealth(facts promptFacts) {
	p, fight, showsFight := facts.resources, facts.fight, facts.localized
	h := &q.health
	before := *h
	h.seen, h.hp, h.max = q.now(), p.HPCurrent, p.HPMax
	h.fighting, h.hidden, h.opponent = fight != nil, !showsFight, ""
	if fight != nil {
		h.opponent = alertText(fight.Opponent)
	}
	if h.hidden || h.fighting || before.fighting {
		h.climbLossID = 0
	}
	if before.seen.IsZero() || h.fighting || before.fighting {
		// The last blow of a fight can land in the prompt that ends it.
		h.from, h.lost, h.drops, h.dropped = 0, 0, 0, time.Time{}
		return
	}
	// Taking off a ring lowers both numbers. That part is not a wound.
	loss := before.hp - h.hp - max(0, before.max-h.max)
	switch {
	case loss > 0:
		if h.dropped.IsZero() || h.seen.Sub(h.dropped) > lossShown {
			h.from, h.lost, h.drops = before.hp, 0, 0
		}
		h.lost, h.drops, h.dropped = h.lost+loss, h.drops+1, h.seen
		h.lastDrop, h.lastDropContext, h.lossPattern = loss, "", "latest_drop"
		h.climbLossID = 0
		if h.drops > 1 && (before.lossPattern == "latest_drop" || before.lossPattern == "consecutive") {
			h.lossPattern = "consecutive"
		}
		if facts.isolatedFall && showsFight && !before.hidden && h.max == before.max && h.seen.Sub(before.seen) <= freshPrompt {
			h.lastDropContext = "climb_fall"
			// One unexplained drop keeps the whole total visible. Two drops
			// can share a packet, HP delta and timestamp.
			if h.hp > 0 && (h.drops == 1 || before.climbLossID != 0) && q.RecallRisk() == nil {
				q.climbSequence++
				h.climbLossID = q.climbSequence
			}
		}
	case !h.dropped.IsZero() && h.hp >= min(h.from, h.max):
		h.dropped = time.Time{} // Healed.
	case !h.dropped.IsZero() && h.hp > before.hp:
		h.lossPattern = "partial_recovery"
	case !h.dropped.IsZero():
		h.lossPattern = "steady"
	}
}

func (q *Inbox) Danger() *Danger {
	h := &q.health
	d := &Danger{HP: h.hp, HPMax: h.max}
	switch now := q.now(); {
	case h.seen.IsZero():
		return nil
	case h.fighting:
		age := now.Sub(h.seen)
		d.Kind, d.Opponent, d.SecondsAgo, d.Stale = "fight", h.opponent, int64(age.Seconds()), age > freshPrompt
	case !h.dropped.IsZero() && now.Sub(h.dropped) <= lossShown:
		d.Kind, d.Lost, d.Drops, d.FightHidden = "hp_loss", h.lost, h.drops, h.hidden
		d.SecondsAgo = int64(now.Sub(h.dropped).Seconds())
		d.LastDrop, d.LastDropContext, d.LossPattern = h.lastDrop, h.lastDropContext, h.lossPattern
		if !q.Unsupported && q.RecallRisk() == nil {
			d.ClimbLossID = h.climbLossID
		}
	default:
		return nil
	}
	return d
}
