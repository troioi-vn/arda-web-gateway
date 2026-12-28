package httpapi

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
)

// Keep the exclusive lock for the entire paced turn, including the quiet
// period. Readers and rejected callers must never wait on that lock.
type pacedBatches struct {
	seat    *gateway.Seat // Nil for local agents.
	gate    sync.Mutex
	current atomic.Pointer[batchProgress]
	late    atomic.Pointer[lateReply]
}

type batchProgress struct {
	session      string
	Total        int      `json:"total" jsonschema:"Number of lines after expanding routes."`
	Sent         int      `json:"sent" jsonschema:"Lines handed to the writer, including any awaiting a reply. Delivery is not guaranteed."`
	Remaining    int      `json:"remaining" jsonschema:"Lines not yet sent, including a queued line."`
	ReplyPending bool     `json:"reply_pending" jsonschema:"Waiting for a recognized answer to the most recently sent line."`
	Actions      []string `json:"actions" jsonschema:"Safe labels in order. The first sent entries have left the queue. Arguments and unknown commands are hidden."`
}

func (p *pacedBatches) snapshot(session string) *batchProgress {
	if current := p.current.Load(); current != nil && current.session == session {
		return current
	}
	return nil
}

// Publish a fresh value for each transition. The labels never change and
// never retain the underlying command strings.
func (p *pacedBatches) track(session string, lines []string) func(int, bool) {
	actions := make([]string, len(lines))
	for i, line := range lines {
		actions[i] = actionLabel(line)
	}
	update := func(sent int, pending bool) {
		p.current.Store(&batchProgress{
			session: session, Total: len(actions), Sent: sent, Remaining: len(actions) - sent,
			ReplyPending: pending, Actions: actions,
		})
	}
	update(0, false)
	return update
}

func actionLabel(line string) string {
	verb, _, _ := strings.Cut(strings.TrimSpace(line), " ")
	verb = strings.ToLower(verb)
	switch verb {
	case "":
		return "Enter"
	case "с", "север", "n", "north":
		return "север"
	case "ю", "юг", "s", "south":
		return "юг"
	case "з", "запад", "w", "west":
		return "запад"
	case "в", "восток", "e", "east":
		return "восток"
	case "вверх", "u", "up":
		return "вверх"
	case "вниз", "d", "down":
		return "вниз"
	case "пнуть", "убить", "бежать", "отдохнуть", "встать", "смотреть", "скан", "где",
		"искать", "копать", "взять", "открыть", "закрыть", "надеть", "снять", "очки",
		"эффекты", "инвентарь", "задание", "сохранить", "есть", "пить":
		return strings.Clone(verb)
	default:
		return "…"
	}
}

func (p *pacedBatches) busyError(session string, status gateway.Status) error {
	const busy = "another batch with stop_on is still running"
	b := p.snapshot(session)
	if b == nil || !status.Connected || status.PrivateInput || status.SessionID != session {
		return errors.New(busy)
	}
	phase := "waiting to send"
	if b.ReplyPending {
		phase = "awaiting reply to " + b.Actions[b.Sent-1]
	} else if b.Remaining == 0 {
		phase = "collecting final output"
	}
	return fmt.Errorf("%s: sent %d/%d [%s], %s, %d remaining [%s]. Check arda_read.active_batch before acting.",
		busy, b.Sent, b.Total, strings.Join(b.Actions[:b.Sent], ", "), phase, b.Remaining, strings.Join(b.Actions[b.Sent:], ", "))
}
