package state

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

const (
	pair         = `\d+[ \t]*/[ \t]*\d+`
	legacyPrompt = `\(\s*-?` + pair + `\s+` + pair + `\s+` + pair + `\s+\d+\s+\|\s*\)`
	// Combat adds free text after оп. The closing delimiter matters since
	// prompts can span multiple reads and have no trailing newline.
	russianPrompt = `<\s*-?` + pair + `\s*зд\s+` + pair + `\s*ма\s+` + pair + `\s*дв\s+\d+\s*оп(?:[ \t]+[^<>\n]*)?>`
	// The compact prompt has gold BEFORE XP and no opponent field.
	compactPrompt = `>[ \t]*-?` + pair + `з[ \t]+` + pair + `м[ \t]+` + pair +
		`д[ \t]+\d+\$[ \t]+\((?:ночь|утро|день|вечер|рассвет|закат|полдень|полночь|сумерки)\)[ \t]+\d+оп[ \t]+\([.\p{L}]{1,16}\)>`
	// Only a complete, delimited lookalike warrants a warning. It never
	// counts as a prompt or an answer.
	lookalike = `[<>][ \t]*-?` + pair + `[^<>\n/]{1,16}` + pair + `[^<>\n/]{1,16}` + pair + `[^<>\n]{0,180}>`
)

var (
	ansiRegex   = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	promptRegex = regexp.MustCompile(`(?i)` + legacyPrompt + "|" + russianPrompt + "|" + compactPrompt + "|(" + lookalike + ")")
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
	Position string `json:"position,omitempty" jsonschema:"standing, sitting, resting, sleeping, fighting, unconscious or unknown. Riding keeps standing, see riding."`
	// A pointer keeps an explicit false apart from no evidence at all.
	Riding       *bool  `json:"riding,omitempty" jsonschema:"True on a mount and false after an observed dismount. Omitted when unknown, as after a fight starts, a flight, a forced move, private input or in a new session. Never blocks a send."`
	RidingSeenAt string `json:"riding_seen_at,omitempty" jsonschema:"UTC time of the line that riding comes from."`
	// A stun leaves position alone, since callers treat fighting and unconscious differently.
	Stunned       *bool  `json:"stunned,omitempty" jsonschema:"True after … оглушил вас своим мощным ударом! or Вы беспомощны!, false after Вы пришли в сознание. The game refuses commands for a while, with health left and the fight going on. Not incapacitated, and position stays as it was. Omitted when unknown, as in a new session, after private input, death or HP at zero. Never blocks a send."`
	StunnedSeenAt string `json:"stunned_seen_at,omitempty" jsonschema:"UTC time of the line that stunned comes from. An old true can mean a missed recovery."`
	Fight         *Fight `json:"fight,omitempty" jsonschema:"Opponent and its condition from the last prompt. Omitted outside a fight."`
	Room          *Room  `json:"room,omitempty"`
	// Room, Location and the rest never come from here.
	WindowView *WindowView `json:"window_view,omitempty" jsonschema:"The last description in the text is a view through a window, and room is still our own place as last seen. Omitted after the next answer, a move, private input or a disconnect."`
}

type Delta struct {
	Location      string
	clearLocation bool // Darkness or unnamed exits invalidate the old location.
	Prompt        *PromptTuple
	StatusTags    []string
	Equipment     map[string]string
	Events        []Event // Not stored. Waiting readers replay them from the transcript.
}

func (d Delta) Empty() bool {
	return !d.clearLocation && d.Location == "" && d.Prompt == nil && len(d.StatusTags) == 0 && len(d.Equipment) == 0
}

type Parser struct {
	rules       *catalog.Set
	inbox       *Inbox
	skipAlert   bool // A partial line began during private input.
	ansi        ansiReader
	pending     styled // incomplete line or prompt, scoped to this connection
	block       blockStart
	roomTitle   string
	publicTitle bool // The title itself must also have arrived outside private input.
	afterBlank  bool
	searching   string // The action between its start and its result.

	position string
	mount    mount
	stun     stun
	fight    *Fight
	room     *Room
	death    deathEvidence
	view     *WindowView
	evidence placeEvidence
	remotes  []RemotePrompt
	sawView  bool            // Some line of this chunk did.
	ownText  strings.Builder // The other lines of the chunk.
	ownStart int             // Where the current block starts in it.
	viewLine bool            // The current line describes what is behind a window.
}

func NewParser() *Parser { return &Parser{} }

// InBlock includes an unfinished line or prompt, even before Feed can
// emit an event. Its first bytes may predate a later command.
func (p *Parser) InBlock() bool {
	return p.block.text || strings.TrimSpace(p.pending.text) != ""
}

// CountPrompts uses the same quote and format checks as the stream parser.
func CountPrompts(text string) int {
	count := 0
	for _, m := range findPrompts(text) {
		if m.tuple != nil {
			count++
		}
	}
	return count
}

// LastPromptFight reports what the last localized prompt in this window
// showed. A session snapshot can predate the entire window.
func LastPromptFight(text string) *bool {
	prompts := findPrompts(text)
	if len(prompts) == 0 {
		return nil
	}
	last := prompts[len(prompts)-1]
	prompt := text[last.start:last.end]
	if last.tuple == nil || prompt[0] != '<' {
		return nil
	}
	fighting := parseFight(prompt) != nil
	return &fighting
}

