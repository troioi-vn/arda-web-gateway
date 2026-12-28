package reply

import (
	"slices"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// History is bounded by transcript retention and the last private boundary.
type History struct {
	Sends                 []*Intent
	Start, PrivateThrough int64
}

// AnswerIndex returns the matching reply index or -1. The game works through its input
// in order, so each answer belongs to the oldest open line, whoever typed it.
// Keep earlier attempts at the same confirmed action beyond the usual
// timeout so a late confirmation cannot acknowledge a newer attempt.
func (o History) AnswerIndex(t *Intent, timeout time.Duration, answers []Answer) int {
	index, _ := o.MatchAnswer(t, timeout, answers)
	return index
}

// MatchAnswer reports only the shape and assignment of candidate replies.
// It never copies a command, opponent or transcript into diagnostics.
func (o History) MatchAnswer(t *Intent, timeout time.Duration, answers []Answer) (int, string) {
	reason := "no_reply_block"
	open, late := o.candidates(t, timeout)
	for i, answer := range answers {
		answer = answer.forOpen(open)
		if answer.Page != nil || answer.Confirmation == state.MissingHelp {
			var claimed bool
			if late, claimed = claimLate(late, open, answer); claimed {
				continue
			}
		}
		if len(open) == 0 || answer.Start <= open[0].Cursor {
			continue
		}
		if answer.Start <= t.Cursor && t.owes(open[0]) && t.SentAt.Sub(open[0].SentAt) >= timeout {
			continue // Its prompt already counted for a line before the owed one.
		}
		if answer.Start > t.Cursor && !answer.Empty && reason == "no_reply_block" {
			reason = "incompatible_reply"
		}
		// Only где prints that heading. An older где has had its turn even if
		// a row was not understood, or it would claim every later list.
		if answer.ZoneUnread && open[0] != t && open[0].confirmation == state.ZoneList {
			open = open[1:]
			continue
		}
		var ok bool
		open, ok = answer.align(open)
		if !ok {
			continue
		}
		var decision confirmationResult
		open, decision = answer.confirm(open, o.PrivateThrough)
		if decision == otherTopic && answer.Start > t.Cursor {
			reason = "other_topic"
		}
		if decision != compatible || !open[0].accepts(answer) {
			continue
		}
		if open[0] == t {
			return i, ""
		}
		if answer.Start > t.Cursor && !answer.Empty && open[0].SentAt.Before(t.SentAt) {
			reason = "earlier_step"
		}
		open = open[1:]
	}
	return -1, reason
}

const helpMemory = time.Minute

// owedMemory bounds how long a silent game can still owe an answer.
const owedMemory = time.Minute

// owes reports whether the game had given no sign of having read s when t left.
// The usual timeout retires a line whose answer went unrecognised. Without even
// a prompt since, there was nothing to recognise: the answer is late, and it
// comes before that of t.
func (t *Intent) owes(s *Intent) bool {
	return t.OwedFrom > 0 && s.Seq >= t.OwedFrom && s.Seq < t.Seq && t.SentAt.Sub(s.SentAt) < owedMemory
}

// claimLate gives a page to an earlier help request that nothing answered in
// time. Otherwise a slow page could confirm the next request, since pages
// mention each other. A page titled after the current request stays with it.
func claimLate(late, open []*Intent, a Answer) ([]*Intent, bool) {
	n := 0
	for n < len(late) && late[n].Cursor < a.Start {
		n++
	}
	current := len(open) > 0 && a.Start > open[0].Cursor
	if n == 0 || current && (a.Page == nil || a.Page.Titles(open[0].topic)) {
		return late, false
	}
	for i, t := range late[:n] {
		if a.Page != nil && a.Page.Titles(t.topic) {
			return late[i+1:], true
		}
	}
	return late[1:], true
}

// candidates bounds the FIFO by the retained transcript. Repeating the
// same action cannot retire an earlier request for the same evidence.
func (o History) candidates(t *Intent, timeout time.Duration) ([]*Intent, []*Intent) {
	open := make([]*Intent, 0, len(o.Sends))
	var late []*Intent // Earlier help requests past the usual timeout.
	for _, s := range o.Sends {
		sameAction := t.confirmation != state.NoConfirmation && t.confirmation == s.confirmation ||
			t.recall && s.spell || (t.track && s.track || t.auction && s.auction) && t.SentAt.Sub(s.SentAt) < helpMemory
		if s.Cursor >= o.Start && (t.SentAt.Sub(s.SentAt) < timeout || sameAction || t.owes(s)) {
			open = append(open, s)
		} else if t.help && s.help && s.Cursor >= o.Start && t.SentAt.Sub(s.SentAt) < helpMemory {
			late = append(late, s)
		}
	}
	return open, late
}

func (answer Answer) forOpen(open []*Intent) Answer {
	if answer.Confirmation == state.QuestRefused {
		// "Не помню ни о каких заданиях" also answers other questions about
		// a quest. Only an outstanding cancellation needs it as evidence.
		answer.Confirmation = state.NoConfirmation
		if slices.ContainsFunc(open, func(s *Intent) bool {
			return s.confirmation == state.QuestCancelled && answer.Start > s.Cursor
		}) {
			answer.Confirmation = state.QuestCancelled
		}
	}
	return answer
}

// align only skips a contiguous prefix known to be incompatible with
// specific evidence. Retain the shortened FIFO even when a later check fails.
func (answer Answer) align(open []*Intent) ([]*Intent, bool) {
	// A page beginning with a newline can leave a help ticket
	// unmatched. Only bypass a contiguous prefix of commands that
	// cannot stand up, move or cast recall. Never bypass another move,
	// a skill, cancellation, or an unknown command.
	if answer.Confirmation == state.NoConfirmation && open[0].info && (answer.Stood || answer.RoomShown || answer.Dark || answer.Effects || answer.RecallFailed) {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.info })
		if j >= 0 && answer.Start > open[j].Cursor &&
			(answer.Effects && open[j].effects || answer.Stood && open[j].stand || answer.RoomShown && (open[j].direction || open[j].look) || answer.Dark && open[j].look || answer.RecallFailed && open[j].recall) {
			open = open[j:]
		}
	}
	// An attack often gets only a combat prompt, which confirms nothing
	// and leaves its ticket open. It cannot produce a spell's own reply,
	// so pass over attacks, and only attacks, to the next spell in line.
	// The game answers in order, and a named refusal of a spell can answer
	// nothing else. So an escape or a step whose own answer went unrecognised
	// must not keep it from the spell. An unknown command can be a shortened
	// cast, so it still holds its place.
	if answer.Confirmation == state.NoConfirmation && !answer.RoomShown && answer.SpellFailed {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.neverCasts() })
		if j > 0 && answer.Start > open[j].Cursor && open[j].spell {
			open = open[j:]
		}
	}
	if answer.Confirmation == state.NoConfirmation && !answer.RoomShown && (answer.LashHit || answer.SpellFailed || answer.Refused) {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack })
		if j > 0 && answer.Start > open[j].Cursor && (answer.LashHit && open[j].lash || (answer.SpellFailed || answer.Refused) && open[j].spell) {
			open = open[j:]
		}
		if answer.LashHit && open[0].attack {
			return open, false
		}
	}
	// A style names itself. Help, an attack or a request for another named
	// style cannot have produced that line, so none of them may consume it.
	// Any other command, an abbreviated style included, holds its place.
	if answer.Style != "" {
		j := slices.IndexFunc(open, func(s *Intent) bool {
			return !s.attack && !s.info && (s.style == "" || s.style == answer.Style)
		})
		if j < 0 || answer.Start <= open[j].Cursor || j > 0 && open[j].style != answer.Style {
			return open, false
		}
		open = open[j:]
	}
	// Only есть ends in a meal. The game answers in order, so help and looks
	// before it were read, even if their own answers went unrecognised. An
	// unknown command can be a shortened есть and still holds its place.
	if answer.Ate && answer.Confirmation == state.NoConfirmation {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.info && !s.look && !s.aimedLook })
		if j > 0 && answer.Start > open[j].Cursor && open[j].eat {
			open = open[j:]
		}
	}
	// Only a bare аукцион ends in the empty list. Help, looks and attacks before
	// it were read. With arguments, shortened or unknown, a command holds its
	// place and does not get this answer either.
	if answer.NoLots {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack && !s.kick && !s.info && !s.look && !s.scan })
		if j < 0 || answer.Start <= open[j].Cursor || !open[j].auction {
			return open, false
		}
		open = open[j:]
	}
	// A bare combat prompt leaves убить open. The kick names itself.
	if answer.Kick {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack })
		if j > 0 && answer.Start > open[j].Cursor && open[j].kick {
			open = open[j:]
		}
		if open[0].attack {
			return open, false
		}
	}
	// Only a move can end in a fall or in climbing practice. It may pass
	// over attacks and read-only commands, never over another move or skill.
	if answer.Climb {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack && !s.info })
		if j > 0 && answer.Start > open[j].Cursor && (open[j].direction || open[j].climb) {
			open = open[j:]
		}
		if !open[0].direction && !open[0].climb {
			return open, false
		}
	}
	// A trail belongs to выследить alone. A late one must not release a
	// move, and a room cannot answer выследить, so it goes to the move.
	// The game answers in order, so a plain look or a scan before выследить was
	// read, even if a system line in front hid its own answer. An unknown
	// command can be a shortened выследить and still holds its place.
	if answer.Trail != "" {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack && !s.info && !s.look && !s.scan })
		if j > 0 && answer.Start > open[j].Cursor && open[j].track {
			open = open[j:]
		}
		if !open[0].track {
			return open, false
		}
	} else if answer.RoomShown && open[0].track {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.track })
		if j < 0 || answer.Start <= open[j].Cursor || !open[j].direction && !open[j].look {
			return open, false
		}
		open = open[j:]
	}
	// Only экипировка prints the whole list of what we wear. An attack often
	// leaves its ticket open, and neither it nor a kick, a look or a scan can
	// print that list. The game answers in order, so they were read. A move, a
	// spell or an unknown command, a shortened экипировка included, holds its place.
	if answer.Kit && answer.Confirmation == state.NoConfirmation {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack && !s.kick && !s.info && !s.look && !s.scan })
		if j > 0 && answer.Start > open[j].Cursor && open[j].kit {
			open = open[j:]
		}
	}
	// Only a look at something shows the place behind a window. The commands
	// passed here never print it and were read before that look. A move or an
	// unknown command holds its place.
	if answer.Window {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack && !s.kick && !s.info && !s.look && !s.scan })
		if j > 0 && answer.Start > open[j].Cursor && open[j].aimedLook {
			open = open[j:]
		}
	}
	if answer.SearchBegan {
		j := slices.IndexFunc(open, func(s *Intent) bool { return !s.attack && !s.info })
		if j > 0 && answer.Start > open[j].Cursor && (open[j].search || open[j].dig) {
			open = open[j:]
		}
	}
	return open, true
}

