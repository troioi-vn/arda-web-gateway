package state

import (
	"fmt"
	"strings"
)

// The strike must land on this character. "Не попадает в вас" and
// "промахивается мимо вас" are misses, and a dodged strike starts with
// "Вы уклонились" and has been seen without blindness.
var eyeStrike = systemLine(`удар в глаз [^'"«»:,.!?]{1,120} вас`)

func landedEyeStrike(lower string) bool {
	return eyeStrike.MatchString(lower) &&
		!strings.HasSuffix(strings.TrimRight(lower, ".!"), " в вас") && !strings.Contains(lower, " мимо вас")
}

func unseen(name string) bool { return strings.EqualFold(name, "Кто-то") }

// finishVision looks for blindness that the game never announced. Three
// signs must share one block of an uninterrupted public fight: a named
// opponent before it, a strike in the eye and "Кто-то" right after it.
// This is an inference, so it has a kind of its own.
func (q *Inbox) finishVision(fight *Fight, broken bool) {
	before, strike := q.opponent, q.eyeStrike
	q.eyeStrike = ""
	if fight == nil {
		return
	}
	if !unseen(fight.Opponent) {
		q.blind = false // A named opponent is visible again.
		return
	}
	if before == "" || strike == "" || broken || q.blind {
		return
	}
	q.recordHazard("maybe_blinded", fmt.Sprintf("Возможна слепота: после строки «%s» противник стал «Кто-то».", strike))
}

// rememberOpponent runs after EndBlock, which forgets the name at every
// private boundary, unsupported prompt and disconnect.
func (q *Inbox) rememberOpponent(fight *Fight) {
	if fight != nil && !unseen(fight.Opponent) {
		q.opponent = strings.Clone(fight.Opponent)
	}
}
