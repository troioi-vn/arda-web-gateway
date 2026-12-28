package state

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

type store interface {
	UpsertDelta(sessionID string, delta Delta) error
	GetLatest() (Snapshot, bool, error)
}

type Service struct {
	ingestMu  sync.Mutex
	sessionID string
	logger    *slog.Logger
	parser    *Parser
	store     store
}

func NewService(sqlitePath string, logger *slog.Logger) *Service {
	svc := &Service{
		logger: logger,
		parser: NewParser(),
	}

	sqliteStore, err := NewSQLiteStore(sqlitePath)
	if err != nil {
		logger.Warn("state sqlite init failed, using in-memory state store", "error", err.Error())
		svc.store = newMemoryStore()
		return svc
	}
	svc.store = sqliteStore
	return svc
}

// NewMemoryService keeps nothing on disk. Public sessions must leave no trace.
func NewMemoryService(logger *slog.Logger) *Service {
	return &Service{logger: logger, parser: NewParser(), store: newMemoryStore()}
}

// NoteAction runs at the write boundary, in the same order as Ingest.
// A move may have succeeded even if its reply never arrives. Only fresh
// exits can reestablish the room. A partial reply predates this attack.
func (s *Service) NoteAction(sessionID string, moving bool, target string) ActionBoundary {
	s.ingestMu.Lock()
	defer s.ingestMu.Unlock()
	if sessionID != s.sessionID || s.parser == nil {
		return ActionBoundary{}
	}
	p := s.parser
	boundary := ActionBoundary{Clean: !p.InBlock() && !p.skipAlert}
	if p.room != nil {
		boundary.Placed = p.room.moves == 0 && !p.room.Partial && p.room.Title != ""
		if moving {
			p.room.invalidate("movement_command")
		} else if target != "" {
			// The attack may be fatal before the first combat prompt.
			p.room.markStale("attack_command")
		}
	}
	p.block.attackTarget = ""
	if boundary.Clean {
		p.block.attackTarget = target
	}
	return boundary
}

// NoteAsk follows NoteAction for every public line, in the order of the writer.
func (s *Service) NoteAsk(sessionID string, ask Ask) {
	s.ingestMu.Lock()
	defer s.ingestMu.Unlock()
	if sessionID == s.sessionID && s.parser != nil {
		s.parser.noteAsk(ask)
	}
}

func (s *Service) Ingest(sessionID, text string, inbox *Inbox) error {
	return s.IngestWithCatalog(sessionID, text, inbox, nil)
}

func (s *Service) IngestWithCatalog(sessionID, text string, inbox *Inbox, rules *catalog.Set) error {
	s.ingestMu.Lock()
	defer s.ingestMu.Unlock()
	if sessionID != s.sessionID {
		s.sessionID = sessionID
		s.parser = NewParser()
	}
	// Only the live parser receives an inbox. Replaying history to evaluate
	// until or stop_on must never duplicate a notification.
	if inbox == nil {
		s.parser.block.attackTarget = ""
	}
	s.parser.inbox = inbox
	s.parser.remotes = nil
	delta := s.parser.FeedWithCatalog(text, rules)
	s.parser.inbox = nil
	if inbox != nil {
		inbox.unfinished = s.parser.InBlock()
		inbox.Remotes = s.parser.remotes
		for i, last := 0, prompted(delta.Events)-1; i < len(inbox.Remotes); i++ {
			inbox.Remotes[i].FromEnd = last - inbox.Remotes[i].FromEnd
		}
	}
	if inbox == nil {
		// A private chunk must not leave a target hint for later public reads.
		// It can also hide a dismount or a recovery, or show one that must stay hidden.
		s.parser.mount, s.parser.stun, s.parser.view, s.parser.evidence = mount{}, stun{}, nil, placeEvidence{}
		s.parser.room.ClearQuestTargets()
		s.parser.skipAlert = s.parser.pending.text != ""
	} else {
		// A later chunk may complete this line or turn it into a quote.
		// Keep only an exact, non-private candidate for a socket close.
		inbox.pendingExit = ""
		if line := strings.TrimSpace(s.parser.pending.text); !s.parser.skipAlert && inbox.characterExit(line) {
			inbox.pendingExit = strings.Clone(line)
		}
	}
	if delta.Empty() {
		return nil
	}
	if err := s.store.UpsertDelta(sessionID, delta); err != nil {
		return fmt.Errorf("persist parsed state: %w", err)
	}
	return nil
}

func (s *Service) Snapshot() (Snapshot, bool, error) {
	s.ingestMu.Lock()
	defer s.ingestMu.Unlock()
	snapshot, found, err := s.store.GetLatest()
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("load latest state snapshot: %w", err)
	}
	if found && snapshot.SessionID == s.sessionID {
		s.parser.describe(&snapshot)
	}
	return snapshot, found, nil
}

// ForgetCondition hides evidence that no longer belongs to a visible session.
func (s *Snapshot) ForgetCondition() {
	s.Riding, s.RidingSeenAt = nil, ""
	s.Stunned, s.StunnedSeenAt = nil, ""
	s.WindowView = nil
}

type memoryStore struct {
	mu       sync.RWMutex
	snapshot Snapshot
	found    bool
}

func newMemoryStore() *memoryStore {
	return &memoryStore{}
}

func (m *memoryStore) UpsertDelta(sessionID string, delta Delta) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.found || m.snapshot.SessionID != sessionID {
		m.snapshot = Snapshot{SessionID: sessionID, Equipment: map[string]string{}}
		m.found = true
	}

	mergeSnapshot(&m.snapshot, delta)
	if sessionID != "" {
		m.snapshot.SessionID = sessionID
	}
	return nil
}

func (m *memoryStore) GetLatest() (Snapshot, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.found {
		return Snapshot{}, false, nil
	}
	copySnapshot := m.snapshot
	if len(m.snapshot.Equipment) > 0 {
		copySnapshot.Equipment = map[string]string{}
		for k, v := range m.snapshot.Equipment {
			copySnapshot.Equipment[k] = v
		}
	}
	if len(m.snapshot.StatusTags) > 0 {
		copySnapshot.StatusTags = append([]string(nil), m.snapshot.StatusTags...)
	}
	if m.snapshot.Prompt != nil {
		prompt := *m.snapshot.Prompt
		copySnapshot.Prompt = &prompt
	}
	return copySnapshot, true, nil
}
