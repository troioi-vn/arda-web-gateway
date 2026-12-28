package httpapi

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
	"github.com/athanasius/arda-web-gateway/backend/internal/suggestions"
)

type Router struct {
	cfg         config.Config
	logger      *slog.Logger
	counter     uint64
	manager     sessionManager
	metrics     *gateway.Metrics
	state       stateSnapshotter
	suggestions suggestionProvider
}

type sessionManager interface {
	Connect(host string, port int) (gateway.Status, error)
	Disconnect() (gateway.Status, int, error)
	Status() gateway.Status
	EnqueueBrowser(expected, command string, literal bool) (gateway.Status, error)
	Subscribe() (<-chan gateway.TerminalEvent, func())
}

type stateSnapshotter interface {
	Snapshot() (state.Snapshot, bool, error)
}

type suggestionProvider interface {
	Latest() (suggestions.Suggestion, bool)
	Status() suggestions.RuntimeStatus
	CancelInFlight() bool
}

func NewRouter(cfg config.Config, logger *slog.Logger) http.Handler {
	return NewRouterWithCatalog(cfg, logger, nil)
}

func NewRouterWithCatalog(cfg config.Config, logger *slog.Logger, rules *catalog.Store) http.Handler {
	if cfg.QueueSendInterval <= 0 {
		cfg.QueueSendInterval = 500 * time.Millisecond
	}
	if cfg.QueueMaxDepth <= 0 {
		cfg.QueueMaxDepth = 20
	}
	if cfg.PublicOrigin != "" {
		return newPublicRouter(cfg, logger, defaultLimits)
	}

	metrics := gateway.NewMetrics()
	stateService := state.NewService(cfg.SQLitePath, logger)
	suggestionClient := suggestions.NewOpenRouterClient(cfg.OpenRouterBaseURL, cfg.OpenRouterModel, cfg.OpenRouterAPIKey, cfg.OpenRouterTimeout)
	suggestionService := suggestions.NewService(logger, suggestionClient, stateService, cfg.SuggestDebounce, cfg.SuggestRecentLines)
	manager := newParsingManager(cfg, logger, metrics, stateService, func(sessionID, text string) {
		if cfg.EnableSuggestions && cfg.OpenRouterAPIKey != "" {
			suggestionService.IngestTerminal(sessionID, text)
		}
	})
	manager.Catalog = rules
	r := &Router{
		cfg:         cfg,
		logger:      logger,
		metrics:     metrics,
		state:       stateService,
		suggestions: suggestionService,
		manager:     manager,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v0/health", r.handleHealth)
	mux.HandleFunc("GET /api/v0/session/status", r.handleSessionStatus)
	mux.HandleFunc("GET /api/v0/state/snapshot", r.handleStateSnapshot)
	mux.HandleFunc("GET /api/v0/suggestions/latest", r.handleSuggestionsLatest)
	mux.HandleFunc("POST /api/v0/suggestions/cancel", r.handleSuggestionsCancel)
	mux.HandleFunc("POST /api/v0/session/connect", r.handleSessionConnect)
	mux.HandleFunc("POST /api/v0/session/disconnect", r.handleSessionDisconnect)
	mux.HandleFunc("POST /api/v0/commands/enqueue", r.handleEnqueueCommand)
	mux.HandleFunc("GET /api/v0/ws/terminal", r.handleTerminalWS)
	mux.HandleFunc("GET /metrics", r.handleMetrics)
	mux.Handle("/mcp", newMCPHandler(cfg, manager, stateService, nil))
	if cfg.StaticDir != "" {
		files := http.FileServer(http.Dir(cfg.StaticDir))
		mux.Handle("GET /{$}", files)
		mux.Handle("GET /assets/", files)
	}
	return withRequestLogging(r.logger, r.nextRequestID, localOnly(mux))
}

// newParsingManager connects a manager to the state parser, which MCP needs.
func newParsingManager(cfg config.Config, logger *slog.Logger, metrics *gateway.Metrics, states *state.Service, onText func(sessionID, text string)) *gateway.Manager {
	m := gateway.NewManager(cfg.QueueSendInterval, cfg.QueueMaxDepth, logger, metrics, nil, func(sessionID string, chunk gateway.Chunk, inbox *state.Inbox) {
		if inbox != nil {
			inbox.CharacterName = cfg.CharacterName
		}
		if err := states.IngestWithCatalog(sessionID, chunk.Text, inbox, chunk.Rules); err != nil {
			logger.Warn("state ingest failed", "session_id", sessionID, "error", err.Error())
		}
		if onText != nil {
			onText(sessionID, chunk.Text)
		}
	})
	m.OnAction, m.OnAsk = states.NoteAction, states.NoteAsk
	return m
}

func (r *Router) nextRequestID() string {
	seq := atomic.AddUint64(&r.counter, 1)
	return time.Now().UTC().Format("20060102T150405.000Z07:00") + "-" + itoa(seq)
}

func (r *Router) requestID(req *http.Request) string {
	if requestID := requestIDFromContext(req.Context()); requestID != "" {
		return requestID
	}
	return r.nextRequestID()
}

type requestIDKey struct{}

func withRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

func requestIDFromContext(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDKey{}).(string)
	return requestID
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func newStatusRecorder(w http.ResponseWriter) *statusRecorder {
	return &statusRecorder{ResponseWriter: w}
}

func (r *statusRecorder) WriteHeader(statusCode int) {
	r.status = statusCode
	r.ResponseWriter.WriteHeader(statusCode)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(data)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	if r.status == 0 {
		r.status = http.StatusSwitchingProtocols
	}
	return hijacker.Hijack()
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func withRequestLogging(logger *slog.Logger, nextRequestID func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requestID := nextRequestID()
		req = req.WithContext(withRequestID(req.Context(), requestID))
		start := time.Now()
		rec := newStatusRecorder(w)
		next.ServeHTTP(rec, req)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}

		logAttrs := []any{
			"request_id", requestID,
			"method", req.Method,
			"path", req.URL.Path,
			"status", status,
			"bytes", rec.bytes,
			"elapsed_ms", time.Since(start).Milliseconds(),
		}
		if status >= http.StatusBadRequest {
			logger.Info("http request completed", logAttrs...)
			return
		}
		logger.Debug("http request completed", logAttrs...)
	})
}

func itoa(v uint64) string {
	return strconv.FormatUint(v, 10)
}

// Keep browser requests on the same origin, including WebSocket upgrades.
// Host validation also covers requests without an Origin header.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		host := (&url.URL{Host: req.Host}).Hostname()
		if host != "localhost" && !net.ParseIP(host).IsLoopback() {
			http.Error(w, "local requests only", http.StatusForbidden)
			return
		}
		if origin := req.Header.Get("Origin"); origin != "" && origin != "http://"+req.Host {
			http.Error(w, "cross-origin request denied", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		req.Body = http.MaxBytesReader(w, req.Body, 64<<10)
		next.ServeHTTP(w, req)
	})
}
