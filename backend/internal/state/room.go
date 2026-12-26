package state

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	PositionUnknown     = "unknown"
	PositionStanding    = "standing"
	PositionResting     = "resting"
	PositionSleeping    = "sleeping"
	PositionFighting    = "fighting"
	PositionUnconscious = "unconscious"
)

// Fight comes from the prompt, so it is as current as the last prompt.
type Fight struct {
	Opponent  string `json:"opponent"`
	Condition string `json:"condition,omitempty"`
}

type Exit struct {
	Direction string `json:"direction"`
	Closed    bool   `json:"closed"`
}

type RoomLine struct {
	QuestTarget bool   `json:"quest_target,omitempty" jsonschema:"Explicit [ЦЕЛЬ] prefix in a complete non-stale room description. Check seen_at. Never inferred from quest text."`
	Text        string `json:"text"`
	Count       int    `json:"count"`
	Kind        string `json:"kind,omitempty" jsonschema:"creature or item from ANSI color, explicit target tags or recognized remains. Omitted when unsure."`
}

// Room is a dated snapshot of the last room description.
type Room struct {
	Title       string     `json:"title,omitempty"`
	Exits       []Exit     `json:"exits"`
	Contents    []RoomLine `json:"contents" jsonschema:"Lines after the exits, grouped by count. May include events. A confirmed death or departure can reduce one count. Check stale before relying on it."`
	SeenAt      string     `json:"seen_at"`
	Partial     bool       `json:"partial" jsonschema:"True until the prompt that ends the description arrives."`
	Stale       bool       `json:"stale" jsonschema:"An action or observed event made the description unreliable. False does not prove nothing changed."`
	StaleReason string     `json:"stale_reason,omitempty" jsonschema:"Reason for stale. Commands only record intent. A zone_reset_warning cannot confirm a reset. Compare seen_at across reads."`
	Changes     []string   `json:"changes,omitempty" jsonschema:"Latest arrivals, departures and door changes since seen_at."`

	// A confirmed kill changes the snapshot but leaves the other counts
	// usable briefly. Any uncertainty closes this window until a new look.
	adjustUntil time.Time
}

const maxRoomChanges = 10

var (
	// The hyphen covers "куда-то" and diagonals such as "северо-восток".
	exitRegex  = regexp.MustCompile(`\[?\p{L}+(?:-\p{L}+)*\]?`)
	countRegex = regexp.MustCompile(`^(.*\S)\s+\((\d{1,4})\)$`)
	// Lines that outdate a room: creatures that walk, fly, swim or flee, and
	// doors that someone opens or closes.
	changeRegex = regexp.MustCompile(`(?i)^\S.{0,80} (?:` +
		`(?:(?P<arrival>при(?:ш[её]л|шл[аои]|летел[аои]?|полз(?:л[аои])?|бежал[аои]?)|в(?:летел|плыл|бежал)[аои]?)|` +
		`(?P<departure>уход(?:ит|ят)|улета[ею]т|уплыва[ею]т|уполза[ею]т|убега[ею]т)|(?P<occupant_motion>летит|летят|плыв[уеё]т))` +
		` (?:(?:с|со|на|из|в) \p{L}+(?:-\p{L}+)?|вверх|вниз|сверху|снизу|откуда-то|куда-то)\.|` +
		`(?P<departure>улепетыва[ею]т прочь!|исчеза[ею]т\.)|(?P<arrival>появля[ею]тся\.)|` +
		// The object isn't necessarily a door.
		`(?P<open_close>(?:закрыва|открыва|запира|отпира)[ею]те? .{1,60}\.|` +
		`(?:закрыл|открыл)[аои]? .{1,40} с обратной стороны\.))$`)
	// These are whole speech and social messages. A verb or a name on
	// its own is not enough to discard a creature description.
	socialLine = regexp.MustCompile(`^[\p{L}-]+(?: [\p{L}-]+){0,5} (?:` +
		`(?:говорит|спрашивает|восклицает|кричит|шепчет|отвечает) ['"«].*['"»]|` +
		`(?:недоуменно смотрит на вас|презрительно отвернул(?:ся|ась) от вас|улыбнул(?:ся|ась) вам|заплакал[ао]?)\.)$`)
	barrierLine   = regexp.MustCompile(`^.{1,80} закрыва[ею]т проход(?: .{1,60})?\.$`)
	haloLine      = regexp.MustCompile(`(?i)^[\p{L}-]+(?: [\p{L}-]+){0,4} окружен[ао]? светящимся ореолом[.!]?$`)
	remainsLine   = regexp.MustCompile(`(?i)^(?:лужица крови вытекла из чьего-то трупа|(?:отрубленная|отрезанная) (?:нога|рука|голова) [\p{L}-]+(?: [\p{L}-]+){0,4} валяется здесь|труп [\p{L}-]+(?: [\p{L}-]+){0,4} лежит (?:здесь|тут))[.!]?$`)
	scoreLine     = regexp.MustCompile(`^сложение\s*:`)
	scorePosition = regexp.MustCompile(`(?i)^сложение\s*:.*\)\s+вы (стоите|отдыхаете|спите|оглушены)(?:\s|$)`)
)