type promptMatch struct {
	start, end int
	tuple      *PromptTuple // nil for a complete but unsupported prompt
}

// findPrompts skips Russian prompts quoted inside a line, such as chat.
func findPrompts(text string) []promptMatch {
	var found []promptMatch
	start := 0
	for _, m := range promptRegex.FindAllStringSubmatchIndex(text, -1) {
		line := max(start, strings.LastIndexByte(text[:m[0]], '\n')+1)
		if text[m[0]] != '(' && strings.TrimSpace(text[line:m[0]]) != "" {
			continue
		}
		match := promptMatch{start: m[0], end: m[1]}
		if m[2] < 0 { // The final alternative captures unsupported layouts.
			match.tuple = parsePrompt(text[m[0]:m[1]])
		}
		found = append(found, match)
		start = m[1]
	}
	return found
}

// Feed consumes complete lines and prompts. A prompt ends a response even
// when the next room title starts on the same physical line.
func (p *Parser) Feed(chunk string) Delta { return p.FeedWithCatalog(chunk, nil) }

// FeedWithCatalog uses the snapshot at the terminating newline or prompt.
// The pending prefix is text only and never generates an event on reload.
func (p *Parser) FeedWithCatalog(chunk string, rules *catalog.Set) Delta {
	p.rules = rules
	fresh := p.ansi.read(chunk)
	text := styled{p.pending.text + fresh.text, append(p.pending.styles, fresh.styles...)}
	end := strings.LastIndexByte(text.text, '\n') + 1
	prompts := findPrompts(text.text)
	if len(prompts) > 0 {
		end = max(end, prompts[len(prompts)-1].end)
	}
	p.pending = text.slice(end, len(text.text))
	if len(p.pending.text) > 32<<10 {
		p.pending = styled{}
	}
	return p.parseClean(text.slice(0, end), prompts)
}

// Parse handles a standalone block, independent of any live stream.
func (p *Parser) Parse(text string) Delta {
	fresh := NewParser()
	cleaned := fresh.ansi.read(text)
	return fresh.parseClean(cleaned, findPrompts(cleaned.text))
}

func (p *Parser) parseClean(cleaned styled, prompts []promptMatch) Delta {
	if cleaned.text == "" {
		return Delta{}
	}
	delta := Delta{StatusTags: parseStatusTags(cleaned.text), Equipment: parseEquipment(cleaned.text)}
	p.ownText, p.ownStart, p.sawView = strings.Builder{}, 0, false
	start := 0
	for _, match := range prompts {
		block := cleaned.slice(start, match.start)
		prompt := cleaned.text[match.start:match.end]
		p.block.read(block.text)
		p.scanBlock(block, &delta)
		start = match.end
		if match.tuple == nil {
			p.rejectPrompt()
			continue
		}
		// Older compact output can consist solely of a title and a numeric prompt.
		if prompt[0] == '(' && p.roomTitle != "" && strings.TrimSpace(block.text) == p.roomTitle &&
			!strings.HasSuffix(p.roomTitle, ".") {
			delta.Location = p.roomTitle
		}
		delta.Prompt = match.tuple
		p.endBlock(prompt, &delta)
		p.ownStart = p.ownText.Len()
	}
	rest := cleaned.slice(start, len(cleaned.text))
	p.block.read(rest.text)
	p.scanBlock(rest, &delta)
	if p.sawView {
		// Neither tags nor equipment may come from behind a window.
		own := p.ownText.String()
		delta.StatusTags, delta.Equipment = parseStatusTags(own), parseEquipment(own)
	}
	return delta
}

// An unsupported layout is a boundary, never evidence for a ticket.
func (p *Parser) rejectPrompt() {
	if p.inbox != nil && !p.skipAlert {
		p.inbox.PromptStatus = PromptStatus{Unsupported: true, LastUnknown: p.inbox.OutputCursor}
		p.inbox.health.climbLossID = 0
		p.inbox.target.forget()
		p.inbox.EndBlock()
		p.inbox.pony = ponyTrail{}
	}
	p.block, p.view, p.evidence = blockStart{}, nil, placeEvidence{}
	p.skipAlert, p.death, p.publicTitle, p.roomTitle = false, deathEvidence{}, false, ""
	if p.room != nil {
		p.room.invalidate("unsupported_prompt")
	}
}

// describe adds what the parser knows about this moment.
func (p *Parser) describe(snapshot *Snapshot) {
	snapshot.Position = p.position
	if snapshot.Position == "" {
		snapshot.Position = PositionUnknown
	}
	p.mount.describe(snapshot)
	p.stun.describe(snapshot)
	if p.fight != nil {
		fight := *p.fight
		snapshot.Fight = &fight
	}
	snapshot.Room = p.room.clone()
	snapshot.WindowView = p.view // Replaced as a whole, never edited.
}

func parsePrompt(matched string) *PromptTuple {
	fields := numberRegex.FindAllString(matched, 8)
	if matched[0] == '>' {
		if len(fields) != 8 {
			return nil
		}
		fields[6] = fields[7] // Skip gold.
	}
	if len(fields) < 7 {
		return nil
	}
	fields = fields[:7]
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
