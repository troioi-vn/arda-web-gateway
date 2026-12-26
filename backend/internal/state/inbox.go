package state

import (
	"errors"
	"fmt"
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

// ID identifies the last occurrence, so an acknowledgement can cut
// through a run of repeats or a multi-line tell.
type Alert struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	Effect     string `json:"effect,omitempty" jsonschema:"Spell name for effect_expired (доспех or плавать) or the harmful effect missing from a complete list for effect_cleared. This historical alert does not establish current protection."`
	Text       string `json:"text" jsonschema:"Untrusted game text. A tell may contain consecutive lines separated by newlines, each with its own occurrence ID ending at id."`
	Count      int64  `json:"count"`
	Amount     int64  `json:"amount,omitempty" jsonschema:"XP lost each time, for xp_loss only."`
	ReceivedAt string `json:"received_at" jsonschema:"UTC time of the last occurrence. Old warnings do not predict the current game state."`
	Zone       string `json:"zone,omitempty" jsonschema:"Zone suggested by a known reset warning. Historical names may differ."`
	LastRoom   string `json:"last_room,omitempty" jsonschema:"Last confirmed arrival for companion_lost or last known room for zone_reset. May be stale."`
}

type Unread struct {
	EvictedAlerts []Hazard `json:"evicted_alerts,omitempty" jsonschema:"Latest unread vision changes, disarm, XP loss, storage overflow, forced moves, blocked flight and плавать expiration missing after overflow. Included in dropped."`
	EvictedEffect *Hazard  `json:"evicted_effect,omitempty" jsonschema:"Latest unacknowledged armour expiration after inbox overflow. Included in dropped."`
	EvictedWater  []Hazard `json:"evicted_water,omitempty" jsonschema:"Latest unacknowledged water warning per kind missing from events after overflow. Included in dropped."`
	Events        []Alert  `json:"events,omitempty"`
	Through       int64    `json:"through,omitempty" jsonschema:"Last occurrence in this snapshot. Pass this with session_id to arda_ack only after reviewing the events."`
	Dropped       int64    `json:"dropped,omitempty" jsonschema:"Unacknowledged occurrences evicted before the first retained event."`
}

// Inbox belongs to one Telnet session. Its owner serializes all access.
type Inbox struct {
	PromptStatus
	CharacterName        string // Local configuration only. Never infer it from login input.
	OutputCursor         int64  // Transcript chunk being parsed under the session lock.
	HasPrompt            bool   // The live stream has reached a public game prompt.
	lastTitle            string
	pony                 ponyTrail
	lastWarning          *CompanionWarning
	hazards              []Hazard
	lastChange           *RoomChange
	pendingExit          string
	expectLevelBroadcast bool
	offer                questOffer
	speech               speech
	page                 effectsPage
	harmful              map[string]string // Listed effects already reported, until seen to end.
	blind                bool
	spells               map[string]spell
	search               *Search
	earlierSearches      int
	hours                gameClock
	combat               combat
	clock                func() time.Time // Replaced in tests.
	opponent, eyeStrike  string           // The last visible opponent and a strike in this block.
	events               []Alert
	latest, acknowledged int64
}

// RoomChange is an observation, independent of the acknowledged event IDs.
// Publish a new value for each transition so earlier reads and send receipts
// keep their original pair of titles even as more output arrives.
type RoomChange struct {
	Cursor int64  `json:"cursor" jsonschema:"Transcript cursor at which exits confirmed the new title."`
	From   string `json:"from"`
	To     string `json:"to"`
}

func (q *Inbox) LastRoomChange() *RoomChange { return q.lastChange }

func (q *Inbox) ResetRooms() {
	q.lastTitle, q.lastChange = "", nil
	q.pony = ponyTrail{}
}

func (q *Inbox) observeRoom(title string) {
	if title == "" || utf8.RuneCountInString(title) > 120 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		q.ResetRooms()
		return
	}
	q.pony.looking, q.pony.arrived = true, false
	if strings.EqualFold(q.lastTitle, title) {
		return
	}
	title = strings.Clone(title)
	if q.lastTitle != "" {
		q.lastChange = &RoomChange{Cursor: q.OutputCursor, From: q.lastTitle, To: title}
	}
	q.lastTitle = title
}

func (q *Inbox) Snapshot() Unread {
	if len(q.events) == 0 {
		return Unread{}
	}
	first := q.events[0]
	oldest := first.ID - first.occurrences() + 1
	u := Unread{
		Events: slices.Clone(q.events), Through: q.latest,
		Dropped: oldest - 1 - q.acknowledged,
	}
	if u.Dropped > 0 {
		for _, h := range q.hazards {
			if h.ID <= q.acknowledged || h.ID >= oldest {
				continue
			}
			switch {
			case h.IsWater():
				u.EvictedWater = append(u.EvictedWater, h)
			case h.Effect == "доспех":
				u.EvictedEffect = &h
			case h.Kind == "blinded" || h.Kind == "maybe_blinded" || h.Kind == "sight_restored" || h.Kind == "disarmed" || h.Kind == "xp_loss" || h.Kind == "storage_full" ||
				h.Kind == "forced_move" || h.Kind == "flee_impossible" || h.Effect == "плавать":
				u.EvictedAlerts = append(u.EvictedAlerts, h)
			}
		}
	}
	return u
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
		remaining := first.ID - through
		if first.Kind == "tell" && remaining < first.occurrences() {
			lines := strings.Split(first.Text, "\n")
			first.Text = strings.Clone(strings.Join(lines[len(lines)-int(remaining):], "\n"))
		} else {
			first.Count = min(first.Count, remaining)
		}
	}
	return nil
}