var scorePositions = map[string]string{
	"стоите": PositionStanding, "отдыхаете": PositionResting, "спите": PositionSleeping, "оглушены": PositionUnconscious,
}

// The start of each line is enough. Punctuation varies between captures.
var positionLines = []struct{ prefix, position string }{
	{"вы прилегли отдохнуть", PositionResting},
	{"вы присели отдохнуть", PositionResting},
	{"вы уже отдыхаете", PositionResting},
	{"вы слишком расслаб", PositionResting},
	{"вы легли на землю и погрузились в сон", PositionSleeping},
	{"вы уже спите", PositionSleeping},
	{"вы проснулись и встали", PositionStanding},
	{"вы уже стоите", PositionStanding},
	{"тяжело вздохнув, вы встаете", PositionStanding},
	{"вам очень плохо, и вы не в состоянии", PositionUnconscious},
	{"невозможно, вас сильно оглушило", PositionUnconscious},
}

func parseExits(line string) []Exit {
	_, list, _ := strings.Cut(line, ":")
	exits := []Exit{} // An empty list is [] in JSON, a nil slice would be null.
	for _, token := range exitRegex.FindAllString(list, -1) {
		name := strings.Trim(token, "[]")
		if strings.EqualFold(name, "нет") || strings.EqualFold(name, "none") {
			continue
		}
		exits = append(exits, Exit{Direction: name, Closed: strings.HasPrefix(token, "[")})
	}
	return exits
}

func (r *Room) add(line string, st style, allowTarget bool) {
	item := RoomLine{Text: line, Count: 1}
	if m := countRegex.FindStringSubmatch(line); m != nil {
		item.Text = m[1]
		item.Count, _ = strconv.Atoi(m[2])
	}
	switch st {
	case creatureStyle:
		item.Kind = "creature"
	case itemStyle:
		item.Kind = "item"
	}
	// A long description wraps in the middle of a sentence.
	first, _ := utf8.DecodeRuneInString(line)
	if n := len(r.Contents); n > 0 && unicode.IsLower(first) {
		last := &r.Contents[n-1]
		if last.Count == 1 && !strings.ContainsAny(last.Text[len(last.Text)-1:], ".!?)") {
			item.Text = last.Text + " " + item.Text
			item.Kind = last.Kind
			allowTarget = allowTarget && last.QuestTarget
			r.Contents = r.Contents[:n-1]
		}
	}
	if haloLine.MatchString(item.Text) {
		return
	}
	if remainsLine.MatchString(item.Text) {
		item.Kind = "item"
	}
	if allowTarget && item.Kind != "item" && item.Count > 0 && markedOccupant(item.Text) {
		item.Kind, item.QuestTarget = "creature", true
	}
	for i := range r.Contents {
		if r.Contents[i].Text == item.Text && r.Contents[i].Kind == item.Kind {
			r.Contents[i].Count += item.Count
			return
		}
	}
	r.Contents = append(r.Contents, item)
}

