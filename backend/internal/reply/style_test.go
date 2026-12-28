package reply

import (
	"slices"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

func TestStyleReplyOwner(t *testing.T) {
	now := time.Now()
	evasive := Answer{Style: state.EvasiveStyle}
	standard := Answer{Style: state.StandardStyle}
	failed := Answer{Style: state.StandardStyle, StyleFailed: true}
	other := Answer{} // A direct line that names nothing.
	const wish = "стиль уклонение"
	for name, tc := range map[string]struct {
		commands []string
		answers  []Answer
		owner    []int // Command answered by each line, -1 for none.
		outcome  string
	}{
		"unmatched help":           {[]string{"справка туннель", wish}, []Answer{evasive}, []int{1}, "style_set"},
		"three help requests":      {[]string{"справка туннель", "спра щит", "справка доспех", wish}, []Answer{evasive}, []int{3}, "style_set"},
		"English":                  {[]string{"справка туннель", "Style  Evasive "}, []Answer{evasive}, []int{1}, "style_set"},
		"attack without an answer": {[]string{"убить волк", wish}, []Answer{evasive}, []int{1}, "style_set"},
		"failure is not success":   {[]string{"справка туннель", "стиль обычный"}, []Answer{failed}, []int{1}, "style_failed"},
		"foreign style":            {[]string{wish}, []Answer{standard}, []int{-1}, ""},
		"foreign, then our own":    {[]string{wish}, []Answer{standard, evasive}, []int{-1, 0}, "style_set"},
		"foreign after help":       {[]string{"справка туннель", wish}, []Answer{standard}, []int{-1}, ""},
		"answer to the older one":  {[]string{"стиль обычный", wish}, []Answer{standard, evasive}, []int{0, 1}, "style_set"},
		"older one got nothing":    {[]string{"стиль обычный", wish}, []Answer{evasive}, []int{1}, "style_set"},
		"same style twice":         {[]string{wish, wish}, []Answer{evasive, evasive}, []int{0, 1}, "style_set"},
		"same style, one answer":   {[]string{wish, wish}, []Answer{evasive}, []int{0}, ""},
		"unknown holds its place":  {[]string{"смеяться", wish}, []Answer{evasive}, []int{0}, ""},
		"abbreviated style holds":  {[]string{"ст укл", "стиль укл", wish}, []Answer{evasive, evasive, evasive}, []int{0, 1, 2}, "style_set"},
		"unknown behind help":      {[]string{"справка туннель", "смеяться", wish}, []Answer{evasive}, []int{-1}, ""},
		"generic after help":       {[]string{"справка туннель", wish}, []Answer{other}, []int{0}, ""},
		"generic refusal":          {[]string{wish}, []Answer{other}, []int{0}, ""},
		"unnamed style":            {[]string{"стиль агрессивный"}, []Answer{other}, []int{0}, ""},
		"help alone":               {[]string{"справка стиль"}, []Answer{evasive}, []int{-1}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var sends []*Intent
			for i, command := range tc.commands {
				in := Classify(command, i == len(tc.commands)-1)
				in.Cursor, in.SentAt = int64(i+1), now.Add(time.Duration(i-len(tc.commands))*time.Second)
				sends = append(sends, &in)
			}
			answers := slices.Clone(tc.answers)
			for i := range answers {
				answers[i].Start = int64(20 + i)
			}
			got := slices.Repeat([]int{-1}, len(answers))
			for i, in := range sends {
				if at := (History{Sends: sends[:i+1]}).AnswerIndex(in, 10*time.Second, answers); at >= 0 {
					got[at] = i
				}
			}
			if !slices.Equal(got, tc.owner) {
				t.Fatalf("owners %v, want %v", got, tc.owner)
			}
			last, outcome := sends[len(sends)-1], ""
			if i := slices.Index(got, len(sends)-1); i >= 0 {
				outcome = last.Outcome(answers[i])
			}
			if outcome != tc.outcome {
				t.Fatalf("outcome %q", outcome)
			}
		})
	}
}
