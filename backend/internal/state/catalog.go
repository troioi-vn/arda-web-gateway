package state

import (
	"fmt"
	"strings"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

// CheckCatalog is shared by startup, the offline checker and reload. In
// particular a zone with no punctuation also claims the "!" and "." forms.
func CheckCatalog(set *catalog.Set) error {
	for _, r := range set.Rules() {
		lines := []string{r.Phrase}
		if r.Kind == catalog.Zone {
			stem := strings.TrimRight(r.Phrase, ".!")
			lines = append(lines, stem, stem+".", stem+"!", stem+"...")
		}
		for _, line := range lines {
			if reason := reserved(coreFacts(line)); reason != "" {
				return fmt.Errorf("line %d: conflicts with gateway signal %s", r.Line, reason)
			}
		}
	}
	return nil
}

func reserved(f lineFacts) string {
	if f.hazard != "" {
		return f.hazard
	}
	if f.kind != "" {
		return string(f.kind)
	}
	if f.speech || f.weakness || f.trail != "" || f.position != "" || f.mount != noMountFact {
		return "speech, weakness, trail or posture"
	}
	if f.item != "" {
		return itemBroken
	}
	l := f.lower
	if kind := alertKind(l); kind != "" {
		return kind
	}
	if strings.HasSuffix(l, strings.ToLower(departureSuffix)) || (&Inbox{}).questLine(f.text, l) {
		return "character exit or quest"
	}
	if hitOnUs.MatchString(l) || weatherLines[l] || changeReason(f.text) != "" || deathLine.MatchString(f.text) || recoveryLines[l] != "" || landedEyeStrike(l) {
		return "room, combat or effect change"
	}
	if searchStarts[l] != "" || searchResult("search", l) != "" || searchResult("dig", l) != "" || l == digRefused {
		return "search"
	}
	// Reuse the actual single-line command evidence, including refusals.
	var b blockStart
	b.observeReply(f)
	b.observeConfirmation(f)
	if b.confirmation != NoConfirmation || b.stood || b.thornsOnly || b.effects || b.refused || b.spellFailure != "" || b.recallFailure != "" || b.kick || b.lashHit || b.fell != "" || b.practised {
		return "command reply"
	}
	return ""
}
