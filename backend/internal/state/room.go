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
	PositionSitting     = "sitting"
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
	Windows     []string   `json:"windows,omitempty" jsonschema:"Directions shown in angle brackets. One can look through a window but not walk through it. Never listed in exits."`
	Contents    []RoomLine `json:"contents" jsonschema:"Lines after the exits, grouped by count. May include events. A confirmed death or departure can reduce one count. Check stale before relying on it."`
	SeenAt      string     `json:"seen_at"`
	Partial     bool       `json:"partial" jsonschema:"True until the prompt that ends the description arrives."`
	Stale       bool       `json:"stale" jsonschema:"An action or observed event made the description unreliable. False does not prove nothing changed."`
	StaleReason string     `json:"stale_reason,omitempty" jsonschema:"Reason for stale. Commands only record intent. A zone_reset_warning cannot confirm a reset. Compare seen_at across reads."`
	Changes     []string   `json:"changes,omitempty" jsonschema:"Latest arrivals, departures and door changes since seen_at."`

	// A confirmed kill changes the snapshot but leaves the other counts
	// usable briefly. Any uncertainty closes this window until a new look.
	adjustUntil time.Time

	// ended means that an empty line has closed the list below the exits.
	ended bool

	// moves counts reasons to doubt that we are still here. The other stale
	// reasons only date the contents. A refused recall takes its own back.
	moves int
}

const maxRoomChanges = 10

var (
	// The hyphen covers "куда-то" and diagonals such as "северо-восток".
	exitRegex  = regexp.MustCompile(`[\[<]*\p{L}+(?:-\p{L}+)*[\]>]*`)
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
	scorePosition = regexp.MustCompile(`(?i)^сложение\s*:.*\)\s+вы (стоите|сидите|отдыхаете|спите|оглушены)(?:\s|$)`)
)

