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
	QuestRefused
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
	Prompted          EventKind = "prompt"
	RecallBlocked     EventKind = "recall_blocked"
	RecallUnconfirmed EventKind = "recall_unconfirmed"
	SpellFailed       EventKind = "spell_failed"
	MoveBlocked       EventKind = "move_blocked"
	TooTired          EventKind = "too_tired"
	NotStanding       EventKind = "not_standing"
	SeatedRefusal     EventKind = "seated_refusal"
	Defeated          EventKind = "defeated"
	TargetGone        EventKind = "target_gone"
	NoFight           EventKind = "no_fight"
	Untargeted        EventKind = "untargeted"
	Incapacitated     EventKind = "incapacitated"
	Dead              EventKind = "dead"
	Fell              EventKind = "fell"
	Stunned           EventKind = "stunned"  // For a while, with health left.
	Helpless          EventKind = "helpless" // A command refused during the stun.
	Awake             EventKind = "awake"
	Dark              EventKind = "dark" // The answer to a plain look.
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
	CatalogOnly   bool   // Only catalog messages, no independent evidence of travel.
	Empty         bool   // No text before the prompt. Could be a tick or a blank Enter.
	Stood         bool
	ZoneUnread    bool // A zone heading came first, but its rows were not all understood.
	RoomShown     bool
	Effects       bool
	NoEffects     bool
	SpellFailure  string
	Senseless     bool
	Untargeted    string    // The line refusing a skill without a target, outside a fight.
	Refused       bool      // A lone "Не удалось.", from a spell or a skill. It names neither.
	Page          *HelpPage // Shaped like help. The topic is still unchecked.
	Climb         bool      // A fall, or practice in climbing together with a new room.
	Trail         string    // "trail_found" or "no_trail", the result of выследить.
	NoLots        bool      // The whole block says that nothing is for sale.
	Ate           bool      // The block opens with our own finished meal.
	Kit           bool      // The whole block is our own equipment list.
	SearchBegan   bool      // Owned by искать even after a blank line.
	Fall          string    // The line that reports the fall.
	Dark          bool      // The block opens with the line about darkness and shows no titled room.
	Window        bool      // The block shows a place behind a window, not ours.
	Helpless      bool      // The block opens with "Вы беспомощны!", so the command did nothing.
	Kick          bool      // The block opens with our own kick.
	Style         Style     // The block opens with a direct answer naming this fighting style.
	StyleFailed   bool      // That answer refuses it.
	Glued         bool      // An ambient line came first, then a room or a corpse list.
	Corpse        bool      // That list.
	LashHit       bool      // The block opens with the caster's own электрокнут.
	Confirmation  Confirmation
	RecallFailure string
	BlindOnly     bool // Direct visibility report, alone or right after the price of a recall. No evidence of travel.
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
	case seatedAnswer:
		// Only the command that received this answer can identify a failed move.
		return SeatedRefusal
	}
	if kind := stunKind(lower); kind != "" {
		return kind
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
	catalogOnly       bool
	zoneHeader        string
	blindOnly         bool
	chargedOnly       bool // Only the price of a recall so far.
	helpless          bool
	dark              bool
	weakened          bool // An incoming spell can occur immediately after a prompt.
	described, moved  bool // Exits followed a title, or something moved us.
	whose             whosePlace
	gap, refusedMove  bool // An empty line came below some text.
	thornsOnly        bool // The block contains only the message about tangled branches.
	noEffects         bool
	spellFailure      string
	refused           bool
	help              helpScan
	scan              scanBlock
	window            windowBlock
	carried           bool // The block opens with the list of what we carry.
	kit               kitPage
	auction           auctionBlock
	lashHit           bool
	kick              bool
	style             styleReply
	ambient, opened   bool   // Messages before the first line of substance.
	first             string // That line, if such messages came before it.
	glued, corpse     bool
	practised         bool
	tookFood, ate     bool
	searchBegan       bool
	senseless         bool   // A direct refusal that many commands share.
	untargeted        string // The line refusing a skill without a target.
	trail             string // Result of выследить.
	searchEnded       bool   // The delayed result of an earlier искать.
	fell              string
	mixedFall         bool // Repeated fall or unrelated text in this block.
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

func (b blockStart) reply(roomShown bool) bool {
	// A prompt after this line alone proves neither success nor refusal.
	if b.thornsOnly {
		return false
	}
	// With a weakness message in the block, proximity to the previous
	// prompt alone cannot establish ownership of an answer.
	direct := b.newlines == 0 && (!b.weakened || roomShown || b.stood || b.kick || b.lashHit || b.spellFailure != "" || b.refused)
	return b.score || b.glued || b.trail != "" || b.auction.empty || b.page() != nil || b.searchBegan || b.effects || b.confirmation != NoConfirmation || b.recallFailure != "" || direct || !b.text && b.newlines == 1
}
