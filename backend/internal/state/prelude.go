package state

import "regexp"

// The game flushes once per pulse. A chat line that lands in the same pulse
// as an answer is printed first, so the answer no longer follows the prompt.
var (
	chatLine = regexp.MustCompile(`^\p{Lu}[\p{L}-]* (?:помечтал|сказал|спросил|ответил|крикнул|воскликнул|прокричал)[аио]?(?: \p{L}+){0,4} '.*'$`)
	// The crowd counter of a warehouse belongs to no title.
	roomCounter = regexp.MustCompile(`\s+\([0-9]+/[0-9]+ предмет(?:а|ов)?\)$`)
	corpseList  = regexp.MustCompile(`^на трупе [^'"«»:]{1,80} находится:$`)
)

// ambientLine accepts only what cannot be an answer and cannot move us. A
// departure stays out: a follower is taken along right after it.
func ambientLine(line, lower string) bool {
	if chatLine.MatchString(line) || spokenLine.MatchString(line) || weatherLines[lower] || changeReason(line) == "arrival" {
		return true
	}
	kind := alertKind(lower)
	return kind == "hunger" || kind == "thirst"
}

// prelude notes the first line after such messages. Only if that very line
// turns out to be a room title, darkness or a corpse list is it a possible answer.
func (b *blockStart) prelude(line, lower string) {
	if b.newlines == 0 || b.opened {
		return
	}
	if ambientLine(line, lower) {
		b.ambient = true
		return
	}
	b.opened = true
	if b.ambient {
		b.first = roomCounter.ReplaceAllString(line, "")
		b.glued = corpseList.MatchString(lower)
		b.corpse = b.glued
		b.dark = isDark(lower)
		b.glued = b.glued || b.dark
	}
}
