package state

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	pair         = `\d+\s*/\s*\d+`
	legacyPrompt = `\(\s*-?` + pair + `\s+` + pair + `\s+` + pair + `\s+\d+\s+\|\s*\)`
	// Combat adds free text after оп. The closing delimiter matters since
	// prompts can span multiple reads and have no trailing newline.
	russianPrompt = `<\s*-?` + pair + `\s*зд\s+` + pair + `\s*ма\s+` + pair + `\s*дв\s+\d+\s*оп(?:[ \t]+[^<>\n]*)?>`
)

var (
	ansiRegex   = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	promptRegex = regexp.MustCompile(`(?i)` + legacyPrompt + "|" + russianPrompt)
	numberRegex = regexp.MustCompile(`-?\d+`)
	tagRegex    = regexp.MustCompile(`\(([^()]{1,64})\)`)
)

var knownStatusTags = map[string]string{
	"белая аура":   "Белая Аура",
	"серая аура":   "СераЯ Аура",
	"красная аура": "Красная Аура",
	"в полете":     "В полете",
	"плавает":      "Плавает",
	"светится":     "Светится",
	"волшебное":    "Волшебное",
}

var equipmentAliases = map[string][]string{
	"head":      {"head", "голова", "на голове"},
	"neck":      {"neck", "шея", "на шее"},
	"body":      {"body", "тело", "туловище", "на теле"},
	"fingers":   {"fingers", "finger", "палец", "пальцы", "на пальце"},
	"arms":      {"arms", "arm", "рука", "руки", "на руках"},
	"shoulders": {"shoulders", "плечо", "плечи", "на плечах"},
	"legs":      {"legs", "нога", "ноги", "на ногах"},
	"wrist":     {"wrist", "запястье", "запястьях", "на запястье"},
	"shield":    {"shield", "щит", "щите"},
	"wield":     {"wield", "wielded", "оружие", "в правой руке", "в левой руке"},
	"held":      {"held", "держит", "в руках"},
}

type PromptTuple struct {
	HPCurrent int `json:"hp_current"`
	HPMax     int `json:"hp_max"`
	MACurrent int `json:"ma_current"`
	MAMax     int `json:"ma_max"`
	MVCurrent int `json:"mv_current"`
	MVMax     int `json:"mv_max"`
	EXP       int `json:"exp"`
}

type Snapshot struct {
	SessionID  string            `json:"-"`
	Location   string            `json:"location,omitempty"`
	Prompt     *PromptTuple      `json:"prompt,omitempty"`
	StatusTags []string          `json:"status_tags,omitempty"`
	Equipment  map[string]string `json:"equipment,omitempty"`
	UpdatedAt  string            `json:"updated_at,omitempty"`
	// The rest describes this moment. It stays in memory, outside SQLite.
	Position string `json:"position,omitempty" jsonschema:"standing, resting, sleeping, fighting, unconscious or unknown"`
	Fight    *Fight `json:"fight,omitempty" jsonschema:"Opponent and its condition from the last prompt. Omitted outside a fight."`
	Room     *Room  `json:"room,omitempty"`
}

type Delta struct {
	Location   string
	Prompt     *PromptTuple
	StatusTags []string
	Equipment  map[string]string
	Events     []Event // Not stored. Waiting readers replay them from the transcript.
}

func (d Delta) Empty() bool {
	return d.Location == "" && d.Prompt == nil && len(d.StatusTags) == 0 && len(d.Equipment) == 0
}

type Parser struct {
	inbox         *Inbox
	skipAlert     bool // A partial line began during private input.
	ansi          ansiReader
	pending       styled // incomplete line or prompt, scoped to this connection
	block         blockStart
	roomTitle     string
	colouredTitle bool

	position string
	fight    *Fight
	room     *Room
}

func NewParser() *Parser { return &Parser{} }

// CountPrompts counts both legacy and localized prompts in plain text.
func CountPrompts(text string) int { return len(promptRegex.FindAllStringIndex(text, -1)) }

// findPrompts skips Russian prompts quoted inside a line, such as chat.
func findPrompts(text string) [][]int {
	var found [][]int
	start := 0
	for _, m := range promptRegex.FindAllStringIndex(text, -1) {
		line := max(start, strings.LastIndexByte(text[:m[0]], '\n')+1)
		if text[m[0]] == '<' && strings.TrimSpace(text[line:m[0]]) != "" {
			continue
		}
		found = append(found, m)
		start = m[1]
	}
	return found
}

// Feed consumes complete lines and prompts. A prompt ends a response even
// when the next room title starts on the same physical line.
func (p *Parser) Feed(chunk string) Delta {
	fresh := p.ansi.read(chunk)
	text := styled{p.pending.text + fresh.text, append(p.pending.styles, fresh.styles...)}
	end := strings.LastIndexByte(text.text, '\n') + 1
	if prompts := findPrompts(text.text); len(prompts) > 0 {
		end = max(end, prompts[len(prompts)-1][1])
	}
	p.pending = text.slice(end, len(text.text))
	if len(p.pending.text) > 32<<10 {
		p.pending = styled{}
	}
	return p.parseClean(text.slice(0, end))
}

// Parse handles a standalone block, independent of any live stream.
func (p *Parser) Parse(text string) Delta {
	fresh := NewParser()
	return fresh.parseClean(fresh.ansi.read(text))
}

