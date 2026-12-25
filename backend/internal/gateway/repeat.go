package gateway

import (
	"errors"
	"hash/maphash"
	"strings"
)

const (
	repeatWarn = 30
	repeatStop = 45
)

var ErrRepeatLimit = errors.New("repeat limit: stop the loop, do not retry")

// Owned by one local session under Manager.mu. A zero key is ignored,
// so Enter and private input neither extend nor reset the run.
type repeatRun struct {
	key   uint64
	count int
}

func (r *repeatRun) add(key uint64) {
	if key == 0 {
		return
	}
	if r.key != key {
		r.key, r.count = key, 0
	}
	r.count++
}

// Project the whole request before reserving queue slots. Keep admission
// atomic for routes. None of these reservations increment the public count.
func (s *session) repeatKeys(commands []string) ([]uint64, error) {
	keys := make([]uint64, len(commands))
	var first uint64
	for i, line := range commands {
		normalized := strings.ToLower(strings.Join(strings.Fields(line), " "))
		if normalized != "" {
			keys[i] = maphash.String(s.seed, normalized) | 1
			if first == 0 {
				first = keys[i]
			}
		}
	}
	if first == 0 {
		return keys, nil
	}
	forecast := s.repeats
	// A queued stop_on step can be withdrawn. Count it if identical,
	// but never rely on a cancellable different step to break this run.
	include := func(t *Ticket) {
		if t != nil && (t.guard == nil || t.repeatKey == first) {
			forecast.add(t.repeatKey)
		}
	}
	q := s.queue
	q.mu.Lock()
	include(q.current)
	for _, t := range q.commands {
		include(t)
	}
	q.mu.Unlock()
	for _, key := range keys {
		forecast.add(key)
		if forecast.count >= repeatStop {
			return nil, ErrRepeatLimit
		}
	}
	return keys, nil
}

// Called only after the socket accepted the complete line. The queue worker
// cannot pop another ticket until this returns. Clear the reservation before
// exposing the increment, so concurrent admissions cannot double count it.
func (m *Manager) writtenLocked(t *Ticket) {
	if t.repeatKey == 0 {
		return
	}
	s := &m.session
	s.repeats.add(t.repeatKey)
	t.repeatKey = 0
	m.output.signal()
	if s.repeats.count == repeatWarn {
		message := s.inbox.WarnRepeats(repeatWarn, repeatStop)
		m.publishLocked("queue.repeat_warning", message)
	}
}
