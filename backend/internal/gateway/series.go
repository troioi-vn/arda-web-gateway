package gateway

import (
	"slices"
	"strings"

	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

// series ties together the lines of one ordinary send in which another line
// follows a plain смотреть. Darkness there makes every later line a guess.
// Only Manager.mu guards it, so the verdict and the writer can't miss each other.
type series struct {
	tickets []*Ticket
	cut     *Ticket // The смотреть that met darkness. The writer refuses every later line.
	cutAt   int64
}

// waiting reports whether the last line, and so the send, is still unfinished.
func (s *series) waiting() bool {
	select {
	case <-s.tickets[len(s.tickets)-1].left:
		return false
	default:
		return true
	}
}

// joinSeries runs in the same critical section as the enqueue.
func joinSeries(tickets []*Ticket, commands []string) {
	for _, line := range commands[:max(len(commands)-1, 0)] {
		if strings.EqualFold(strings.TrimSpace(line), "смотреть") {
			s := &series{tickets: tickets}
			for _, t := range tickets {
				t.series = s
			}
			return
		}
	}
}

// settleDarkLocked drops the rest of a send as soon as its own смотреть is
// answered by darkness. The reader calls it under the lock that took the text
// in, before anybody can observe that text and before the writer can decide
// about another line. Nothing here waits for the network. An answer that has
// not arrived yet can't stop a line whose turn has come.
func (m *Manager) settleDarkLocked(text string) {
	if !strings.ContainsRune(text, '>') {
		return // Only a prompt completes an answer.
	}
	out := m.historyLocked()
	var looks []*Ticket
	for _, t := range out.sends {
		if t.series == nil || t.series.cut != nil || t.settled || !t.intent.PlainLook() || !t.series.waiting() {
			continue
		}
		// Matching replays the whole history, so skip it unless darkness came up.
		if since := out.History[max(t.intent.Cursor-out.Start, 0):]; state.MentionsDark(PlainText(joinChunks(since))) {
			looks = append(looks, t)
		}
	}
	if looks == nil {
		return
	}
	blocks := out.replay()
	for _, t := range looks {
		if t.series.cut != nil {
			continue
		}
		i, sure := out.lookAnswer(t, blocks)
		if i < 0 {
			continue
		}
		t.settled = true
		// During a fight the next line may be the escape.
		if e := blocks.events[i]; sure && blocks.cursors[i] > out.PrivateThrough && e.Fight == nil && darkHere(e) {
			m.cutLocked(t)
		}
	}
}

// lookAnswer finds the block that answers a смотреть, and whether it surely does.
// An ordinary line takes any text with a prompt, so «Вам хочется есть!» can pass
// for the answer while the real one is still on its way. Hence the second match
// asks for a room or darkness. By then a later line may have found darkness
// elsewhere, and that proves nothing about this place.
func (o Output) lookAnswer(t *Ticket, blocks replies) (int, bool) {
	if i := o.AnswerIndex(t, answerWindow, blocks.answers); i >= 0 && blocks.events[i].Dark {
		return i, true
	}
	sends := make([]*reply.Intent, len(o.sends))
	strict := t.intent.Paced()
	at := slices.Index(o.sends, t)
	for i, s := range o.sends {
		sends[i] = &s.intent
	}
	sends[at] = strict
	history := reply.History{Sends: sends, Start: o.Start, PrivateThrough: o.PrivateThrough}
	i, _ := history.MatchAnswer(strict, answerWindow, blocks.answers)
	if i < 0 {
		return i, false
	}
	return i, !slices.ContainsFunc(o.sends[at+1:], func(s *Ticket) bool {
		return s.intent.Cursor < blocks.cursors[i] && s.intent.MayFindDark()
	})
}

// darkHere keeps the order in which other outcomes take priority.
func darkHere(e state.Event) bool {
	return e.Dark && e.Fall == "" && !e.BlindOnly && e.RecallFailure == "" && !e.Helpless
}

func (m *Manager) cutLocked(look *Ticket) {
	s := look.series
	s.cut, s.cutAt = look, m.output.cursor
	dropped := 0
	for _, t := range s.tickets {
		if m.session.queue.Withdraw(t) {
			dropped++
		}
	}
	m.logger.Info("rest of a send dropped", "reason", "dark", "dropped", dropped)
	m.publishLocked("session.status", "")
}

// DarkCut returns the смотреть whose dark answer dropped the rest of this send,
// or nil, and the cursor of the output that decided it.
func (m *Manager) DarkCut(r Receipt) (*Ticket, int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := r.Tickets[0].series; s != nil {
		return s.cut, s.cutAt
	}
	return nil, 0
}