const forcedMove = "forced_move"

// A command can make the room unreliable before an answer arrives.
// Keep the short adjustment window for a confirmed kill only.
func (r *Room) markStale(reason string) {
	if r.StaleReason == forcedMove {
		return // Nothing that follows makes the old room any more current.
	}
	r.Stale, r.StaleReason = true, reason
}

func (r *Room) invalidate(reason string) {
	r.markStale(reason)
	r.adjustUntil = time.Time{}
}

func changeReason(line string) string {
	for i, part := range changeRegex.FindStringSubmatch(line) {
		if i > 0 && part != "" {
			return changeRegex.SubexpNames()[i]
		}
	}
	return ""
}

func (r *Room) change(line, reason string) {
	if r.StaleReason == "movement_command" {
		reason = r.StaleReason // The doubt about our own place outweighs a passer-by.
	}
	r.invalidate(reason)
	r.Changes = append(r.Changes, line)
	if extra := len(r.Changes) - maxRoomChanges; extra > 0 {
		r.Changes = r.Changes[extra:]
	}
}

// clone gives readers their own slices, since the parser keeps editing.
func (r *Room) clone() *Room {
	if r == nil {
		return nil
	}
	c := *r
	c.Exits, c.Contents, c.Changes = slices.Clone(r.Exits), slices.Clone(r.Contents), slices.Clone(r.Changes)
	if c.Stale || c.Partial || c.Title == "" {
		c.ClearQuestTargets()
	}
	return &c
}

// The unqualified где reply can start on a new line. Keep only a
// discriminator, never names, room names or the list itself.
var (
	zoneHeading = regexp.MustCompile(`^В зоне [А-ЯЁ][А-ЯЁа-яё -]{0,79} \([A-Za-z][A-Za-z -]{0,79}\) сейчас находятся:$`)
	zoneEntry   = regexp.MustCompile(`^([А-ЯЁ][а-яё-]{1,35} +)[А-ЯЁ][А-ЯЁа-яё .,()-]{0,99}$`)
)

func isZoneEntry(line string) bool {
	// The server pads the name to 37 characters before CP1251 decoding.
	m := zoneEntry.FindStringSubmatch(line)
	return m != nil && utf8.RuneCountInString(m[1]) == 37
}

