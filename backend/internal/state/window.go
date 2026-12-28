package state

import (
	"slices"
	"strings"
	"time"
)

// WindowView marks a look through a window. The room seen there keeps its
// title only, so nobody can mistake its exits or occupants for ours.
type WindowView struct {
	Title  string `json:"title,omitempty" jsonschema:"Title of the place seen through the window, not of the current room. Omitted when the view had no titled description."`
	SeenAt string `json:"seen_at" jsonschema:"UTC time of the prompt that closed the view."`
}

// The game opens the view with this whole line. A scan prints it too, below the
// name of a side, and describes no room there.
const windowHeading = "в окне вы увидели..."

type windowPhase uint8

const (
	noWindow windowPhase = iota
	windowText
	windowList  // The exits have been read, and occupants follow.
	windowEnded // An empty line closed that list, so the next description is ours.
	windowLeft  // Something moved us since, so nothing after it is a view.
)

// windowBlock lives no longer than one prompt block. A view always ends at the prompt.
type windowBlock struct {
	phase   windowPhase
	title   string
	below   string // The first likely title under a gap. The line above it names the side.
	vivid   bool   // The title had its colour, so it needs no guess.
	scanned bool
}

// line reports whether this line belongs to the view.
func (w *windowBlock) line(lower string) bool {
	switch {
	case lower == scanHeading || scanSection.MatchString(lower):
		w.scanned = true
	case lower == windowHeading && !w.scanned && w.phase == noWindow:
		w.phase = windowText
	case lower == "" && w.phase == windowList:
		w.phase = windowEnded
	}
	return w.remote()
}

func (w *windowBlock) remote() bool { return w.phase == windowText || w.phase == windowList }

// leaveWindow runs on every sign that we moved. What follows is our own place.
func (p *Parser) leaveWindow() {
	p.view = nil
	p.block.moved, p.evidence.placed = true, false
	if p.block.window.phase != noWindow {
		p.block.window.phase = windowLeft
	}
}

// openView starts a view that only the sent line gave away, at its exits line.
func (p *Parser) openView() {
	w := &p.block.window
	if w.title = p.roomTitle; !w.vivid && w.below != "" {
		w.title = w.below
	}
	p.roomTitle, p.publicTitle = "", false
	w.phase = windowList
	p.disownText()
}

// disownText takes back the lines of this block. Tags in them are not ours.
func (p *Parser) disownText() {
	own := p.ownText.String()[:p.ownStart]
	p.ownText.Reset()
	p.ownText.WriteString(own)
	p.sawView = true
}

// losePlace forgets the room when a description could be ours or not.
func (p *Parser) losePlace(delta *Delta) {
	p.room, p.roomTitle, p.publicTitle, p.death = nil, "", false, deathEvidence{}
	p.view, p.evidence.placed = nil, false
	delta.Location, delta.clearLocation = "", true
	p.disownText()
	p.inbox.ResetRooms()
}

// applyView takes the lines of a view that would otherwise describe our room.
// Everything that can happen to the character was handled before it.
func (p *Parser) applyView(f lineFacts, raw styled, change string, public, afterBlank bool) {
	w := &p.block.window
	switch {
	case strings.HasPrefix(f.lower, "выходы:"), strings.HasPrefix(f.lower, "exits:"):
		w.title = p.roomTitle
		p.roomTitle, p.publicTitle = "", false
		w.phase = windowList
	case isDark(f.lower):
		p.roomTitle, p.publicTitle = "", false // It is dark behind the window.
		w.phase = windowEnded
	case change != "":
		// Somebody moved, there or here. Doubt our room, but remove nobody from it.
		if p.room != nil && !slices.Contains(roomFixtures, f.lower) {
			p.room.change(f.text, change)
		}
	case strings.HasPrefix(f.text, "*:"):
		// A system line, never a title.
	default:
		p.noteTitle(f.text, raw, public, w.phase == windowText || afterBlank)
	}
}

// finishView publishes the view at its prompt. The next answer withdraws it. A
// tick or somebody passing by does not, since the view is still the last description.
func (p *Parser) finishView(roomShown bool) {
	switch w := p.block.window; {
	case (w.phase == windowText || w.phase == windowList || w.phase == windowEnded) && !roomShown:
		p.view = &WindowView{Title: strings.Clone(w.title), SeenAt: p.now().UTC().Format(time.RFC3339Nano)}
	case roomShown || p.block.dark || p.block.text && p.block.reply(roomShown):
		p.view = nil
	}
}
