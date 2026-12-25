package state

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTellLines = 6
	tellWindow   = 2 * time.Second
)

var tellPrefix = regexp.MustCompile(`^([\p{L}-]+(?: [\p{L}-]+){0,5}) (?:говорит вам|шепчет вам(?: на ухо)?|спрашивает вас|обращается к вам|отвечает вам|сказал[аи]? вам) ['"«]`)

type speech struct {
	prefix, speaker string
	started         time.Time
}

// EndSpeech prevents a later answer from extending the preceding conversation.
func (q *Inbox) EndSpeech() { q.speech = speech{} }

// Publish immediately, even without a prompt. Each line has its own ID.
// alertText strips controls, so only the gateway can insert a line break.
func (q *Inbox) tell(line, lower string) bool {
	match := tellPrefix.FindStringSubmatch(lower)
	if match == nil {
		// The merchant cries between the second and third lines.
		if q.speech.speaker == "" || lower != q.speech.speaker+" заплакал." {
			q.EndSpeech()
		}
		return false
	}
	now := time.Now()
	if n := len(q.events); n > 0 && q.speech.prefix == match[0] && now.Sub(q.speech.started) <= tellWindow {
		last := &q.events[n-1]
		if last.Kind == "tell" && last.occurrences() < maxTellLines &&
			utf8.RuneCountInString(last.Text)+1+utf8.RuneCountInString(line) <= maxAlertRunes {
			q.latest++
			last.Text += "\n" + alertText(line)
			last.ID, last.ReceivedAt = q.latest, now.UTC().Format(time.RFC3339Nano)
			return true
		}
	}
	q.add("tell", line, "", "")
	q.speech = speech{prefix: strings.Clone(match[0]), speaker: strings.Clone(match[1]), started: now}
	return true
}

func (a Alert) occurrences() int64 {
	if a.Kind == "tell" {
		return int64(1 + strings.Count(a.Text, "\n"))
	}
	return a.Count
}
