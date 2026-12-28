package state

import (
	"slices"
	"strings"
	"time"
)

// AskKind says what the answer to a sent line can look like.
type AskKind uint8

const (
	AskOther AskKind = iota // Unknown to us, so it may describe a place.
	AskQuiet                // Never describes a place.
	AskBlank
	AskPlace // A step, a recall or a plain look. Its description is our own room.
	AskLook  // A look at a side or a thing. It never moves us.
)

// Ask is what the parser may know about a sent line, never the line itself.
type Ask struct {
	Kind  AskKind
	Moves bool
	Side  string // The side of an AskLook in the words of the exits line, or empty for a thing.
}

type sentAsk struct {
	Ask
	at    time.Time
	late  bool // Sent into an unfinished block, which cannot answer it.
	maybe bool // Some block could have been its answer already.
	told  bool // A window whose answer so far was text without a place.
}

const (
	askWait   = 10 * time.Second // The usual wait for a reply.
	askMemory = time.Minute
	maxAsks   = 64
)

// placeEvidence tells whose place a description shows. The game answers lines
// in order and starts an answer right after the prompt. Nothing else sets a
// view apart: it has the same title, exits and occupants as our own room.
type placeEvidence struct {
	asks   []sentAsk
	placed bool // The room is where we stand, as far as every answer so far tells.
}

func (p *Parser) noteAsk(a Ask) {
	e := &p.evidence
	if len(e.asks) == maxAsks {
		e.asks = slices.Delete(e.asks, 0, 1)
	}
	e.asks = append(e.asks, sentAsk{Ask: a, at: p.now(), late: p.InBlock()})
}

// candidates counts the leading lines that the current block could answer.
func (p *Parser) candidates() int {
	e, now := &p.evidence, p.now()
	e.asks = slices.DeleteFunc(e.asks, func(a sentAsk) bool {
		age := now.Sub(a.at)
		return age > askMemory || age > askWait && a.maybe && a.Kind != AskLook
	})
	for i := range e.asks {
		if e.asks[i].late {
			return i
		}
		if now.Sub(e.asks[i].at) > askWait {
			e.asks[i].maybe = true
		}
		if !e.asks[i].maybe {
			return i + 1
		}
	}
	return len(e.asks)
}

// lookAfter counts the lines up to a look waiting behind the first n, or is 0.
func (p *Parser) lookAfter(n int) int {
	for i, a := range p.evidence.asks[n:] {
		if a.late {
			break
		}
		if a.Kind == AskLook {
			return n + i + 1
		}
	}
	return 0
}

func (p *Parser) directBlock() bool { return p.block.newlines == 0 && !p.block.weakened }

type whosePlace uint8

const (
	ownPlace whosePlace = iota
	behindWindow
	doubtfulPlace
)

// whose decides at the exits line. Without an unanswered look at something the
// place is ours, as it always was. Otherwise only a sure match counts as a view,
// and a doubtful one must confirm neither the old place nor the new one.
func (p *Parser) whose(public bool) whosePlace {
	if !public || p.block.moved {
		return ownPlace
	}
	found := false
	verdict := behindWindow
	n := p.candidates()
	for _, a := range p.evidence.asks[:n] {
		switch a.Kind {
		case AskLook:
			if a.maybe && !p.block.gap {
				// The game puts its line about the side and a gap above a view.
				// Without them this belongs to a later line.
				continue
			}
			found = true
			if !p.throughWindow(a.Ask) {
				verdict = doubtfulPlace
			}
		case AskOther, AskPlace:
			verdict = doubtfulPlace
		}
	}
	if !found {
		// An earlier line should own this, but it looks like a view asked for later.
		if p.block.gap && p.lookAfter(n) > 0 {
			return doubtfulPlace
		}
		return ownPlace
	}
	if !p.directBlock() {
		return doubtfulPlace
	}
	return verdict
}

// viewComing keeps tags of a description from us until its exits decide.
func (p *Parser) viewComing() bool {
	return p.block.gap && !p.block.described && len(p.evidence.asks) > 0 && p.whose(p.inbox != nil && !p.skipAlert) == behindWindow
}

func (p *Parser) throughWindow(a Ask) bool {
	r := p.room
	if a.Kind != AskLook || !p.evidence.placed || r == nil || r.Partial || r.Title == "" {
		return false
	}
	return a.Side == "" && len(r.Windows) > 0 || slices.ContainsFunc(r.Windows, func(w string) bool { return strings.EqualFold(w, a.Side) })
}

// settleAsks retires the line that this block answered.
func (p *Parser) settleAsks() {
	e, b := &p.evidence, &p.block
	n := p.candidates()
	defer func() {
		for i := range e.asks {
			e.asks[i].late = false
		}
	}()
	if n == 0 {
		return
	}
	head := &e.asks[0]
	if !b.text {
		// A tick looks the same.
		if head.Kind == AskBlank && b.newlines == 1 {
			e.asks = e.asks[1:]
		} else if head.Kind != AskLook && head.Kind != AskPlace {
			head.maybe = true
		}
		return
	}
	last := 0 // The answered line.
	switch {
	case b.window.phase != noWindow && b.window.phase != windowLeft:
		looks := func(told bool) int {
			return slices.IndexFunc(e.asks[:n], func(a sentAsk) bool { return a.Kind == AskLook && a.told == told })
		}
		if last = looks(false); last < 0 {
			last = looks(true)
		}
	case b.described && b.whose == ownPlace:
		last = slices.IndexFunc(e.asks[:n], func(a sentAsk) bool { return a.Kind == AskPlace || a.Kind == AskOther })
	case b.described: // In doubt only the first line is surely done.
		n = max(n, p.lookAfter(n))
	case !p.directBlock():
		last = -1 // Unsolicited text, or an answer that starts on a new line.
	case !head.maybe && head.Side != "" && p.throughWindow(head.Ask):
		head.told, last = true, -1
	}
	if last < 0 {
		head.maybe = true
		return
	}
	if e.asks[last].Moves && !b.described && !b.refusedMove && b.recallFailure == "" && b.spellFailure == "" && !b.helpless {
		e.placed = false
	}
	for i := last + 1; i < n; i++ {
		e.asks[i].maybe = true
	}
	e.asks = slices.Delete(e.asks, 0, last+1)
}

// RemotePrompt pins the verdict to a prompt, counted from the end of its chunk.
// A replay knows neither the sent lines nor the room before its first line.
type RemotePrompt struct {
	FromEnd  int
	Doubtful bool
}

// PinRemote applies the verdicts of the live parser to replayed events.
func PinRemote(events []Event, pins []RemotePrompt) []Event {
	if len(pins) == 0 {
		return events
	}
	n := 0
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != Prompted {
			continue
		}
		for _, pin := range pins {
			if pin.FromEnd == n {
				events[i].remote(pin.Doubtful)
			}
		}
		n++
	}
	return events
}

func (e *Event) remote(doubtful bool) {
	e.RoomShown, e.Glued, e.Window = false, false, !doubtful
}
