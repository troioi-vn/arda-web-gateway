package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
	"github.com/gorilla/websocket"
)

const browserCookie = "__Host-arda"

type browserSession struct {
	router    *Router
	sockets   int
	requests  int
	expiry    *time.Timer
	awaySince time.Time    // Zero while a tab is open.
	link      *copilotLink // At most one.
}

func (s *browserSession) manager() *gateway.Manager { return s.router.manager.(*gateway.Manager) }

type browserPool struct {
	mu       sync.Mutex
	sessions map[string]*browserSession
	links    map[keyHash]*copilotLink
	limits   publicLimits
	cfg      config.Config
	logger   *slog.Logger
}

func browserID(req *http.Request) string {
	c, err := req.Cookie(browserCookie)
	if err != nil || len(c.Value) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(c.Value); err != nil {
		return ""
	}
	return c.Value
}

// Public deployments register only the routes needed by the terminal and by a
// copilot with a key. The local manager, the keyless MCP handler, SQLite and the
// model client are never constructed here.
func newPublicRouter(cfg config.Config, logger *slog.Logger, limits publicLimits) http.Handler {
	origin, err := url.Parse(cfg.PublicOrigin)
	if err != nil || origin.Hostname() == "" || cfg.PublicOrigin != "https://"+origin.Host ||
		cfg.MUDHost == "" || cfg.MUDPort < 1 || cfg.MUDPort > 65535 || cfg.StaticDir == "" {
		panic("public mode requires an HTTPS origin, a static directory and a fixed MUD address")
	}
	pool := &browserPool{sessions: make(map[string]*browserSession), links: make(map[keyHash]*copilotLink), limits: limits, cfg: cfg, logger: logger}
	r := &Router{cfg: cfg, logger: logger}
	mux := http.NewServeMux()
	files := http.FileServer(http.Dir(cfg.StaticDir))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet && browserID(req) == "" {
			var id [32]byte
			rand.Read(id[:])
			// Lax keeps a returning player's cookie on top-level links from other sites.
			http.SetCookie(w, &http.Cookie{
				Name: browserCookie, Value: hex.EncodeToString(id[:]), Path: "/",
				HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
			})
		}
		files.ServeHTTP(w, req)
	})
	mux.Handle("GET /assets/", files)
	mux.HandleFunc("GET /api/v0/health", r.handleHealth)
	mux.HandleFunc("GET /api/v0/ws/terminal", pool.withBrowser(true, (*Router).handleTerminalWS))
	mux.HandleFunc("GET /api/v0/session/status", pool.withBrowser(false, (*Router).handleSessionStatus))
	mux.HandleFunc("POST /api/v0/session/connect", pool.withBrowser(false, (*Router).handleSessionConnect))
	mux.HandleFunc("POST /api/v0/session/disconnect", pool.withBrowser(false, (*Router).handleSessionDisconnect))
	mux.HandleFunc("POST /api/v0/commands/enqueue", pool.withBrowser(false, (*Router).handleEnqueueCommand))
	if cfg.PublicCopilot {
		mux.HandleFunc("GET /copilot", pool.serveCopilotPage)
		mux.HandleFunc("POST /api/v0/copilot/link", pool.withSession(false, pool.issue))
		mux.HandleFunc("POST /api/v0/copilot/revoke", pool.withSession(false, pool.handleRevoke))
		mux.HandleFunc("/mcp", pool.serveMCP)
	}
	return withRequestLogging(logger, r.nextRequestID, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		source := req.Header.Get("Origin")
		// Agents send no Origin. Their key does the job of the cookie check,
		// and a foreign Origin is still refused below.
		byKey := cfg.PublicCopilot && req.URL.Path == "/mcp"
		requireOrigin := req.Method == http.MethodPost && !byKey || websocket.IsWebSocketUpgrade(req)
		if req.Host != origin.Host || ((source != "" || requireOrigin) && source != cfg.PublicOrigin) {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 64<<10)
		mux.ServeHTTP(w, req)
	}))
}

func (p *browserPool) withBrowser(socket bool, serve func(*Router, http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return p.withSession(socket, func(s *browserSession, w http.ResponseWriter, req *http.Request) { serve(s.router, w, req) })
}

func (p *browserPool) withSession(socket bool, serve func(*browserSession, http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		id := browserID(req)
		if id == "" {
			writeError(p.logger, w, http.StatusForbidden, requestIDFromContext(req.Context()), "FORBIDDEN", "open the terminal first", nil)
			return
		}
		if socket && !websocket.IsWebSocketUpgrade(req) {
			http.Error(w, "websocket upgrade required", http.StatusBadRequest)
			return
		}
		s := p.acquire(id, socket)
		if s == nil {
			if socket {
				http.Error(w, "terminal capacity reached", http.StatusServiceUnavailable)
			} else {
				writeError(p.logger, w, http.StatusConflict, requestIDFromContext(req.Context()), "SESSION_NOT_CONNECTED", "terminal not open", nil)
			}
			return
		}
		defer p.release(id, s, socket)
		serve(s, w, req)
	}
}

// Only a terminal socket can start a session. Keep the pool lock out of all
// network operations, including a potentially slow dial or disconnect.
func (p *browserPool) acquire(id string, socket bool) *browserSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sessions[id]
	if !socket && (s == nil || s.sockets == 0) {
		return nil
	}
	if s == nil {
		if len(p.sessions) >= 64 {
			return nil
		}
		s = &browserSession{router: p.newSession()}
		p.sessions[id] = s
	}
	if socket {
		if s.sockets >= 8 {
			return nil
		}
		s.sockets++
	}
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	s.awaySince = time.Time{}
	s.requests++
	return s
}

func (p *browserPool) release(id string, s *browserSession, socket bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if socket {
		s.sockets--
	}
	s.requests--
	if s.requests != 0 {
		return
	}
	// Empty landing pages need no grace period or transcript.
	if s.link == nil && s.router.manager.Status().SessionID == "" {
		delete(p.sessions, id)
		return
	}
	s.awaySince = time.Now()
	p.watch(id, s)
}

func (p *browserPool) watch(id string, s *browserSession) {
	var timer *time.Timer
	timer = time.AfterFunc(time.Until(p.deadline(s, time.Now())), func() {
		p.mu.Lock()
		// Stop can race a callback already waiting for the lock.
		if s.expiry != timer {
			p.mu.Unlock()
			return
		}
		if now := time.Now(); now.Before(p.deadline(s, now)) {
			p.watch(id, s) // The copilot has called since.
			p.mu.Unlock()
			return
		}
		p.closeLink(s.link)
		delete(p.sessions, id)
		p.mu.Unlock()
		_, _, _ = s.router.manager.Disconnect()
	})
	s.expiry = timer
}

func (p *browserPool) newSession() *Router {
	r := &Router{cfg: p.cfg, logger: p.logger}
	if !p.cfg.PublicCopilot {
		r.manager = gateway.NewManager(p.cfg.QueueSendInterval, p.cfg.QueueMaxDepth, p.logger, gateway.NewMetrics(), nil, nil)
		return r
	}
	// A copilot needs parsed state. It stays in memory and goes with the session.
	states := state.NewMemoryService(p.logger)
	m := newParsingManager(p.cfg, p.logger, gateway.NewMetrics(), states, nil)
	m.Public = true
	m.SetCopilot(gateway.CopilotStatus{State: "none"})
	r.manager, r.state = m, states
	return r
}
