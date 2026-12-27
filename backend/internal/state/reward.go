package state

import (
	"regexp"
	"strings"
)

// Маслютик pays every player in the tavern aloud and never names the payee in
// that sentence. The lines just before it do, all within one prompt block.
type handIn struct {
	reporter string // "вы" or a name, in lower case.
	thanked  string // The name in the sentence before the reward.
}

type rewardOwner uint8

const (
	notReward rewardOwner = iota
	unknownReward
	ownReward
	foreignReward
)

var (
	// Older logs have a single н in выполненом.
	handInLine = regexp.MustCompile(`^([\p{L}-]+) сообщил[аи]? маслютику о выполнен{1,2}ом задании\.$`)
	thanksLine = regexp.MustCompile(`^маслютик говорит 'спасибо за прекрасную работу, ([\p{L}-]+)!'$`)
	rewardLine = systemLine(`маслютик говорит 'в награду я даю вам \d+ qp .+'`)
)

// unknownPayee marks a reward in the event text itself. The kind stays quest,
// because scripts accept only the kinds they know.
const unknownPayee = "Адресат неизвестен: "

const unseenName = "кто-то"

func (q *Inbox) observeReward(lower string) rewardOwner {
	if lower == "" {
		return notReward
	}
	h := &q.handIn
	if rewardLine.MatchString(lower) {
		owner := h.owner(strings.ToLower(q.CharacterName))
		*h = handIn{} // It proves one reward, never the next.
		return owner
	}
	if h.thanked != "" {
		*h = handIn{} // The game prints the thanks and the reward together.
	}
	if m := handInLine.FindStringSubmatch(lower); m != nil {
		*h = handIn{reporter: strings.Clone(m[1])}
	} else if m := thanksLine.FindStringSubmatch(lower); m != nil {
		h.thanked = strings.Clone(m[1])
	}
	return notReward
}

// owner needs full proof to call a reward foreign, since that hides the event.
// Lines that contradict each other prove nothing.
func (h handIn) owner(me string) rewardOwner {
	own := h.reporter == "вы"
	switch {
	case h.thanked == "" || h.thanked == unseenName:
		if own {
			return ownReward
		}
	case me == "":
		if own {
			return ownReward
		} else if h.reporter == h.thanked {
			return foreignReward
		}
	case h.thanked == me:
		if own || h.reporter == "" {
			return ownReward
		}
	case !own && h.reporter != me:
		return foreignReward
	}
	return unknownReward
}
