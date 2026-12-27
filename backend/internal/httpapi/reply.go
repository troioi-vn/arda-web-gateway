package httpapi

import (
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
	"github.com/google/uuid"
)

type stepTiming struct {
	Unmatched      string `json:"unmatched,omitempty" jsonschema:"After dispatch, no_reply_block means no fresh nonempty candidate, earlier_step means a candidate went to an older line, other_topic means a help page that does not name the requested topic, incompatible_reply means another mismatch. This cannot establish delivery."`
	DispatchCursor *int64 `json:"dispatch_cursor,omitempty" jsonschema:"On an unmatched prompt, read after this output cursor for the last step. Never resend it."`
	HeldBy         string `json:"held_by,omitempty" jsonschema:"The unanswered step left within 4 seconds of this skill, выследить or закопать. The game answers the skill at once but holds the next command for 2 or 3 seconds, so this step is probably just late. Read it with reply_token if present. Never resend."`
	Step           int    `json:"step" jsonschema:"One-based index in sent, zero if nothing was dispatched."`
	PriorMS        int64  `json:"prior_ms" jsonschema:"Time spent before starting this step, in milliseconds."`
	BeforeSendMS   int64  `json:"before_send_ms"`
	AwaitMS        int64  `json:"await_ms"`
	Phase          string `json:"phase" jsonschema:"not_sent, no_output, no_prompt, unmatched_prompt or matched at the deadline boundary."`
}

// Keep at most one immutable handle. No command, transcript or connection
// is retained. The manager checks identity in the same snapshot as the text.
type lateReply struct {
	token  string
	ticket *gateway.Ticket
	stop   stopInput
}

func (p *pacedBatches) describeTimeout(report *batchReport, out gateway.Output, start, end time.Time, stop stopInput, replies replyLog) {
	if report.ticket == nil {
		report.Timing = &stepTiming{BeforeSendMS: end.Sub(start).Milliseconds(), Phase: "not_sent"}
		return
	}
	if out.Latest != report.ticket {
		if report.ReplyPending {
			report.ReplyUnavailable = "boundary"
		}
		return
	}
	after, sent := report.ticket.Dispatch()
	// Earlier steps spend the same budget. A later step withdrawn
	// before handoff must not replace the last actual dispatch.
	stepStart := report.stepStart
	if len(report.Sent) == 1 {
		stepStart = start
	}
	timing := &stepTiming{Step: len(report.Sent), PriorMS: stepStart.Sub(start).Milliseconds(),
		BeforeSendMS: sent.Sub(stepStart).Milliseconds(), AwaitMS: report.stepEnd.Sub(sent).Milliseconds()}
	report.Timing = timing
	switch {
	case !report.ReplyPending:
		timing.Phase = "matched"
	case out.Cursor == after:
		timing.Phase = "no_output"
	case out.LastKnown <= after:
		timing.Phase = "no_prompt"
	default:
		timing.Phase = "unmatched_prompt"
		if after >= out.PrivateThrough {
			timing.DispatchCursor = &after
			_, timing.Unmatched = out.MatchAnswer(report.ticket, answerTimeout, replies.prompts)
		}
	}
	if report.ReplyPending {
		timing.HeldBy = out.HeldBy(report.ticket)
		if !report.ticket.Followable() {
			report.ReplyUnavailable = "unsupported_command"
			return
		}
		report.ReplyToken = uuid.NewString()
		p.late.Store(&lateReply{token: report.ReplyToken, ticket: report.ticket, stop: stop})
	}
}

func (log replyLog) outcome(out gateway.Output, t *gateway.Ticket) string {
	if i := out.AnswerIndex(t, answerTimeout, log.prompts); i >= 0 {
		return t.Outcome(log.prompts[i])
	}
	return ""
}

// refusedSpell finds a spell of an ordinary send that the game refused. Such a
// send has no other report, and a refused recall must not pass for a trip.
// Only an answer already assigned to its own line counts.
func refusedSpell(out gateway.Output, r gateway.Receipt) string {
	if !out.Status.Connected || out.Status.PrivateInput || out.Truncated || out.Status.SessionID != r.SessionID {
		return ""
	}
	_, replies := replay(out, r.Cursor, nil)
	refused := ""
	for _, ticket := range r.Tickets {
		if !dispatched(ticket) {
			continue
		}
		switch outcome := replies.outcome(out, ticket); outcome {
		case "recall_fizzled", "recall_blocked":
			return outcome
		case reply.SpellRefused:
			refused = outcome
		}
	}
	return refused
}

func (r *lateReply) check(out gateway.Output) (string, string, *wake) {
	if !out.Status.Connected || out.Status.PrivateInput || out.Truncated || out.Latest != r.ticket {
		return "unavailable", "", nil
	}
	after, _ := r.ticket.Dispatch()
	stop := r.stop
	stop.FightStarts, stop.MoveBlocked = true, true
	stop.InWater, stop.Swimming, stop.Fled = true, true, true
	b := batch{cursor: after, session: out.Status.SessionID, conditions: stop.conditions(),
		hazards: stop.pacedHazards(), watchCompanion: stop.CompanionLost}
	woke, replies := b.check(out)
	if woke != nil {
		return "interrupted", "", woke
	}
	if outcome := replies.outcome(out, r.ticket); outcome != "" {
		return "matched", outcome, nil
	}
	return "pending", "", nil
}

func publicVision(out gateway.Output) string {
	if !out.Status.Connected || out.Status.PrivateInput {
		return "unknown"
	}
	return out.Vision
}

func unavailableReply(out gateway.Output) readResult {
	return readResult{Vision: publicVision(out), sessionStatusPayload: toSessionStatusPayload(out.Status), Cursor: out.Cursor,
		RepeatCount: out.Status.RepeatCount, PrivateInput: out.Status.PrivateInput, Truncated: out.Truncated, Unread: out.Unread, ReplyStatus: "unavailable"}
}
