package state

import (
	"regexp"
	"slices"
	"strings"
)

const compass = `(?:север|юг|запад|восток|(?:северо|юго)-(?:восток|запад))`

var (
	lootFullLine = systemLine(
		`в ваших карманах нет места`,
		`вы не можете удержать .{1,200} в руках, положите что-нибудь в сумку`,
	)
	swimmingLine = systemLine(`вы поплыли на ` + compass)
	// Someone blinds this character, optionally with a spell. The attempt
	// "ослепить вас" and any qualified verb, as in "чуть не", stay out.
	blindedLine = systemLine(`[^'"«»:,.!?]{1,80} ослепил[ао]? вас(?: своим заклятьем)?`)
	// The archive has the masculine, feminine and neuter forms. "Выбил оружие
	// из рук у Гостя" is about someone else.
	disarmedLine = systemLine(`[^'"«»:,.!?]{1,80} выбил[ао]? оружие у вас из рук`)
	// A summons names the summoner, then the hands. Either line may stand alone.
	summonLine  = regexp.MustCompile(`^(?:[^'"«»:,.!?]{1,80} призвал[аио]? вас к себе!|волшебные невидимые руки схватили вас и потащили\.\.\.)$`)
	storageLine = regexp.MustCompile(`^кладовщик вынес [^'"«»:]{1,160} из комнаты, бормоча о том, что не может хранить так много вещей\.$`)
	fledLine    = systemLine(`вы (?:убегаете|убежали) из битвы(?:, потеряв [0-9]+ (?:очко|очка|очков) опыта)?`)
)

// pushedOut lists what a guard says when he shows his room, then puts us back
// outside. Entrances word it differently. Only whole
// lines seen in play count.
var pushedOut = []string{
	"страж вытолкал вас за дверь.",
	"стражник вытолкал вас за дверь.",
}

// carriedAway lists what moves the character in the wind tunnel, one line per
// move. Several rooms can follow, all before a single prompt, and it needs no
// step of ours. Only whole lines seen in play count. The words about the wind
// that stops a fall, or about a vision of falling, move nobody.
var carriedAway = []string{
	"поток воздуха недостаточно силен, чтобы удержать вас - вы падаете в колодец!",
	"вы проваливаетесь в глубину колодца!",
	"ветер швырнул вас в темноту!",
	"ветер швырнул вас вверх!",
	"ветер несет вас вверх по колодцу!",
}

func hazardKind(lower string) string {
	switch lower {
	case "вы ослепли!", "вас ослепило!", "ваши глаза ничего не видят!":
		return "blinded"
	case "вы излечились от слепоты.", "вы прозрели.":
		return "sight_restored"
	case "вы теряете силы в борьбе с волнами!", "вы теряете силы и идете ко дну!", "вы теряете силы и идёте ко дну!",
		fellInWater:
		return "in_water"
	}
	if lootFullLine.MatchString(lower) {
		return "loot_full"
	}
	if swimmingLine.MatchString(lower) {
		// The line alone cannot establish whether a current moved us.
		return "swimming"
	}
	if blindedLine.MatchString(lower) && !strings.Contains(lower, " не ослепил") && !strings.Contains(lower, " почти ослепил") {
		return "blinded"
	}
	if disarmedLine.MatchString(lower) && !strings.Contains(lower, " не выбил") && !strings.Contains(lower, " почти выбил") {
		return "disarmed"
	}
	switch lower {
	case "...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю.":
		return "forced_move"
	case "вам некуда бежать!":
		return "flee_impossible"
	}
	if summonLine.MatchString(lower) || slices.Contains(carriedAway, lower) || slices.Contains(pushedOut, lower) {
		return "forced_move"
	}
	if projectileLine.MatchString(lower) {
		return "ranged_attack"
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
	Item   string `json:"item,omitempty"`
	Amount int64  `json:"amount,omitempty"`
}

func (q *Inbox) Hazards() []Hazard { return slices.Clone(q.hazards) }

func (q *Inbox) recordHazard(kind, line, effect string) {
	switch kind {
	case "fled", "forced_move", "swimming", "in_water":
		q.Zone, q.expectZone = nil, false
	}
	switch kind {
	case "blinded", "maybe_blinded":
		q.vision = kind
		q.explicitVision = kind == "blinded"
	case "sight_restored":
		// An eye strike before this cure cannot cause a later inference.
		// A subsequent strike in the same block can.
		q.vision, q.eyeStrike, q.explicitVision = "clear", "", true
	case "fled":
		q.setCombat(phaseFlight)
		q.health.climbLossID = 0
	case "ranged_attack":
		q.health.climbLossID = 0
	case "forced_move":
		// Every push is one line and one move, even with no room shown between.
		lower := strings.ToLower(line)
		pushed := slices.Contains(pushedOut, lower) || slices.Contains(carriedAway, lower)
		if q.relocated && !pushed {
			return // The second line of the same summons.
		}
		q.relocated = !pushed
		q.InterruptSearch()
	}
	alert := q.addWithEffect(kind, line, "", "", effect)
	if kind == "disarmed" {
		q.weapons.disarm(alert.ReceivedAt, q.lastTitle)
	}
	if kind == "effect_expired" {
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
		if h.ID > through && hazardPolicies[h.Kind].stopUnread {
			pending = append(pending, h)
		}
	}
	return pending
}
