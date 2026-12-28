package gateway

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"log/slog"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
	"github.com/google/uuid"
	"golang.org/x/text/encoding/charmap"
)

var (
	ErrSessionAlreadyConnected = errors.New("session already connected")
	ErrSessionNotConnected     = errors.New("session not connected")
	ErrUpstreamUnavailable     = errors.New("upstream unavailable")
	ErrInvalidCommand          = errors.New("expected one Windows-1251 line of up to 512 characters")
	ErrPrivateInput            = errors.New("waiting for private input in the browser")
)

var (
	ansiCSI        = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	passwordPrompt = regexp.MustCompile(`(?i)(парол[ья]|password|parol)[^.!?\n]{0,60}[:?]\s*$`)
)

func PlainText(text string) string { return ansiCSI.ReplaceAllString(text, "") }

type DialFunc func(context.Context, string, string) (net.Conn, error)

type TerminalEvent struct {
	Event           string `json:"event"`
	SessionID       string `json:"session_id"`
	Connected       bool   `json:"connected"`
	PrivateInput    bool   `json:"private_input"`
	Text            string `json:"text,omitempty"`
	QueueDepth      int    `json:"queue_depth"`
	QueueMax        int    `json:"queue_max"`
	QueueRejectCode string `json:"queue_reject_code,omitempty"`
	Timestamp       string `json:"timestamp"`
	Copilot         string `json:"copilot,omitempty"`
	CopilotUntil    string `json:"copilot_until,omitempty"`
}

type Status struct {
	RepeatCount  int
	SessionID    string
	Connected    bool
	PrivateInput bool
	QueueDepth   int
	QueueMax     int
	LastActivity time.Time
}

type Manager struct {
	// Set before Connect. Only local game actions reach the state parser.
	Catalog  *catalog.Store
	OnAction func(sessionID string, moving bool, target string) state.ActionBoundary
	OnAsk    func(sessionID string, ask state.Ask) // Every public line, after OnAction.

	// Serialize dial and teardown without blocking status reads during network I/O.
	// Public sessions keep output around password prompts out of agent reads.
	// Their repeat limit applies to agents only.
	Public bool

	lifecycle     sync.Mutex
	mu            sync.Mutex
	logger        *slog.Logger
	metrics       *Metrics
	queueInterval time.Duration
	queueMaxDepth int
	dial          DialFunc
	onTerminal    func(sessionID string, chunk Chunk, inbox *state.Inbox)

	session session
	clients map[chan TerminalEvent]struct{}
	output  transcript
	copilot CopilotStatus
}

type session struct {
	seed           maphash.Seed
	repeats        repeatRun
	id             string
	conn           net.Conn
	privateInput   bool
	privateThrough int64 // Last output chunk excluded from condition checks.
	hidden         hiddenPrompt
	entering       bool // Login menu and pager, before the first game prompt.
	lastActivity   time.Time
	queue          *CommandQueue
	inbox          state.Inbox // Populated only by the local terminal parser.
}

func NewManager(interval time.Duration, depth int, logger *slog.Logger, metrics *Metrics, dial DialFunc, onTerminal func(string, Chunk, *state.Inbox)) *Manager {
	if dial == nil {
		dial = (&net.Dialer{Timeout: 8 * time.Second}).DialContext
	}
	return &Manager{
		logger: logger, metrics: metrics,
		queueInterval: interval, queueMaxDepth: depth,
		dial: dial, onTerminal: onTerminal,
		clients: make(map[chan TerminalEvent]struct{}),
		output:  transcript{changed: make(chan struct{})},
	}
}

func (m *Manager) Connect(host string, port int) (Status, error) {
	return m.ConnectSeat(nil, host, port)
}

