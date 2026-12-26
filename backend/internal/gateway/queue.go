package gateway

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

var ErrQueueFull = errors.New("command queue is full")

type SenderFunc func(context.Context, string) error
type SendFailureFunc func(command string, err error, queueDepth int, queueMax int)

// Ticket follows one queued line until it leaves the queue.
type Ticket struct {
	repeatKey uint64 // Reservation under Manager.mu. Cleared on write or veto.
	guard     *StepGuard
	command   string
	left      chan struct{}

	// Written before left is closed, so a reader that has seen it close
	// needs no lock.
	sent                                  bool
	blank                                 bool
	confirmation                          state.Confirmation
	recall, spell, lash, attack, climb    bool
	help, search, dig, track, bury        bool
	topic                                 state.HelpQuery // Hashed, for a help request only.
	info, stand, direction, look, effects bool
	sentAt                                time.Time
	cursor                                int64
}

// Left is closed once the line is sent, dropped or withdrawn.
func (t *Ticket) Left() <-chan struct{} { return t.left }

// Sent reports whether the line reached the socket. Call it after Left closes.
// A failed write counts as sent, because the game may have received it.
func (t *Ticket) Sent() bool { return t.sent }

// Dispatch identifies the handoff to the writer, not delivery by the game.
// Like Sent, it is safe to read after Left closes.
func (t *Ticket) Dispatch() (int64, time.Time) { return t.cursor, t.sentAt }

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
			// Keep only the reply discriminators, never the input itself.
			normalized := strings.ToLower(strings.TrimSpace(command))
			switch normalized {
			case "задание отменить":
				ticket.confirmation = state.QuestCancelled
			case "сохранить":
				ticket.confirmation = state.Saved
			case "где":
				ticket.confirmation = state.ZoneList
			case "колд возврат":
				ticket.recall = true
			}
			verb, rest, _ := strings.Cut(normalized, " ")
			ticket.spell = verb == "колд" || verb == "колдовать"
			spell, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
			ticket.lash = ticket.spell && spell == "электрокнут"
			ticket.attack = verb == "убить"
			ticket.climb = verb == "лезть" || verb == "climb"
			ticket.search = verb == "искать" || verb == "search"
			ticket.track = verb == "выследить" || verb == "track"
			ticket.bury = verb == "закопать" || verb == "bury"
			ticket.dig = verb == "копать" || verb == "dig"
			ticket.help = verb == "спра" || verb == "справка"
			if ticket.help {
				ticket.confirmation, ticket.topic = state.HelpTopic(rest), state.NewHelpQuery(rest)
			}
			ticket.info = ticket.help || normalized == "запись дата" || normalized == "надеть шарик"
			ticket.stand = normalized == "встать"
			ticket.direction = IsDirection(normalized)
			ticket.look = normalized == "смотреть"
			ticket.effects = normalized == "эффекты"
			ticket.blank, ticket.command = command == "", ""

			start := time.Now()
			ticket.sentAt = start
			if q.onSend != nil && !q.onSend(ticket, state.AttackTarget(normalized)) {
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
