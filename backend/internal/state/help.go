package state

import (
	"regexp"
	"strings"
)

// An unlisted topic can only be confirmed by the direct "no hint" reply.
var helpTopics = map[string]Confirmation{
	"толкать": PushHelp, "разбойничье логово": LairHelp, "починить": RepairHelp,
	"лечить": HealHelp, "лечиться": HealHelp,
	"лечение слепоты": BlindnessHelp, "'лечение слепоты'": BlindnessHelp,
}

func HelpTopic(topic string) Confirmation { return helpTopics[strings.TrimSpace(topic)] }

// This page ends with a table of classes instead of a fixed sentence. Each
// row holds one or more complete columns, and any row can be the last.
var classRow = regexp.MustCompile(`^(?:[\p{L} -]+:\s*\d+\s*ур\.\|\s*\d+%\s*\|\s*\d+ практик\p{L}*\s*)+$`)

func (c Confirmation) IsHelp() bool {
	return c == PushHelp || c == LairHelp || c == RepairHelp || c == HealHelp || c == BlindnessHelp || c == MissingHelp
}

// A leading blank line is normal for both help and unsolicited output.
// Match the first and last nonblank lines in one prompt block. Keep scanning
// the body for danger signals without retaining a query or page in the ticket.
func (b *blockStart) helpLine(lower string) bool {
	if b.helpPage == BlindnessHelp && classRow.MatchString(lower) {
		if b.confirmation == NoConfirmation {
			b.confirm(BlindnessHelp)
		}
		return true
	}
	if b.confirmation.IsHelp() {
		b.confirmation = Conflicting // Text after a footer invalidates the match.
	}
	var page Confirmation
	switch lower {
	case "использование:  толкать <персонаж>  <направление>":
		page = PushHelp
	case "разбойничье логово (bandit's lair)":
		page = LairHelp
	case "использование:  починить <вещь>":
		page = RepairHelp
	case "использование:  лечиться":
		page = HealHelp
	case "использование:  колд 'лечение слепоты' <персонаж>", "использование:  колд 'лечение слепоты' <персона>":
		page = BlindnessHelp
	case "на это слово нет подсказки.":
		if !b.seenLine && b.newlines == 0 {
			b.confirm(MissingHelp)
		} else {
			b.confirmation = Conflicting
		}
		return true
	case "толкать можно также мобов, принадлежащих вам.":
		b.finishHelp(PushHelp)
		return true
	case "бандитов рекомендуется группам игроков не ниже 25 уровня.":
		b.finishHelp(LairHelp)
		return true
	case "дороже, чем починить каждую вещь по отдельности.":
		b.finishHelp(RepairHelp)
		return true
	case "про заклинание исцеления(heal) читайте спра исцеление (help heal spell).":
		b.finishHelp(HealHelp)
		return true
	default:
		return false
	}
	if b.seenLine {
		b.confirmation = Conflicting
	} else {
		b.helpPage = page
	}
	return true
}

func (b *blockStart) finishHelp(page Confirmation) {
	if b.helpPage != page {
		b.confirmation = Conflicting
		return
	}
	b.confirm(page)
}
