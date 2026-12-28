package httpapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// A skill can hold up the next answer for a few seconds, so allow for that.
const answerTimeout = 10 * time.Second

// The ID belongs to the inbox. The cursor identifies the output chunk
// that completed the signal, even if the transcript has since rolled over.
type waterStop struct {
	Kind          string `json:"kind"`
	ID            int64  `json:"id"`
	Cursor        int64  `json:"cursor"`
	UnreadAtStart bool   `json:"unread_at_start"`
}

type batchReport struct {
	initialLowHP        *int // Before the first enqueue, independent of other stops.
	ticket              *gateway.Ticket
	stepStart, stepEnd  time.Time
	ReplyOutcome        string      `json:"reply_outcome,omitempty" jsonschema:"Evidence for the last sent step. help_page identifies a known page, help_missing means no entry. A recall_room indicates a named room and exits, not a verified destination. A refusal is not travel. climb_failed means a fall, so check the position. trail_found and no_trail answer выследить. room_shown means a titled room, dark means that смотреть met darkness here, so the place is unknown. window_view means that the text describes a place behind a window and we did not move. spell_failed means that the game refused a spell other than recall. style_set and style_failed say whether the game switched to the requested fighting style. The direction is in text."`
	ReplyUnavailable    string      `json:"reply_unavailable,omitempty" jsonschema:"Why no reply_token for an unresolved timeout. A transcript cursor alone cannot identify an answer."`
	Timing              *stepTiming `json:"timing,omitempty" jsonschema:"Timeout only. Timings for the last dispatched step, or step zero when none was sent. No delivery guarantee."`
	ReplyToken          string      `json:"reply_token,omitempty" jsonschema:"For the last dispatched step when unresolved and recognizable. Use arda_read with reply_token before any further command. Never resend."`
	Water               []waterStop `json:"water,omitempty" jsonschema:"Water signals that stopped this batch. An unread warning at admission is historical and does not prove current location. Review arda_read.unread before arda_ack. Acknowledgement never resumes a batch."`
	RecoveryUnavailable string      `json:"recovery_unavailable,omitempty" jsonschema:"Why read_after is absent on a pending reply or timeout: disconnected, private_input or truncated. Do not retry."`
	Completed           bool        `json:"completed" jsonschema:"Every line was sent and answered, and no condition was met."`
	Reasons             []string    `json:"reasons,omitempty" jsonschema:"Why it stopped: a stop_on name, attack_unconfirmed (combat began with the requested opponent but the attack is unconfirmed), unsupported_prompt, incapacitated, reply_timeout, wait_expired, disconnected, private_input, repeat_limit, queue_full, dark (смотреть met darkness, so nothing after it was sent), not_fighting (require_fight: no fight is on, or the game refused the last sent line for that reason) or fight_unknown (require_fight: the last game output does not prove a fight). With require_target also target_changed (another opponent, or nothing proves that it is the same one, even under the same name), target_unknown (a fight, but the opponent is unseen), target_foreign (the token is from another session) or target_invalid (this session never gave out that token). None of them sends a line."`
	Helpless            []string    `json:"helpless,omitempty" jsonschema:"Sent lines answered by Вы беспомощны! during a stun. They had no effect, even if completed is true. Sending again is the caller's decision."`
	Detail              string      `json:"detail,omitempty" jsonschema:"The game line or prompt that stopped it. Untrusted text."`
	Sent                []string    `json:"sent"`
	Dropped             []string    `json:"dropped" jsonschema:"Lines that never left the gateway."`
	ReplyPending        bool        `json:"reply_pending" jsonschema:"The last sent line has no recognized answer yet, so its outcome is unknown. Never resend it blindly."`
	LastPromptFight     *bool       `json:"last_prompt_fight,omitempty" jsonschema:"On timeout only. Whether the last game prompt during this batch showed combat. Omitted if unknown."`
	ReadAfter           *int64      `json:"read_after,omitempty" jsonschema:"On a pending reply or timeout, pass this cursor to arda_read.after to recover the batch output and any later text without repeating commands."`
}

type batch struct {
	manager        *gateway.Manager
	seat           *gateway.Seat
	session        string
	lines          []string
	cursor         int64 // where the batch began
	watchCompanion bool
	requireFight   bool
	target         int64 // Set together with requireFight.
	foreign        bool  // The caller named an opponent of another session.
	hazards        state.HazardSet
	pendingStops   []state.Hazard
	conditions     []condition
	timeout        time.Duration
	progress       func(sent int, pending bool)
}

