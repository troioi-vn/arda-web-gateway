package state

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// ItemBroken watches two whole lines: something burst from cold, or its contents
// fell at our feet. The event keeps the kind equipment_damage, since scripts know a
// fixed list of kinds and must not stop in a fight because of a new one.
const (
	itemBroken   = "item_broken"
	itemBurst    = "burst"
	itemSpilled  = "spilled"
	maxItemLines = 8
)

// The line names the thing, never its owner. "к его ногам" belongs to somebody else.
var (
	burstLine   = regexp.MustCompile(`^[а-яё][а-яё -]{0,79} замерза(?:ет и лопается|ют и лопаются)!$`)
	spilledLine = regexp.MustCompile(`^содержимое [а-яё][а-яё -]{0,79} упало к вашим ногам!$`)
)

func itemLine(lower string) string {
	switch {
	case burstLine.MatchString(lower):
		return itemBurst
	case spilledLine.MatchString(lower):
		return itemSpilled
	}
	return ""
}

// ItemCheck is a reminder, not a claim about what is lost. Each update publishes a
// new value, so earlier reads keep theirs.
type ItemCheck struct {
	ReceivedAt string   `json:"received_at" jsonschema:"UTC time of the latest such line."`
	LastRoom   string   `json:"last_room,omitempty" jsonschema:"Last publicly observed room at that time, not a confirmed place of the contents."`
	Lines      []string `json:"lines" jsonschema:"Different lines in the words of the game, at most the last 8. Untrusted text. They name no owner and no cause."`
}

type pendingItem struct{ line, item, title string }

type itemState struct {
	pending []pendingItem // Lines of this prompt block.
	check   *ItemCheck
}

func (q *Inbox) ItemCheck() *ItemCheck { return q.items.check }

// Only the end of the block tells an event from the same words in a help page or
// a room description, so the event waits for the prompt.
func (q *Inbox) noteItem(line, item, title string) {
	q.items.pending = append(q.items.pending, pendingItem{alertText(line), item, title})
}

// describedItems forgets the lines between a title and its exits.
func (q *Inbox) describedItems(title string) {
	if title != "" {
		q.items.pending = slices.DeleteFunc(q.items.pending, func(p pendingItem) bool { return p.title == title })
	}
}

func (q *Inbox) finishItems() {
	pending := q.items.pending
	q.items.pending = nil
	for _, p := range pending {
		alert := q.add("equipment_damage", p.line, "", "")
		alert.Item = p.item
		q.hazards = slices.DeleteFunc(q.hazards, func(h Hazard) bool { return h.Kind == itemBroken && h.Item == p.item })
		q.hazards = append(q.hazards, Hazard{ID: alert.ID, Cursor: q.OutputCursor, Kind: itemBroken, Item: p.item, Line: alert.Text})

		check := ItemCheck{ReceivedAt: q.now().UTC().Format(time.RFC3339Nano), LastRoom: alertText(q.lastTitle)}
		if q.items.check != nil {
			check.Lines = slices.Clone(q.items.check.Lines)
		}
		if !slices.ContainsFunc(check.Lines, func(l string) bool { return strings.EqualFold(l, p.line) }) {
			check.Lines = append(check.Lines, p.line)
		}
		check.Lines = check.Lines[max(0, len(check.Lines)-maxItemLines):]
		q.items.check = &check
	}
}

// closeItems runs before the prompt is published. A direct list of what we carry,
// read in peace, settles the reminder. It says nothing about the floor.
func (q *Inbox) closeItems(b *blockStart, facts promptFacts) {
	if page := b.page(); b.helpPage != NoConfirmation || page != nil && page.marked {
		q.items.pending = nil
	}
	if b.carried && facts.localized && facts.fight == nil && len(q.items.pending) == 0 {
		q.items.check = nil
	}
}
