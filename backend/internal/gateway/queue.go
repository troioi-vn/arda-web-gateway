package gateway

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

var ErrQueueFull = errors.New("command queue is full")

type SenderFunc func(context.Context, string) error
type SendFailureFunc func(command string, err error, queueDepth int, queueMax int)

type CommandQueue struct {
	mu       sync.Mutex
	commands []string

	sessionID string
	maxDepth  int
	interval  time.Duration
	sender    SenderFunc
	logger    *slog.Logger
	metrics   *Metrics
	onFailure SendFailureFunc

	running bool
	stopCh  chan struct{}
	doneCh  chan struct{}
}

func NewCommandQueue(sessionID string, maxDepth int, interval time.Duration, sender SenderFunc, logger *slog.Logger, metrics *Metrics, onFailure SendFailureFunc) *CommandQueue {
	return &CommandQueue{
		commands:  make([]string, 0, maxDepth),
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
	q.mu.Lock()
	defer q.mu.Unlock()

	// Reserve the entire batch under one lock. A rejected route never moves the player.
	if len(commands) > q.maxDepth-len(q.commands) {
		q.metrics.IncQueueRejected()
		return len(q.commands), ErrQueueFull
	}

	q.commands = append(q.commands, commands...)
	depth := len(q.commands)
	q.metrics.SetQueueDepth(depth)
	return depth, nil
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
			command, ok := q.pop()
			if !ok {
				continue
			}

			start := time.Now()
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

func (q *CommandQueue) pop() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.commands) == 0 {
		return "", false
	}

	command := q.commands[0]
	q.commands[0] = ""
	q.commands = q.commands[1:]
	q.metrics.SetQueueDepth(len(q.commands))
	return command, true
}