func (p *Parser) parseClean(cleaned styled) Delta {
	if cleaned.text == "" {
		return Delta{}
	}
	delta := Delta{StatusTags: parseStatusTags(cleaned.text), Equipment: parseEquipment(cleaned.text)}
	start := 0
	for _, match := range findPrompts(cleaned.text) {
		block := cleaned.slice(start, match[0])
		prompt := cleaned.text[match[0]:match[1]]
		p.block.read(block.text)
		p.scanBlock(block, &delta)
		// Older compact output can consist solely of a title and a numeric prompt.
		if prompt[0] == '(' && p.roomTitle != "" && strings.TrimSpace(block.text) == p.roomTitle &&
			!strings.HasSuffix(p.roomTitle, ".") {
			delta.Location = p.roomTitle
		}
		p.endBlock(prompt, &delta)
		start = match[1]
	}
	rest := cleaned.slice(start, len(cleaned.text))
	p.block.read(rest.text)
	p.scanBlock(rest, &delta)
	return delta
}

func (p *Parser) endBlock(prompt string, delta *Delta) {
	if p.inbox != nil {
		p.inbox.inEffects = false
	}
	p.skipAlert = false
	delta.Prompt = parsePrompt(prompt)
	fought := p.fight != nil
	p.fight = parseFight(prompt)
	if p.room != nil {
		p.room.Partial = false
		// The opponent died or got away, and either changes the room.
		p.room.Stale = p.room.Stale || fought && p.fight == nil
	}
	p.roomTitle, p.colouredTitle = "", false
	reply := p.block.reply()
	p.block = blockStart{}
	if delta.Prompt == nil {
		return
	}
	switch {
	case delta.Prompt.HPCurrent <= 0:
		p.position = PositionUnconscious
	case p.fight != nil:
		p.position = PositionFighting
	case p.position == PositionFighting:
		p.position = PositionStanding
	case p.position == PositionUnconscious:
		p.position = "" // Awake again, but the text doesn't say how.
	}
	delta.Events = append(delta.Events, Event{Kind: Prompted, Line: prompt, Prompt: *delta.Prompt, Fight: p.fight, Reply: reply})
}

// describe adds what the parser knows about this moment.
func (p *Parser) describe(snapshot *Snapshot) {
	snapshot.Position = p.position
	if snapshot.Position == "" {
		snapshot.Position = PositionUnknown
	}
	if p.fight != nil {
		fight := *p.fight
		snapshot.Fight = &fight
	}
	snapshot.Room = p.room.clone()
}

func parsePrompt(matched string) *PromptTuple {
	// Both validated formats put the same seven numbers first.
	fields := numberRegex.FindAllString(matched, 7)
	values := make([]int, 0, 7)
	for _, raw := range fields {
		v, err := strconv.Atoi(raw)
		if err != nil {
			return nil
		}
		values = append(values, v)
	}

	return &PromptTuple{
		HPCurrent: values[0],
		HPMax:     values[1],
		MACurrent: values[2],
		MAMax:     values[3],
		MVCurrent: values[4],
		MVMax:     values[5],
		EXP:       values[6],
	}
}

func parseStatusTags(text string) []string {
	matches := tagRegex.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}

	seen := map[string]struct{}{}
	tags := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		normalized := strings.ToLower(strings.TrimSpace(match[1]))
		canonical, ok := knownStatusTags[normalized]
		if !ok {
			continue
		}
		if _, ok := seen[canonical]; ok {
			continue
		}
		seen[canonical] = struct{}{}
		tags = append(tags, canonical)
	}

	sort.Strings(tags)
	if len(tags) == 0 {
		return nil
	}
	return tags
}

func parseEquipment(text string) map[string]string {
	lines := strings.Split(text, "\n")
	equipment := make(map[string]string)

	for _, line := range lines {
		label, item, ok := parseEquipmentLine(line)
		if !ok {
			continue
		}

		slot := normalizeEquipmentSlot(label)
		if slot == "" {
			continue
		}
		if strings.Contains(item, "|") || item == "" || strings.EqualFold(item, "none") || strings.EqualFold(item, "nothing") || strings.Contains(strings.ToLower(item), "ничего") {
			continue
		}
		equipment[slot] = item
	}

	if len(equipment) == 0 {
		return nil
	}
	return equipment
}

func parseEquipmentLine(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", "", false
	}
	if strings.HasPrefix(line, "#") {
		return "", "", false
	}

	if strings.HasPrefix(line, "[") {
		if idx := strings.Index(line, "]"); idx > 1 {
			label := strings.TrimSpace(line[1:idx])
			item := strings.TrimSpace(line[idx+1:])
			return label, item, true
		}
	}

	parts := strings.SplitN(line, ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}

	label := strings.TrimSpace(parts[0])
	item := strings.TrimSpace(parts[1])
	if label == "" || item == "" {
		return "", "", false
	}
	return label, item, true
}

func normalizeEquipmentSlot(label string) string {
	value := strings.ToLower(strings.TrimSpace(label))
	for slot, aliases := range equipmentAliases {
		for _, alias := range aliases {
			if value == alias {
				return slot
			}
		}
	}
	return ""
}
