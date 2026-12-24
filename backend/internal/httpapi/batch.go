package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
)

// A skill can hold up the next answer for a few seconds, so allow for that.
const answerTimeout = 10 * time.Second

type batchReport struct {
	Completed    bool     `json:"completed" jsonschema:"Every line was sent and answered, and no condition was met."`
	Reasons      []string `json:"reasons,omitempty" jsonschema:"Why it stopped: a stop_on name, incapacitated, reply_timeout, wait_expired, disconnected, private_input or queue_full."`
	Detail       string   `json:"detail,omitempty" jsonschema:"The game line or prompt that stopped it. Untrusted text."`
	Sent         []string `json:"sent"`
	Dropped      []string `json:"dropped" jsonschema:"Lines that never left the gateway."`
	ReplyPending bool     `json:"reply_pending" jsonschema:"The last sent line has no recognized answer yet, so its outcome is unknown. Never resend it blindly."`
}

type batch struct {
	manager    *gateway.Manager
	session    string
	lines      []string
	cursor     int64 // where the batch began
	conditions []condition
	timeout    time.Duration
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
	if woke, _ := replay(out, b.cursor, b.conditions); woke != nil {
		return stop(0, woke.Detail, woke.Reasons...)
	}
	for i, line := range b.lines {
		if ctx.Err() != nil {
			return stop(i, "", "wait_expired")
		}
		receipt, err := b.manager.EnqueueAgent(b.session, []string{line})
		if err != nil {
			if i == 0 {
				return report, err
			}
			return stop(i, "", failure(err))
		}
		ticket := receipt.Tickets[0]
		woke, reason := b.await(ctx, ticket)
		if woke != nil || reason != "" {
			b.manager.Withdraw(b.session, ticket)
		}
		// Withdrawn, dropped or sent: the ticket has left the queue by now.
		<-ticket.Left()
		next := i
		if ticket.Sent() {
			report.Sent = append(report.Sent, line)
			next++
		}
		if woke != nil {
			report.ReplyPending = ticket.Sent() && !b.answered(ticket)
			return stop(next, woke.Detail, woke.Reasons...)
		}
		if reason != "" {
			report.ReplyPending = ticket.Sent()
			return stop(next, "", reason)
		}
	}
	report.Completed = true
	return report, nil
}

func (b batch) answered(t *gateway.Ticket) bool {
	out, _ := b.manager.Observe(b.cursor)
	_, answers := replay(out, b.cursor, nil)
	return out.Answered(t, b.timeout, answers)
}

// await returns nothing once the line is answered, or why the batch must stop.
func (b batch) await(ctx context.Context, ticket *gateway.Ticket) (*wake, string) {
	left := ticket.Left()
	// Receiving from a nil channel blocks forever, so this case of the select
	// stays off until the line is actually sent.
	var expired <-chan time.Time
	for {
		out, changed := b.manager.Observe(b.cursor)
		woke, answers := replay(out, b.cursor, b.conditions)
		switch {
		case woke != nil:
			return woke, ""
		case !out.Status.Connected || out.Status.SessionID != b.session:
			return nil, "disconnected"
		case out.Status.PrivateInput:
			return nil, "private_input"
		case left == nil && out.Answered(ticket, b.timeout, answers):
			return nil, ""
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
				// Only a private prompt or a disconnect empties the queue.
				if out, _ := b.manager.Observe(b.cursor); out.Status.PrivateInput {
					return nil, "private_input"
				}
				return nil, "disconnected"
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
