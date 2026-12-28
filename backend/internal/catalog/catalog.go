// Package catalog loads literal game messages. Published sets are immutable.
package catalog

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

//go:embed phrases.txt
var defaults string

type Kind string

const (
	Zone   Kind = "zone"
	Start  Kind = "start"
	End    Kind = "end"
	Notice Kind = "notice"

	Armour = "доспех"
	Swim   = "плавать"
	// Stone has a timer only from the table of effects. Its ending stays a
	// notice, so catalogs written for earlier releases remain valid.
	Stone = "закаменеть"
	// Breath also needs the table. Its ending is an optional
	// notice row, never a required default, so older catalogs remain valid.
	Breath   = "подводное дыхание"
	maxBytes = 64 << 10
	header   = "kind | name | phrase | source"
)

type Rule struct {
	Kind                 Kind
	Name, Phrase, Source string
	Line                 int
}

// Rows are returned by value. No caller can edit the lookup index.
type Set struct {
	id    string
	rows  []Rule
	byKey map[string]int
}

func (s *Set) ID() string    { return s.id }
func (s *Set) Rules() []Rule { return slices.Clone(s.rows) }

// Zone messages historically ignore trailing dots and exclamation marks.
// Reserve that whole key for a single rule, but match spell punctuation exactly.
func key(lower string) string { return strings.TrimRight(lower, ".!") }

func (s *Set) Lookup(lower string) Rule {
	if s == nil {
		s = builtin
	}
	if i, ok := s.byKey[key(lower)]; ok {
		r := s.rows[i]
		if r.Kind == Zone || lower == strings.ToLower(r.Phrase) {
			return r
		}
	}
	return Rule{}
}

var (
	zoneName   = regexp.MustCompile("^[А-Яа-яЁё][А-Яа-яЁё0-9 ,()-]*$")
	effectName = regexp.MustCompile("^[а-яё]+([ -][а-яё]+)*$")
	literal    = regexp.MustCompile("^[А-Яа-яЁё][А-Яа-яЁё ,.!?—-]+$")
	builtin    = mustParse(defaults)
)

func mustParse(data string) *Set {
	s, err := parse(data)
	if err != nil {
		panic(err)
	}
	return s
}

func Default() *Set { return builtin }

// Store's zero value serves the embedded catalog. One load covers the
// complete input chunk, including any line finished by that chunk.
type Store struct{ active atomic.Pointer[Set] }

func (s *Store) Current() *Set {
	if s != nil {
		if set := s.active.Load(); set != nil {
			return set
		}
	}
	return builtin
}

func (s *Store) Replace(set *Set) { s.active.Store(set) }

func Load(path string) (*Set, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	set, err := parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s:%w", path, err)
	}
	// A live edit may extend the shipped vocabulary, never silently lose
	// an existing warning, move it to another zone or disable a timer.
	for _, base := range builtin.rows {
		r := set.Lookup(strings.ToLower(base.Phrase))
		if r.Kind != base.Kind || r.Name != base.Name {
			return nil, fmt.Errorf("%s: missing or changed built-in %s %q (reference line %d)", path, base.Kind, base.Name, base.Line)
		}
	}
	return set, nil
}

func parse(data string) (*Set, error) {
	if len(data) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxBytes)
	}
	lines := strings.Split(strings.TrimSuffix(data, "\n"), "\n")
	set := &Set{id: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), byKey: make(map[string]int)}
	for i, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		n := i + 1
		if !utf8.ValidString(line) || strings.IndexFunc(line, func(r rune) bool { return !unicode.IsPrint(r) || r == utf8.RuneError }) >= 0 {
			return nil, fmt.Errorf("%d: invalid UTF-8 or non-printing character", n)
		}
		if i == 0 {
			if line != header {
				return nil, fmt.Errorf("1: expected header %q", header)
			}
			continue
		}
		if line == "END" {
			if i != len(lines)-1 {
				return nil, fmt.Errorf("%d: unexpected content after END", n+1)
			}
			if len(set.rows) == 0 {
				return nil, fmt.Errorf("%d: empty catalog", n)
			}
			return set, nil
		}
		fields := strings.Split(line, "|")
		if len(fields) != 4 {
			return nil, fmt.Errorf("%d: expected exactly four fields separated by |", n)
		}
		for j, field := range fields {
			fields[j] = strings.TrimSpace(field)
			if fields[j] == "" {
				return nil, fmt.Errorf("%d: empty %s", n, strings.Split(header, " | ")[j])
			}
		}
		r := Rule{Kind: Kind(fields[0]), Name: strings.Clone(fields[1]), Phrase: fields[2], Source: fields[3], Line: n}
		if err := r.validate(); err != nil {
			return nil, fmt.Errorf("%d: %w", n, err)
		}
		k := key(strings.ToLower(r.Phrase))
		if previous, ok := set.byKey[k]; ok {
			return nil, fmt.Errorf("%d: duplicate or conflicting phrase with line %d", n, set.rows[previous].Line)
		}
		set.byKey[k] = len(set.rows)
		set.rows = append(set.rows, r)
	}
	return nil, fmt.Errorf("%d: missing END (truncated file?)", len(lines)+1)
}

func (r Rule) validate() error {
	if utf8.RuneCountInString(r.Name) > 80 || utf8.RuneCountInString(r.Source) > 180 {
		return fmt.Errorf("name or source too long (80/180 characters)")
	}
	if !literal.MatchString(r.Phrase) || !strings.Contains(r.Phrase, " ") || strings.Contains(r.Phrase, "  ") || utf8.RuneCountInString(r.Phrase) > 240 {
		return fmt.Errorf("expected a literal Russian sentence, single spaces, at most 240 characters")
	}
	timed := r.Name == Armour || r.Name == Swim
	switch r.Kind {
	case Zone:
		if !zoneName.MatchString(r.Name) {
			return fmt.Errorf("expected a Russian zone name")
		}
	case Start, End:
		if !timed {
			return fmt.Errorf("unknown timer %q, expected %s or %s", r.Name, Armour, Swim)
		}
	case Notice:
		if timed || !effectName.MatchString(r.Name) {
			return fmt.Errorf("expected a lower-case effect name without a timer")
		}
	default:
		return fmt.Errorf("unknown kind %q, expected zone, start, end or notice", r.Kind)
	}
	return nil
}
