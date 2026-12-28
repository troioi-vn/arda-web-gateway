package state

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	effectsHeading = "вы находитесь под действием эффектов:"
	noEffectsLine  = "вы не находитесь под действием какой-либо магии."
)

// Match the caster, the player as target and the exact spell wording.
// A quoted message, another target or a negated cast is not evidence.
var weaknessCast = regexp.MustCompile(`^[а-яё][а-яё-]*(?: [а-яё][а-яё-]*){0,5} ослабил[аои]? вас своими чарами[.!]$`)

func appliedWeakness(lower string) bool {
	return weaknessCast.MatchString(lower) && !strings.HasPrefix(lower, "не ") && !strings.Contains(lower, " не ослабил")
}

var harmfulEffects = map[string]string{
	"слабость": "weakness", "проклятие": "curse", "проклятье": "curse",
	"паралич": "paralysis", "болезнь": "disease", "чума": "disease",
}

// Clear effects in a fixed order. Ranging over a map is deliberately random.
var harmfulKinds = []string{"weakness", "curse", "paralysis", "disease"}

const swordCurse = "проклятье меча"

// These lines end an effect on their own, so a later list must not report
// the same change again.
var recoveryLines = map[string]string{
	"к вам вернулась былая сила.": "weakness",
	"вы больше не прокляты.":      "curse",
}

var (
	// Names are lowercase, except that Telnet leaves every я as a capital.
	bareEffect = regexp.MustCompile(`^[\p{Ll}Я][\p{L} -]{1,39}$`)
	// The older table pads the name, then describes the change.
	tableEffect = regexp.MustCompile(`^\|\s*(\d{1,4})\s*\|\s*\d+\s*\|\s*([\p{L} -]+?)(?:\s{2,}|\s+(?:изменяет|поднимает|понижает|повышает|позволяет|да[её]т)\s|$)`)
	// Match the description only after parsing both numeric columns and
	// the effect name. A curse name alone says nothing about vulnerability.
	vulnerability = regexp.MustCompile(`^да[её]т уязвимость к ([а-яё-]+(?: [а-яё-]+){0,7})[.!]?$`)
)

// effectName also gives the hours left, or -1 for a list without them.
func effectName(line, lower string) (string, int64) {
	if m := tableEffect.FindStringSubmatch(lower); m != nil {
		hours, _ := strconv.ParseInt(m[1], 10, 64) // The pattern keeps it short.
		return m[2], hours
	}
	if bareEffect.MatchString(line) {
		return lower, -1
	}
	return "", -1
}

// effectsPage follows one reply to эффекты from its heading to the prompt.
// Only an uninterrupted page can show that something is missing.
type effectsPage struct {
	lines   int  // Nonblank lines in this block, before and after the heading.
	open    bool // Between the heading and the first blank line.
	started bool
	none    bool // The game says there are no effects at all.
	dirty   bool // Anything unrecognized, including chat, spoils the evidence.
	entries int
	blind   bool
	seen    map[string]bool
	hours   map[string]int64
}

// effectLine reports whether the line belongs to a list of effects.
func (q *Inbox) effectLine(line, lower string) bool {
	p := &q.page
	if lower == "" {
		p.open = false
		return false
	}
	p.lines++
	switch {
	case lower == effectsHeading:
		*p = effectsPage{lines: p.lines, open: true, started: true, dirty: p.started, seen: map[string]bool{}, hours: map[string]int64{}}
		return true
	case lower == noEffectsLine:
		p.none, p.dirty = true, p.dirty || p.lines > 1
		return true
	case p.open && lower == "|часов|раундов|":
		return true
	case !p.open:
		p.dirty = true
		return false
	}
	name, hours := effectName(line, lower)
	if name == "" {
		p.dirty = true
		return false
	}
	p.entries++
	p.blind = p.blind || name == "слепота"
	p.seen[name] = true
	if hours >= 0 {
		p.hours[strings.Clone(name)] = hours
		q.observeVulnerability(line, lower, name)
	}
	q.listSpell(name)
	if kind := harmfulEffects[name]; kind != "" {
		p.seen[kind] = true
		q.observeHarmful(kind, name, line)
	}
	return true
}

// Both sources describe the same active effect. Only its first observation
// adds a line to the inbox. Ack removes the alert without ending the effect.
func (q *Inbox) observeHarmful(kind, name, line string) {
	if _, known := q.harmful[kind]; known {
		return
	}
	if q.harmful == nil {
		q.harmful = map[string]string{}
	}
	q.harmful[kind] = strings.Clone(name)
	q.add(kind, line, "", "")
}

type listedVulnerability struct{ name, damage string }

func (q *Inbox) observeVulnerability(line, lower, name string) {
	if strings.HasSuffix(name, " не") {
		return
	}
	_, description, _ := strings.Cut(lower, name)
	m := vulnerability.FindStringSubmatch(strings.TrimSpace(description))
	if m == nil || q.vulnerable[listedVulnerability{name, m[1]}] {
		return
	}
	if q.vulnerable == nil {
		q.vulnerable = make(map[listedVulnerability]bool)
	}
	// Bound memory even if a broken stream never finishes a clean page.
	if len(q.vulnerable) < maxAlerts && len(name) <= 160 && len(m[1]) <= 160 {
		q.vulnerable[listedVulnerability{strings.Clone(name), strings.Clone(m[1])}] = true
	}
	q.add("vulnerability", line, "", "")
}

// finishEffects runs only at a recognized public prompt. A disconnect or
// private input discards the page through EndBlock instead.
func (q *Inbox) finishEffects(fight *Fight) {
	p := q.page
	q.page = effectsPage{}
	if p.dirty || !p.none && p.entries == 0 {
		return
	}
	q.anchorHours(p.hours)
	if q.impaired() || p.blind || fight != nil && unseen(fight.Opponent) {
		return // Nothing confirms that a blinded character sees the full list.
	}
	// A short list can show the source without the damage description.
	// Re-arm only on confirmed absence. Never infer restored resistance.
	for v := range q.vulnerable {
		if !p.seen[v.name] {
			delete(q.vulnerable, v)
		}
	}
	// The end itself was missed, so stop the timer without inventing an event.
	for _, name := range timedSpells {
		if !p.seen[name] {
			delete(q.spells, name)
		}
	}
	for _, kind := range harmfulKinds {
		if name, known := q.harmful[kind]; known && !p.seen[kind] {
			delete(q.harmful, kind)
			q.add("effect_cleared", "В полном списке эффектов больше нет: "+name+".", "", "").Effect = name
		}
	}
}
