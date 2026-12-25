package gateway

import (
	"context"
	"errors"
	"fmt"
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
	SessionID    string
	Connected    bool
	PrivateInput bool
	QueueDepth   int
	QueueMax     int
	LastActivity time.Time
}

type Manager struct {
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
	id           string
	conn         net.Conn
	privateInput bool
	lastActivity time.Time
	queue        *CommandQueue
	inbox        state.Inbox // Populated only by the local terminal parser.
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
	q.onSend = func(t *Ticket) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.session.conn == conn {
			t.cursor = m.output.cursor
			m.output.sent(t)
		}
	}
	m.session = session{id: id, conn: conn, queue: q, lastActivity: time.Now().UTC()}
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
	}
	return st
}

// Receipt records the cursor before any response can reach the transcript.
type Receipt struct {
	Status
	Cursor  int64
	Queued  int
	Tickets []*Ticket
	Unread  *state.Unread
}

func (m *Manager) EnqueueBrowser(expected, command string, literal bool) (Status, error) {
	r, err := m.enqueue(expected, []string{command}, false, literal)
	return r.Status, err
}

func (m *Manager) EnqueueAgent(expected string, lines []string) (Receipt, error) {
	if expected == "" {
		return Receipt{}, ErrSessionNotConnected
	}
	return m.enqueue(expected, lines, true, false)
}

// PlanAgent validates a batch and expands its routes without queueing anything.
func (m *Manager) PlanAgent(expected string, lines []string) ([]string, Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if expected == "" {
		return nil, Receipt{}, ErrSessionNotConnected
	}
	commands, receipt, err := m.planLocked(expected, lines, true, false)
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

func route(line string) []string {
	steps := strings.Fields(line)
	if len(steps) > 1 {
		for _, step := range steps {
			switch strings.ToLower(step) {
			case "с", "ю", "в", "з", "север", "юг", "восток", "запад", "вверх", "вниз",
				"n", "s", "e", "w", "u", "d", "north", "south", "east", "west", "up", "down":
			default:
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

func (m *Manager) enqueue(expected string, lines []string, fromMCP, literal bool) (Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	commands, receipt, err := m.planLocked(expected, lines, fromMCP, literal)
	if err != nil {
		return receipt, err
	}
	s := &m.session
	tickets, depth, err := s.queue.enqueue(commands)
	if err != nil {
		m.publishLocked("queue.rejected", "command rejected: queue full")
		return receipt, err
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
					}
					m.onTerminal(id, text, inbox)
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
