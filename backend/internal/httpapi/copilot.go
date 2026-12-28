package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// copilotPage is the same for everybody and holds no secret.
//
//go:embed copilot.md
var copilotPage string

const (
	keyBytes     = 32
	maxLinkCalls = 8 // Long reads and a send at once. More is a runaway client.
)

// publicLimits says how long things live without the player.
type publicLimits struct {
	grace   time.Duration // After the last tab closes.
	copilot time.Duration // The same, at most, while the copilot keeps calling.
	link    time.Duration // From the button to the end, however busy the link is.
	redial  time.Duration // Between two connections opened by one copilot.
}

var defaultLimits = publicLimits{grace: 90 * time.Second, copilot: 10 * time.Minute, link: 2 * time.Hour, redial: 5 * time.Second}

type keyHash [sha256.Size]byte

// copilotLink opens one browser session to one agent. The fields below
// handler are under browserPool.mu.
type copilotLink struct {
	session *browserSession
	seat    *gateway.Seat
	expires time.Time
	handler http.Handler

	hash     keyHash // The key itself is never kept.
	timer    *time.Timer
	used     bool
	calls    int
	lastSeen time.Time
}

type copilotLinkPayload struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}

// playerAway tells the copilot that nobody is watching the terminal.
type playerAway struct {
	ClosesInSeconds int `json:"closes_in_seconds" jsonschema:"The gateway then closes the game connection. Sooner if you stop calling."`
}

// issue replaces the session's link. Pool state and the state shown in the tabs
// change together, so p.mu is held while the manager is told. The manager never
// calls back into the pool.
func (p *browserPool) issue(s *browserSession, w http.ResponseWriter, req *http.Request) {
	var raw [keyBytes]byte
	rand.Read(raw[:])
	key := base64.RawURLEncoding.EncodeToString(raw[:])
	link := &copilotLink{session: s, seat: gateway.NewSeat(), hash: sha256.Sum256([]byte(key)), expires: time.Now().Add(p.limits.link)}
	link.handler = newMCPHandler(p.cfg, s.router.manager.(*gateway.Manager), s.router.state,
		&remoteAgent{seat: link.seat, redial: p.limits.redial, away: func() *playerAway { return p.away(s) }})

	p.mu.Lock()
	p.closeLink(s.link)
	s.link = link
	p.links[link.hash] = link
	link.timer = time.AfterFunc(p.limits.link, func() { p.revoke(s, link) })
	s.manager().SetCopilot(gateway.CopilotStatus{State: "waiting", Until: link.expires})
	p.mu.Unlock()

	requestID := requestIDFromContext(req.Context())
	p.logger.Info("copilot link issued", "request_id", requestID)
	writeSuccess(p.logger, w, http.StatusOK, requestID, copilotLinkPayload{
		URL: p.cfg.PublicOrigin + "/copilot#" + key, ExpiresAt: link.expires.UTC().Format(time.RFC3339),
	})
}

func (p *browserPool) handleRevoke(s *browserSession, w http.ResponseWriter, req *http.Request) {
	revoked := p.revoke(s, nil)
	requestID := requestIDFromContext(req.Context())
	p.logger.Info("copilot link revoked", "request_id", requestID, "active", revoked)
	writeSuccess(p.logger, w, http.StatusOK, requestID, map[string]bool{"revoked": revoked})
}

// revoke ends the session's link. An expiry timer names its own link, since a
// newer one may have taken the place already.
func (p *browserPool) revoke(s *browserSession, only *copilotLink) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.link == nil || only != nil && s.link != only {
		return false
	}
	p.closeLink(s.link)
	return true
}

func (p *browserPool) closeLink(link *copilotLink) {
	if link == nil {
		return
	}
	link.timer.Stop()
	delete(p.links, link.hash)
	link.session.link = nil
	m := link.session.manager()
	m.Revoke(link.seat)
	m.SetCopilot(gateway.CopilotStatus{State: "none"})
}

func (p *browserPool) away(s *browserSession) *playerAway {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.awaySince.IsZero() {
		return nil
	}
	return &playerAway{ClosesInSeconds: max(0, int(time.Until(s.awaySince.Add(p.limits.copilot)).Seconds()))}
}

// deadline says when a session without tabs ends. A copilot that keeps calling
// can hold it for longer, but only up to a limit that its calls do not move.
func (p *browserPool) deadline(s *browserSession, now time.Time) time.Time {
	end := s.awaySince.Add(p.limits.grace)
	if l := s.link; l != nil && l.used {
		seen := l.lastSeen
		if l.calls > 0 {
			seen = now
		}
		held, limit := seen.Add(p.limits.grace), s.awaySince.Add(p.limits.copilot)
		if held.After(limit) {
			held = limit
		}
		if held.After(end) {
			end = held
		}
	}
	return end
}

const deadLink = "This copilot link does not work: it is wrong, expired, replaced or revoked. Do not retry. Ask the player to press «Копайлот» in the terminal and send you the new message."

// serveMCP never looks at the browser cookie, so another site cannot borrow it.
// Unknown, expired and revoked keys get the same answer.
func (p *browserPool) serveMCP(w http.ResponseWriter, req *http.Request) {
	scheme, key, _ := strings.Cut(req.Header.Get("Authorization"), " ")
	if key = strings.TrimSpace(key); !strings.EqualFold(scheme, "Bearer") || len(key) != base64.RawURLEncoding.EncodedLen(keyBytes) {
		key = ""
	}
	link, busy := p.enter(sha256.Sum256([]byte(key)))
	if link == nil {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, deadLink, http.StatusUnauthorized)
		return
	}
	if busy {
		http.Error(w, "too many calls at once, wait for one to finish", http.StatusTooManyRequests)
		return
	}
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		link.calls--
		link.lastSeen = time.Now()
	}()
	link.handler.ServeHTTP(w, req)
}

// The map is keyed by a hash of the key, so lookup time tells nothing about it.
func (p *browserPool) enter(hash keyHash) (link *copilotLink, busy bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	link = p.links[hash]
	now := time.Now()
	if link == nil || !now.Before(link.expires) {
		return nil, false
	}
	if link.calls >= maxLinkCalls {
		return link, true
	}
	link.calls++
	link.lastSeen = now
	if !link.used {
		link.used = true
		link.session.manager().SetCopilot(gateway.CopilotStatus{State: "connected", Until: link.expires})
	}
	return link, false
}

func (p *browserPool) serveCopilotPage(w http.ResponseWriter, _ *http.Request) {
	// Plain text, so a browser shows it instead of downloading.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(strings.ReplaceAll(copilotPage, "{{ORIGIN}}", p.cfg.PublicOrigin)))
}

// remoteAgent is what the MCP handler knows about a copilot. It is nil in local mode.
type remoteAgent struct {
	seat *gateway.Seat
	away func() *playerAway

	mu     sync.Mutex // Guards dialed and serializes dials.
	dialed time.Time
	redial time.Duration
}

// forAgent ends a call when its seat is revoked and withholds the result.
func forAgent[In any](a *remoteAgent, serve mcp.ToolHandlerFor[In, readResult]) mcp.ToolHandlerFor[In, readResult] {
	if a == nil {
		return serve
	}
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, readResult, error) {
		ctx, stop := a.seat.Bind(ctx)
		defer stop()
		res, out, err := serve(ctx, req, in)
		if a.seat.Revoked() {
			return nil, readResult{}, gateway.ErrSeatRevoked
		}
		out.PlayerAway = a.away()
		return res, out, err
	}
}
