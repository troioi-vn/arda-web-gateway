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
	Text  string `json:"text"`
	Count int    `json:"count"`
	Kind  string `json:"kind,omitempty" jsonschema:"creature or item when the ANSI color identifies it. Omitted when unsure."`
}

// Room is a dated snapshot of the last room description.
type Room struct {
	Title    string     `json:"title,omitempty"`
	Exits    []Exit     `json:"exits"`
	Contents []RoomLine `json:"contents" jsonschema:"Lines shown after the exits, identical ones counted. Can include events that arrived with the room."`
	SeenAt   string     `json:"seen_at"`
	Partial  bool       `json:"partial" jsonschema:"True until the prompt that ends the description arrives."`
	Stale    bool       `json:"stale" jsonschema:"True after a creature came or left, a door moved, a fight ended or the character fled. False does not prove nothing changed."`
	Changes  []string   `json:"changes,omitempty" jsonschema:"Latest arrivals, departures and door changes since seen_at."`
}

const maxRoomChanges = 10

var (
	// The hyphen covers "куда-то" and diagonals such as "северо-восток".
	exitRegex  = regexp.MustCompile(`\[?\p{L}+(?:-\p{L}+)*\]?`)
	countRegex = regexp.MustCompile(`^(.*\S)\s+\((\d{1,4})\)$`)
	// Lines that outdate a room: creatures that walk, fly, swim or flee, and
	// doors that someone opens or closes.
	changeRegex = regexp.MustCompile(`(?i)^\S.{0,80} (?:` +
		`(?:при(?:ш[её]л|шл[аои]|летел[аои]?|полз(?:л[аои])?|бежал[аои]?)|в(?:летел|плыл|бежал)[аои]?|` +
		`уход(?:ит|ят)|летит|летят|улета[ею]т|плыв[уеё]т|уплыва[ею]т|уполза[ею]т|убега[ею]т)` +
		` (?:(?:с|со|на|из|в) \p{L}+|вверх|вниз|сверху|снизу|откуда-то|куда-то)\.|` +
		`улепетыва[ею]т прочь!|исчеза[ею]т\.|появля[ею]тся\.|` +
		// "Вы открываете дверь." is the player's own, with a different ending.
		`(?:закрыва|открыва|запира|отпира)[ею]те? .{1,60}\.|` +
		`(?:закрыл|открыл)[аои]? .{1,40} с обратной стороны\.)$`)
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

func (r *Room) add(line string, st style) {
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
			r.Contents = r.Contents[:n-1]
		}
	}
	for i := range r.Contents {
		if r.Contents[i].Text == item.Text && r.Contents[i].Kind == item.Kind {
			r.Contents[i].Count += item.Count
			return
		}
	}
	r.Contents = append(r.Contents, item)
}

func (r *Room) change(line string) {
	r.Stale = true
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
	return &c
}

// scanLine updates the room and position from one complete line.
func (p *Parser) scanLine(raw styled, delta *Delta) {
	line := strings.TrimSpace(raw.text)
	if p.inbox != nil && !p.skipAlert {
		p.inbox.record(line, p.room)
	}
	p.skipAlert = false
	if line == "" {
		return
	}
	lower := strings.ToLower(line)
	if kind := lineKind(lower); kind != "" {
		delta.Events = append(delta.Events, Event{Kind: kind, Line: line})
		if kind == Dead {
			// The character wakes elsewhere, in a position the text doesn't give.
			p.position, p.room = "", nil
		}
	}
	for _, known := range positionLines {
		if strings.HasPrefix(lower, known.prefix) {
			p.position = known.position
		}
	}
	if scoreLine.MatchString(lower) {
		p.block.score = true
	}
	if m := scorePosition.FindStringSubmatch(lower); m != nil {
		p.position = scorePositions[m[1]]
	}

	st, uniform := raw.dominant()
	switch {
	case strings.HasPrefix(lower, "выходы:"), strings.HasPrefix(lower, "exits:"):
		if p.roomTitle != "" {
			delta.Location = p.roomTitle
		}
		p.room = &Room{Title: p.roomTitle, Exits: parseExits(line), Contents: []RoomLine{},
			SeenAt: time.Now().UTC().Format(time.RFC3339Nano), Partial: true}
		p.roomTitle, p.colouredTitle = "", false
	case strings.HasPrefix(lower, "нажмите [") || strings.HasPrefix(line, "*:"):
		p.roomTitle, p.colouredTitle = "", false
	case strings.HasPrefix(lower, "вы убегаете из битвы"), strings.HasPrefix(lower, "вы убежали из битвы"):
		// The next room starts here, so nothing above can be its title.
		p.roomTitle, p.colouredTitle = "", false
		p.position = PositionStanding
		if p.room != nil {
			p.room.Stale = true
		}
	case changeRegex.MatchString(line):
		if p.room != nil {
			p.room.change(line)
		}
	case p.room != nil && p.room.Partial:
		p.room.add(line, st)
	case uniform && st == titleStyle:
		// Colour is the game's own mark. It beats any guess from the wording.
		p.roomTitle, p.colouredTitle = line, true
	case !p.colouredTitle && p.roomTitle == "" && isLikelyLocation(line):
		p.roomTitle = line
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
