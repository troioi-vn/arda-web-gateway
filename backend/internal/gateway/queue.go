package gateway

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

var ErrQueueFull = errors.New("command queue is full")

type SenderFunc func(context.Context, string) error
type SendFailureFunc func(command string, err error, queueDepth int, queueMax int)

// Ticket follows one queued line until it leaves the queue.
type Ticket struct {
	repeatKey uint64 // Reservation under Manager.mu. Cleared on write or veto.
	guard     *StepGuard
	seat      *Seat   // Under Manager.mu. Nil for the player and local agents.
	series    *series // Under Manager.mu, like settled.
	settled   bool    // This смотреть has its answer.
	hidden    int64   // Number of the hidden prompt this line was typed for, or zero.
	secret    uint64  // Seeded hash of a copilot's password.
	command   string
	left      chan struct{}

	// Written before left is closed, so a reader that has seen it close
	// needs no lock.
	sent    bool
	refusal string
	detail  string // The game line behind the refusal, if one is known.
	intent  reply.Intent
}

// Left is closed once the line is sent, dropped or withdrawn.
func (t *Ticket) Left() <-chan struct{} { return t.left }

// Sent reports whether the line reached the socket. Call it after Left closes.
// A failed write counts as sent, because the game may have received it.
func (t *Ticket) Sent() bool { return t.sent }

// Refusal says why the fight guard vetoed the line. Call it after Left closes.
func (t *Ticket) Refusal() (reason, detail string) { return t.refusal, t.detail }

// Dispatch identifies the handoff to the writer, not delivery by the game.
// Like Sent, it is safe to read after Left closes.
func (t *Ticket) Dispatch() (int64, time.Time) { return t.intent.Cursor, t.intent.SentAt }

type CommandQueue struct {
	mu       sync.Mutex
	commands []*Ticket
	current  *Ticket // Popped but possibly still waiting for writer handoff.

	sessionID string
	maxDepth  int
	interval  time.Duration
	sender    SenderFunc
	logger    *slog.Logger
	metrics   *Metrics
	onFailure SendFailureFunc
	onSend    func(*Ticket, string) bool // Can veto a popped ticket before the write.

	running bool
	stopCh  chan struct{}
	doneCh  chan struct{}
}

func NewCommandQueue(sessionID string, maxDepth int, interval time.Duration, sender SenderFunc, logger *slog.Logger, metrics *Metrics, onFailure SendFailureFunc) *CommandQueue {
	return &CommandQueue{
		commands:  make([]*Ticket, 0, maxDepth),
		sessionID: sessionID,
		maxDepth:  maxDepth,
		interval:  interval,
		sender:    sender,
		logger:    logger,
		metrics:   metrics,
		onFailure: onFailure,
	}
}

func (q *CommandQueue) Start() {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.running {
		return
	}

	q.stopCh = make(chan struct{})
	q.doneCh = make(chan struct{})
	q.running = true
	go q.run(q.stopCh, q.doneCh)
}

func (q *CommandQueue) Enqueue(commands ...string) (int, error) {
	_, depth, err := q.enqueue(commands, nil)
	return depth, err
}

func (q *CommandQueue) enqueue(commands []string, guard *StepGuard) ([]*Ticket, int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	// Reserve the entire batch under one lock. A rejected route never moves the player.
	if len(commands) > q.maxDepth-len(q.commands) {
		q.metrics.IncQueueRejected()
		return nil, len(q.commands), ErrQueueFull
	}

	tickets := make([]*Ticket, len(commands))
	for i, command := range commands {
		tickets[i] = &Ticket{command: command, left: make(chan struct{}), guard: guard}
	}
	q.commands = append(q.commands, tickets...)
	depth := len(q.commands)
	q.metrics.SetQueueDepth(depth)
	return tickets, depth, nil
}

// Withdraw removes one line if it is still waiting. Other lines keep their place.
func (q *CommandQueue) Withdraw(t *Ticket) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.Index(q.commands, t)
	if i < 0 {
		return false
	}
	q.commands = slices.Delete(q.commands, i, i+1)
	close(t.left)
	q.metrics.SetQueueDepth(len(q.commands))
	q.metrics.AddQueueDropped(1)
	q.metrics.AddQueueDroppedForSession(q.sessionID, 1)
	return true
}

func (q *CommandQueue) Depth() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.commands)
}

func (q *CommandQueue) MaxDepth() int {
	return q.maxDepth
}

func (q *CommandQueue) dropLocked() int {
	dropped := len(q.commands)
	for _, t := range q.commands {
		close(t.left)
	}
	clear(q.commands)
	q.commands = q.commands[:0]
	q.metrics.SetQueueDepth(0)
	if dropped > 0 {
		q.metrics.AddQueueDropped(dropped)
		q.metrics.AddQueueDroppedForSession(q.sessionID, dropped)
	}
	return dropped
}

func (q *CommandQueue) DropPending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropLocked()
}

func (q *CommandQueue) StopAndDrop() int {
	q.mu.Lock()
	dropped := q.dropLocked()

	if !q.running {
		q.mu.Unlock()
		return dropped
	}

	stopCh := q.stopCh
	doneCh := q.doneCh
	q.running = false
	q.stopCh = nil
	q.doneCh = nil
	q.mu.Unlock()

	close(stopCh)
	<-doneCh
	return dropped
}

func (q *CommandQueue) run(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)

	ticker := time.NewTicker(q.interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			ticket, ok := q.pop()
			if !ok {
				continue
			}
			command := ticket.command
			ticket.intent = reply.Classify(command, ticket.guard != nil)
			ticket.command = ""
			start := time.Now()
			ticket.intent.SentAt = start
			if q.onSend != nil && !q.onSend(ticket, state.AttackTarget(strings.ToLower(strings.TrimSpace(command)))) {
				q.metrics.AddQueueDropped(1)
				q.metrics.AddQueueDroppedForSession(q.sessionID, 1)
				close(ticket.left)
				continue
			}
			ticket.sent = true
			close(ticket.left)
			if err := q.sender(context.Background(), command); err != nil {
				q.metrics.IncQueueSendFailed()
				queueDepth := q.Depth()
				q.logger.Error("command send failed", "queue_depth", queueDepth, "queue_max", q.maxDepth, "error", err.Error())
				if q.onFailure != nil {
					q.onFailure(command, err, queueDepth, q.maxDepth)
				}
				continue
			}

			elapsed := time.Since(start)
			q.metrics.IncQueueSent()
			q.metrics.ObserveQueueSendLatency(elapsed)
			q.logger.Info("command sent", "elapsed_ms", elapsed.Milliseconds())
		}
	}
}

func (q *CommandQueue) pop() (*Ticket, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.commands) == 0 {
		return nil, false
	}

	ticket := q.commands[0]
	q.current = ticket
	q.commands[0] = nil
	q.commands = q.commands[1:]
	q.metrics.SetQueueDepth(len(q.commands))
	return ticket, true
}
