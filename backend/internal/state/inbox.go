package state

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxAlerts     = 32
	maxAlertRunes = 512
)

// Alert represents a run of identical notifications. ID identifies the last
// occurrence, so an acknowledgement can cut through a run.
type Alert struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	Count      int64  `json:"count"`
	ReceivedAt string `json:"received_at" jsonschema:"UTC time of the last occurrence. Old warnings do not predict the current game state."`
	Zone       string `json:"zone,omitempty" jsonschema:"Zone suggested by a known reset warning. Historical names may differ."`
	LastRoom   string `json:"last_room,omitempty" jsonschema:"Last room described before the warning. May be stale."`
}

type Unread struct {
	Events  []Alert `json:"events,omitempty"`
	Through int64   `json:"through,omitempty" jsonschema:"Last occurrence in this snapshot. Pass this with session_id to arda_ack only after reviewing the events."`
	Dropped int64   `json:"dropped,omitempty" jsonschema:"Unacknowledged occurrences evicted before the first retained event."`
}

// Inbox belongs to one Telnet session. Its owner serializes all access.
type Inbox struct {
	inEffects            bool
	events               []Alert
	latest, acknowledged int64
}

func (q *Inbox) Snapshot() Unread {
	if len(q.events) == 0 {
		return Unread{}
	}
	first := q.events[0]
	return Unread{
		Events: slices.Clone(q.events), Through: q.latest,
		Dropped: first.ID - first.Count - q.acknowledged,
	}
}

func (q *Inbox) Ack(through int64) error {
	if through <= 0 || through > q.latest {
		return errors.New("expected a positive event ID from this session")
	}
	if through <= q.acknowledged {
		return nil
	}
	q.acknowledged = through
	i := 0
	for i < len(q.events) && q.events[i].ID <= through {
		i++
	}
	q.events = slices.Delete(q.events, 0, i)
	if len(q.events) != 0 {
		first := &q.events[0]
		first.Count = min(first.Count, first.ID-through)
	}
	return nil
}

func (q *Inbox) record(line string, room *Room) {
	lower := strings.ToLower(line)
	// The short effects listing uses bare names. Outside this block
	// "Яд" could just be an item in a room or a skill in a list.
	if lower == "вы находитесь под действием эффектов:" {
		q.inEffects = true
		return
	}
	if lower == "" {
		q.inEffects = false
		return
	}
	zone := resetZones[strings.TrimRight(lower, ".!")]
	kind := "zone_reset"
	if zone == "" {
		kind = alertKind(lower)
		if kind == "" && q.inEffects {
			kind = harmfulEffects[lower]
		}
	}
	if kind == "" {
		return
	}
	text := alertText(line)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	q.latest++
	if n := len(q.events); n > 0 && zone == "" && text == line {
		last := &q.events[n-1]
		if last.Text == line && last.Kind == kind {
			last.ID, last.Count, last.ReceivedAt = q.latest, last.Count+1, now
			return
		}
	}
	if len(q.events) == maxAlerts {
		q.events = slices.Delete(q.events, 0, 1)
	}
	event := Alert{ID: q.latest, Kind: kind, Text: text, Count: 1, ReceivedAt: now, Zone: zone}
	if zone != "" && room != nil {
		event.LastRoom = alertText(room.Title)
	}
	q.events = append(q.events, event)
}

func alertText(line string) string {
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, line)
	if utf8.RuneCountInString(line) > maxAlertRunes {
		line = string([]rune(line)[:maxAlertRunes]) + "…"
	}
	// A short substring can otherwise retain the entire input buffer.
	return strings.Clone(line)
}
