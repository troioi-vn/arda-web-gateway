package state

import (
	"regexp"
	"strings"
)

// Why a line meant for one particular opponent must not leave.
const (
	TargetInvalid = "target_invalid"
	TargetUnknown = "target_unknown"
	TargetChanged = "target_changed"
)

// Target numbers the opponents of one session. A name can't tell two boars
// apart, so any sign that the fight with this one ended starts a new number.
// The inbox owns it. Readers and the writer get copies.
type Target struct {
	last    int64 // The latest number given out.
	ID      int64 // Zero while no opponent is known by name.
	Since   int64 // Transcript cursor of the prompt that first showed this one.
	Name    string
	Wounds  string
	cut     string // The line of this block that ended the fight with the opponent.
	changed string // What the game showed when the number last changed.
}

// Any death counts, whoever it names. A prompt can shorten the full name,
// and the cost of a mistake is one more look before the next blow.
var (
	deadLine    = regexp.MustCompile(`^\p{Lu}[^'"«»:]{0,80} мертв[ао]?!$`)
	partingLine = regexp.MustCompile(`^(\p{Lu}[^'"«»:]{0,80}) (?:улепетыва[ею]т прочь!|исчеза[ею]т\.)$`)
	wonLine     = regexp.MustCompile(`^вы получаете \d+ очк[^'"«»:]{0,40}\(\d+ за весь бой\)\.?$`)
)

func (q *Inbox) targetLine(line, lower string) {
	t := &q.target
	if deathLine.MatchString(line) || deadLine.MatchString(line) || wonLine.MatchString(lower) {
		t.end(line)
	} else if m := partingLine.FindStringSubmatch(line); m != nil && (unseen(m[1]) || sameCreature(strings.ToLower(m[1]), strings.ToLower(t.Name))) {
		t.end(line)
	}
}

func (t *Target) end(line string) {
	if t.cut == "" {
		t.cut = alertText(line)
	}
}

func (t *Target) forget() { t.ID, t.Since, t.Name, t.Wounds, t.cut, t.changed = 0, 0, "", "", "", "" }

// noteTarget runs at every public prompt, once its whole block is known.
func (q *Inbox) noteTarget(facts promptFacts) {
	t := &q.target
	cut := t.cut
	t.cut = ""
	if facts.fight == nil || facts.fight.Opponent == "" || unseen(facts.fight.Opponent) {
		t.forget()
		if t.changed = cut; cut == "" {
			t.changed = alertText(facts.line)
		}
		return
	}
	name, wounds := facts.fight.Opponent, facts.fight.Condition
	// Wounds come and go, but a body without a scratch is not the wounded one.
	if t.ID == 0 || cut != "" || !strings.EqualFold(t.Name, name) || unhurt(wounds) && t.Wounds != "" && !unhurt(t.Wounds) {
		t.last++
		t.ID, t.Since = t.last, q.OutputCursor
		if cut != "" {
			t.changed = cut
		} else if t.changed == "" || t.Name != "" {
			t.changed = alertText(facts.line)
		}
	}
	t.Name, t.Wounds = alertText(name), alertText(wounds)
}

// The game mixes Latin letters into these words.
var cyrillic = strings.NewReplacer("a", "а", "c", "с", "o", "о", "e", "е", "p", "р")

func unhurt(wounds string) bool {
	return strings.HasPrefix(cyrillic.Replace(strings.ToLower(wounds)), "абсолютно здоров")
}

// Target returns a copy, so a reader keeps what it saw.
func (q *Inbox) Target() Target { return q.target }

// Doubt says why a line aimed at opponent id must not leave now, and which
// game line showed it. fight is the answer of FightDoubt at the same moment.
func (t Target) Doubt(id int64, fight string) (reason, line string) {
	switch {
	case id <= 0 || id > t.last:
		return TargetInvalid, ""
	case fight != "":
		return fight, ""
	case t.ID == 0:
		return TargetUnknown, t.changed
	case t.ID != id:
		return TargetChanged, t.changed
	}
	return "", ""
}
