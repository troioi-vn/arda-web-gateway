package state

import "regexp"

var (
	tookFood = regexp.MustCompile(`^вы достали [^'"«»:]{1,80} из [^'"«»:]{1,80}\.$`)
	ateFood  = regexp.MustCompile(`^вы съели [^'"«»:]{1,80}\.$`)
)

// observeMeal notes that the block opens with our own meal, taken out of a bag
// or not. Taking food out alone proves nothing. Must run before seenLine is set.
func (b *blockStart) observeMeal(lower string) {
	opens := !b.seenLine && b.newlines == 0 && !b.weakened
	b.ate = b.ate || (opens || b.tookFood) && ateFood.MatchString(lower)
	b.tookFood = opens && tookFood.MatchString(lower)
}
