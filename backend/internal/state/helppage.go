package state

import (
	"hash/maphash"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Help covers hundreds of topics, so most pages are recognized by shape. A
// page is one block that begins with a blank line, ends with a blank line
// and holds nothing else. Its text must also name the requested topic.
type HelpPage struct {
	lines  []string
	marked bool // Has a feature that no ambient message shares.
}

var (
	helpHeading = regexp.MustCompile(`^(?:использование|умение|заклинание)\s*:\s*\S`)
	helpTitle   = regexp.MustCompile(`^\p{Lu}[\p{L} '-]{1,60} \([A-Za-z][A-Za-z' -]{1,60}\)$`)
	helpSeeAlso = regexp.MustCompile(`^(?:смотрите также|см\. также|смотрите справку на темы)\s*:`)
	// УМЕНИЯ(SLIST): other topics are printed in capitals.
	helpReference = regexp.MustCompile(`\p{Lu}{3,}\([A-Z][A-Z ]{2,}\)`)
	spokenLine    = regexp.MustCompile(`^\p{Lu}[\p{L}-]*(?: [\p{L}-]+){0,5} (?:говорит|произносит|спрашивает|восклицает|кричит|шепчет|отвечает|поет|стонет)[^'"«»]{0,60} ['"«].*['"»][.!]?$`)
)

// helpScan collects one block. Anything that the game can say on its own
// makes the block unusable, wherever it stands.
type helpScan struct {
	lines    []string
	dirty    bool
	blankEnd bool
}

const maxHelpLines = 400

func (h *helpScan) line(f lineFacts, hidden bool) {
	line, lower := f.text, f.lower
	if hidden {
		h.dirty = true
	}
	h.blankEnd = line == ""
	if h.dirty || line == "" {
		return
	}
	if len(h.lines) == maxHelpLines || strings.HasPrefix(line, "*:") || strings.HasPrefix(lower, "выходы:") || strings.HasPrefix(lower, "совет:") ||
		tellPrefix.MatchString(lower) || spokenLine.MatchString(line) || changeReason(line) != "" || deathLine.MatchString(line) ||
		weatherLines[lower] || f.kind != "" || f.hazard != "" || f.zone != "" || f.started != "" || alertKind(lower) != "" || searchResult("search", lower) != "" || searchResult("dig", lower) != "" {
		h.lines, h.dirty = nil, true
		return
	}
	h.lines = append(h.lines, line)
}

func (b *blockStart) page() *HelpPage {
	h := &b.help
	// A zone with a long name has a heading as long as a line of prose.
	if b.zoneHeader != "" || h.dirty || !h.blankEnd || b.newlines == 0 || len(h.lines) < 2 {
		return nil
	}
	first := h.lines[0]
	page := &HelpPage{lines: h.lines, marked: helpHeading.MatchString(strings.ToLower(first)) || helpTitle.MatchString(first)}
	for _, line := range h.lines {
		if page.marked {
			break
		}
		lower := strings.ToLower(line)
		page.marked = helpHeading.MatchString(lower) || helpSeeAlso.MatchString(lower) || classRow.MatchString(lower) || helpReference.MatchString(line)
	}
	// Plain prose needs a first line long enough to have been wrapped.
	if !page.marked && utf8.RuneCountInString(first) < 50 {
		return nil
	}
	return page
}

// HelpQuery holds hashed word beginnings, never the words the player typed.
type HelpQuery []helpTerm

// helpTerm lists the ways the page may print one word of the topic.
type helpTerm []helpStem

type helpStem struct {
	runes   int
	hash    uint64
	endings []string // Case endings of a short noun. Nil asks for a plain prefix.
}

// A short word is kept whole, so "еда" would miss "Еду". Dropping its last
// letters would let "ед" find "едкий" and "единый". These are the endings of a
// noun in -а or -я, and the word on the page must consist of the stem and one of them.
var shortNoun = map[rune][]string{
	'а': {"ы", "и", "е", "у", "ой", "ою", "ей", "ею"},
	'я': {"и", "е", "ю", "ей", "ею"},
}

func (s helpStem) matches(word []rune) bool {
	if len(word) < s.runes || s.endings != nil && !slices.Contains(s.endings, string(word[s.runes:])) {
		return false
	}
	return maphash.String(helpSeed, string(word[:s.runes])) == s.hash
}

var helpSeed = maphash.MakeSeed()

func newHelpStem(runes []rune, endings []string) helpStem {
	return helpStem{len(runes), maphash.String(helpSeed, string(runes)), endings}
}

func helpWords(text string) []string {
	return strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool { return !unicode.IsLetter(r) })
}

// NewHelpQuery drops the last two letters of a longer word, so "позиция"
// finds "позиции". Abbreviations work too, since the game accepts them.
// A noun of three or four letters may also change its case ending.
func NewHelpQuery(topic string) HelpQuery {
	var query HelpQuery
	for _, word := range helpWords(topic) {
		runes := []rune(word)
		last := len(runes) - 1
		var endings []string
		if last == 2 || last == 3 {
			endings = shortNoun[runes[last]]
		} else if last > 3 {
			runes = runes[:max(4, last-1)]
		}
		term := helpTerm{newHelpStem(runes, nil)}
		if endings != nil {
			term = append(term, newHelpStem(runes[:last], endings))
		}
		query = append(query, term)
	}
	return query
}

func (query HelpQuery) in(lines []string) bool {
	found := make([]bool, len(query))
	missing := len(query)
	for _, line := range lines {
		for _, word := range helpWords(line) {
			runes := []rune(word)
			for i, term := range query {
				if !found[i] && slices.ContainsFunc(term, func(s helpStem) bool { return s.matches(runes) }) {
					found[i] = true
					missing--
				}
			}
		}
	}
	return len(query) > 0 && missing == 0
}

// Titles reports whether the first line or a usage line names the topic.
// Pages often mention other topics further down, which proves less.
func (p *HelpPage) Titles(query HelpQuery) bool {
	heading := []string{p.lines[0]}
	for i, line := range p.lines {
		if helpHeading.MatchString(strings.ToLower(line)) {
			// The next line repeats the command in English.
			heading = append(heading, p.lines[i:min(i+2, len(p.lines))]...)
		}
	}
	return query.in(heading)
}

// Mentions covers topics that redirect to a page with another heading. The
// closing list of related topics names other pages, so it proves nothing.
func (p *HelpPage) Mentions(query HelpQuery) bool {
	body := p.lines
	if i := slices.IndexFunc(body, func(line string) bool { return helpSeeAlso.MatchString(strings.ToLower(line)) }); i >= 0 {
		body = body[:i]
	}
	return p.marked && query.in(body)
}
