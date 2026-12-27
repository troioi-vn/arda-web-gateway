// Package reply assigns observations to dispatched actions. It has no access
// to sockets, the queue, or the original command after classification.
package reply

import (
	"strings"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// Intent contains only reply discriminators. Cursor and SentAt are fixed at
// handoff. Identity, not equality of fields, distinguishes repeated actions.
type Intent struct {
	paced                                 bool
	blank                                 bool
	mayRelocate                           bool
	confirmation                          state.Confirmation
	recall, spell, lash, attack, climb    bool
	help, search, dig, track, bury        bool
	kick, corpse                          bool
	style                                 state.Style     // Only a style with known replies.
	topic                                 state.HelpQuery // Hashed, for a help request only.
	info, stand, direction, look, effects bool
	eat                                   bool
	aimedLook                             bool // It can describe darkness somewhere else.
	SentAt                                time.Time
	Cursor                                int64

	// Seq numbers the lines of a session. OwedFrom is the first earlier line
	// for which the game had not sent as much as a prompt when this one left,
	// or zero. Both are fixed at handoff too.
	Seq, OwedFrom int64
}

func Classify(command string, paced bool) Intent {
	in := Intent{paced: paced, blank: command == ""}
	// Keep only the reply discriminators, never the input itself.
	normalized := strings.ToLower(strings.TrimSpace(command))
	switch normalized {
	case "задание отменить":
		in.confirmation = state.QuestCancelled
	case "сохранить":
		in.confirmation = state.Saved
	case "где":
		in.confirmation = state.ZoneList
	case "колд возврат":
		in.recall = true
	}
	verb, rest, _ := strings.Cut(normalized, " ")
	in.spell = verb == "колд" || verb == "колдовать"
	spell, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
	in.lash = in.spell && spell == "электрокнут"
	in.attack = verb == "убить"
	in.climb = verb == "лезть" || verb == "climb"
	in.search = verb == "искать" || verb == "search"
	in.track = verb == "выследить" || verb == "track"
	in.kick = verb == "лягнуть" || verb == "пнуть" || verb == "kick"
	in.corpse = verb == "смотреть" && strings.HasPrefix(rest, "в ")
	in.bury = verb == "закопать" || verb == "bury"
	in.dig = verb == "копать" || verb == "dig"
	if verb == "стиль" || verb == "style" {
		in.style = state.NamedStyle(strings.TrimSpace(rest))
	}
	in.help = verb == "спра" || verb == "справка"
	if in.help {
		in.confirmation, in.topic = state.HelpTopic(rest), state.NewHelpQuery(rest)
	}
	in.info = in.help || normalized == "запись дата" || normalized == "надеть шарик"
	in.stand = normalized == "встать"
	in.direction = IsDirection(normalized)
	switch verb {
	case "северо-восток", "северо-запад", "юго-восток", "юго-запад", "св", "сз", "юв", "юз",
		"войти", "влезть", "enter", "бежать", "flee":
		in.mayRelocate = true
	}
	in.eat = verb == "есть" || verb == "съесть" || verb == "eat"
	in.look = normalized == "смотреть"
	in.aimedLook = verb == "смотреть" && !in.look
	in.effects = normalized == "эффекты"
	return in
}

func (in *Intent) Navigation() state.NavigationAction {
	return state.NavigationAction{Where: in.confirmation == state.ZoneList, Recall: in.recall, MayMove: in.Moves() || in.mayRelocate}
}

func (in *Intent) PlainLook() bool { return in.look }

// Paced returns a copy that only specific evidence can close, as in a paced batch.
func (in Intent) Paced() *Intent { in.paced = true; return &in }

// MayFindDark reports whether darkness can answer this line about another place.
func (in *Intent) MayFindDark() bool      { return in.Moves() || in.mayRelocate || in.aimedLook }
func (in *Intent) Moves() bool            { return in.direction || in.climb || in.recall }
func (in *Intent) InterruptsSearch() bool { return in.Moves() || in.attack }

// neverCasts lists the commands that cannot be a spell under another name.
func (in *Intent) neverCasts() bool {
	return in.attack || in.kick || in.direction || in.climb || in.mayRelocate || in.look || in.stand || in.effects
}

func (in *Intent) SearchAction() string {
	if in.search {
		return "search"
	}
	if in.dig {
		return "dig"
	}
	return ""
}

// IsDirection recognizes the single steps accepted in a space-separated route.
func IsDirection(step string) bool {
	switch strings.ToLower(step) {
	case "с", "ю", "в", "з", "север", "юг", "восток", "запад", "вверх", "вниз",
		"n", "s", "e", "w", "u", "d", "north", "south", "east", "west", "up", "down":
		return true
	}
	return false
}

// Followable reports whether this ticket has a specific reply marker.
// Generic prompt-terminated text is insufficient for a late read.
func (t *Intent) Followable() bool {
	return t.look || t.effects || t.track || t.direction || t.climb || t.recall || t.help || t.style != "" || t.confirmation != state.NoConfirmation
}

// SpellRefused names the outcome of any refused spell but recall, which has
// outcomes of its own.
const SpellRefused = "spell_failed"

// Outcome describes only evidence from an answer already assigned by
// AnswerIndex. Even a freshly described room does not prove the destination.
func (t *Intent) Outcome(a Answer) string {
	switch {
	case a.Helpless:
		return "helpless"
	case t.recall && a.NoMagic:
		return "recall_blocked"
	case t.recall && a.SpellFailed:
		return "recall_fizzled"
	case t.recall && a.AlreadyHere:
		return "recall_already"
	case t.recall && a.BlindOnly:
		return "recall_unconfirmed"
	case t.recall && a.RecallFailed:
		return "recall_blocked"
	case a.Style != "" && a.Style == t.style && a.StyleFailed:
		return "style_failed"
	case a.Style != "" && a.Style == t.style:
		return "style_set"
	case t.spell && a.SpellFailed:
		return SpellRefused
	case t.recall && a.RoomShown:
		return "recall_room"
	case (t.direction || t.climb) && a.Fell:
		return "climb_failed"
	case (t.look || t.direction || t.climb) && a.RoomShown:
		return "room_shown"
	case t.look && a.Dark:
		return "dark"
	case t.track:
		return a.Trail
	case t.effects && a.NoEffects:
		return "no_effects"
	case t.effects && a.Effects:
		return "effects"
	case a.Confirmation == state.MissingHelp:
		return "help_missing"
	case a.Confirmation.IsHelp(), t.help && a.Page != nil:
		return "help_page"
	case a.Confirmation == state.ZoneList:
		return "zone_list"
	case a.Confirmation == state.Saved:
		return "saved"
	case a.Confirmation == state.QuestRefused && t.confirmation == state.QuestCancelled:
		return "quest_refused"
	case a.Confirmation == state.QuestCancelled:
		return "quest_cancelled"
	}
	return ""
}

func (in *Intent) DelaySkill() string {
	switch {
	case in.track:
		return "выследить"
	case in.bury:
		return "закопать"
	}
	return ""
}
