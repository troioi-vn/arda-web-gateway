package httpapi

import (
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// Thresholds are pointers because 0 is a useful value. A plain int could not
// tell "hp_below": 0 from a missing field.
type untilInput struct {
	HPBelow       *int `json:"hp_below,omitempty" jsonschema:"Health is below this value."`
	HPDrops       bool `json:"hp_drops,omitempty" jsonschema:"Health falls by any amount."`
	HPAtLeast     *int `json:"hp_at_least,omitempty" jsonschema:"Health has reached this value."`
	MVAtLeast     *int `json:"mv_at_least,omitempty" jsonschema:"Movement has reached this value."`
	FightStarts   bool `json:"fight_starts,omitempty" jsonschema:"A fight is on."`
	FightEnds     bool `json:"fight_ends,omitempty" jsonschema:"No fight is on. Cannot be combined with fight_starts."`
	Incapacitated bool `json:"incapacitated,omitempty" jsonschema:"The character is stunned, unconscious or dies."`
}

type stopInput struct {
	FightStarts bool `json:"fight_starts,omitempty" jsonschema:"A fight starts. If one is already on, nothing is sent."`
	FightEnds   bool `json:"fight_ends,omitempty" jsonschema:"The fight ends, or the game says there is none."`
	HPBelow     *int `json:"hp_below,omitempty" jsonschema:"Health is below this value. If it already is, nothing is sent."`
	MoveBlocked bool `json:"move_blocked,omitempty" jsonschema:"A move fails: no exit, a closed exit, not standing or too tired."`
	TooTired    bool `json:"too_tired,omitempty" jsonschema:"The character is too tired to move."`
	TargetGone  bool `json:"target_gone,omitempty" jsonschema:"The game finds no such target, or there is no fight for the skill."`
}

// wake says why a wait ended early.
type wake struct {
	Reasons     []string `json:"reasons" jsonschema:"Conditions met by the same event."`
	Detail      string   `json:"detail,omitempty" jsonschema:"The game line or prompt that met them. Untrusted text."`
	AlreadyTrue bool     `json:"already_true" jsonschema:"The condition held before the first new output."`
}

// situation is what the output so far says about the character.
type situation struct {
	known, fighting, down bool
	hp, mv                int
	line                  string
}

func (s situation) after(e state.Event) situation {
	switch e.Kind {
	case state.Prompted:
		return situation{known: true, fighting: e.Fight != nil, down: e.Prompt.HPCurrent <= 0,
			hp: e.Prompt.HPCurrent, mv: e.Prompt.MVCurrent, line: e.Line}
	case state.Incapacitated, state.Dead:
		s.down, s.line = true, e.Line
	}
	return s
}

// condition pairs a name with two questions. met looks at one event and the
// situation around it. holds looks at a standing situation, and is nil when
// only a change counts.
type condition struct {
	name  string
	met   func(before, now situation, e state.Event) bool
	holds func(situation) bool
}

// level is met by every new prompt that satisfies it.
func level(name string, holds func(situation) bool) condition {
	return condition{name, func(_, now situation, e state.Event) bool {
		return e.Kind == state.Prompted && holds(now)
	}, holds}
}

func said(name string, kinds ...state.EventKind) condition {
	return condition{name: name, met: func(_, _ situation, e state.Event) bool {
		for _, kind := range kinds {
			if e.Kind == kind {
				return true
			}
		}
		return false
	}}
}

func hpBelow(limit int) condition {
	return level("hp_below", func(s situation) bool { return s.known && s.hp < limit })
}

func fightStarts() condition {
	return condition{"fight_starts",
		func(before, now situation, _ state.Event) bool { return !before.fighting && now.fighting },
		func(s situation) bool { return s.fighting }}
}

func fightEnds() condition {
	return condition{"fight_ends",
		func(before, now situation, _ state.Event) bool { return before.fighting && !now.fighting },
		func(s situation) bool { return s.known && !s.fighting }}
}

func incapacitated() condition {
	return condition{"incapacitated",
		func(_, now situation, _ state.Event) bool { return now.down },
		func(s situation) bool { return s.down }}
}

func (in untilInput) conditions() []condition {
	var list []condition
	if in.HPBelow != nil {
		list = append(list, hpBelow(*in.HPBelow))
	}
	if in.HPDrops {
		list = append(list, condition{name: "hp_drops", met: func(before, now situation, _ state.Event) bool {
			return before.known && now.hp < before.hp
		}})
	}
	if in.HPAtLeast != nil {
		list = append(list, level("hp_at_least", func(s situation) bool { return s.known && s.hp >= *in.HPAtLeast }))
	}
	if in.MVAtLeast != nil {
		list = append(list, level("mv_at_least", func(s situation) bool { return s.known && s.mv >= *in.MVAtLeast }))
	}
	if in.FightStarts {
		list = append(list, fightStarts())
	}
	if in.FightEnds {
		list = append(list, fightEnds())
	}
	if in.Incapacitated {
		list = append(list, incapacitated())
	}
	return list
}

// Nothing else can succeed once the character is down, so that always stops a batch.
func (in stopInput) conditions() []condition {
	list := []condition{incapacitated()}
	if in.FightStarts {
		list = append(list, fightStarts())
	}
	if in.FightEnds {
		ends := fightEnds()
		change := ends.met
		// The first line may be the one that starts the fight.
		ends.holds = nil
		ends.met = func(before, now situation, e state.Event) bool {
			return change(before, now, e) || e.Kind == state.NoFight
		}
		list = append(list, ends)
	}
	if in.HPBelow != nil {
		list = append(list, hpBelow(*in.HPBelow))
	}
	if in.MoveBlocked {
		list = append(list, said("move_blocked", state.MoveBlocked, state.NotStanding, state.TooTired))
	}
	if in.TooTired {
		list = append(list, said("too_tired", state.TooTired))
	}
	if in.TargetGone {
		list = append(list, said("target_gone", state.TargetGone, state.NoFight))
	}
	return list
}

// replay reads the retained transcript from its start, so that a prompt split
// around the cursor and the situation before it are both understood. Only
// output after the cursor can meet a condition. answers holds the cursors of
// all retained prompts that end a command's answer, before the cursor as well.
func replay(out gateway.Output, after int64, conditions []condition) (woke *wake, answers []int64) {
	parser := state.NewParser()
	var base, now situation
	for i, chunk := range out.History {
		cursor := out.Start + int64(i) + 1
		for _, event := range parser.Feed(chunk).Events {
			before := now
			now = now.after(event)
			// Earlier answers matter too. They close the lines sent before a
			// batch, which would otherwise claim its first answers.
			if event.Kind == state.Prompted && event.Reply {
				answers = append(answers, cursor)
			}
			if cursor <= after {
				base = now
				continue
			}
			if woke != nil {
				continue
			}
			for _, c := range conditions {
				if c.met(before, now, event) {
					woke = woke.with(c, event.Line, c.holds != nil && c.holds(base))
				}
			}
		}
	}
	if woke == nil {
		for _, c := range conditions {
			if c.holds != nil && c.holds(now) {
				woke = woke.with(c, now.line, true)
			}
		}
	}
	return woke, answers
}

// with works on a nil wake, which is what "nothing met yet" looks like.
func (w *wake) with(c condition, detail string, already bool) *wake {
	if w == nil {
		w = &wake{Detail: detail, AlreadyTrue: true}
	}
	w.Reasons = append(w.Reasons, c.name)
	w.AlreadyTrue = w.AlreadyTrue && already
	return w
}
