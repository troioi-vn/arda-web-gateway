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
	auction                               bool   // Without arguments, which could name a lot or a bid.
	aimedLook                             bool   // It can describe darkness somewhere else.
	scan                                  bool   // Only the full word, since a shorter one can mean another command.
	kit                                   bool   // Likewise.
	report                                bool   // It only prints a list about us or the world.
	side                                  string // Where an aimed look goes, in the words of the exits line.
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
	in.auction = normalized == "аукцион"
	in.look = normalized == "смотреть"
	in.aimedLook = verb == "смотреть" && !in.look
	switch normalized {
	case "очки", "счет", "счёт", "инвентарь", "кто", "время", "погода", "умения", "заклинания":
		in.report = true
	}
	if in.aimedLook {
		in.side = sides[strings.TrimSpace(rest)]
	}
	in.scan = normalized == "скан"
	in.kit = normalized == "экипировка" || normalized == "экипировка все"
	in.effects = normalized == "эффекты"
	return in
}

func (in *Intent) Navigation() state.NavigationAction {
	return state.NavigationAction{Where: in.confirmation == state.ZoneList, Recall: in.recall, MayMove: in.Moves() || in.mayRelocate}
}

var sides = map[string]string{
	"с": "север", "ю": "юг", "в": "восток", "з": "запад", "n": "север", "s": "юг", "e": "восток", "w": "запад",
	"north": "север", "south": "юг", "east": "восток", "west": "запад", "u": "вверх", "up": "вверх", "d": "вниз", "down": "вниз",
	"св": "северо-восток", "сз": "северо-запад", "юв": "юго-восток", "юз": "юго-запад",
	"север": "север", "юг": "юг", "восток": "восток", "запад": "запад", "вверх": "вверх", "вниз": "вниз",
	"северо-восток": "северо-восток", "северо-запад": "северо-запад", "юго-восток": "юго-восток", "юго-запад": "юго-запад",
}

// Ask tells the parser what the answer can be, so that a view through a window
// cannot pass for our own room. Only the full word смотреть counts as a look.
func (in *Intent) Ask() state.Ask {
	switch {
	case in.blank:
		return state.Ask{Kind: state.AskBlank}
	case in.aimedLook:
		return state.Ask{Kind: state.AskLook, Side: in.side}
	case in.Moves(), in.mayRelocate:
		return state.Ask{Kind: state.AskPlace, Moves: true}
	case in.look:
		return state.Ask{Kind: state.AskPlace}
	case in.info, in.confirmation != state.NoConfirmation, in.scan, in.kit, in.effects, in.attack, in.kick, in.eat, in.stand, in.style != "":
		return state.Ask{Kind: state.AskQuiet}
	case in.report:
		return state.Ask{Kind: state.AskQuiet}
	}
	return state.Ask{}
}

func (in *Intent) PlainLook() bool { return in.look }

// Casts reports an attempt at any spell, a recall included.
func (in *Intent) Casts() bool { return in.spell }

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

// neverPeers lists the commands that cannot show what is behind a window. An
// unknown one can be another word for смотреть.
func (in *Intent) neverPeers() bool {
	return in.neverCasts() || in.blank || in.spell || in.info || in.search || in.dig || in.track || in.bury ||
		in.eat || in.scan || in.kit || in.style != "" || in.confirmation != state.NoConfirmation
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

// WindowSeen is the outcome of a look that showed a place behind a window.
const WindowSeen = "window_view"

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
	case t.aimedLook && a.Window:
		return WindowSeen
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
