package state

import (
	"regexp"
	"strings"
)

// An intention to follow isn't evidence of arrival. Only a public arrival
// after named exits and before their prompt establishes a checkpoint.
type ponyTrail struct {
	following bool
	looking   bool
	arrived   bool
	push      bool
	last      string
}

var ponyArrival = regexp.MustCompile(`^пони приш[её]л (?:со? (?:севера|юга|востока|запада|(?:северо|юго)-(?:востока|запада))|сверху|снизу)\.$`)

var ponyPushed = systemLine(`пони выпихнут на ` + compass)

func (p *ponyTrail) observe(lower string) {
	// Only the paired confirmation in the same block puts the pony
	// ahead. Require a fresh arrival to re-arm the next missing check.
	if p.push && ponyPushed.MatchString(lower) {
		p.last, p.arrived, p.push = "", false, false
		return
	}
	if lower != "" {
		p.push = lower == "вы толкнули пони."
	}
	switch lower {
	case "пони начал следовать за вами.", "пони уже следует за вами.":
		p.following = true
	case "вы сели верхом на пони.", "вы уже едете верхом.", tiredMount,
		"вы привязали пони.", "пони на привязи ждет своего хозяина.", "пони на привязи ждёт своего хозяина.",
		"вы слезли с пони.", "слезая с пони, вы не удержались на ногах и плюхнулись на землю.",
		"пони убит!", "пони перестал следовать за вами.":
		*p = ponyTrail{}
	default:
		if p.following && p.looking && ponyArrival.MatchString(lower) {
			p.arrived = true
		}
	}
}

// A stop must survive a concurrent ack. Publish its cursor and detail
// together, independently of the bounded unread queue.
type CompanionWarning struct {
	Cursor int64
	Detail string
}

func (q *Inbox) LastCompanionWarning() *CompanionWarning { return q.lastWarning }

func (q *Inbox) finishRoom() {
	p := &q.pony
	if !p.looking {
		return
	}
	p.looking = false
	if p.arrived {
		p.last = q.lastTitle
		p.arrived = false
		return
	}
	if p.last == "" || strings.EqualFold(p.last, q.lastTitle) {
		return
	}
	const warning = "К моменту промпта приход пони не подтверждён."
	q.add("companion_lost", warning, "", p.last)
	q.lastWarning = &CompanionWarning{q.OutputCursor, warning + " Последний подтверждённый приход — " + p.last}
	p.last = "" // One warning per gap, even over a long route.
}