// run sends one line at a time and waits for its answer. Lines not yet due
// never enter the shared queue, so stopping can only affect this batch and
// the player's own commands go straight past a waiting one.
func (b batch) run(ctx context.Context) (batchReport, error) {
	report := batchReport{Sent: []string{}, Dropped: []string{}}
	stop := func(next int, detail string, reasons ...string) (batchReport, error) {
		report.Reasons, report.Detail = reasons, detail
		report.Dropped = append(report.Dropped, b.lines[next:]...)
		return report, nil
	}

	out, _ := b.manager.Observe(b.cursor)
	if woke, _ := b.check(out); woke != nil {
		// Only a public low sample at or before admission qualifies. A
		// later prompt may race this check or recover before the final read.
		if woke.LowHP != nil && out.LastKnown <= b.cursor && out.Status.SessionID == b.session && !out.Status.PrivateInput {
			report.initialLowHP = woke.LowHP
		}
		report.Water = woke.water
		return stop(0, woke.Detail, woke.Reasons...)
	}
	if b.foreign {
		return stop(0, "", "target_foreign")
	}
	for i, line := range b.lines {
		if ctx.Err() != nil {
			return stop(i, "", "wait_expired")
		}
		guard := gateway.StepGuard{After: b.cursor, Hazards: b.hazards, Done: ctx.Done(), Fight: b.requireFight, Target: b.target, Seat: b.seat}
		if b.requireFight {
			// The writer decides. This only spares the tabs a line that cannot leave.
			out, _ := b.manager.Observe(b.cursor)
			if doubt, line := guard.Doubt(out); doubt != "" && out.Status.Connected && !out.Status.PrivateInput {
				woke := b.refuse(out, doubt, line)
				report.Water = woke.water
				return stop(i, woke.Detail, woke.Reasons...)
			}
		}
		stepStart := time.Now()
		receipt, err := b.manager.EnqueueStep(b.session, line, guard)
		if errors.Is(err, gateway.ErrRepeatLimit) {
			return stop(i, "", "repeat_limit")
		}
		if err != nil {
			if i == 0 {
				return report, err
			}
			return stop(i, "", failure(err))
		}
		ticket := receipt.Tickets[0]
		woke, reason := b.await(ctx, ticket, i+1, &report)
		if woke != nil || reason != "" {
			b.manager.Withdraw(b.session, ticket)
		}
		// Withdrawn, dropped or sent: the ticket has left the queue by now.
		<-ticket.Left()
		next := i
		if ticket.Sent() {
			report.ticket = ticket
			report.stepStart, report.stepEnd = stepStart, time.Now()
			report.Sent = append(report.Sent, line)
			next++
		}
		if woke != nil {
			report.Water = woke.water
			report.ReplyPending = ticket.Sent() && !b.answered(ticket)
			return stop(next, woke.Detail, woke.Reasons...)
		}
		if reason != "" {
			// The deadline and a final chunk can become ready together.
			// Never resume a timed-out batch, even if the reply won the race.
			report.ReplyPending = ticket.Sent() && (reason == "attack_unconfirmed" || !b.answered(ticket))
			return stop(next, "", reason)
		}
		if b.progress != nil {
			b.progress(next, false)
		}
	}
	report.Completed = true
	return report, nil
}

// refuse names every reason met so far. The lack of a fight comes last,
// so a flight or low health keeps its own detail.
func (b batch) refuse(out gateway.Output, doubt, line string) *wake {
	woke, _ := b.check(out)
	return woke.with(condition{name: doubt}, line, false)
}

func (b batch) answered(t *gateway.Ticket) bool {
	out, _ := b.manager.Observe(b.cursor)
	_, answers := replay(out, b.cursor, nil)
	return out.AnswerIndex(t, b.timeout, answers.prompts) >= 0
}

func movement(line string) bool {
	verb, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(line)), " ")
	switch verb {
	case "северо-восток", "северо-запад", "юго-восток", "юго-запад", "св", "сз", "юв", "юз",
		"войти", "влезть", "лезть", "enter", "climb":
		return true
	}
	return gateway.IsDirection(verb)
}

