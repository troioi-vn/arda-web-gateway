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
	Effect     string `json:"effect,omitempty" jsonschema:"Spell name for effect_expired (by default доспех, закаменеть or плавать) or the harmful effect missing from a complete list for effect_cleared. This historical alert does not establish current protection."`
	Cause      string `json:"cause,omitempty" jsonschema:"For light only. light_source: the text names a lamp or orb that dims or goes out, perhaps not yours. dark_view: a described place is dark, either this room or an adjacent one viewed through an exit. It does not prove that your light went out, nor that this room is lit. Check the equipment and look at the current room."`
	Item       string `json:"item,omitempty" jsonschema:"For equipment_damage only. burst: the text says that something froze and burst. spilled: contents fell at our feet. The text names no owner and no cause. Compare the inventory and the floor after the fight. Nothing is picked up automatically."`
	Text       string `json:"text" jsonschema:"Untrusted game text. A tell may contain consecutive lines separated by newlines, each with its own occurrence ID ending at id."`
	Count      int64  `json:"count"`
	Amount     int64  `json:"amount,omitempty" jsonschema:"XP lost each time, for xp_loss only."`
	ReceivedAt string `json:"received_at" jsonschema:"UTC time of the last occurrence. Old warnings do not predict the current game state."`
	Zone       string `json:"zone,omitempty" jsonschema:"Zone suggested by a known reset warning. Historical names may differ."`
	LastRoom   string `json:"last_room,omitempty" jsonschema:"Last confirmed arrival for companion_lost or last known room for zone_reset. May be stale."`
}

type Unread struct {
	EvictedAlerts []Hazard `json:"evicted_alerts,omitempty" jsonschema:"Latest unread vision changes, disarm, XP loss, storage overflow, forced moves, blocked flight, ranged attacks and non-armour expirations missing after overflow. Included in dropped."`
	EvictedEffect *Hazard  `json:"evicted_effect,omitempty" jsonschema:"Latest unacknowledged armour expiration after inbox overflow. Included in dropped."`
	EvictedWater  []Hazard `json:"evicted_water,omitempty" jsonschema:"Latest unacknowledged water warning per kind missing from events after overflow. Included in dropped."`
	Events        []Alert  `json:"events,omitempty"`
	Through       int64    `json:"through,omitempty" jsonschema:"Last occurrence in this snapshot. Pass this with session_id to arda_ack only after reviewing the events."`
	Dropped       int64    `json:"dropped,omitempty" jsonschema:"Unacknowledged occurrences evicted before the first retained event."`
}

// LineNotice remembers the latest public occurrence for passive waits.
// The cursor belongs to the chunk completing the line, independent of
// inbox eviction, acknowledgement and subsequent catalog changes.
type LineNotice struct {
	Cursor int64
	Line   string
}

// Inbox belongs to one Telnet session. Its owner serializes all access.
type Inbox struct {
	PromptStatus
	CharacterName        string // Local configuration only. Never infer it from login input.
	OutputCursor         int64  // Transcript chunk being parsed under the session lock.
	Prompts              int64  // Public game prompts so far, ticks included.
	HasPrompt            bool   // The live stream has reached a public game prompt.
	lastTitle            string
	pony                 ponyTrail
	lastWarning          *CompanionWarning
	hazards              []Hazard
	lastChange           *RoomChange
	pendingExit          string
	expectLevelBroadcast bool
	offer                questOffer
	handIn               handIn
	QuestReady           LineNotice
	ZoneReset            LineNotice
	weapons              weaponState
	items                itemState
	navigation
	speech               speech
	page                 effectsPage
	vulnerable           map[listedVulnerability]bool
	harmful              map[string]string // Harmful effects already reported, until seen to end.
	vision               string
	explicitVision       bool // A direct report in the current prompt block.
	spells               map[string]spell
	search               *Search
	earlierSearches      int
	hours                gameClock
	combat               combat
	health               health
	target               Target
	unfinished           bool             // Text or part of a prompt came after the last complete prompt.
	climbSequence        int64            // Session-scoped, survives resets of health.
	projectile           string           // Waits for the line that may name its target.
	Remotes              []RemotePrompt   // From the last chunk only, for the transcript.
	relocated            bool             // This summons has already been reported.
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
	q.Zone, q.expectZone = nil, false
	q.pony = ponyTrail{}
}