// ConnectSeat dials for a copilot. The link can be revoked while the dial is
// under way, so check it again before anything appears in the player's terminal.
func (m *Manager) ConnectSeat(seat *Seat, host string, port int) (Status, error) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	if st := m.Status(); st.Connected {
		return st, ErrSessionAlreadyConnected
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := m.dial(context.Background(), "tcp", address)
	if err != nil {
		return Status{}, fmt.Errorf("%w: %v", ErrUpstreamUnavailable, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if seat.Revoked() {
		_ = conn.Close()
		return Status{}, ErrSeatRevoked
	}
	id := uuid.NewString()
	// Each worker captures its own socket. A delayed write can never reach a new character.
	var writing *Ticket
	q := NewCommandQueue(id, m.queueMaxDepth, m.queueInterval, func(_ context.Context, command string) error {
		if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return err
		}
		payload, err := charmap.Windows1251.NewEncoder().String(command + "\n")
		if err != nil {
			return ErrInvalidCommand
		}
		if _, err = io.WriteString(conn, payload); err != nil {
			return err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.session.conn == conn {
			m.writtenLocked(writing)
			if writing.hidden != 0 && writing.seat != nil {
				m.publishLocked("queue.accepted", "MCP › [скрытая строка]")
			}
			m.publishLocked("session.status", "")
		}
		return nil
	}, m.logger.With("session_id", id), m.metrics, func(_ string, _ error, _, _ int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.session.conn == conn {
			m.publishLocked("queue.send_failed", "command send failed")
			_ = conn.Close()
		}
	})
	q.onSend = func(t *Ticket, target string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.session.conn != conn {
			return false
		}
		h := &m.session.hidden
		if h.vetoes(t) {
			if t.seat == nil {
				m.rejectLocked(rejectAnswered, "the copilot has already answered this prompt")
			}
			m.publishLocked("session.status", "")
			return false
		}
		if t.seat.Revoked() || t.seat != nil && t.hidden == 0 && m.session.privateInput || t.series != nil && t.series.cut != nil {
			t.repeatKey = 0
			m.publishLocked("session.status", "")
			return false
		}
		if m.session.privateInput && (t.guard != nil || t.repeatKey != 0) || t.guard != nil && t.guard.blocked(&m.session.inbox) {
			t.repeatKey = 0
			m.publishLocked("session.status", "")
			return false
		}
		if t.guard != nil && t.guard.Fight {
			// The reader feeds the inbox under this same lock, so no parsed
			// prompt can slip in between this check and the write.
			t.refusal, t.detail = t.guard.doubt(m.session.inbox.Target(), m.session.inbox.FightDoubt())
			if t.refusal != "" {
				t.repeatKey = 0
				m.publishLocked("session.status", "")
				return false
			}
		}
		writing = t
		if m.session.privateInput {
			h.leaving(t)
		} else {
			h.accept(false) // A menu choice after the password. The game let us in.
			// Arda asks for the password on the line that held the name prompt.
			h.tail, h.since = "", ""
		}
		m.session.inbox.EndSpeech()
		intent := &t.intent
		intent.Cursor = m.output.cursor
		if !m.session.privateInput && !m.session.entering {
			if m.OnAction != nil && m.session.inbox.HasPrompt {
				boundary := m.OnAction(id, intent.Moves(), target)
				action := intent.Navigation()
				action.AfterCast = m.output.owesSpell()
				m.session.inbox.NoteNavigation(action, boundary)
			}
			if m.OnAsk != nil {
				m.OnAsk(id, intent.Ask())
			}
			if action := intent.SearchAction(); action != "" {
				m.session.inbox.NoteSearch(intent.Cursor, action)
			} else if intent.InterruptsSearch() {
				m.session.inbox.InterruptSearch()
			}
			intent.SentAt = time.Now()
			m.output.sent(t)
		}
		return true
	}
	m.session = session{id: id, conn: conn, queue: q, lastActivity: time.Now().UTC()}
	if m.onTerminal != nil {
		m.session.seed = maphash.MakeSeed()
	}
	m.output.reset()
	q.Start()
	m.publishLocked("session.connected", "connected to "+address)
	m.logger.Info("session connected", "session_id", id, "address", address)
	go m.readUpstream(id, conn)
	return m.statusLocked(), nil
}

func (m *Manager) Disconnect() (Status, int, error) {
	return m.DisconnectSession("")
}

func (m *Manager) DisconnectSession(expected string) (Status, int, error) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	s := m.session
	if s.conn == nil || expected != "" && expected != s.id {
		status := m.statusLocked()
		m.mu.Unlock()
		return status, 0, ErrSessionNotConnected
	}
	m.session.inbox.EndSession()
	m.session.conn = nil
	m.session.privateInput = false
	m.session.hidden.asks, m.session.hidden.open = "", false
	m.session.lastActivity = time.Now().UTC()
	m.output.signal()
	m.mu.Unlock()
	_ = s.conn.Close()
	dropped := s.queue.StopAndDrop()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.publishLocked("session.disconnected", fmt.Sprintf("disconnected, dropped_unsent=%d", dropped))
	m.logger.Info("session disconnected", "session_id", s.id, "dropped_unsent", dropped)
	return m.statusLocked(), dropped, nil
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *Manager) statusLocked() Status {
	s := m.session
	st := Status{SessionID: s.id, Connected: s.conn != nil, PrivateInput: s.privateInput, QueueMax: m.queueMaxDepth, LastActivity: s.lastActivity}
	if st.Connected {
		st.QueueDepth = s.queue.Depth()
		if !s.privateInput {
			st.RepeatCount = s.repeats.count
		}
	}
	return st
}

// Receipt records the cursor before any response can reach the transcript.
type Receipt struct {
	Status
	LastRoomChange *state.RoomChange
	PendingStops   []state.Hazard
	Vision         string
	Cursor         int64
	LoggingIn      bool // No game prompt yet on this connection.
	Queued         int
	Tickets        []*Ticket
	Lines          []string // One per ticket, after routes were split.
	Unread         *state.Unread
}

func (m *Manager) EnqueueBrowser(expected, command string, literal bool) (Status, error) {
	r, err := m.enqueue(expected, []string{command}, false, literal, nil, nil)
	return r.Status, err
}

func (m *Manager) EnqueueAgent(expected string, lines []string) (Receipt, error) {
	return m.EnqueueSeat(nil, expected, lines)
}

func (m *Manager) EnqueueSeat(seat *Seat, expected string, lines []string) (Receipt, error) {
	if expected == "" {
		return Receipt{}, ErrSessionNotConnected
	}
	return m.enqueue(expected, lines, true, false, nil, seat)
}

// StepGuard covers the gap between checking a paced step and its turn
// at the writer. Once observed during this batch, a matching warning vetoes the step
// even if another reader acknowledges it before the next queue tick.
type StepGuard struct {
	After   int64
	Hazards state.HazardSet
	Done    <-chan struct{}
	Fight   bool  // The line may leave only while a fight is known to be on.
	Seat    *Seat // Whose line it is, nil for a local agent.
	Target  int64 // And only while it is with this opponent, see state.Target. Zero for any.
}

func (g StepGuard) doubt(target state.Target, fight string) (reason, detail string) {
	if g.Target == 0 {
		return fight, ""
	}
	return target.Doubt(g.Target, fight)
}

// Doubt applies the writer's own rule to an observation. Only the writer decides.
func (g StepGuard) Doubt(o Output) (reason, detail string) { return g.doubt(o.Target, o.FightDoubt) }

func (g StepGuard) blocked(inbox *state.Inbox) bool {
	select {
	case <-g.Done:
		return true
	default:
	}
	return inbox.BlocksSince(g.After, g.Hazards)
}

func (m *Manager) EnqueueStep(expected, line string, guard StepGuard) (Receipt, error) {
	if expected == "" {
		return Receipt{}, ErrSessionNotConnected
	}
	return m.enqueue(expected, []string{line}, true, false, &guard, guard.Seat)
}

// PlanAgent validates a batch and expands its routes without queueing anything.
func (m *Manager) PlanAgent(expected string, lines []string, waterAck *int64) ([]string, Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if expected == "" {
		return nil, Receipt{}, ErrSessionNotConnected
	}
	commands, receipt, err := m.planLocked(expected, lines, true, false)
	if err == nil {
		receipt.PendingStops = m.session.inbox.PendingStops(waterAck)
	}
	if err == nil && len(commands) > m.queueMaxDepth {
		err = ErrQueueFull
	}
	return commands, receipt, err
}

// Withdraw removes a line that has not been sent and tells the tabs.
func (m *Manager) Withdraw(sessionID string, t *Ticket) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session.id != sessionID || m.session.queue == nil || !m.session.queue.Withdraw(t) {
		return false
	}
	m.publishLocked("session.status", "")
	return true
}

