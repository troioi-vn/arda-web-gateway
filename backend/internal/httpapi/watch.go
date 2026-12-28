package httpapi

import (
	"slices"
	"strings"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// Reads watch for new observations. A paced send also checks for matching
// unread water, blindness, disarm or spell warnings at admission. Unconditional sends bypass both.
type HazardInput struct {
	Blinded        bool `json:"blinded,omitempty" jsonschema:"Explicit blindness, or maybe_blinded when an eye strike is followed by a known opponent turning into Кто-то. The reason tells them apart. Unread warnings also wake a cursorless read and block a guarded send, even if sight was later restored."`
	Disarmed       bool `json:"disarmed,omitempty" jsonschema:"An opponent knocks a weapon out of the character's hands. The game does not say which hand, so check both with экипировка. Unread warnings also wake a cursorless read and block a guarded send, even if the weapon was picked up later."`
	SightRestored  bool `json:"sight_restored,omitempty" jsonschema:"A new explicit message says the character can see again."`
	EffectExpired  bool `json:"effect_expired,omitempty" jsonschema:"A catalogued spell expired (by default доспех, закаменеть or плавать). An unread expiration also wakes a cursorless read or blocks a guarded batch before its first command."`
	InWater        bool `json:"in_water,omitempty" jsonschema:"Waves drain movement or the rider falls into the water."`
	Swimming       bool `json:"swimming,omitempty" jsonschema:"The game reports swimming in a direction. The cause is unknown."`
	XPLoss         bool `json:"xp_loss,omitempty" jsonschema:"The game takes experience away, as for a recall during combat. New lines only. Does not prove that the recall worked. The cost of a flight is part of fled."`
	ForcedMove     bool `json:"forced_move,omitempty" jsonschema:"The character falls through the ground or is summoned elsewhere. state.room has no exits until the next description, which often follows a summons at once, so do not follow the old route. New lines only."`
	FleeImpossible bool `json:"flee_impossible,omitempty" jsonschema:"The game says there is nowhere to flee. The fight goes on. New lines only."`
	RangedAttack   bool `json:"ranged_attack,omitempty" jsonschema:"A projectile such as Острый шип flies in from another room, even if it misses. Not reported when the next line shows it hitting somebody else. Does not mean melee. New lines only."`
	StorageFull    bool `json:"storage_full,omitempty" jsonschema:"Кладовщик carries an item out because the room holds too many. Text names the item, with one event per item. New lines only. Nothing is picked up automatically."`
	ItemBroken     bool `json:"item_broken,omitempty" jsonschema:"A line says that something froze and burst, or that contents fell at our feet. The text names no owner and no cause. Different lines of one block are separate events, and detail holds only one. An unread one also wakes a cursorless read. Only new lines stop a guarded send. Nothing is picked up automatically."`
	Fled           bool `json:"fled,omitempty" jsonschema:"The character flees combat, voluntarily or automatically."`
}

// Keep the SDK's typed schema at the boundary. All downstream checks use
// the same selection, including the writer's final veto.
func (in HazardInput) selected() state.HazardSet {
	var set state.HazardSet
	if in.Blinded {
		set |= state.WatchBlinded
	}
	if in.Disarmed {
		set |= state.WatchDisarmed
	}
	if in.SightRestored {
		set |= state.WatchSightRestored
	}
	if in.EffectExpired {
		set |= state.WatchEffectExpired
	}
	if in.InWater {
		set |= state.WatchInWater
	}
	if in.Swimming {
		set |= state.WatchSwimming
	}
	if in.XPLoss {
		set |= state.WatchXPLoss
	}
	if in.ForcedMove {
		set |= state.WatchForcedMove
	}
	if in.FleeImpossible {
		set |= state.WatchFleeImpossible
	}
	if in.RangedAttack {
		set |= state.WatchRangedAttack
	}
	if in.StorageFull {
		set |= state.WatchStorageFull
	}
	if in.ItemBroken {
		set |= state.WatchItemBroken
	}
	if in.Fled {
		set |= state.WatchFled
	}
	return set
}

func mergeHazards(set state.HazardSet, w *wake, hazards []state.Hazard, after int64) *wake {
	for _, h := range hazards {
		if h.Cursor <= after || w != nil && slices.Contains(w.Reasons, h.Kind) {
			continue
		}
		if set.Watches(h) {
			w = w.with(condition{name: h.Kind}, h.Line, false)
			if h.IsWater() {
				w.water = append(w.water, waterStop{Kind: h.Kind, ID: h.ID, Cursor: h.Cursor})
			}
		}
	}
	return w
}

// Thresholds are pointers because 0 is a useful value. A plain int could not
// tell "hp_below": 0 from a missing field.
type untilInput struct {
	HazardInput
	HPBelow       *int `json:"hp_below,omitempty" jsonschema:"Wake on known HP strictly below N, including a current low reading. Equal HP does not qualify. Combine with fight_ends and fled."`
	HPDrops       bool `json:"hp_drops,omitempty" jsonschema:"Health falls by any amount."`
	HPAtLeast     *int `json:"hp_at_least,omitempty" jsonschema:"Health has reached this value."`
	MVAtLeast     *int `json:"mv_at_least,omitempty" jsonschema:"Movement has reached this value."`
	FightStarts   bool `json:"fight_starts,omitempty" jsonschema:"A fight is on."`
	FightEnds     bool `json:"fight_ends,omitempty" jsonschema:"No fight is on. Cannot be combined with fight_starts."`
	Incapacitated bool `json:"incapacitated,omitempty" jsonschema:"HP is at zero or below, or the character is unconscious or dies. A temporary stun with health left is state.stunned, see stun_ends."`
	StunEnds      bool `json:"stun_ends,omitempty" jsonschema:"A new Вы пришли в сознание. after the cursor or the start of this wait, so pass after from the send that was refused. Also printed after fainting outside a fight. Combine with hp_below and fight_ends. Never holds back a send."`
	ZoneReset     bool `json:"zone_reset,omitempty" jsonschema:"A new zone warning recognized at arrival after the cursor or the start of this wait. Older unread warnings do not qualify. This does not confirm a reset or respawn."`
	QuestReady    bool `json:"quest_ready,omitempty" jsonschema:"A new standalone Вы можете получить очередное задание after the cursor or the start of this wait. Other quest events and older unread alerts do not qualify."`
	SearchDone    bool `json:"search_done,omitempty" jsonschema:"The last искать or копать sent on this connection gives its result, not merely its start. An interrupted dig counts. Use after=search.after from the send. Without after, a result from the last minute returns at once. See search.status."`
}

type stopInput struct {
	HazardInput
	CompanionLost bool `json:"companion_lost,omitempty" jsonschema:"A following pony was not seen arriving by the next named room prompt. Check the last confirmed room."`
	FightStarts   bool `json:"fight_starts,omitempty" jsonschema:"A fight starts. If one is already on, nothing is sent."`
	FightEnds     bool `json:"fight_ends,omitempty" jsonschema:"The fight ends, or the game says there is none."`
	HPBelow       *int `json:"hp_below,omitempty" jsonschema:"Known HP strictly below N, same as until.hp_below. If already below, nothing is sent."`
	MoveBlocked   bool `json:"move_blocked,omitempty" jsonschema:"A move fails due to a missing or blocked exit, a fall while climbing, posture, exhaustion or a riding restriction. A confirmed колд возврат failure always stops paced sends."`
	TooTired      bool `json:"too_tired,omitempty" jsonschema:"The character or mount is too tired to move."`
	TargetGone    bool `json:"target_gone,omitempty" jsonschema:"The game finds no such target, or there is no fight for the skill."`
}

// A refused acquisition cannot authorize the next step, whatever stops the caller chose.
func (in stopInput) pacedHazards() state.HazardSet {
	return in.selected() | state.WatchLootFull
}

// wake says why a wait ended early.
type wake struct {
	LowHP       *int `json:"low_hp,omitempty" jsonschema:"First HP observed below the requested threshold. The latest state.prompt may already show recovery."`
	water       []waterStop
	Reasons     []string `json:"reasons" jsonschema:"Conditions met by the waking event plus requested hazards and hp_below observed in the same window."`
	Detail      string   `json:"detail,omitempty" jsonschema:"First waking line or prompt, when retained. A later threshold crossing is in low_hp. Untrusted text."`
	AlreadyTrue bool     `json:"already_true" jsonschema:"The condition held before the first new output."`
}

// situation is what the output so far says about the character.
type situation struct {
	known, fighting, down bool
	combatUnknown         bool
	hp, mv                int
	line                  string
}

func (s situation) after(e state.Event) situation {
	switch e.Kind {
	case state.Prompted:
		return situation{known: true, combatUnknown: strings.HasPrefix(e.Line, ">"), fighting: e.Fight != nil, down: e.Prompt.HPCurrent <= 0,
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
		func(before, now situation, _ state.Event) bool {
			return before.fighting && !now.fighting && !now.combatUnknown
		},
		func(s situation) bool { return s.known && !s.fighting && !s.combatUnknown }}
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
	if in.StunEnds {
		list = append(list, said("stun_ends", state.Awake))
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
			return change(before, now, e) || e.Kind == state.NoFight || e.Kind == state.Defeated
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

// A single chunk can contain multiple replies at the same cursor. Keep
// ambiguous outcomes by reply index so they only affect the matching step.
type replyLog struct {
	bareFights []bareFight
	prompts    []reply.Answer
	outcomes   map[int]state.Event
}

// A bare prompt can establish that combat began, never who initiated it.
// Keep both bounds so a split prompt or an earlier tick cannot be attributed
// to a command sent in the middle of the transition.
type bareFight struct {
	previous, start int64
	opponent        string
}

func (log replyLog) bareAttack(command string, dispatch int64) bool {
	target, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(command)), "убить ")
	if !ok || target == "" || target == "кто-то" {
		return false
	}
	for _, f := range log.bareFights {
		if f.previous <= dispatch && dispatch < f.start &&
			strings.HasSuffix(" "+strings.ToLower(f.opponent), " "+target) {
			return true
		}
	}
	return false
}

// replay reads the retained transcript from its start, so that a prompt split
// around the cursor and the situation before it are both understood. Only
// output after the cursor can meet a condition. answers holds the cursors of
// all retained prompts that end a command's answer, before the cursor as well.
func replay(out gateway.Output, after int64, conditions []condition) (woke *wake, answers replyLog) {
	parser := state.NewParser()
	var base, now situation
	var previousPrompt int64
	var outcome state.Event
	start := out.Start + 1
	for i, chunk := range out.History {
		cursor := out.Start + int64(i) + 1
		for _, event := range chunk.Replay(parser) {
			before := now
			now = now.after(event)
			// Earlier answers matter too. They close the lines sent before a
			// batch, which would otherwise claim its first answers.
			switch event.Kind {
			case state.SeatedRefusal, state.NoFight, state.TargetGone:
				// A delayed skill refusal can arrive during the next batch.
				// Decide whose it was only once its prompt closes the reply.
				outcome = event
				continue
			case state.Prompted:
				if cursor > after && previousPrompt > out.PrivateThrough && previousPrompt > out.LastUnknown && !out.Status.PrivateInput &&
					before.known && !before.down && !before.combatUnknown && !before.fighting &&
					event.Empty && event.Fight != nil && event.Fight.Condition != "" && !strings.EqualFold(event.Fight.Opponent, "Кто-то") {
					answers.bareFights = append(answers.bareFights, bareFight{previousPrompt, start, event.Fight.Opponent})
				}
				previousPrompt = cursor
				if event.Reply {
					if event.Fall != "" {
						outcome = state.Event{Kind: state.Fell, Line: event.Fall}
					} else if event.BlindOnly {
						outcome = state.Event{Kind: state.RecallUnconfirmed, Line: "Ваши глаза ничего не видят!"}
					} else if event.RecallFailure != "" {
						outcome = state.Event{Kind: state.RecallBlocked, Line: event.RecallFailure}
					} else if event.Helpless {
						outcome = state.Event{Kind: state.Helpless, Line: "Вы беспомощны!"}
					} else if event.Dark {
						outcome = state.Event{Kind: state.Dark, Line: "Темно хоть глаз выколи...", Fight: event.Fight}
					} else if event.SpellFailure != "" {
						outcome = state.Event{Kind: state.SpellFailed, Line: event.SpellFailure}
					}
					if outcome.Kind == "" && event.Verdict != "" && event.Fight == nil && strings.HasPrefix(event.Line, "<") {
						outcome = state.Event{Kind: state.Defeated, Line: event.Verdict}
					}
					if outcome.Kind == "" && event.Untargeted != "" {
						outcome = state.Event{Kind: state.Untargeted, Line: event.Untargeted}
					}
					if outcome.Kind != "" {
						if answers.outcomes == nil {
							answers.outcomes = make(map[int]state.Event)
						}
						answers.outcomes[len(answers.prompts)] = outcome
					}
					answers.prompts = append(answers.prompts, reply.FromPrompt(start, event))
				}
				start = cursor
				outcome = state.Event{}
			}
			// Keep reply assignment intact, but never let a private prompt
			// establish HP or a baseline for subsequent public events.
			if cursor <= out.PrivateThrough || out.Status.PrivateInput {
				now = situation{}
				continue
			}
			if cursor <= after {
				base = now
				continue
			}
			// Keep the first event and its detail. A later prompt in this
			// same read can still cross a requested safety threshold.
			first := woke == nil
			for _, c := range conditions {
				if !first && (c.name != "hp_below" || woke.LowHP != nil) {
					continue
				}
				if c.met(before, now, event) {
					woke = woke.observed(c, event.Line, c.holds != nil && c.holds(base), now.hp)
				}
			}
		}
		if cursor == out.PrivateThrough {
			// A prefix from hidden input must never combine with a public
			// suffix to form a prompt or a command outcome.
			parser, outcome = state.NewParser(), state.Event{}
		}
		if !parser.InBlock() {
			start = cursor + 1
		}
	}
	if woke == nil && !out.Status.PrivateInput && !out.Unsupported {
		// The latest public reading can outlive its bounded transcript.
		// The resource tuple alone cannot establish a combat transition.
		if !now.known && out.Resources != nil {
			now.known, now.combatUnknown = true, true
			now.hp, now.mv = out.Resources.HPCurrent, out.Resources.MVCurrent
			now.down = now.down || now.hp <= 0
		}
		for _, c := range conditions {
			if c.holds != nil && c.holds(now) {
				woke = woke.observed(c, now.line, true, now.hp)
			}
		}
	}
	return woke, answers
}

func (w *wake) observed(c condition, detail string, already bool, hp int) *wake {
	w = w.with(c, detail, already)
	if c.name == "hp_below" {
		w.LowHP = &hp
	}
	return w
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

// withNotice keeps one reason per kind even if quiet_ms spans more messages.
func (w *wake) withNotice(name string, selected bool, notice state.LineNotice, after int64) *wake {
	if !selected || notice.Cursor <= after || w != nil && slices.Contains(w.Reasons, name) {
		return w
	}
	return w.with(condition{name: name}, notice.Line, false)
}
