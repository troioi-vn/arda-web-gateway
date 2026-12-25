package state

import (
	"regexp"
	"strconv"
	"strings"
)

// This status is scoped to the live session. The last unknown cursor also
// stops a batch when a valid prompt follows in the very same socket read.
type PromptStatus struct {
	Unsupported            bool
	LastKnown, LastUnknown int64
	Details                *PromptDetails
	Resources              *PromptTuple // Last complete public reading, immutable at this cursor.
}

type PromptDetails struct {
	Coins   int    `json:"coins"`
	Daypart string `json:"daypart"`
}

var compactGold = regexp.MustCompile(`(\d+)\$[ \t]+\((\p{L}+)\)`)

func promptDetails(prompt string) *PromptDetails {
	if prompt[0] != '>' {
		return nil
	}
	m := compactGold.FindStringSubmatch(prompt)
	if m == nil {
		return nil
	}
	coins, err := strconv.Atoi(m[1])
	if err != nil {
		return nil
	}
	return &PromptDetails{Coins: coins, Daypart: strings.Clone(m[2])}
}