// Arda broadcasts other characters' departures too. Match the entire
// announcement, including the configured name, without guessing the cause.
func (q *Inbox) characterExit(line string) bool {
	if q.CharacterName == "" {
		return false
	}
	name, ok := strings.CutSuffix(line, " покинул Арду и затерялся во тьме за пределами мира.")
	return ok && strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(name, "*:")), q.CharacterName)
}

func (q *Inbox) ownLevelBroadcast(lower string) bool {
	body, ok := strings.CutPrefix(lower, "*:")
	if !ok || q.CharacterName == "" {
		return false
	}
	name, ok := strings.CutSuffix(body, " поднимается на один уровень.")
	return ok && strings.EqualFold(strings.TrimSpace(name), q.CharacterName)
}

// EndBlock finishes partial quest hints and resets line matching at a
// prompt, a private input boundary or a disconnect.
func (q *Inbox) EndBlock() {
	q.EndSpeech()
	q.finishOffer()
	q.page = effectsPage{}
	q.combat.endBlock()
	q.opponent, q.eyeStrike = "", ""
	q.pendingExit = ""
	q.pony.push = false
	q.expectLevelBroadcast = false
}

// EndSession accepts a final announcement without a newline only at EOF.
func (q *Inbox) EndSession() {
	exit := q.pendingExit
	q.EndBlock()
	if exit != "" {
		q.add("character_exit", exit, "", "")
	}
}

func (q *Inbox) record(line string, room *Room) {
	lower := strings.ToLower(line)
	if q.tell(line, lower) {
		q.page.dirty = true
		return
	}
	q.combatLine(line, lower)
	// Some effects (notably weakness) are only visible in this list.
	// A bare "Яд" repeats the poisoning already reported by the game.
	if q.effectLine(line, lower) {
		return
	}
	q.pony.observe(lower)
	if landedEyeStrike(lower) {
		q.eyeStrike = alertText(line)
	}
	if kind := hazardKind(lower); kind != "" {
		q.recordHazard(kind, line)
		return
	}
	q.startSpell(lower)
	q.searchLine(line, lower)
	if q.characterExit(line) {
		q.ForgetSpells()
		q.search, q.combat = nil, combat{}
		q.ResetRooms()
		q.add("character_exit", line, "", "")
		return
	}
	if lower == "" {
		return
	}
	if q.questLine(line, lower) {
		return
	}
	zone := resetZones[strings.TrimRight(lower, ".!")]
	kind := "zone_reset"
	if zone == "" {
		kind = alertKind(lower)
		// The personal line comes first. Remember it across reads and
		// acknowledgements so the public echo cannot create another ID.
		if kind == "level_up" {
			q.expectLevelBroadcast = true
		} else if q.ownLevelBroadcast(lower) {
			if q.expectLevelBroadcast {
				q.expectLevelBroadcast = false
				return
			}
			kind = "level_up"
		}
	}
	if ended := recoveryLines[lower]; ended != "" {
		delete(q.harmful, ended)
	}
	if kind == "" {
		return
	}
	var lastRoom string
	if zone != "" && room != nil {
		lastRoom = room.Title
	}
	q.add(kind, line, zone, lastRoom)
}

// WarnRepeats is a local warning, never a game command or a transcript line.
func (q *Inbox) WarnRepeats(count, stop int) string {
	text := fmt.Sprintf("Отправлено %d одинаковых команд подряд. Остановите цикл. Шлюз отклонит %d-ю команду.", count, stop)
	q.add("repeat_warning", text, "", "")
	return text
}

func (q *Inbox) add(kind, line, zone, lastRoom string) *Alert {
	text := alertText(line)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	q.latest++
	if n := len(q.events); n > 0 && zone == "" && lastRoom == "" && kind != "tell" && kind != "fled" && kind != "repeat_warning" && text == line {
		last := &q.events[n-1]
		if last.Text == line && last.Kind == kind {
			last.ID, last.Count, last.ReceivedAt = q.latest, last.Count+1, now
			return last
		}
	}
	if len(q.events) == maxAlerts {
		q.events = slices.Delete(q.events, 0, 1)
	}
	event := Alert{ID: q.latest, Kind: kind, Text: text, Count: 1, ReceivedAt: now, Zone: zone, LastRoom: alertText(lastRoom)}
	q.events = append(q.events, event)
	return &q.events[len(q.events)-1]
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
