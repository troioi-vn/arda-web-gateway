package state

import (
	"regexp"
	"strconv"
	"strings"
)

// style is the part of an ANSI colour that separates room titles, creatures
// and items in Arda. It is comparable, so == and map keys work directly.
type style struct {
	bold   bool
	colour int // 30-37, or 0 for the default
}

var (
	titleStyle    = style{true, 37}
	creatureStyle = style{true, 35}
	itemStyle     = style{true, 33}
)

// An escape can be cut anywhere by a read boundary.
var partialANSI = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*)?$`)

// styled is plain text with one style per byte. Offsets found by a regexp
// in text therefore select the matching styles too.
type styled struct {
	text   string
	styles []style
}

func (s styled) slice(from, to int) styled { return styled{s.text[from:to], s.styles[from:to]} }

// dominant reports the style of most visible bytes, and whether they all share it.
func (s styled) dominant() (best style, uniform bool) {
	counts := map[style]int{}
	for i := range len(s.text) {
		if s.text[i] > ' ' {
			counts[s.styles[i]]++
		}
	}
	for st, n := range counts {
		if n > counts[best] {
			best = st
		}
	}
	return best, len(counts) == 1
}

// ansiReader strips escapes from a stream while remembering the current style.
type ansiReader struct {
	partial string
	current style
}

func (r *ansiReader) read(chunk string) styled {
	raw := r.partial + chunk
	r.partial = partialANSI.FindString(raw)
	raw = raw[:len(raw)-len(r.partial)]
	if len(r.partial) > 64 {
		r.partial = ""
	}
	var text strings.Builder
	var styles []style
	add := func(s string) {
		s = strings.ReplaceAll(s, "\r", "")
		text.WriteString(s)
		for range len(s) {
			styles = append(styles, r.current)
		}
	}
	pos := 0
	for _, m := range ansiRegex.FindAllStringIndex(raw, -1) {
		add(raw[pos:m[0]])
		r.apply(raw[m[0]:m[1]])
		pos = m[1]
	}
	add(raw[pos:])
	return styled{text.String(), styles}
}

func (r *ansiReader) apply(escape string) {
	codes, ok := strings.CutSuffix(strings.TrimPrefix(escape, "\x1b["), "m")
	if !ok {
		return
	}
	for _, code := range strings.Split(codes, ";") {
		n, _ := strconv.Atoi(code) // an empty code means 0, a reset
		switch {
		case n == 0:
			r.current = style{}
		case n == 1:
			r.current.bold = true
		case n == 22:
			r.current.bold = false
		case n >= 30 && n <= 37:
			r.current.colour = n
		case n == 39:
			r.current.colour = 0
		}
	}
}
