package state

import (
	"slices"
	"strings"
)

const compass = `(?:север|юг|запад|восток|(?:северо|юго)-(?:восток|запад))`

var (
	expiredSpells = map[string]string{
		"магический доспех, окружавший ваше тело, исчез.": "доспех",
		"ваше тело отяжелело...":                          "плавать",
	}
	swimmingLine = systemLine(`вы поплыли на ` + compass)
	fledLine     = systemLine(`вы (?:убегаете|убежали) из битвы(?:, потеряв [0-9]+ (?:очко|очка|очков) опыта)?`)
)

func hazardKind(lower string) string {
	switch lower {
	case "вы ослепли!", "ваши глаза ничего не видят!":
		return "blinded"
	case "вы излечились от слепоты.", "вы прозрели.":
		return "sight_restored"
	case "вы теряете силы в борьбе с волнами!", "вы плюхнулись в воду и поплыли рядом со своим верховым животным.":
		return "in_water"
	}
	if expiredSpells[lower] != "" {
		return "effect_expired"
	}
	if swimmingLine.MatchString(lower) {
		// The line alone cannot establish whether a current moved us.
		return "swimming"
	}
	if fledLine.MatchString(lower) {
		return "fled"
	}
	return ""
}

// Retain the last public observation per kind and spell independently of ack
// and transcript eviction. Cursors belong to the closing newline.
type Hazard struct {
	ID     int64  `json:"id"`
	Cursor int64  `json:"cursor"`
	Kind   string `json:"kind"`
	Line   string `json:"text"`
	Effect string `json:"effect,omitempty"`
}

func (h Hazard) IsWater() bool { return h.Kind == "in_water" || h.Kind == "swimming" }

func (q *Inbox) Hazards() []Hazard { return slices.Clone(q.hazards) }

func (q *Inbox) recordHazard(kind, line string) {
	alert := q.add(kind, line, "", "")
	if kind == "effect_expired" {
		alert.Effect = expiredSpells[strings.ToLower(line)]
	}
	q.hazards = slices.DeleteFunc(q.hazards, func(h Hazard) bool { return h.Kind == kind && h.Effect == alert.Effect })
	q.hazards = append(q.hazards, Hazard{ID: alert.ID, Cursor: q.OutputCursor, Kind: kind, Line: alert.Text, Effect: alert.Effect})
}

func (q *Inbox) Acknowledged() int64 { return q.acknowledged }

// PendingStops survives inbox eviction and partial ack of a repeated alert.
// Acknowledgement uses occurrence IDs, never transcript cursors.
func (q *Inbox) PendingStops(preflight *int64) []Hazard {
	through := q.acknowledged
	if preflight != nil {
		// An ack racing a preflight read can only release a NEW request.
		through = min(through, *preflight)
	}
	var pending []Hazard
	for _, h := range q.hazards {
		if h.ID > through && (h.IsWater() || h.Kind == "effect_expired" || h.Kind == "blinded") {
			pending = append(pending, h)
		}
	}
	return pending
}
