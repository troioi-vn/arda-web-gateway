package state

import "regexp"

// The first line of an answer to выследить. Only wordings seen in play count.
// Anything else, such as a trail leading up, still ends the step as plain text.
var trailFound = regexp.MustCompile(`^следы уходят на (?:север|восток|юг|запад)\.$`)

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
