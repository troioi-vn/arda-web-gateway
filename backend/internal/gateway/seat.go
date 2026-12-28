package gateway

import (
	"context"
	"errors"
	"hash/maphash"
	"slices"
	"time"
)

var ErrSeatRevoked = errors.New("this copilot link was revoked or has expired. Lines not yet sent were dropped. Ask the player for a new link")

// Seat is one remote agent's permission to use a session. A nil Seat stands for
// a local agent, which nobody can revoke.
//
// Checking the key when a request arrives is not enough. The request may still
// be running, or its lines may be queued, when the player takes the key back.
// So the writer checks the seat again right before each line, under the same
// lock that Revoke holds.
type Seat struct {
	ctx    context.Context
	cancel context.CancelFunc

	// Under Manager.mu. They stop an agent that keeps trying passwords, even over
	// several connections. The password itself is never kept.
	seed        maphash.Seed
	refusals    int
	refusedHash uint64
}

func NewSeat() *Seat {
	ctx, cancel := context.WithCancel(context.Background())
	return &Seat{ctx: ctx, cancel: cancel, seed: maphash.MakeSeed()}
}

func (s *Seat) Revoked() bool { return s != nil && s.ctx.Err() != nil }

// Bind returns a context that also ends when the seat is revoked. A long read
// would otherwise keep listening for up to 30 seconds.
func (s *Seat) Bind(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if s == nil {
		return ctx, cancel
	}
	stop := context.AfterFunc(s.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// CopilotStatus is what the tabs show about a remote agent. The zero value means
// that agents are turned off.
type CopilotStatus struct {
	State string // none, waiting or connected.
	Until time.Time
}

func (m *Manager) SetCopilot(st CopilotStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.copilot = st
	m.publishLocked("session.status", "")
}

// Revoke drops the seat's waiting lines. Once it returns, none of them can
// reach the game. The player's own lines keep their place.
func (m *Manager) Revoke(seat *Seat) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seat.cancel()
	if m.session.queue != nil {
		m.session.queue.withdrawSeat(seat)
	}
	m.publishLocked("session.status", "")
}

func (q *CommandQueue) withdrawSeat(seat *Seat) {
	q.mu.Lock()
	defer q.mu.Unlock()
	before := len(q.commands)
	q.commands = slices.DeleteFunc(q.commands, func(t *Ticket) bool {
		if t.seat != seat {
			return false
		}
		close(t.left)
		return true
	})
	if dropped := before - len(q.commands); dropped > 0 {
		q.metrics.SetQueueDepth(len(q.commands))
		q.metrics.AddQueueDropped(dropped)
		q.metrics.AddQueueDroppedForSession(q.sessionID, dropped)
	}
}