// IsDirection uses the same vocabulary as the reply classifier.
func IsDirection(step string) bool { return reply.IsDirection(step) }

func route(line string) []string {
	steps := strings.Fields(line)
	if len(steps) > 1 {
		for _, step := range steps {
			if !IsDirection(step) {
				return []string{line}
			}
		}
		return steps
	}
	return []string{line}
}

func validLine(line string) bool {
	_, err := charmap.Windows1251.NewEncoder().String(line)
	return err == nil && utf8.RuneCountInString(line) <= 512 && strings.IndexFunc(line, unicode.IsControl) < 0
}

func (m *Manager) planLocked(expected string, lines []string, fromMCP, literal bool) ([]string, Receipt, error) {
	s := &m.session
	receipt := Receipt{Status: m.statusLocked(), Cursor: m.output.cursor, LoggingIn: !s.inbox.HasPrompt}
	if s.conn == nil || expected != "" && expected != s.id {
		return nil, receipt, ErrSessionNotConnected
	}
	if fromMCP && s.privateInput {
		return nil, receipt, ErrPrivateInput
	}
	if fromMCP {
		receipt.LastRoomChange = s.inbox.LastRoomChange()
		receipt.Vision = s.inbox.Vision()
	}
	if len(lines) == 0 {
		return nil, receipt, ErrInvalidCommand
	}
	var commands []string
	for _, line := range lines {
		if !validLine(line) {
			return nil, receipt, ErrInvalidCommand
		}
		if literal || s.privateInput {
			commands = append(commands, line)
		} else {
			commands = append(commands, route(line)...)
		}
		if len(commands) > m.queueMaxDepth {
			break // The queue rejects the entire oversized batch.
		}
	}
	return commands, receipt, nil
}