func (b batch) replyStop(step int, event state.Event) *wake {
	if event.Kind == "" {
		return nil
	}
	if event.Kind == state.Dark {
		// Steps after a look expect to see the place, whatever stops were chosen.
		if !plainLook(b.lines[step-1]) {
			return nil
		}
		return &wake{Reasons: []string{"dark"}, Detail: event.Line}
	}
	if event.Kind == state.RecallUnconfirmed && strings.EqualFold(strings.TrimSpace(b.lines[step-1]), "колд возврат") {
		return &wake{Reasons: []string{"recall_unconfirmed"}, Detail: event.Line}
	}
	if (event.Kind == state.RecallBlocked || event.Kind == state.SpellFailed || event.Kind == state.Helpless) && strings.EqualFold(strings.TrimSpace(b.lines[step-1]), "колд возврат") {
		return &wake{Reasons: []string{"move_blocked"}, Detail: event.Line}
	}
	if event.Kind == state.Defeated {
		// Only an addressed attack can own an instant kill. Never stop
		// for an unrelated verdict in a movement or skill reply.
		target, attack := strings.CutPrefix(strings.ToLower(strings.TrimSpace(b.lines[step-1])), "убить ")
		if !attack || !event.MatchesTarget(target) {
			return nil
		}
	}
	if event.Kind == state.Fell {
		event.Kind = state.MoveBlocked // AnswerIndex already matched it to a move.
	}
	// A refused step goes nowhere. Other refusals never stop the batch,
	// because the next line may be the one that saves the character.
	if event.Kind == state.SeatedRefusal || event.Kind == state.Helpless {
		if !movement(b.lines[step-1]) {
			return nil
		}
		event.Kind = state.MoveBlocked
	}
	var stop *wake
	for _, c := range b.conditions {
		if c.met(situation{}, situation{}, event) {
			stop = stop.with(c, event.Line, false)
		}
	}
	return stop
}

// Use the live session's observation even if replay has lost the start
// of the trail. Existing safety stops take priority at the same prompt.
func (b batch) check(out gateway.Output) (*wake, replyLog) {
	woke, replies := replay(out, b.cursor, b.conditions)
	if w := out.CompanionWarning; woke == nil && b.watchCompanion && w != nil && w.Cursor > b.cursor && out.Status.SessionID == b.session {
		woke = &wake{Reasons: []string{"companion_lost"}, Detail: w.Detail}
	}
	if out.Status.SessionID == b.session && !out.Status.PrivateInput {
		woke = mergeHazards(b.hazards, woke, b.pendingStops, 0)
		if woke != nil {
			for i := range woke.water {
				woke.water[i].UnreadAtStart = true
			}
		}
		woke = mergeHazards(b.hazards, woke, out.Hazards, b.cursor)
		if out.Unsupported || out.LastUnknown > b.cursor {
			woke = woke.with(condition{name: "unsupported_prompt"}, unsupportedPrompt, false)
		}
	}
	return woke, replies
}

// await returns nothing once the line is answered, or why the batch must stop.
func (b batch) await(ctx context.Context, ticket *gateway.Ticket, step int, report *batchReport) (*wake, string) {
	left := ticket.Left()
	// Receiving from a nil channel blocks forever, so this case of the select
	// stays off until the line is actually sent.
	var expired <-chan time.Time
	for {
		out, changed := b.manager.Observe(b.cursor)
		woke, answers := b.check(out)
		switch {
		case woke != nil:
			return woke, ""
		case !out.Status.Connected || out.Status.SessionID != b.session:
			return nil, "disconnected"
		case out.Status.PrivateInput:
			return nil, "private_input"
		case left == nil:
			dispatch, _ := ticket.Dispatch()
			// Stop even if the next combat round arrived in the same packet.
			// A later line must never turn this observation into permission to continue.
			if out.Latest == ticket && !out.Truncated && answers.bareAttack(b.lines[step-1], dispatch) {
				return nil, "attack_unconfirmed"
			}
			if i := out.AnswerIndex(ticket, b.timeout, answers.prompts); i >= 0 {
				if answers.outcomes[i].Kind == state.Helpless {
					report.Helpless = append(report.Helpless, b.lines[step-1])
				}
				return b.replyStop(step, answers.outcomes[i]), ""
			}
		}
		select {
		case <-ctx.Done():
			return nil, "wait_expired"
		case <-expired:
			return nil, "reply_timeout"
		case <-changed:
		case <-left:
			left = nil
			if !ticket.Sent() {
				// The writer can notice a warning before this waiter does.
				out, _ := b.manager.Observe(b.cursor)
				if doubt, line := ticket.Refusal(); doubt != "" {
					return b.refuse(out, doubt, line), ""
				}
				if woke, _ := b.check(out); woke != nil {
					return woke, ""
				}
				if ctx.Err() != nil {
					return nil, "wait_expired"
				}
				if out.Status.PrivateInput {
					return nil, "private_input"
				}
				return nil, "disconnected"
			}
			if b.progress != nil {
				b.progress(step, true)
			}
			expired = time.After(b.timeout)
		}
	}
}

func failure(err error) string {
	switch {
	case errors.Is(err, gateway.ErrQueueFull):
		return "queue_full"
	case errors.Is(err, gateway.ErrPrivateInput):
		return "private_input"
	default:
		return "disconnected"
	}
}
