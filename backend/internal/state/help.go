package state

func (c Confirmation) IsHelp() bool {
	return c == PushHelp || c == LairHelp || c == RepairHelp || c == MissingHelp
}

// A leading blank line is normal for both help and unsolicited output.
// Match the first and last nonblank lines in one prompt block. Keep scanning
// the body for danger signals without retaining a query or page in the ticket.
func (b *blockStart) helpLine(lower string) bool {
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
