package httpapi

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/gorilla/websocket"
)

func TestPublicBrowserIsolation(t *testing.T) {
	t.Parallel()
	mud, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer mud.Close()
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/index.html", []byte("terminal"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "https://" + server.Listener.Addr().String()
	cfg := config.Config{PublicOrigin: origin, StaticDir: dir, MUDHost: "127.0.0.1", MUDPort: mud.Addr().(*net.TCPAddr).Port, QueueSendInterval: time.Millisecond, QueueMaxDepth: 20}
	server.Config.Handler = newPublicRouter(cfg, slog.Default(), publicLimits{grace: 300 * time.Millisecond})
	server.StartTLS()
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	cookie := func() string {
		t.Helper()
		res, err := client.Get(origin + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		cookies := res.Cookies()
		if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Path != "/" || cookies[0].SameSite != http.SameSiteLaxMode || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("missing protected cookie or cache policy")
		}
		return cookies[0].Name + "=" + cookies[0].Value
	}
	a, b := cookie(), cookie()
	if a == b {
		t.Fatal("duplicate browser identity")
	}
	post := func(id, path, body string, want int) {
		t.Helper()
		req, _ := http.NewRequest("POST", origin+"/api/v0/"+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Cookie", id)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: got %d, want %d", path, res.StatusCode, want)
		}
	}
	open := func(id string) *websocket.Conn {
		t.Helper()
		d := websocket.Dialer{TLSClientConfig: client.Transport.(*http.Transport).TLSClientConfig, HandshakeTimeout: 3 * time.Second}
		ws, _, err := d.Dial("wss"+origin[5:]+"/api/v0/ws/terminal", http.Header{"Origin": {origin}, "Cookie": {id}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.Close() })
		return ws
	}
	next := func(ws *websocket.Conn, event string) terminalEvent {
		t.Helper()
		ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			var e terminalEvent
			if err := ws.ReadJSON(&e); err != nil {
				t.Fatal(err)
			}
			if e.Event == event {
				return e
			}
		}
	}
	connect := func(id string, ws *websocket.Conn) (net.Conn, string) {
		t.Helper()
		post(id, "session/connect", "{}", 200)
		mud.SetDeadline(time.Now().Add(3 * time.Second))
		c, err := mud.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(3 * time.Second))
		return c, next(ws, "session.connected").SessionID
	}
	post(a, "session/connect", "{}", 409)
	wa, wb := open(a), open(b)
	if next(wa, "session.status").Connected || next(wb, "session.status").Connected {
		t.Fatal("unexpected auto-connect")
	}
	post(a, "session/connect", `{"host":"localhost","port":1234}`, 400)
	ca, sa := connect(a, wa)
	cb, sb := connect(b, wb)
	if sa == sb || sa == "" || sb == "" {
		t.Fatal("expected unique MUD sessions")
	}
	io.WriteString(ca, "first")
	if next(wa, "terminal.output").Text != "first" {
		t.Fatal("missing first reply")
	}
	io.WriteString(cb, "second")
	if next(wb, "terminal.output").Text != "second" {
		t.Fatal("cross-browser output")
	}
	line := fmt.Sprintf(`{"session_id":%q,"command":"look"}`, sa)
	post(b, "commands/enqueue", line, 409)
	post(a, "commands/enqueue", line, 200)
	if got, err := bufio.NewReader(ca).ReadString('\n'); err != nil || got != "look\n" {
		t.Fatalf("upstream got %q, %v", got, err)
	}
	wa.Close()
	wa = open(a)
	if e := next(wa, "session.status"); e.SessionID != sa || e.Text != "first" {
		t.Fatalf("refresh: %+v", e)
	}
	tab := open(b)
	if e := next(tab, "session.status"); e.SessionID != sb || e.Text != "second" {
		t.Fatalf("second tab: %+v", e)
	}
	wb.Close()
	wa.Close()
	if _, err := ca.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("last tab did not release MUD: %v", err)
	}
	if next(open(a), "session.status").Text != "" {
		t.Fatal("expired transcript restored")
	}
	io.WriteString(cb, "still here")
	if next(tab, "terminal.output").Text != "still here" {
		t.Fatal("lost remaining tab")
	}
	post(b, "session/disconnect", "{}", 200)
	if _, err := cb.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected disconnect: %v", err)
	}
}

func TestPublicRouteBoundaries(t *testing.T) {
	t.Parallel()
	const origin = "https://example.org"
	h := NewRouter(config.Config{PublicOrigin: origin, StaticDir: t.TempDir(), MUDHost: "127.0.0.1", MUDPort: 7000}, slog.Default())
	for _, tc := range []struct {
		method, path, source string
		want                 int
	}{
		{"GET", "/api/v0/health", "", 200},
		{"GET", "/api/v0/health", "https://other.example", 403},
		{"GET", "/mcp", "", 404},
		{"POST", "/mcp", origin, 404},
		{"GET", "/copilot", "", 404},
		{"POST", "/api/v0/copilot/link", origin, 404},
		{"POST", "/api/v0/copilot/revoke", origin, 404},
		{"GET", "/metrics", "", 404},
		{"GET", "/api/v0/state/snapshot", "", 404},
		{"GET", "/api/v0/suggestions/latest", "", 404},
		{"GET", "/api/v0/ws/terminal", "", 403},
		{"GET", "/api/v0/ws/terminal", origin, 403},
		{"POST", "/api/v0/session/connect", "", 403},
		{"POST", "/api/v0/session/connect", "https://other.example", 403},
		{"POST", "/api/v0/session/connect", origin, 403},
	} {
		req := httptest.NewRequest(tc.method, origin+tc.path, nil)
		req.Header.Set("Origin", tc.source)
		if tc.path == "/api/v0/ws/terminal" {
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%+v: got %d", tc, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "https://other.example/api/v0/health", nil))
	if rec.Code != 403 {
		t.Fatal("foreign host accepted")
	}
}