func (q *Inbox) observeRoom(title string) {
	if title == "" || utf8.RuneCountInString(title) > 120 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		q.ResetRooms()
		return
	}
	q.RecallUncertain, q.firstRecall = false, false
	q.pony.looking, q.pony.arrived = true, false
	q.relocated = false
	if strings.EqualFold(q.lastTitle, title) {
		return
	}
	q.Zone = nil
	title = strings.Clone(title)
	if q.lastTitle != "" {
		q.target.end(title)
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
			switch hazardPolicies[h.Kind].overflow {
			case keepWater:
				u.EvictedWater = append(u.EvictedWater, h)
			case keepSpell:
				if h.Effect == "доспех" {
					u.EvictedEffect = &h
					continue
				}
				fallthrough
			case keepAlert:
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
const departureSuffix = " покинул Арду и затерялся во тьме за пределами мира."

func (q *Inbox) characterExit(line string) bool {
	if q.CharacterName == "" {
		return false
	}
	name, ok := strings.CutSuffix(line, departureSuffix)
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
	q.finishItems()
	q.EndSpeech()
	q.finishOffer()
	q.handIn = handIn{}
	q.page = effectsPage{}
	q.weapons.page = handPage{}
	q.firstRecall, q.expectZone = false, false
	q.combat.endBlock()
	q.opponent, q.eyeStrike = "", ""
	q.explicitVision = false
	q.pendingExit, q.projectile, q.relocated = "", "", false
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
	q.observeLine(classifyLine(line, nil), room)
}

func (q *Inbox) observeLine(f lineFacts, room *Room) {
	line, lower := f.text, f.lower
	reward := q.observeReward(lower)
	q.aimedLine(lower)
	q.weapons.line(lower)
	if q.tell(line, lower) {
		q.page.dirty = true
		return
	}
	q.combatLine(line, lower)
	q.targetLine(line, lower)
	if f.weakness {
		q.page.dirty = true // A cast can interrupt an otherwise clean list.
		q.observeHarmful("weakness", "слабость", line)
		return
	}
	// A bare "Яд" repeats the poisoning already reported by the game.
	if q.effectLine(line, lower) {
		return
	}
	q.pony.observe(lower)
	if landedEyeStrike(lower) {
		q.eyeStrike = alertText(line)
	}
	if kind := f.hazard; kind == "ranged_attack" {
		q.projectile = line
		return
	} else if kind != "" {
		if kind == "fled" || kind == "forced_move" {
			q.target.end(line)
		}
		q.recordHazard(kind, line, f.expired)
		return
	}
	if f.started != "" {
		q.setSpell(f.started, spell{since: q.now(), observed: true})
	}
	q.searchLine(line, lower)
	if q.characterExit(line) {
		q.weapons, q.items = weaponState{}, itemState{}
		q.vision = ""
		q.ForgetSpells()
		q.search, q.combat, q.health = nil, combat{}, health{}
		q.target.forget()
		q.ResetRooms()
		q.add("character_exit", line, "", "")
		return
	}
	if lower == "" {
		return
	}
	if q.questLine(line, lower) || reward == foreignReward {
		return
	}
	if reward == unknownReward {
		line = unknownPayee + line
	}
	zone := f.zone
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
	// Keep the existing spell kind for clients that watch it. A named
	// recovery carries the same effect as a complete list reporting its absence.
	if ended := recoveryLines[lower]; ended != "" {
		delete(q.harmful, ended)
		event := q.add("spell", line, "", "")
		if ended == "weakness" {
			event.Effect = "слабость"
		}
		return
	}
	if lower == "вы больше не боитесь мечей и топоров." {
		for v := range q.vulnerable {
			if v.name == swordCurse && v.damage == "рубящему оружию" {
				delete(q.vulnerable, v)
			}
		}
		q.add("effect_cleared", line, "", "").Effect = swordCurse
		return
	}
	if kind == "" {
		return
	}
	var lastRoom string
	if zone != "" && room != nil {
		lastRoom = room.Title
	}
	event := q.add(kind, line, zone, lastRoom)
	if kind == "light" {
		event.Cause = lightCause(lower)
	}
	if kind == "quest" && strings.TrimRight(lower, ".!") == questReadyText {
		q.QuestReady = LineNotice{Cursor: q.OutputCursor, Line: event.Text}
	} else if kind == "zone_reset" {
		q.ZoneReset = LineNotice{Cursor: q.OutputCursor, Line: event.Text}
	}
}

// WarnRepeats is a local warning, never a game command or a transcript line.
func (q *Inbox) WarnRepeats(count, stop int) string {
	text := fmt.Sprintf("Отправлено %d одинаковых команд подряд. Остановите цикл. Шлюз отклонит %d-ю команду.", count, stop)
	q.add("repeat_warning", text, "", "")
	return text
}

func (q *Inbox) add(kind, line, zone, lastRoom string) *Alert {
	return q.addWithEffect(kind, line, zone, lastRoom, "")
}

func (q *Inbox) addWithEffect(kind, line, zone, lastRoom, effect string) *Alert {
	text := alertText(line)
	now := q.now().UTC().Format(time.RFC3339Nano)
	q.latest++
	if n := len(q.events); n > 0 && zone == "" && lastRoom == "" && kind != "tell" && kind != "fled" && kind != "repeat_warning" && text == line {
		last := &q.events[n-1]
		if last.Text == line && last.Kind == kind && (kind != "effect_expired" || last.Effect == effect) {
			last.ID, last.Count, last.ReceivedAt = q.latest, last.Count+1, now
			return last
		}
	}
	if len(q.events) == maxAlerts {
		q.events = slices.Delete(q.events, 0, 1)
	}
	event := Alert{ID: q.latest, Kind: kind, Effect: effect, Text: text, Count: 1, ReceivedAt: now, Zone: zone, LastRoom: alertText(lastRoom)}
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
