package state

import "regexp"

// A failed climb can answer "вверх" as well as "лезть вверх". It often
// starts on a new line, like ambient text, so match the whole line. Older
// logs spell it "подскользнулись".
var climbFall = regexp.MustCompile(`^вы начали карабкаться, но под?скользнулись и упали!$`)

// Practice can improve on any outcome. Alone it proves neither a move nor a fall.
var climbPractice = regexp.MustCompile(`^вы стали опытнее в умении 'лезть' \(\+\d+ опыта\)\.$`)

// climbReply reports whether this block answers a climb, and whether the
// block must not count as an answer at all.
func (b *blockStart) climbReply(roomShown bool) (answered, inconclusive bool) {
	if b.confirmation != NoConfirmation {
		return false, false
	}
	answered = b.fell != "" || b.practised && roomShown
	return answered, b.practised && !answered
}
