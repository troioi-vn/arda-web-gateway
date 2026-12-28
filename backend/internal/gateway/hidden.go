package gateway

import (
	"errors"
	"hash/maphash"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNoHiddenPrompt   = errors.New("the game is not asking for a password now, nothing was sent. Read hidden_input first")
	ErrHiddenAnswered   = errors.New("this password prompt already has an answer, nothing was sent. Read the output to see what the game says")
	ErrPasswordRefused  = errors.New("the game did not accept this password a moment ago, so it was not sent again. Ask the player")
	ErrPasswordAttempts = errors.New("three passwords were not accepted, so this link cannot send another one. Ask the player to type it in the terminal")
)

const (
	maxRefusals = 3
	// A player may still be typing a password when the copilot answers. Their Enter
	// would then send it as an ordinary, visible command.
	lateAnswer = 3 * time.Second
)

// Kinds of hidden prompt, as told to the copilot in place of the text.
const (
	AskPassword = "password"
	AskNew      = "new_password"
	AskRepeat   = "repeat_password"
	AskUnknown  = "unknown"
)

var (
	passwordWord = regexp.MustCompile(`(?i)парол|password|parol`)
	askRepeat    = regexp.MustCompile(`(?i)повтор|подтверд|ещ[её] раз|снова|retype|repeat|again|confirm`)
	askNew       = regexp.MustCompile(`(?i)нов(ый|ого|ым)|придума|choose|new|pick`)
	notAccepted  = regexp.MustCompile(`(?i)(неверн|неправильн|не совпад|не подход|wrong|incorrect|invalid)[^\n]{0,40}(парол|password|parol)|(парол|password|parol)[^\n]{0,40}(неверн|неправильн|не совпад|не подход|wrong|incorrect|invalid|match)`)
	namePrompt   = regexp.MustCompile(`(?i)имя[^\n]{0,60}\bNEW\b[^\n]*:\s*$`)
)

// HiddenInput tells an agent what a hidden prompt wants without showing its text.
type HiddenInput struct {
	Asks     string
	Answered bool // Somebody has replied and the game has not asked again.
	Refused  bool // The last hidden line did not get anybody in.
}

// hiddenPrompt follows one password prompt after another. Everything is under
// Manager.mu. Each prompt gets a number, and each number takes one answer.
// Otherwise a second line could arrive after login and leave as a plain command.
type hiddenPrompt struct {
	id       int64
	open     bool // The prompt still waits for a line.
	echoOff  bool // The game itself switched echo off, unlike a prompt we guessed from words.
	asks     string
	tail     string // The unfinished line, since anybody last sent one.
	since    string // All text since then. Never shown.
	refused  bool
	answers  map[int64]*Seat
	last     *hiddenAnswer
	pending  bool      // The game has yet to show what it thinks of last.
	agentsAt time.Time // When a copilot last answered.
}

type hiddenAnswer struct {
	seat *Seat
	asks string
	hash uint64
}

func classifyPrompt(line string) string {
	switch line = strings.ToLower(line); {
	case !passwordWord.MatchString(line) && !askRepeat.MatchString(line):
		return AskUnknown
	case askRepeat.MatchString(line):
		return AskRepeat
	case askNew.MatchString(line):
		return AskNew
	}
	return AskPassword
}

// hear takes the text of one read. private says that the game now wants hidden input.
func (h *hiddenPrompt) hear(text string, was, private, echoOff bool) {
	text = PlainText(text)
	h.tail += text
	h.tail = h.tail[max(0, len(h.tail)-512):]
	h.tail = h.tail[strings.LastIndexByte(h.tail, '\n')+1:]
	h.since += text
	h.since = h.since[max(0, len(h.since)-2048):]
	h.echoOff = echoOff
	line := strings.TrimSpace(h.tail)
	// An answered prompt stays answered until the game writes a new one.
	asked := private && (!was || line != "")
	if asked {
		if line == "" { // Echo went off after the line had ended.
			lines := strings.Split(strings.TrimSpace(h.since), "\n")
			line = lines[len(lines)-1]
		}
		if !h.open {
			h.id++
		}
		h.asks = classifyPrompt(line)
	}
	opened := asked && !h.open
	h.open = asked || private && h.open
	if !private {
		h.asks = ""
	}
	a := h.last
	if !h.pending {
		return
	}
	// The wording in Arda may differ from what we know, so the order of prompts counts too.
	progress := h.asks == AskRepeat && a.asks != AskRepeat || h.asks == AskNew && a.asks == AskPassword
	if notAccepted.MatchString(h.since) || namePrompt.MatchString(h.tail) {
		h.refuse()
	} else if opened && progress {
		h.pending = false
	} else if opened && (h.asks != AskUnknown || a.asks == AskUnknown) {
		h.refuse() // Asked for the same again, or sent back a step.
	}
}