func (m *Manager) enqueue(expected string, lines []string, fromMCP, literal bool, guard *StepGuard, seat *Seat) (Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if seat.Revoked() {
		return Receipt{}, ErrSeatRevoked
	}
	commands, receipt, err := m.planLocked(expected, lines, fromMCP, literal)
	if err != nil {
		return receipt, err
	}
	s := &m.session
	if m.Public && !fromMCP && literal && !s.privateInput && time.Since(s.hidden.agentsAt) < lateAnswer {
		return receipt, ErrHiddenAnswered
	}
	var keys []uint64
	if s.inbox.HasPrompt && !s.privateInput && !literal && (fromMCP || !m.Public) {
		keys, err = s.repeatKeys(commands)
		if err != nil {
			receipt.Unread = m.unreadLocked()
			m.metrics.IncQueueRejected()
			return receipt, err
		}
	}
	tickets, depth, err := s.queue.enqueue(commands, guard)
	if err != nil {
		m.publishLocked("queue.rejected", "command rejected: queue full")
		return receipt, err
	}
	// Even if the worker popped a ticket, its handoff waits for m.mu.
	for i, key := range keys {
		tickets[i].repeatKey = key
	}
	for _, t := range tickets {
		t.seat = seat
		if m.Public && s.privateInput {
			t.hidden = s.hidden.id
		}
	}
	if fromMCP && guard == nil {
		joinSeries(tickets, commands)
	}
	s.lastActivity = time.Now().UTC()
	receipt.Status = m.statusLocked()
	receipt.QueueDepth = depth
	if fromMCP {
		receipt.Unread = m.unreadLocked()
	}
	receipt.Queued = len(commands)
	receipt.Tickets, receipt.Lines = tickets, commands
	message := "command queued"
	if fromMCP {
		message = "MCP › " + strings.Join(lines, " › ")
	}
	event := m.eventLocked("queue.accepted", message)
	event.QueueDepth = depth
	m.broadcastLocked(event)
	return receipt, nil
}

