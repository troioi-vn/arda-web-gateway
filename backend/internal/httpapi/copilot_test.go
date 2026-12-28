package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/gorilla/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/encoding/charmap"
)

// The public name differs from the loopback address we listen on, as behind NGINX.
const publicOrigin = "https://arda.example"

const copilotPrompt = "<25/30зд 100/100ма 99/117дв 619оп> "

type publicSite struct {
	t      *testing.T
	mud    *net.TCPListener
	server *httptest.Server
	log    *safeBuffer
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func newPublicSite(t *testing.T, limits publicLimits, pace time.Duration) *publicSite {
	t.Helper()
	mud, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mud.Close() })
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/index.html", []byte("terminal"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &publicSite{t: t, mud: mud, log: &safeBuffer{}}
	cfg := config.Config{PublicOrigin: publicOrigin, PublicCopilot: true, StaticDir: dir, MUDHost: "127.0.0.1",
		MUDPort: mud.Addr().(*net.TCPAddr).Port, QueueSendInterval: pace, QueueMaxDepth: 20}
	s.server = httptest.NewServer(newPublicRouter(cfg, slog.New(slog.NewJSONHandler(s.log, &slog.HandlerOptions{Level: slog.LevelDebug})), limits))
	t.Cleanup(s.server.Close)
	return s
}

func (s *publicSite) do(method, path, body string, header map[string]string) (int, []byte) {
	s.t.Helper()
	req, _ := http.NewRequest(method, s.server.URL+path, strings.NewReader(body))
	req.Host = strings.TrimPrefix(publicOrigin, "https://")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

// visitor is one browser profile with a tab, a game and maybe a copilot.
type visitor struct {
	*publicSite
	cookie string
	tab    *websocket.Conn
	game   net.Conn
	lines  *bufio.Reader
	key    string
	id     string
}

func (s *publicSite) visit() *visitor {
	s.t.Helper()
	req, _ := http.NewRequest("GET", s.server.URL+"/", nil)
	req.Host = strings.TrimPrefix(publicOrigin, "https://")
	res, err := http.DefaultClient.Do(req)
	if err != nil || len(res.Cookies()) != 1 {
		s.t.Fatalf("no cookie: %v", err)
	}
	res.Body.Close()
	v := &visitor{publicSite: s, cookie: res.Cookies()[0].Name + "=" + res.Cookies()[0].Value}
	v.open()
	return v
}

func (v *visitor) open() {
	v.t.Helper()
	host := strings.TrimPrefix(publicOrigin, "https://")
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(v.server.URL, "http")+"/api/v0/ws/terminal",
		http.Header{"Origin": {publicOrigin}, "Cookie": {v.cookie}, "Host": {host}})
	if err != nil {
		v.t.Fatal(err)
	}
	v.t.Cleanup(func() { ws.Close() })
	v.tab = ws
}

func (v *visitor) next(match func(terminalEvent) bool) terminalEvent {
	v.t.Helper()
	v.tab.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var e terminalEvent
		if err := v.tab.ReadJSON(&e); err != nil {
			v.t.Fatal(err)
		}
		if match(e) {
			return e
		}
	}
}

func (v *visitor) post(path, body string) (int, []byte) {
	v.t.Helper()
	return v.do("POST", "/api/v0/"+path, body, map[string]string{"Origin": publicOrigin, "Cookie": v.cookie})
}

func (v *visitor) play() {
	v.t.Helper()
	if code, body := v.post("session/connect", "{}"); code != 200 {
		v.t.Fatalf("connect: %d %s", code, body)
	}
	v.mud.SetDeadline(time.Now().Add(3 * time.Second))
	c, err := v.mud.Accept()
	if err != nil {
		v.t.Fatal(err)
	}
	v.t.Cleanup(func() { c.Close() })
	v.game, v.lines = c, bufio.NewReader(c)
	v.id = v.next(func(e terminalEvent) bool { return e.Event == "session.connected" }).SessionID
}

