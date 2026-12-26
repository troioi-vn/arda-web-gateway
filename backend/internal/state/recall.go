package state

import (
	"regexp"
	"strconv"
)

// The game charges for a recall during combat, even when the recall fails. The line alone never proves that the character moved.
var xpLossLine = regexp.MustCompile(`^(?:не удалось! )?вы потеряли ([0-9]{1,18}) опыта[.!]$`)

func xpLoss(lower string) int64 {
	m := xpLossLine.FindStringSubmatch(lower)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseInt(m[1], 10, 64) // The pattern keeps it in range.
	return n
}