type confirmationResult uint8

const (
	incompatible confirmationResult = iota
	compatible
	otherTopic
)

// confirm handles exact confirmations and topic checks after alignment.
func (answer Answer) confirm(open []*Intent, privateThrough int64) ([]*Intent, confirmationResult) {
	// An exact confirmation can realign the queue after an
	// unsolicited-looking page. Only the oldest matching send owns it.
	if answer.Page != nil && (!open[0].help || answer.Confirmation == state.NoConfirmation || open[0].confirmation == state.NoConfirmation) {
		// Shape alone is not enough. The page must name the topic of the
		// oldest open line, which must itself be a help request.
		first := open[0]
		if !first.help || first.confirmation != state.NoConfirmation || first.Cursor < privateThrough {
			return open, incompatible
		}
		if !answer.Page.Titles(first.topic) && !answer.Page.Mentions(first.topic) {
			return open, otherTopic
		}
	} else if answer.Confirmation.IsHelp() {
		// A different or abbreviated query might produce the same page.
		// Never skip an outstanding ticket to claim it, even on a miss.
		first := open[0]
		if !first.help || first.Cursor < privateThrough ||
			answer.Confirmation != state.MissingHelp && first.confirmation != answer.Confirmation {
			return open, incompatible
		}
	} else if answer.Confirmation != state.NoConfirmation {
		j := slices.IndexFunc(open, func(s *Intent) bool { return s.confirmation == answer.Confirmation })
		if j < 0 || answer.Start <= open[j].Cursor {
			return open, incompatible
		}
		open = open[j:]
	} else if open[0].confirmation != state.NoConfirmation || open[0].help && open[0].paced {
		// A tick, chat, cooldown or a late answer cannot unlock the route.
		return open, incompatible
	}
	return open, compatible
}

