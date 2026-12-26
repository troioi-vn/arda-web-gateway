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
	OnAction func(sessionID string, moving bool, target string)

	// Serialize dial and teardown without blocking status reads during network I/O.
	lifecycle     sync.Mutex
	mu            sync.Mutex
	logger        *slog.Logger
	metrics       *Metrics
	queueInterval time.Duration
	queueMaxDepth int
	dial          DialFunc
	onTerminal    func(sessionID, text string, inbox *state.Inbox)

	session session
	clients map[chan TerminalEvent]struct{}
	output  transcript
}

type session struct {
	seed           maphash.Seed
	repeats        repeatRun
	id             string
	conn           net.Conn
	privateInput   bool
	privateThrough int64 // Last output chunk excluded from condition checks.
	entering       bool  // Login menu and pager, before the first game prompt.
	lastActivity   time.Time
	queue          *CommandQueue
	inbox          state.Inbox // Populated only by the local terminal parser.
}

func NewManager(interval time.Duration, depth int, logger *slog.Logger, metrics *Metrics, dial DialFunc, onTerminal func(string, string, *state.Inbox)) *Manager {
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
		if m.session.privateInput && (t.guard != nil || t.repeatKey != 0) || t.guard != nil && t.guard.blocked(&m.session.inbox) {
			t.repeatKey = 0
			m.publishLocked("session.status", "")
			return false
		}
		writing = t
		m.session.inbox.EndSpeech()
		t.cursor = m.output.cursor
		if !m.session.privateInput && !m.session.entering {
			if m.OnAction != nil && m.session.inbox.HasPrompt {
				m.OnAction(id, t.direction || t.climb || t.recall, target)
			}
			switch {
			case t.search:
				m.session.inbox.NoteSearch(t.cursor, "search")
			case t.dig:
				m.session.inbox.NoteSearch(t.cursor, "dig")
			case t.direction || t.climb || t.recall || t.attack:
				m.session.inbox.InterruptSearch()
			}
			t.sentAt = time.Now()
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
	Cursor         int64
	Queued         int
	Tickets        []*Ticket
	Unread         *state.Unread
}

func (m *Manager) EnqueueBrowser(expected, command string, literal bool) (Status, error) {
	r, err := m.enqueue(expected, []string{command}, false, literal, nil)
	return r.Status, err
}

func (m *Manager) EnqueueAgent(expected string, lines []string) (Receipt, error) {
	if expected == "" {
		return Receipt{}, ErrSessionNotConnected
	}
	return m.enqueue(expected, lines, true, false, nil)
}

// StepGuard covers the gap between checking a paced step and its turn
// at the writer. Once observed during this batch, a matching warning vetoes the step
// even if another reader acknowledges it before the next queue tick.
type StepGuard struct {
	After                                                                                                int64
	InWater, Swimming, EffectExpired, Blinded, Disarmed, XPLoss, StorageFull, ForcedMove, FleeImpossible bool
	Done                                                                                                 <-chan struct{}
}

func (g StepGuard) blocked(inbox *state.Inbox) bool {
	select {
	case <-g.Done:
		return true
	default:
	}
	if g.InWater || g.Swimming || g.EffectExpired || g.Blinded || g.Disarmed || g.XPLoss || g.StorageFull || g.ForcedMove || g.FleeImpossible {
		for _, h := range inbox.Hazards() {
			if h.Cursor > g.After && (g.InWater && h.Kind == "in_water" || g.Swimming && h.Kind == "swimming" ||
				g.EffectExpired && h.Kind == "effect_expired" || g.Blinded && (h.Kind == "blinded" || h.Kind == "maybe_blinded") ||
				g.Disarmed && h.Kind == "disarmed" || g.XPLoss && h.Kind == "xp_loss" || g.StorageFull && h.Kind == "storage_full" ||
				g.ForcedMove && h.Kind == "forced_move" || g.FleeImpossible && h.Kind == "flee_impossible") {
				return true
			}
		}
	}
	return false
}

func (m *Manager) EnqueueStep(expected, line string, guard StepGuard) (Receipt, error) {
	if expected == "" {
		return Receipt{}, ErrSessionNotConnected
	}
	return m.enqueue(expected, []string{line}, true, false, &guard)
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

// IsDirection recognizes the single steps accepted in a space-separated route.
func IsDirection(step string) bool {
	switch strings.ToLower(step) {
	case "с", "ю", "в", "з", "север", "юг", "восток", "запад", "вверх", "вниз",
		"n", "s", "e", "w", "u", "d", "north", "south", "east", "west", "up", "down":
		return true
	}
	return false
}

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

func (m *Manager) planLocked(expected string, lines []string, fromMCP, literal bool) ([]string, Receipt, error) {
	s := &m.session
	receipt := Receipt{Status: m.statusLocked(), Cursor: m.output.cursor}
	if s.conn == nil || expected != "" && expected != s.id {
		return nil, receipt, ErrSessionNotConnected
	}
	if fromMCP && s.privateInput {
		return nil, receipt, ErrPrivateInput
	}
	if fromMCP {
		receipt.LastRoomChange = s.inbox.LastRoomChange()
	}
	if len(lines) == 0 {
		return nil, receipt, ErrInvalidCommand
	}
	var commands []string
	for _, line := range lines {
		if utf8.RuneCountInString(line) > 512 || strings.IndexFunc(line, unicode.IsControl) >= 0 {
			return nil, receipt, ErrInvalidCommand
		}
		if _, err := charmap.Windows1251.NewEncoder().String(line); err != nil {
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

func (m *Manager) enqueue(expected string, lines []string, fromMCP, literal bool, guard *StepGuard) (Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	commands, receipt, err := m.planLocked(expected, lines, fromMCP, literal)
	if err != nil {
		return receipt, err
	}
	s := &m.session
	var keys []uint64
	if s.inbox.HasPrompt && !s.privateInput && !literal {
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
	s.lastActivity = time.Now().UTC()
	receipt.Status = m.statusLocked()
	receipt.QueueDepth = depth
	if fromMCP {
		receipt.Unread = m.unreadLocked()
	}
	receipt.Queued = len(commands)
	receipt.Tickets = tickets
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
			if private || filter.privateData {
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
					m.onTerminal(id, text, inbox)
					if m.session.inbox.HasPrompt {
						m.session.entering = false
					}
				}
				m.output.append(text)
				m.publishLocked("terminal.output", text)
			}
			m.mu.Unlock()
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				m.logger.Warn("upstream read failed", "error", err)
			}
			return
		}
	}
}
