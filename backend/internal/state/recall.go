package state

import (
	"regexp"
	"strconv"
)

// AlreadyHere is an explicit non-movement reply, never a room name.
const AlreadyHere = "вы уже на месте."

// NoMagic refuses every spell in a place. The character stays where they were.
const NoMagic = "в этом месте магия не работает."

// The game charges for a recall during combat, even when the recall fails. The line alone never proves that the character moved.
var xpLossLine = regexp.MustCompile(`^(?:не удалось! )?вы потеряли ([0-9]{1,18}) опыта[.!]$`)

// Without the refusal in front. The price is taken whether or not the character moved.
var recallCharge = regexp.MustCompile(`^вы потеряли [0-9]{1,18} опыта!$`)

func xpLoss(lower string) int64 {
	m := xpLossLine.FindStringSubmatch(lower)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseInt(m[1], 10, 64) // The pattern keeps it in range.
	return n
}
