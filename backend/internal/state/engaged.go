package state

import "regexp"

// Why a line that needs a fight must not leave.
const (
	NotFighting  = "not_fighting"
	FightUnknown = "fight_unknown"
)

// The answer to a skill such as лягнуть once the opponent is gone. Older logs
// have no comma.
var untargetedLine = regexp.MustCompile(`^непонятно,? в кого вы целите '[^']{1,80}'\.$`)

// FightDoubt returns "" only while a fight is the last thing the game showed:
// a complete recent prompt named an opponent and nothing has followed it yet.
// Half a round may already contain the kill, so it counts as doubt.
func (q *Inbox) FightDoubt() string {
	h := &q.health
	switch {
	case q.unfinished || q.Unsupported || q.LastKnown == 0 || h.seen.IsZero() || h.hidden:
		return FightUnknown
	case !h.fighting:
		return NotFighting
	case q.now().Sub(h.seen) > freshPrompt:
		return FightUnknown
	}
	return ""
}
