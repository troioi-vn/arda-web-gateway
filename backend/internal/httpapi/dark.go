package httpapi

import (
	"strings"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
)

func plainLook(line string) bool {
	return strings.EqualFold(strings.TrimSpace(line), "смотреть")
}

// darkCut reports an ordinary send that its own смотреть cut short. The gateway
// drops the lines itself, in the same step that takes the darkness in, so a slow
// waiter or none at all lets nothing through. An ordinary send never waits, so a
// line can still leave before the answer arrives. During a fight nothing is
// dropped: the next line may be the escape.
type darkCut struct {
	manager *gateway.Manager
	receipt gateway.Receipt
	report  *batchReport
}

// newDarkCut returns nil when no line follows a look.
func newDarkCut(manager *gateway.Manager, r gateway.Receipt) *darkCut {
	for _, line := range r.Lines[:max(len(r.Lines)-1, 0)] {
		if plainLook(line) {
			return &darkCut{manager: manager, receipt: r}
		}
	}
	return nil
}

// check runs on every change of the output and reports whether it cut the send.
func (c *darkCut) check(out gateway.Output) bool {
	if c.report != nil {
		return true
	}
	if !out.Status.Connected || out.Status.PrivateInput || out.Status.SessionID != c.receipt.SessionID {
		return false
	}
	look, at := c.manager.DarkCut(c.receipt)
	if look == nil || out.Cursor < at {
		return false // Or this copy of the output predates the darkness.
	}
	tickets, lines := c.receipt.Tickets, c.receipt.Lines
	end := len(tickets)
	for ; end > 0; end-- {
		<-tickets[end-1].Left() // The writer may be refusing it. It never waits for the network first.
		if tickets[end-1].Sent() {
			break
		}
	}
	if end == 0 || end == len(tickets) {
		return false // The last line has already left.
	}
	c.report = &batchReport{Reasons: []string{"dark"}, Detail: "Темно хоть глаз выколи...", Sent: lines[:end], Dropped: lines[end:]}
	if last := tickets[end-1]; last == look {
		c.report.ReplyOutcome = "dark"
	} else {
		_, replies := replay(out, c.receipt.Cursor, nil)
		c.report.ReplyPending = out.AnswerIndex(last, answerTimeout, replies.prompts) < 0
	}
	return true
}

func dispatched(t *gateway.Ticket) bool {
	select {
	case <-t.Left():
		return t.Sent()
	default:
		return false
	}
}
