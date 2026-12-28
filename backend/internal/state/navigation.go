package state

import "time"

// NavigationAction carries only the evidence needed at the write boundary.
type NavigationAction struct {
	Where, Recall, MayMove bool
	AfterCast              bool // An earlier spell is still unanswered, so a failure may be its own.
}

// Capture the boundary before NoteAction invalidates the room. A reply
// already in progress cannot locate us on behalf of a later command.
// Placed means that nothing has questioned the last described room since.
// Its contents can still be stale, as they always are after a fight.
type ActionBoundary struct{ Clean, Placed bool }

type ZoneObservation struct {
	Name       string `json:"name" jsonschema:"Russian zone name observed in a complete bare где list. For the rooms of an order the game names no zone and this is a local label, not a name from its list of zones. Discarded on possible movement."`
	ReceivedAt string `json:"received_at" jsonschema:"UTC time of the closing prompt. This is a past observation."`
}

type navigation struct {
	Zone            *ZoneObservation
	expectZone      bool
	RecallUncertain bool
	firstRecall     bool
}

func (q *Inbox) NoteNavigation(a NavigationAction, at ActionBoundary) {
	q.expectZone = at.Clean && a.Where
	if a.MayMove {
		q.Zone = nil
	}
	// A second refusal cannot settle an earlier uncertain trip.
	q.firstRecall = a.Recall && !a.AfterCast && at.Clean && at.Placed && !q.RecallUncertain
	if a.Recall {
		q.RecallUncertain = true
	}
}

func (q *Inbox) finishNavigation(b blockStart, room *Room) {
	if q.expectZone && b.confirmation == ZoneList && b.zoneHeader != "" {
		q.Zone = &ZoneObservation{Name: b.zoneHeader, ReceivedAt: q.now().UTC().Format(time.RFC3339Nano)}
	}
	if q.firstRecall && b.confirmation == NoConfirmation && (b.recallFailure != "" || b.spellFailure != "" || b.helpless) {
		// The recall never happened, so it leaves the place as known as it
		// was. A flight or a fall in the meantime still counts.
		q.firstRecall = false
		if room != nil {
			room.moves = max(room.moves-1, 0)
			q.RecallUncertain = room.moves > 0
		}
	}
}