func (m *Manager) unreadLocked() *state.Unread {
	if m.onTerminal == nil {
		return nil
	}
	unread := m.session.inbox.Snapshot()
	return &unread
}

// A disconnect leaves the final output readable until the next connection.
func (m *Manager) Ack(sessionID string, through int64) (*state.Unread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onTerminal == nil || sessionID == "" || m.session.id != sessionID {
		return nil, ErrSessionNotConnected
	}
	if m.session.privateInput {
		return nil, ErrPrivateInput
	}
	if err := m.session.inbox.Ack(through); err != nil {
		return nil, err
	}
	return m.unreadLocked(), nil
}

func (m *Manager) readUpstream(id string, conn net.Conn) {
	defer m.DisconnectSession(id)
	filter := &TelnetFilter{}
	var prompt string
	decoder := NewTextDecoder()
	buffer := make([]byte, 4096)
	for {
		n, err := conn.Read(buffer)
		if n > 0 {
			text := decoder.Decode(filter.Filter(buffer[:n]))
			m.mu.Lock()
			if m.session.conn != conn {
				m.mu.Unlock()
				return
			}
			if text != "" {
				prompt += text
				if len(prompt) > 512 {
					prompt = prompt[len(prompt)-512:]
				}
				prompt = prompt[strings.LastIndexByte(prompt, '\n')+1:]
			}
			private := filter.PrivateInput || passwordPrompt.MatchString(PlainText(prompt))
			if m.Public {
				m.session.hidden.hear(text, m.session.privateInput, private, filter.PrivateInput)
			}
			if private || filter.privateData {
				m.output.silent = nil
				if m.output.latest != nil {
					m.output.latest = nil
					m.output.signal()
				}
				// Menu choices have no matching game prompts. Forget only the
				// login preamble, never outstanding commands during gameplay.
				if m.onTerminal != nil && !m.session.inbox.HasPrompt {
					m.session.entering = true
					m.output.sends = nil
				}
				m.session.inbox.EndBlock()
				m.session.inbox.ResetRooms()
				m.session.inbox.ForgetHidden()
				m.session.inbox.PromptStatus = state.PromptStatus{}
				m.session.privateThrough = m.output.cursor
				if text != "" {
					m.session.privateThrough++ // append below advances the cursor.
				}
			}
			if m.session.privateInput != private {
				m.session.privateInput = private
				if private {
					// Never feed the remainder of a route to a password prompt.
					m.session.queue.DropPending()
				}
				m.output.signal()
				m.publishLocked("session.status", "")
			}
			if text != "" {
				m.session.lastActivity = time.Now().UTC()
				chunk := Chunk{Text: text, Private: private || filter.privateData, Rules: m.Catalog.Current()}
				if m.onTerminal != nil {
					// Echo can switch on and off within one read. Never offer
					// private data to the inbox, even on a transition.
					inbox := &m.session.inbox
					if private || filter.privateData {
						inbox = nil
					} else {
						// append below assigns this chunk the next cursor.
						inbox.OutputCursor = m.output.cursor + 1
					}
					before := m.session.inbox.Prompts
					m.session.inbox.Remotes = nil
					m.onTerminal(id, chunk, inbox)
					chunk.Remotes = m.session.inbox.Remotes
					m.output.heard(m.session.inbox.Prompts - before)
					if m.session.inbox.HasPrompt {
						m.session.entering = false
						m.session.hidden.accept(true)
					}
				}
				m.output.append(chunk)
				if m.onTerminal != nil && !private && !filter.privateData {
					m.settleDigLocked(text)
					m.settleDarkLocked(text)
				}
				m.publishLocked("terminal.output", text)
			}
			m.mu.Unlock()
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				m.logger.Warn("upstream read failed", "error", err)
			}
			// The game may answer a wrong password by hanging up.
			m.mu.Lock()
			if m.session.conn == conn {
				m.session.hidden.refuse()
			}
			m.mu.Unlock()
			return
		}
	}
}
