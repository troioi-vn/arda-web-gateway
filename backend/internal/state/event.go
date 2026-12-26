package state

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only the corresponding command can own a positive confirmation.
type Confirmation uint8

const (
	NoConfirmation Confirmation = iota
	QuestCancelled
	Saved
	ZoneList
	PushHelp
	LairHelp
	RepairHelp
	HealHelp
	BlindnessHelp
	MissingHelp
	Conflicting
)

type EventKind string

const (
	Prompted      EventKind = "prompt"
	RecallBlocked EventKind = "recall_blocked"
	SpellFailed   EventKind = "spell_failed"
	MoveBlocked   EventKind = "move_blocked"
	TooTired      EventKind = "too_tired"
	NotStanding   EventKind = "not_standing"
	SeatedRefusal EventKind = "seated_refusal"
	Defeated      EventKind = "defeated"
	TargetGone    EventKind = "target_gone"
	NoFight       EventKind = "no_fight"
	Incapacitated EventKind = "incapacitated"
	Dead          EventKind = "dead"
	Fell          EventKind = "fell"
)

// Event is something recognized in the text, in the order the game sent it.
// Prompt, Fight and Reply are only set on a Prompted event.
type Event struct {
	Kind          EventKind
	Line          string
	Prompt        PromptTuple
	Fight         *Fight
	Verdict       string // Standalone kill line in this prompt block.
	Reply         bool   // Candidate answer, subject to matching against sent lines.
	Empty         bool   // No text before the prompt. Could be a tick or a blank Enter.
	Stood         bool
	RoomShown     bool
	Effects       bool
	NoEffects     bool
	SpellFailure  string
	Refused       bool      // A lone "Не удалось.", from a spell or a skill. It names neither.
	Page          *HelpPage // Shaped like help. The topic is still unchecked.
	Climb         bool      // A fall, or practice in climbing together with a new room.
	Trail         string    // "trail_found" or "no_trail", the result of выследить.
	SearchBegan   bool      // Owned by искать even after a blank line.
	Fall          string    // The line that reports the fall.
	LashHit       bool      // The block opens with the caster's own электрокнут.
	Confirmation  Confirmation
	RecallFailure string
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

const tiredMount = "тот, на ком вы едете верхом, сильно утомлен."

func lineKind(lower string) EventKind {
	switch lower {
	case tiredMount:
		return TooTired
	case "въехать туда верхом? даже и не пробуйте.",
		"въехать верхом в помещение? даже и не пробуйте.",
		"вы не можете влезть туда.":
		return MoveBlocked
	case "вы не можете сделать этого в сидячем положении.":
		// Only the command that received this answer can identify a failed move.
		return SeatedRefusal
	}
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
// prompt. An empty answer is a single newline before the next prompt. A few
// replies have explicit markers even after a blank line.
type blockStart struct {
	attackTarget      string
	newlines          int
	text              bool
	score             bool
	seenLine, effects bool
	zoneHeader        bool
	noEffects         bool
	spellFailure      string
	refused           bool
	help              helpScan
	lashHit           bool
	practised         bool
	searchBegan       bool
	trail             string // Result of выследить.
	searchEnded       bool   // The delayed result of an earlier искать.
	fell              string
	stood             bool
	helpPage          Confirmation
	confirmation      Confirmation
	recallFailure     string
	verdict           string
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

func (b *blockStart) confirm(c Confirmation) {
	if b.confirmation != NoConfirmation || b.recallFailure != "" {
		b.confirmation = Conflicting
		return
	}
	b.confirmation = c
}

func (b blockStart) reply() bool {
	return b.score || b.trail != "" || b.page() != nil || b.searchBegan || b.effects || b.confirmation != NoConfirmation || b.recallFailure != "" || b.newlines == 0 || !b.text && b.newlines == 1
}
