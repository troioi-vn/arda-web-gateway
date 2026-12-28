package reply

import (
	"strings"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

type Answer struct {
	Start                                int64 // First chunk of this block, not the closing prompt's cursor.
	Empty, CatalogOnly                   bool
	Stood, RoomShown, Effects            bool
	ZoneUnread                           bool
	Confirmation                         state.Confirmation
	RecallFailed, AlreadyHere, BlindOnly bool
	SpellFailed, NoMagic, NoEffects      bool
	LashHit, Kick                        bool
	Glued, Corpse                        bool // See state.Event.
	Climb, Fell, SearchBegan             bool
	Refused, Helpless, Dark              bool
	Ate, Kit, Window, NoLots             bool
	Trail                                string
	Style                                state.Style
	StyleFailed                          bool
	Page                                 *state.HelpPage
}

// FromPrompt drops raw lines, names and prompt values before matching.
func FromPrompt(start int64, e state.Event) Answer {
	return Answer{
		Start: start, Empty: e.Empty, CatalogOnly: e.CatalogOnly, Confirmation: e.Confirmation,
		Stood: e.Stood, ZoneUnread: e.ZoneUnread, RoomShown: e.RoomShown, Effects: e.Effects, NoEffects: e.NoEffects,
		SpellFailed: e.SpellFailure != "", NoMagic: strings.EqualFold(e.SpellFailure, state.NoMagic), RecallFailed: e.RecallFailure != "",
		AlreadyHere: strings.EqualFold(e.RecallFailure, state.AlreadyHere), BlindOnly: e.BlindOnly, Refused: e.Refused,
		LashHit: e.LashHit, Kick: e.Kick, Style: e.Style, StyleFailed: e.StyleFailed, Glued: e.Glued, Corpse: e.Corpse,
		Climb: e.Climb, Fell: e.Fall != "", SearchBegan: e.SearchBegan, Trail: e.Trail, NoLots: e.NoLots, Ate: e.Ate, Kit: e.Kit, Page: e.Page, Helpless: e.Helpless, Dark: e.Dark, Window: e.Window,
	}
}
