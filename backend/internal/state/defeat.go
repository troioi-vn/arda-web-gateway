package state

import (
	"regexp"
	"slices"
	"strings"
)

// Only the game's standalone verdict counts. Damage, experience, corpses,
// severed limbs and an opponent's condition are not additional deaths.
var deathLine = regexp.MustCompile(`^(\p{Lu}[\p{L}-]*(?: [\p{L}-]+){0,4}) (?:убит[ао]?!|падает М[ЕЁ]РТВ(?:ОЙ|ЫМ)[.!])$`)

// MatchesTarget allows a short command such as "убить человечек" when
// the verdict includes an adjective. Require a whole-word suffix.
func (e Event) MatchesTarget(target string) bool {
	m := deathLine.FindStringSubmatch(e.Line)
	return m != nil && target != "" && !strings.EqualFold(m[1], "Кто-то") &&
		strings.HasSuffix(" "+strings.ToLower(m[1]), " "+strings.ToLower(target))
}

// AttackTarget returns only a static mob label, never user input.
func AttackTarget(normalized string) string {
	target, attack := strings.CutPrefix(normalized, "убить ")
	if !attack || target == "" {
		return ""
	}
	match := ""
	for _, name := range mobDescriptions {
		if strings.HasSuffix(" "+name, " "+target) {
			if match != "" && match != name {
				return ""
			}
			match = name
		}
	}
	return match
}

// The game can print both verdicts for a single death, even at zero XP.
// Without a combat prompt require both, following a matching public attack.
type deathEvidence struct {
	name         string
	killed, fell bool
}

func (d deathEvidence) confirmed(fight *Fight, target string) bool {
	if fight != nil {
		return strings.EqualFold(d.name, fight.Opponent)
	}
	return target == d.name && d.killed && d.fell
}

func (p *Parser) scanDeath(line string) bool {
	m := deathLine.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	p.block.verdict = line
	r := p.room
	if r == nil {
		return true
	}
	name := strings.ToLower(m[1])
	d := &p.death
	if r.Partial || r.Title == "" || name == "кто-то" || d.name != "" && d.name != name {
		r.invalidate("death")
		return true
	}
	r.markStale("death")
	d.name = name
	if strings.Contains(line, " падает ") {
		d.fell = true
	} else {
		d.killed = true
	}
	return true
}

// Uncoloured descriptions need stronger evidence than a name. Some prompts
// omit an adjective from the creature's name. Keep those aliases explicit.
var mobDescriptions = map[string]string{
	"(прячется)(красная аура)черная ольха":                             "черная ольха",
	"альбатрос парит над вашей головой.":                               "альбатрос",
	"тарантул резво бежит на своих восьми ногах.":                      "тарантул",
	"гигантская сколопендра шуршит своими кольцами, мерзко извиваясь.": "сколопендра",
	"молодой волчонок скалит на вас свои клыки.":                       "волчонок",
	"серая жаба скорчилась в комочек, стараясь сделаться незаметной.":  "жаба",
	"маленькая змея с шипением поднимает свою треугольную голову.":     "маленькая змея",
}

// Colour alone also covers players. Don't infer a mob from e.g. "X стоит здесь."
var mobAction = regexp.MustCompile(`^(?:скалит|шуршит|квакает|рычит|ползает|резво бежит)(?:[ .!]|$)`)
var nameSeparators = regexp.MustCompile(`[^\p{L}-]+`)

var mobMarkers = regexp.MustCompile(`^(?:(?:\[цель\]|\(в пол[её]те\)|\((?:розовая|красная|серая) аура\))\s*)+`)

func (r *Room) removeOne(name string) bool {
	index := -1
	for i, row := range r.Contents {
		if row.Kind == "item" {
			continue
		}
		// Known markers can stack and touch the first word. Keep the displayed row intact.
		text := mobMarkers.ReplaceAllString(strings.ToLower(row.Text), "")
		// A second description mentioning the name can indicate another
		// creature or a player. Never choose between two possible matches.
		if !strings.Contains(" "+nameSeparators.ReplaceAllString(text, " ")+" ", " "+name+" ") {
			continue
		}
		if index >= 0 || row.Count < 1 {
			return false
		}
		action, leading := strings.CutPrefix(text, name+" ")
		if mobDescriptions[text] != name && !(row.Kind == "creature" && leading && mobAction.MatchString(action)) {
			return false
		}
		index = i
	}
	if index < 0 {
		return false
	}
	r.Contents[index].Count--
	if r.Contents[index].Count == 0 {
		r.Contents = slices.Delete(r.Contents, index, index+1)
	}
	return true
}