func (in *Intent) accepts(answer Answer) bool {
	// A list of effects can start on a new line. Only its own
	// command can claim that page. Conversely, unrelated output
	// cannot finish a paced observation.
	if answer.CatalogOnly && (in.Moves() || in.attack || in.stand || in.search || in.dig || in.track || in.kick || in.bury) {
		return false
	}
	if answer.Window && in.neverPeers() {
		return false // The view proves neither a step nor a look around.
	}
	if answer.Effects != in.effects || in.look && in.paced && !answer.RoomShown && !answer.Dark {
		return false
	}
	// After an ambient line only a room or a corpse list counts, and only
	// for the command that asks for one.
	if answer.Glued && !(answer.Dark && in.look || answer.RoomShown && (in.direction || in.look) || answer.Corpse && in.corpse) {
		return false
	}
	// A refusal never proves travel. A successful recall must show
	// a named room and exits. Preserve FIFO for other spells and skills.
	if answer.RecallFailed && (!in.recall || answer.RoomShown) {
		return false
	}
	if answer.SpellFailed && (!in.spell || answer.RoomShown) {
		return false
	}
	// A direct blind report closes the turn only as an inconclusive stop.
	// Otherwise this ticket can consume the next recall's explicit reply.
	if in.recall && !answer.RecallFailed && !answer.SpellFailed && !answer.RoomShown && !answer.BlindOnly && !answer.Helpless {
		return false
	}
	// Health ticks can be indistinguishable from a blank Enter.
	if answer.Empty && !in.blank {
		return false
	}
	return true
}
