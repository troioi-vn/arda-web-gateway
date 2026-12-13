package state

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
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
}

type Delta struct {
	Location   string
	Prompt     *PromptTuple
	StatusTags []string
	Equipment  map[string]string
}

func (d Delta) Empty() bool {
	return d.Location == "" && d.Prompt == nil && len(d.StatusTags) == 0 && len(d.Equipment) == 0
}

type Parser struct {
	pending   string // incomplete line or prompt, scoped to this connection
	roomTitle string
}

func NewParser() *Parser { return &Parser{} }

// CountPrompts counts both legacy and localized prompts in plain text.
func CountPrompts(text string) int { return len(promptRegex.FindAllStringIndex(text, -1)) }

// Feed consumes complete lines and prompts. A prompt ends a response even
// when the next room title starts on the same physical line.
func (p *Parser) Feed(chunk string) Delta {
	text := normalizeText(p.pending + chunk)
	end := strings.LastIndexByte(text, '\n') + 1
	if prompts := promptRegex.FindAllStringIndex(text[end:], -1); len(prompts) > 0 {
		end += prompts[len(prompts)-1][1]
	}
	p.pending = text[end:]
	if len(p.pending) > 32<<10 {
		p.pending = ""
	}
	return p.parseClean(text[:end])
}

// Parse handles a standalone block, independent of any live stream.
func (p *Parser) Parse(text string) Delta {
	return NewParser().parseClean(normalizeText(text))
}

func (p *Parser) parseClean(cleaned string) Delta {
	if strings.TrimSpace(cleaned) == "" {
		return Delta{}
	}
	delta := Delta{StatusTags: parseStatusTags(cleaned), Equipment: parseEquipment(cleaned)}
	start := 0
	for _, match := range promptRegex.FindAllStringIndex(cleaned, -1) {
		block := cleaned[start:match[0]]
		p.scanRoom(block, &delta)
		// Older compact output can consist solely of a title and a numeric prompt.
		if cleaned[match[0]] == '(' && p.roomTitle != "" && strings.TrimSpace(block) == p.roomTitle &&
			!strings.HasSuffix(p.roomTitle, ".") {
			delta.Location = p.roomTitle
		}
		delta.Prompt = parsePrompt(cleaned[match[0]:match[1]])
		p.roomTitle = ""
		start = match[1]
	}
	p.scanRoom(cleaned[start:], &delta)
	return delta
}

func normalizeText(text string) string {
	text = ansiRegex.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return text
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

// Remember a candidate across reads, but only publish it once exits
// confirm a room. Objects and messages after the exits aren't titles.
func (p *Parser) scanRoom(block string, delta *Delta) {
	for _, raw := range strings.Split(block, "\n") {
		line := strings.TrimSpace(raw)
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "выходы:"), strings.HasPrefix(lower, "exits:"):
			if p.roomTitle != "" {
				delta.Location = p.roomTitle
			}
			p.roomTitle = ""
		case strings.HasPrefix(lower, "нажмите [") || strings.HasPrefix(line, "*:"):
			p.roomTitle = ""
		case p.roomTitle == "" && isLikelyLocation(line):
			p.roomTitle = line
		}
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
