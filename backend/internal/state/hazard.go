package state

import (
	"regexp"
	"slices"
	"strings"
)

const compass = `(?:север|юг|запад|восток|(?:северо|юго)-(?:восток|запад))`

var (
	expiredSpells = map[string]string{
		"магический доспех, окружавший ваше тело, исчез.": "доспех",
		"магический доспех, окружающий ваше тело, исчез.": "доспех", // Older logs.
		"ваше тело отяжелело...":                          "плавать",
	}
	swimmingLine = systemLine(`вы поплыли на ` + compass)
	// Someone blinds this character, optionally with a spell. The attempt
	// "ослепить вас" and any qualified verb, as in "чуть не", stay out.
	blindedLine = systemLine(`[^'"«»:,.!?]{1,80} ослепил[ао]? вас(?: своим заклятьем)?`)
	// The archive has the masculine, feminine and neuter forms. "Выбил оружие
	// из рук у Гостя" is about someone else.
	disarmedLine = systemLine(`[^'"«»:,.!?]{1,80} выбил[ао]? оружие у вас из рук`)
	storageLine  = regexp.MustCompile(`^кладовщик вынес [^'"«»:]{1,160} из комнаты, бормоча о том, что не может хранить так много вещей\.$`)
	fledLine     = systemLine(`вы (?:убегаете|убежали) из битвы(?:, потеряв [0-9]+ (?:очко|очка|очков) опыта)?`)
)

func hazardKind(lower string) string {
	switch lower {
	case "вы ослепли!", "вас ослепило!", "ваши глаза ничего не видят!":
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
	if blindedLine.MatchString(lower) && !strings.Contains(lower, " не ослепил") && !strings.Contains(lower, " почти ослепил") {
		return "blinded"
	}
	if disarmedLine.MatchString(lower) {
		return "disarmed"
	}
	switch lower {
	case "...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю.":
		return "forced_move"
	case "вам некуда бежать!":
		return "flee_impossible"
	}
	if storageLine.MatchString(lower) {
		return "storage_full"
	}
	if xpLoss(lower) > 0 {
		return "xp_loss"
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
	Amount int64  `json:"amount,omitempty"`
}

func (h Hazard) IsWater() bool { return h.Kind == "in_water" || h.Kind == "swimming" }

func (q *Inbox) Hazards() []Hazard { return slices.Clone(q.hazards) }

func (q *Inbox) recordHazard(kind, line string) {
	switch kind {
	case "blinded", "maybe_blinded":
		q.blind = true
	case "sight_restored":
		q.blind = false
	case "fled":
		q.setCombat(phaseFlight)
	case "forced_move":
		q.InterruptSearch()
	}
	alert := q.add(kind, line, "", "")
	if kind == "effect_expired" {
		alert.Effect = expiredSpells[strings.ToLower(line)]
		delete(q.spells, alert.Effect)
	}
	alert.Amount = xpLoss(strings.ToLower(line))
	q.hazards = slices.DeleteFunc(q.hazards, func(h Hazard) bool { return h.Kind == kind && h.Effect == alert.Effect })
	q.hazards = append(q.hazards, Hazard{ID: alert.ID, Cursor: q.OutputCursor, Kind: kind, Line: alert.Text, Effect: alert.Effect, Amount: alert.Amount})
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
		if h.ID > through && (h.IsWater() || h.Kind == "effect_expired" || h.Kind == "blinded" || h.Kind == "maybe_blinded" || h.Kind == "disarmed") {
			pending = append(pending, h)
		}
	}
	return pending
}