func (v *visitor) says(text string) {
	v.t.Helper()
	raw, err := charmap.Windows1251.NewEncoder().String(text)
	if err != nil {
		v.t.Fatal(err)
	}
	if _, err := io.WriteString(v.game, raw); err != nil {
		v.t.Fatal(err)
	}
}

// heard returns the next line the game received, or "" if none came in time.
func (v *visitor) heard(wait time.Duration) string {
	v.t.Helper()
	v.game.SetReadDeadline(time.Now().Add(wait))
	line, err := v.lines.ReadString('\n')
	if err != nil {
		return ""
	}
	text, _ := charmap.Windows1251.NewDecoder().String(strings.TrimSpace(line))
	return text
}

func (v *visitor) link() string {
	v.t.Helper()
	code, body := v.post("copilot/link", "")
	var reply struct{ Data copilotLinkPayload }
	if err := json.Unmarshal(body, &reply); err != nil || code != 200 {
		v.t.Fatalf("link: %d %s", code, body)
	}
	page, key, ok := strings.Cut(reply.Data.URL, "#")
	if !ok || page != publicOrigin+"/copilot" || len(key) != 43 {
		v.t.Fatalf("unexpected link %q", reply.Data.URL)
	}
	v.key = key
	return key
}

func (s *publicSite) mcp(key, method string, params any) (int, []byte) {
	s.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	return s.do("POST", "/mcp", string(body), map[string]string{
		"Authorization": "Bearer " + key, "Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
}

func (s *publicSite) tool(key, name string, in args) (out readResult, failure string) {
	s.t.Helper()
	code, body := s.mcp(key, "tools/call", args{"name": "arda_" + name, "arguments": in})
	if code != 200 {
		return out, string(body)
	}
	var reply struct {
		Error  *struct{ Message string }
		Result struct {
			IsError           bool
			Content           []struct{ Text string }
			StructuredContent json.RawMessage
		}
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		s.t.Fatalf("%v in %s", err, body)
	}
	if reply.Error != nil {
		return out, reply.Error.Message
	}
	if reply.Result.IsError {
		return out, reply.Result.Content[0].Text
	}
	if err := json.Unmarshal(reply.Result.StructuredContent, &out); err != nil {
		s.t.Fatal(err)
	}
	return out, ""
}

func (v *visitor) read(in args) readResult {
	v.t.Helper()
	out, failure := v.tool(v.key, "read", in)
	if failure != "" {
		v.t.Fatal(failure)
	}
	return out
}

func calm() publicLimits {
	return publicLimits{grace: time.Minute, copilot: time.Minute, link: time.Minute}
}

// Two players, each with a copilot, at the same time.
func TestCopilotsStayInTheirOwnSessions(t *testing.T) {
	t.Parallel()
	s := newPublicSite(t, calm(), time.Millisecond)
	a, b := s.visit(), s.visit()
	a.play()
	b.play()
	if a.link() == b.link() {
		t.Fatal("two players got one key")
	}
	a.says("Первая комната.\nВыходы: север.\n" + copilotPrompt)
	b.says("Вторая комната.\nВыходы: юг.\n" + copilotPrompt)
	var wg sync.WaitGroup
	for _, v := range []*visitor{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, failure := v.tool(v.key, "read", args{"wait_ms": 2000, "min_prompts": 1})
			own, foreign := "Первая", "Вторая"
			if v == b {
				own, foreign = foreign, own
			}
			if failure != "" || out.SessionID != v.id || !strings.Contains(out.Text, own) || strings.Contains(out.Text, foreign) || !strings.HasPrefix(out.State.Room.Title, own) {
				t.Errorf("mixed sessions: %q %+v", failure, out)
			}
		}()
	}
	wg.Wait()

	// Knowing the other session ID does not help.
	if _, failure := s.tool(a.key, "send", args{"session_id": b.id, "command": "юг"}); !strings.Contains(failure, "not connected") {
		t.Fatalf("foreign session: %q", failure)
	}
	if _, failure := s.tool(a.key, "send", args{"session_id": a.id, "command": "север"}); failure != "" {
		t.Fatal(failure)
	}
	if got := a.heard(2 * time.Second); got != "север" {
		t.Fatalf("own game got %q", got)
	}
	if got := b.heard(100 * time.Millisecond); got != "" {
		t.Fatalf("foreign game got %q", got)
	}
	// The player sees what the copilot does.
	a.next(func(e terminalEvent) bool { return e.Event == "queue.accepted" && e.Text == "MCP › север" })

	// Taking one key back leaves the other copilot alone.
	if code, _ := a.post("copilot/revoke", ""); code != 200 {
		t.Fatal(code)
	}
	if code, _ := s.mcp(a.key, "tools/list", args{}); code != 401 {
		t.Fatalf("revoked key: %d", code)
	}
	if !b.read(args{}).Connected {
		t.Fatal("the other copilot lost its game")
	}
}

func TestCopilotKeys(t *testing.T) {
	t.Parallel()
	limits := calm()
	limits.link = 700 * time.Millisecond
	s := newPublicSite(t, limits, time.Millisecond)
	v := s.visit()
	old := v.link() // Works before the game is connected.
	if v.read(args{}).Connected {
		t.Fatal("connected by itself")
	}
	if e := v.next(func(e terminalEvent) bool { return e.Copilot == "connected" }); e.CopilotUntil == "" {
		t.Fatal("no expiry for the player")
	}
	key := v.link()
	for name, k := range map[string]string{"none": "", "short": "abc", "guess": strings.Repeat("A", 43), "replaced": old} {
		if code, body := s.mcp(k, "tools/list", args{}); code != 401 || strings.TrimSpace(string(body)) != deadLink {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	// The key works only as a bearer token, never in an address.
	for _, path := range []string{"/mcp?key=" + key, "/copilot/" + key, "/mcp/" + key} {
		if code, _ := s.do("POST", path, "{}", map[string]string{"Origin": publicOrigin}); code < 400 {
			t.Errorf("%s: %d", path[:9], code)
		}
	}
	if code, _ := s.mcp(key, "tools/list", args{}); code != 200 {
		t.Fatalf("current key: %d", code)
	}
	if code, _ := s.do("POST", "/mcp", "{}", map[string]string{"Authorization": "Bearer " + key, "Origin": "https://other.example"}); code != 403 {
		t.Fatal("a foreign site got in")
	}
	v.next(func(e terminalEvent) bool { return e.Copilot == "none" && e.CopilotUntil == "" })
	v.next(func(e terminalEvent) bool { return e.Copilot == "connected" })
	v.next(func(e terminalEvent) bool { return e.Copilot == "none" }) // Expired.
	if code, body := s.mcp(key, "tools/list", args{}); code != 401 || strings.TrimSpace(string(body)) != deadLink {
		t.Fatalf("expired: %d", code)
	}
}

func TestCopilotLinkNeedsThePlayer(t *testing.T) {
	t.Parallel()
	s := newPublicSite(t, calm(), time.Millisecond)
	v := s.visit()
	for name, header := range map[string]map[string]string{
		"no cookie":      {"Origin": publicOrigin},
		"no origin":      {"Cookie": v.cookie},
		"foreign origin": {"Cookie": v.cookie, "Origin": "https://other.example"},
	} {
		for _, path := range []string{"/api/v0/copilot/link", "/api/v0/copilot/revoke"} {
			if code, _ := s.do("POST", path, "", header); code != 403 {
				t.Errorf("%s %s: %d", name, path, code)
			}
		}
	}
	stranger := "__Host-arda=" + strings.Repeat("a", 64)
	if code, _ := s.do("POST", "/api/v0/copilot/link", "", map[string]string{"Cookie": stranger, "Origin": publicOrigin}); code != 409 {
		t.Fatal("a link without a terminal")
	}
}

func TestCopilotToolsAndPage(t *testing.T) {
	t.Parallel()
	s := newPublicSite(t, calm(), time.Millisecond)
	v := s.visit()
	v.link()
	code, body := s.mcp(v.key, "initialize", args{"protocolVersion": "2025-06-18", "capabilities": args{}, "clientInfo": args{"name": "t", "version": "1"}})
	if code != 200 || !strings.Contains(string(body), "copilot in the player's own game session") {
		t.Fatalf("initialize: %d %s", code, body)
	}
	_, body = s.mcp(v.key, "tools/list", args{})
	for tool, want := range map[string]bool{"arda_read": true, "arda_send": true, "arda_ack": true, "arda_connect": false, "arda_disconnect": false} {
		if strings.Contains(string(body), `"name":"`+tool+`"`) != want {
			t.Errorf("%s: want %v", tool, want)
		}
	}
	code, page := s.do("GET", "/copilot", "", nil)
	if code != 200 || !strings.Contains(string(page), publicOrigin+"/mcp") || strings.Contains(string(page), "{{") {
		t.Fatalf("page: %d", code)
	}
	if strings.Contains(s.log.String(), v.key) {
		t.Fatal("the key is in the log")
	}
}

type keyedTransport string

func (k keyedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Host = strings.TrimPrefix(publicOrigin, "https://")
	req.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(req)
}

// An ordinary MCP client needs nothing but the address and the header.
func TestCopilotWithRealClient(t *testing.T) {
	t.Parallel()
	s := newPublicSite(t, calm(), time.Millisecond)
	v := s.visit()
	v.play()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: s.server.URL + "/mcp", HTTPClient: &http.Client{Transport: keyedTransport(v.link())}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatalf("%v %+v", err, tools)
	}
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "arda_send", Arguments: args{"session_id": v.id, "command": "смотреть"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	if got := v.heard(2 * time.Second); got != "смотреть" {
		t.Fatalf("got %q", got)
	}
}

// The password goes from the browser to the game and nowhere else.
func TestCopilotNeverSeesPrivateInput(t *testing.T) {
	t.Parallel()
	s := newPublicSite(t, calm(), time.Millisecond)
	v := s.visit()
	v.play()
	v.link()
	const secret = "тайна42"
	v.says("Введите ваше имя: ")
	v.game.Write([]byte{255, 251, 1}) // IAC WILL ECHO
	v.says("Пароль: ")
	v.next(func(e terminalEvent) bool { return e.PrivateInput })
	if _, failure := v.tool(v.key, "send", args{"session_id": v.id, "command": "смотреть"}); !strings.Contains(failure, "private input") {
		t.Fatalf("a command during a password prompt: %q", failure)
	}
	line, _ := json.Marshal(args{"session_id": v.id, "command": secret, "literal": true})
	if code, _ := v.post("commands/enqueue", string(line)); code != 200 {
		t.Fatal(code)
	}
	if got := v.heard(2 * time.Second); got != secret {
		t.Fatalf("game got %q", got)
	}
	v.says("Неверно: " + secret + "\nПароль: ") // A careless game must not leak it either.
	time.Sleep(50 * time.Millisecond)
	if out := v.read(args{}); !out.PrivateInput || strings.Contains(out.Text, secret) || strings.Contains(out.Text, "Пароль") {
		t.Fatalf("private text reached the copilot: %q", out.Text)
	}
	v.game.Write([]byte{255, 252, 1}) // IAC WONT ECHO
	v.says("\nДвор.\nВыходы: юг.\n" + copilotPrompt)
	out := v.read(args{"wait_ms": 2000, "min_prompts": 1})
	data, _ := json.Marshal(out)
	if strings.Contains(string(data), secret) || strings.Contains(s.log.String(), secret) {
		t.Fatal("the password stayed in the state or the log")
	}
}

// Revoking stops what the copilot has already started.
func TestRevokeStopsQueuedLinesAndReads(t *testing.T) {
	t.Parallel()
	for name, paced := range map[string]bool{"queued": false, "paced": true} {
		t.Run(name, func(t *testing.T) {
			s := newPublicSite(t, calm(), 150*time.Millisecond)
			v := s.visit()
			v.play()
			v.link()
			v.says(copilotPrompt)
			v.read(args{"wait_ms": 2000, "min_prompts": 1})
			in := args{"session_id": v.id, "commands": []string{"очки", "умения", "эффекты", "инвентарь"}, "wait_ms": 20000}
			if paced {
				in["stop_on"] = args{"fight_starts": true}
			}
			done := make(chan string, 1)
			go func() {
				_, failure := v.tool(v.key, "send", in)
				done <- failure
			}()
			if got := v.heard(2 * time.Second); got != "очки" {
				t.Fatalf("got %q", got)
			}
			own, _ := json.Marshal(args{"session_id": v.id, "command": "время"})
			if code, _ := v.post("commands/enqueue", string(own)); code != 200 {
				t.Fatal(code)
			}
			if code, _ := v.post("copilot/revoke", ""); code != 200 {
				t.Fatal(code)
			}
			select {
			case failure := <-done:
				if !strings.Contains(failure, "revoked") {
					t.Fatalf("got %q", failure)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the call outlived its key")
			}
			// The player's own line keeps its place. Nothing else leaves.
			if got := v.heard(time.Second); got != "время" {
				t.Fatalf("got %q", got)
			}
			if got := v.heard(500 * time.Millisecond); got != "" {
				t.Fatalf("a revoked line left: %q", got)
			}
		})
	}
}

// A copilot holds the session without tabs, but not for ever.
func TestSessionWithoutTheLastTab(t *testing.T) {
	t.Parallel()
	limits := publicLimits{grace: 300 * time.Millisecond, copilot: 1200 * time.Millisecond, link: time.Minute}
	closed := func(v *visitor, wait time.Duration) bool {
		v.game.SetReadDeadline(time.Now().Add(wait))
		_, err := v.lines.ReadByte()
		return err == io.EOF
	}
	start := func(t *testing.T) *visitor {
		v := newPublicSite(t, limits, time.Millisecond).visit()
		v.play()
		v.link()
		return v
	}
	t.Run("unused link", func(t *testing.T) {
		v := start(t)
		v.tab.Close()
		if !closed(v, 900*time.Millisecond) {
			t.Fatal("an unused link kept the session")
		}
	})
	t.Run("silent copilot", func(t *testing.T) {
		v := start(t)
		if v.read(args{}).PlayerAway != nil {
			t.Fatal("the player is here")
		}
		v.tab.Close()
		if !closed(v, 900*time.Millisecond) {
			t.Fatal("a silent copilot kept the session")
		}
	})
	t.Run("busy copilot", func(t *testing.T) {
		v := start(t)
		v.read(args{})
		v.tab.Close()
		left := time.Now()
		var away bool
		for {
			out, failure := v.tool(v.key, "read", args{"wait_ms": 100, "after": 1000})
			if failure != "" {
				break
			}
			away = away || out.PlayerAway != nil
			if time.Since(left) > 3*time.Second {
				t.Fatal("no limit")
			}
		}
		if held := time.Since(left); !away || held < 900*time.Millisecond || !closed(v, time.Second) {
			t.Fatalf("away %v, held %v", away, held)
		}
	})
	t.Run("player returns", func(t *testing.T) {
		v := start(t)
		v.read(args{})
		v.tab.Close()
		time.Sleep(100 * time.Millisecond)
		v.open()
		time.Sleep(time.Second)
		if out := v.read(args{}); !out.Connected || out.PlayerAway != nil {
			t.Fatalf("%+v", out)
		}
	})
}

func TestCopilotCallLimit(t *testing.T) {
	t.Parallel()
	s := newPublicSite(t, calm(), time.Millisecond)
	v := s.visit()
	v.play()
	v.link()
	var wg sync.WaitGroup
	for range maxLinkCalls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v.tool(v.key, "read", args{"until": args{"fight_starts": true}, "wait_ms": 1500})
		}()
	}
	time.Sleep(500 * time.Millisecond)
	if code, _ := s.mcp(v.key, "tools/list", args{}); code != 429 {
		t.Errorf("got %d", code)
	}
	wg.Wait()
	if code, _ := s.mcp(v.key, "tools/list", args{}); code != 200 {
		t.Errorf("after: %d", code)
	}
}
