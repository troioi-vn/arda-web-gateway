package catalog

import (
	"fmt"
	"html"
	"strings"
)

// Markdown renders the complete reference, or just the table used inside
// the player's notes. The rest of that guide belongs to its author.
func (s *Set) Markdown(zonesOnly bool) string {
	var b strings.Builder
	if !zonesOnly {
		fmt.Fprintf(&b, "# Game phrases\n\nGenerated from phrases.txt by make catalog-docs. SHA-256 %s\n\n", s.id)
		b.WriteString("A zone message warns of an upcoming reset. It establishes neither the time nor the return of any creature.\n\n")
	}
	b.WriteString("| Zone | Warning | Source |\n| --- | --- | --- |\n")
	for _, r := range s.rows {
		if r.Kind == Zone {
			fmt.Fprintf(&b, "| %s | «%s» | %s |\n", cell(r.Name), r.Phrase, cell(r.Source))
		}
	}
	if zonesOnly {
		return b.String()
	}
	b.WriteString("\nA start sets or restarts a timer. An end removes it and raises effect_expired. A notice raises the same event. For закаменеть and подводное дыхание it also removes the timer, which only a list of effects can set. Other notices have no timer.\n\n| Kind | Effect | Phrase | Source |\n| --- | --- | --- | --- |\n")
	for _, r := range s.rows {
		if r.Kind != Zone {
			fmt.Fprintf(&b, "| %s | %s | «%s» | %s |\n", r.Kind, cell(r.Name), r.Phrase, cell(r.Source))
		}
	}
	return b.String()
}

func cell(s string) string {
	return strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`").Replace(html.EscapeString(s))
}
