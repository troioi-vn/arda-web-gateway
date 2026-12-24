package state

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type EventKind string

const (
	Prompted      EventKind = "prompt"
	MoveBlocked   EventKind = "move_blocked"
	TooTired      EventKind = "too_tired"
	NotStanding   EventKind = "not_standing"
	TargetGone    EventKind = "target_gone"
	NoFight       EventKind = "no_fight"
	Incapacitated EventKind = "incapacitated"
	Dead          EventKind = "dead"
)

// Event is something recognized in the text, in the order the game sent it.
// Prompt, Fight and Reply are only set on a Prompted event.
type Event struct {
	Kind   EventKind
	Line   string
	Prompt PromptTuple
	Fight  *Fight
	Reply  bool // This prompt ends the answer to a command, not an ambient message.
}

// Each prefix starts a line of its own. Chat puts the speaker first, so a
// player quoting one of these does not match.
var lineKinds = []struct {
	prefix string
	kind   EventKind
}{
	{"вы не можете идти в этом направлении", MoveBlocked},
	{"вы слишком устали", TooTired},
	{"вы слишком расслаб", NotStanding},
	{"здесь таких нет", TargetGone},
	{"это умение пригодится вам во время боя", NoFight},
	{"вам очень плохо, и вы не в состоянии", Incapacitated},
	{"невозможно, вас сильно оглушило", Incapacitated},
	{"|перестали тревожить вас. ваша душа устремилась на запад", Dead},
	{"чьи-то сильные руки волокут ваше безжизненное тело", Dead},
}

func lineKind(lower string) EventKind {
	for _, known := range lineKinds {
		if strings.HasPrefix(lower, known.prefix) {
			return known.kind
		}
	}
	// A closed exit names the obstacle: "Выход в ворота закрыт."
	if strings.HasPrefix(lower, "выход в ") && strings.HasSuffix(lower, " закрыт.") {
		return MoveBlocked
	}
	return ""
}

// parseFight reads what follows оп in a prompt. The condition can mix Latin
// and Cyrillic letters, so it is passed on as is. A blinded character sees
// "Кто-то" and no condition.
func parseFight(prompt string) *Fight {
	_, rest, ok := strings.Cut(prompt, "оп")
	if !ok {
		return nil
	}
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ">"))
	if first, _ := utf8.DecodeRuneInString(rest); !unicode.IsLetter(first) {
		return nil // Empty, or a custom prompt that shows money here.
	}
	opponent, condition, _ := strings.Cut(rest, ":")
	return &Fight{Opponent: strings.TrimSpace(opponent), Condition: strings.TrimSpace(condition)}
}

// blockStart tells a command's answer from an ambient message. SMAUG starts
// unsolicited output on a new line, while an answer directly follows the old
// prompt. An empty answer is a single newline before the next prompt. The score
// begins with a blank line of its own, but nobody sees it without asking.
type blockStart struct {
	newlines int
	text     bool
	score    bool
}

func (b *blockStart) read(s string) {
	for _, r := range s {
		if b.text {
			return
		}
		if r == '\n' {
			b.newlines++
		} else if !unicode.IsSpace(r) {
			b.text = true
		}
	}
}

func (b blockStart) reply() bool { return b.score || b.newlines == 0 || !b.text && b.newlines == 1 }
