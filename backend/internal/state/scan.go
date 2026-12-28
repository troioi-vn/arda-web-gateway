package state

import (
	"regexp"
	"slices"
	"strings"
)

const scanHeading = "вы смотрите в разных направлениях и видите:"

var scanSection = regexp.MustCompile(`^===\( (север|юг|(?:северо-|юго-)?(?:восток|запад)|вверх|вниз) \)===$`)

// scanViews lists what скан says about a side in the words of a departure.
// It describes a direction, not the next room or its title. Only lines seen in
// play count, whole and unchanged, because "Гость уходит в горы." has the same
// shape. They live here and not in the live catalog, which must never be able to
// hide somebody leaving.
var scanViews = []string{
	"дорога уходит в горы.",
	"едва заметная тропинка уходит на карниз.",
}

// scanBlock follows the answer to скан from its heading to the prompt.
// Its zero value means that no line has been read yet.
type scanBlock struct {
	started, broken bool
	sides           []string
	fresh           bool // The previous line named a side.
}

// view reports whether the line describes the side named directly above it.
// Any doubt about the layout ends the scan until the next prompt, so the line
// keeps its usual meaning. Hidden input cannot start one either.
func (s *scanBlock) view(lower string, hidden bool) bool {
	fresh := s.fresh
	s.fresh = false
	switch {
	case s.broken:
		return false
	case !s.started:
		if lower != "" {
			s.started, s.broken = true, hidden || lower != scanHeading
		}
		return false
	case strings.Contains(lower, "==") || lower == scanHeading:
		m := scanSection.FindStringSubmatch(lower)
		if m == nil || slices.Contains(s.sides, m[1]) {
			s.broken = true
			return false
		}
		s.sides, s.fresh = append(s.sides, m[1]), true
		return false
	}
	return fresh && slices.Contains(scanViews, lower)
}