func (h *hiddenPrompt) refuse() {
	if !h.pending {
		return
	}
	h.pending, h.refused = false, true
	if a := h.last; a.seat != nil {
		a.seat.refusals++
		a.seat.refusedHash = a.hash
	}
}

// accept settles the last answer once the game has moved on.
func (h *hiddenPrompt) accept(entered bool) {
	h.pending = false
	if !entered {
		return
	}
	h.refused = false
	if h.last != nil && h.last.seat != nil {
		h.last.seat.refusals, h.last.seat.refusedHash = 0, 0
	}
	h.last = nil
}

// vetoes says whether a line meant for an earlier hidden prompt must not leave.
// The player keeps the freedom to type ahead, unless the copilot was quicker.
func (h *hiddenPrompt) vetoes(t *Ticket) bool {
	if t.hidden == 0 {
		return false
	}
	seat, answered := h.answers[t.hidden]
	if t.seat != nil {
		return answered || !h.open || t.hidden != h.id
	}
	return answered && seat != nil
}

// leaving records the answer before the game can react to it.
func (h *hiddenPrompt) leaving(t *Ticket) {
	if h.answers == nil {
		h.answers = make(map[int64]*Seat)
	}
	h.answers[h.id] = t.seat
	h.last, h.pending = &hiddenAnswer{seat: t.seat, asks: h.asks, hash: t.secret}, true
	h.open, h.refused, h.tail, h.since = false, false, "", ""
	if t.seat != nil {
		h.agentsAt = time.Now()
	}
}

func (m *Manager) hiddenLocked() *HiddenInput {
	h := &m.session.hidden
	if !m.Public || !m.session.privateInput && !h.refused {
		return nil
	}
	return &HiddenInput{Asks: h.asks, Answered: m.session.privateInput && !h.open, Refused: h.refused}
}

// EnqueuePassword sends one hidden line for a copilot, and only while the game
// waits for one. Nothing may ever return or log the line itself.
func (m *Manager) EnqueuePassword(seat *Seat, expected, line string) (Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if seat.Revoked() {
		return Receipt{}, ErrSeatRevoked
	}
	s := &m.session
	receipt := Receipt{Status: m.statusLocked(), Cursor: m.output.cursor}
	if s.conn == nil || expected == "" || expected != s.id {
		return receipt, ErrSessionNotConnected
	}
	// Once in the game, words on the screen can come from other players. Then
	// only the game's own signal counts.
	if !s.privateInput || s.inbox.HasPrompt && !s.hidden.echoOff {
		return receipt, ErrNoHiddenPrompt
	}
	if !s.hidden.open {
		return receipt, ErrHiddenAnswered
	}
	if line == "" || !validLine(line) {
		return receipt, ErrInvalidCommand
	}
	if seat.refusals >= maxRefusals {
		return receipt, ErrPasswordAttempts
	}
	secret := maphash.String(seat.seed, line)
	if seat.refusals > 0 && secret == seat.refusedHash {
		return receipt, ErrPasswordRefused
	}
	tickets, depth, err := s.queue.enqueue([]string{line}, nil)
	if err != nil {
		return receipt, err
	}
	t := tickets[0]
	t.seat, t.hidden, t.secret = seat, s.hidden.id, secret
	s.lastActivity = time.Now().UTC()
	receipt.QueueDepth, receipt.Queued, receipt.Tickets = depth, 1, tickets
	return receipt, nil
}