var scorePositions = map[string]string{
	"стоите": PositionStanding, "сидите": PositionSitting, "отдыхаете": PositionResting, "спите": PositionSleeping, "оглушены": PositionUnconscious,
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

// parseExits also returns the windows, <юг> in the game's own list. A door in
// square brackets stays an exit. An angle bracket without its pair still marks
// a window, since a doubtful way must not pass for an exit.
func parseExits(line string) (exits []Exit, windows []string) {
	_, list, _ := strings.Cut(line, ":")
	exits = []Exit{} // An empty list is [] in JSON, a nil slice would be null.
	for _, token := range exitRegex.FindAllString(list, -1) {
		name := strings.Trim(token, "[]<>")
		if strings.EqualFold(name, "нет") || strings.EqualFold(name, "none") {
			continue
		}
		if strings.ContainsAny(token, "<>") {
			windows = append(windows, name)
			continue
		}
		exits = append(exits, Exit{Direction: name, Closed: strings.HasPrefix(token, "[")})
	}
	return exits, windows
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

// roomFixtures lists things in a room that are described in the words of a
// departure. Only lines seen in play count, whole and unchanged, and only in the
// list below the exits. Like scanViews, they stay out of the live catalog.
var roomFixtures = []string{
	"большая труба выходит из пола и уходит в потолок.",
}

// fixture reports whether the line belongs to the description being read.
// The same words anywhere else keep their usual meaning.
func (r *Room) fixture(lower string) bool {
	return r != nil && r.Partial && !r.ended && r.Title != "" && r.StaleReason != forcedMove && slices.Contains(roomFixtures, lower)
}

func changeReason(line string) string {
	for i, part := range changeRegex.FindStringSubmatch(line) {
		if i > 0 && part != "" {
			return changeRegex.SubexpNames()[i]
		}
	}
	return ""
}

// clone gives readers their own slices, since the parser keeps editing.
func (r *Room) clone() *Room {
	if r == nil {
		return nil
	}
	c := *r
	c.Exits, c.Windows = slices.Clone(r.Exits), slices.Clone(r.Windows)
	c.Contents, c.Changes = slices.Clone(r.Contents), slices.Clone(r.Changes)
	if c.Stale || c.Partial || c.Title == "" {
		c.ClearQuestTargets()
	}
	return &c
}

// Remember a title across reads, but only publish it once exits confirm a room.
func (p *Parser) scanBlock(block styled, delta *Delta) {
	for start := 0; start < len(block.text); {
		end := len(block.text)
		if i := strings.IndexByte(block.text[start:], '\n'); i >= 0 {
			end = start + i
		}
		p.scanLine(block.slice(start, end), delta)
		if p.viewLine || p.viewComing() {
			p.sawView = true
		} else {
			p.ownText.WriteString(block.text[start:end] + "\n")
		}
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

// applyRoom is called only for lines that may describe or change a room.
func (p *Parser) applyRoom(f lineFacts, raw styled, delta *Delta, public, allowTarget, afterBlank bool) {
	line, lower := f.text, f.lower
	if p.room != nil && questReplaced.MatchString(lower) && p.room.hasQuestTarget() {
		p.room.invalidate("quest_changed")
	}
	st, _ := raw.dominant()
	change := changeReason(line)
	// "(Серая Аура)Ель закрывает проход своими ветвями." stands in the room
	// and closes no door. Nobody who acts is shown with an aura.
	if change == "open_close" && (occupantTags.FindString(line) != "" || (p.room != nil && p.room.Partial || p.block.window.remote()) && barrierLine.MatchString(lower)) {
		change = ""
	}
	if change == "departure" && allowTarget && p.room.fixture(lower) {
		change = "" // An ordinary line of the list. It clears no earlier doubt.
	}
	if p.block.window.remote() && f.zone == "" && !strings.HasPrefix(lower, "вы убегаете из битвы") && !strings.HasPrefix(lower, "вы убежали из битвы") {
		p.applyView(f, raw, change, public, afterBlank)
		return
	}
	switch {
	case strings.HasPrefix(lower, "выходы:"), strings.HasPrefix(lower, "exits:"):
		p.block.described, p.block.whose = true, p.whose(public)
		switch p.block.whose {
		case behindWindow:
			p.openView()
			return
		case doubtfulPlace:
			p.losePlace(delta)
			return
		}
		p.evidence.placed = public && p.publicTitle && p.roomTitle != ""
		if public {
			p.inbox.describedItems(p.roomTitle)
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
		p.block.glued = p.block.glued || p.block.first != "" && p.block.first == p.roomTitle
		p.death = deathEvidence{}
		p.block.attackTarget = ""
		now := p.now()
		exits, windows := parseExits(line)
		p.room = &Room{Title: p.roomTitle, Exits: exits, Windows: windows, Contents: []RoomLine{},
			SeenAt: now.UTC().Format(time.RFC3339Nano), Partial: true, adjustUntil: now.Add(adjustmentWindow)}
		p.roomTitle, p.publicTitle = "", false
	case strings.HasPrefix(lower, "нажмите [") || strings.HasPrefix(line, "*:"):
		p.roomTitle, p.publicTitle = "", false
	case isDark(lower):
		// Our own light may have gone out, so even a look through a window
		// makes the place unknown here.
		p.evidence.placed = false
		// The game gives no title or exits in darkness. Forget the old
		// description and the persistent fallback in the same update.
		p.room, p.roomTitle, p.publicTitle, p.death = nil, "", false, deathEvidence{}
		delta.Location, delta.clearLocation = "", true
		if public {
			p.inbox.ResetRooms()
		}
	case f.zone != "":
		if p.room != nil {
			p.room.invalidate("zone_reset_warning")
		}
	case strings.HasPrefix(lower, "вы убегаете из битвы"), strings.HasPrefix(lower, "вы убежали из битвы"):
		// The next room starts here, so nothing above can be its title.
		p.leaveWindow()
		p.roomTitle, p.publicTitle = "", false
		p.position = PositionStanding
		if p.room != nil {
			p.room.invalidate("fled")
		}
	case change != "":
		if p.room != nil {
			p.room.observeChange(line, lower, change, p.fight == nil && p.death.name == "", p.now())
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
		if w := &p.block.window; p.block.gap && afterBlank && w.below == "" && isLikelyLocation(line) {
			w.below = line
		}
		p.noteTitle(line, raw, public, !partial || afterBlank)
	}
}

// noteTitle remembers a possible title. A coloured one wins, a plain one must come first.
func (p *Parser) noteTitle(line string, raw styled, public, plain bool) {
	title := roomCounter.ReplaceAllString(line, "")
	st, uniform := raw.dominant()
	vivid := uniform && st == titleStyle
	p.block.window.vivid = p.block.window.vivid || vivid
	if vivid || plain && p.roomTitle == "" && isLikelyLocation(title) {
		p.roomTitle, p.publicTitle = title, public
	}
}
