package state

import "strings"

const (
	// A named lamp or orb dims or goes out, not necessarily the player's.
	lightSource = "light_source"
	// A described place is dark. The game prints the same line for the
	// room itself and for an adjacent one viewed through an exit.
	darkView = "dark_view"
	darkLine = "темно хоть глаз выколи"
)

// MentionsDark is a cheap first test. A quote passes it too, so only a parsed
// block can tell what the line means.
func MentionsDark(text string) bool { return strings.Contains(strings.ToLower(text), darkLine) }

func isDark(lower string) bool { return strings.TrimRight(lower, ".!") == darkLine }

// lightCause names the evidence, never the reason for the darkness. The
// commands sent earlier cannot settle it: a late answer looks the same.
func lightCause(lower string) string {
	if isDark(lower) {
		return darkView
	}
	return lightSource
}
