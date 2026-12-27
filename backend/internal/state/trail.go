package state

import "regexp"

// The first line of an answer to выследить. Only wordings seen in play count,
// with every compass direction in the same sentence. Each must be listed: a line
// that is not a trail reads as somebody leaving and makes the room stale.
// Down was seen above a hidden grate and up below an open ladder, so a trail
// never proves an exit. Anything else still ends the step as plain text.
var trailFound = regexp.MustCompile(`^следы уходят (?:вверх|вниз|на (?:север|юг|(?:северо-|юго-)?(?:восток|запад)))\.$`)

const noTrail = "вы не нашли ни одного похожего следа."

// trailReply names the result, or nothing for any other line. A help page or
// a quote never matches, because the line must stand alone and come first.
func trailReply(lower string) string {
	switch {
	case trailFound.MatchString(lower):
		return "trail_found"
	case lower == noTrail:
		return "no_trail"
	}
	return ""
}