// scanLine updates the room and position from one complete line.
func (p *Parser) scanLine(raw styled, delta *Delta) {
	line := strings.TrimSpace(raw.text)
	allowTarget := !p.skipAlert
	public := p.inbox != nil && !p.skipAlert
	if public {
		p.inbox.record(line, p.room)
	}
	lower := strings.ToLower(line)
	p.block.help.line(line, lower, p.skipAlert)
	p.skipAlert = false
	afterBlank := p.afterBlank
	p.afterBlank = line == ""
	if line == "" {
		return
	}
	b := &p.block
	if action := searchStarts[lower]; action != "" {
		p.searching, b.searchBegan = action, true
	} else if result := searchResult(p.searching, lower); result != "" {
		// An interruption opens the answer to the command that caused it.
		p.searching, b.searchEnded = "", !b.searchBegan && result != "interrupted"
	}
	if climbPractice.MatchString(lower) {
		b.practised = true
	} else if climbFall.MatchString(lower) {
		b.fell = line
	}
	if b.helpLine(lower) {
		b.seenLine = true
		return
	}
	if !b.seenLine && zoneHeading.MatchString(line) {
		b.seenLine, b.zoneHeader = true, true
		return
	}
	if b.zoneHeader && isZoneEntry(line) {
		if b.confirmation != ZoneList {
			b.confirm(ZoneList)
		}
		return
	}
	// These short replies must stand alone. A quoted or conflicting
	// second line cannot vouch for a pending spell or effects request.
	if b.noEffects || b.spellFailure != "" {
		b.confirmation = Conflicting
	}
	if !b.seenLine {
		b.seenLine, b.trail = true, trailReply(lower)
		switch lower {
		case effectsHeading:
			b.effects = true
		case noEffectsLine:
			b.effects, b.noEffects = true, true
		case "на середине фразы волшебная сила покинула вас.", "вы не смогли сконцентрироваться.",
			"что-то отвлекло вас, и заклинание не удалось.",
			"что-то отвлекло вас и заклинание не удалось.", // Older logs.
			"камешек закатился в вашу обувь и помешал сосредоточиться.":
			if b.newlines == 0 {
				b.spellFailure = line
			}
		case "не удалось.":
			b.refused = b.newlines == 0
		default:
			b.lashHit = b.newlines == 0 && ownLash(lower)
		}
	}
	if tellPrefix.MatchString(lower) || socialLine.MatchString(lower) {
		// Even a bold white whisper must not become a persisted room title.
		return
	}
	if kind := lineKind(lower); kind != "" {
		delta.Events = append(delta.Events, Event{Kind: kind, Line: line})
		if kind == Dead {
			// The character wakes elsewhere, in a position the text doesn't give.
			p.position, p.room, p.death = "", nil, deathEvidence{}
			if public {
				p.inbox.ResetRooms()
				p.inbox.ForgetSpells()
				p.inbox.combat = combat{}
			}
		}
		if kind == TargetGone && p.room != nil && (p.block.attackTarget != "" || p.room.hasQuestTarget()) {
			p.room.invalidate("target_gone")
		}
		if kind == NoFight {
			// A delayed skill reply can precede the next plain room title.
			return
		}
	}
	if spellStarts[lower] != "" || weatherLines[lower] || trailReply(lower) != "" {
		return // Neither an occupant nor somebody leaving.
	}
	switch hazardKind(lower) {
	case "in_water", "effect_expired", "blinded", "sight_restored", "disarmed", "storage_full", "flee_impossible":
		return // A warning between exits and the prompt is not an occupant.
	case "forced_move":
		// We fell somewhere without a title or exits. The old exits are gone,
		// and so is the old location. Only the next description restores them.
		p.roomTitle, p.publicTitle = "", false
		delta.Location, delta.clearLocation = "", true
		if p.room != nil {
			p.room.invalidate(forcedMove)
			p.room.Exits, p.room.Contents = []Exit{}, []RoomLine{}
		}
		return
	case "swimming":
		p.roomTitle, p.publicTitle = "", false
		if p.room != nil {
			p.room.invalidate("swimming")
		}
		return
	}
	if p.scanDeath(line) {
		return
	}
	for _, known := range positionLines {
		if strings.HasPrefix(lower, known.prefix) {
			p.position = known.position
		}
	}
	if scoreLine.MatchString(lower) {
		p.block.score = true
	}
	switch lower {
	case "тяжело вздохнув, вы встаете.", "тяжело вздохнув, вы встаёте.":
		p.block.stood = true
	case "вы отказались от задания!":
		p.block.confirm(QuestCancelled)
	case "успешно сохранен.", "успешно сохранён.":
		p.block.confirm(Saved)
	case "ничего не произошло. видимо, в этом странном месте подобная магия не действует.":
		if p.block.confirmation != NoConfirmation {
			p.block.confirmation = Conflicting
		}
		p.block.recallFailure = line
	}
	if m := scorePosition.FindStringSubmatch(lower); m != nil {
		p.position = scorePositions[m[1]]
	}

	if p.room != nil && questReplaced.MatchString(lower) && p.room.hasQuestTarget() {
		p.room.invalidate("quest_changed")
	}
	st, uniform := raw.dominant()
	change := changeReason(line)
	// "(Серая Аура)Ель закрывает проход своими ветвями." stands in the room
	// and closes no door. Nobody who acts is shown with an aura.
	if change == "open_close" && (occupantTags.FindString(line) != "" || p.room != nil && p.room.Partial && barrierLine.MatchString(lower)) {
		change = ""
	}
	switch {
	case strings.HasPrefix(lower, "выходы:"), strings.HasPrefix(lower, "exits:"):
		if public {
			if p.publicTitle {
				p.inbox.observeRoom(p.roomTitle)
			} else {
				p.inbox.ResetRooms()
			}
		}
		// Never combine old location and new exits. An orphan exits line
		// alone at the start of a session cannot establish a location.
		if p.roomTitle == "" && p.room != nil && p.room.Title != "" {
			delta.clearLocation = true
		}
		delta.Location = p.roomTitle
		p.death = deathEvidence{}
		p.block.attackTarget = ""
		now := time.Now()
		p.room = &Room{Title: p.roomTitle, Exits: parseExits(line), Contents: []RoomLine{},
			SeenAt: now.UTC().Format(time.RFC3339Nano), Partial: true, adjustUntil: now.Add(time.Minute)}
		p.roomTitle, p.publicTitle = "", false
	case strings.HasPrefix(lower, "нажмите [") || strings.HasPrefix(line, "*:"):
		p.roomTitle, p.publicTitle = "", false
	case strings.TrimRight(lower, ".!") == "темно хоть глаз выколи":
		// The game gives no title or exits in darkness. Forget the old
		// description and the persistent fallback in the same update.
		p.room, p.roomTitle, p.publicTitle, p.death = nil, "", false, deathEvidence{}
		delta.Location, delta.clearLocation = "", true
		if public {
			p.inbox.ResetRooms()
		}
	case resetZones[strings.TrimRight(lower, ".!")] != "":
		if p.room != nil {
			p.room.invalidate("zone_reset_warning")
		}
	case strings.HasPrefix(lower, "вы убегаете из битвы"), strings.HasPrefix(lower, "вы убежали из битвы"):
		// The next room starts here, so nothing above can be its title.
		p.roomTitle, p.publicTitle = "", false
		p.position = PositionStanding
		if p.room != nil {
			p.room.invalidate("fled")
		}
	case change != "":
		if p.room != nil {
			// A departure is the last adjustment we can make from a
			// fresh look. In combat we cannot tell which creature left.
			if !p.room.Stale && !p.room.Partial && p.room.Title != "" &&
				p.fight == nil && p.death.name == "" && time.Now().Before(p.room.adjustUntil) {
				if name, _, ok := strings.Cut(lower, " уходит "); ok && name != "кто-то" {
					p.room.removeOne(name)
				}
			}
			p.room.change(line, change)
		}
	default:
		// A second room can follow the first without an intervening prompt.
		// Keep ordinary contents until new exits actually confirm the title.
		partial := p.room != nil && p.room.Partial && p.room.StaleReason != forcedMove
		if partial {
			// A long stack of coloured markers can outweigh the occupant.
			// Classify the body independently, retaining the whole line.
			if tags := occupantTags.FindString(line); strings.Contains(tags, "[ЦЕЛЬ]") {
				start := strings.Index(raw.text, line) + len(tags)
				st, _ = raw.slice(start, len(raw.text)).dominant()
			}
			p.room.add(line, st, allowTarget)
		}
		if uniform && st == titleStyle {
			p.roomTitle, p.publicTitle = line, public
		} else if (!partial || afterBlank) && p.roomTitle == "" && isLikelyLocation(line) {
			p.roomTitle, p.publicTitle = line, public
		}
	}
}

// Remember a title across reads, but only publish it once exits confirm a room.
func (p *Parser) scanBlock(block styled, delta *Delta) {
	for start := 0; start < len(block.text); {
		end := len(block.text)
		if i := strings.IndexByte(block.text[start:], '\n'); i >= 0 {
			end = start + i
		}
		p.scanLine(block.slice(start, end), delta)
		start = end + 1
	}
}

func isLikelyLocation(line string) bool {
	first, _ := utf8.DecodeRuneInString(line)
	if !unicode.IsUpper(first) || !unicode.Is(unicode.Cyrillic, first) ||
		utf8.RuneCountInString(line) > 80 || strings.ContainsAny(line, ":|/<>!?()[]") {
		return false
	}
	return !strings.HasPrefix(line, "Вы ") && !strings.HasPrefix(line, "Вас ") &&
		!strings.HasPrefix(line, "Ваш") && !strings.Contains(line, " говорит ")
}
