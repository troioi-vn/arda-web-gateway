package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPAndBrowserShareSession(t *testing.T) {
	upstream := newFakeUpstream(t)
	defer upstream.Close()
	upstream.SetResponse("осмотреться", "\x1b[32mТихая поляна\x1b[0m\n\r(10/20 3/4 5/6 100 |)")
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/index.html", []byte("Arda"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{StaticDir: dir, MUDHost: "127.0.0.1", MUDPort: upstream.Port(), QueueSendInterval: 10 * time.Millisecond}
	server := httptest.NewServer(NewRouter(cfg, slog.Default()))
	defer server.Close()
	resp, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "Arda" {
		t.Fatalf("index: %q %v", body, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "arda-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 5 {
		t.Fatalf("tools: %v %v", list, err)
	}
	call := func(name string, args map[string]any, wantError bool) readResult {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "arda_" + name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError != wantError {
			t.Fatalf("%s: %v", name, res.Content)
		}
		var result readResult
		data, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	ws := dialWebSocket(t, server.URL, "/api/v0/ws/terminal")
	defer ws.Close()
	_ = readEvent(t, ws)
	connected := call("connect", map[string]any{}, false)
	id := connected.SessionID
	if !connected.Connected || id == "" {
		t.Fatalf("connect: %+v", connected)
	}
	if got := readUntilEvent(t, ws, "session.connected", time.Second); got.SessionID != id {
		t.Fatal("session mismatch")
	}
	out := call("read", map[string]any{}, false)
	for _, cmd := range []string{"look\nquit", "x\r", "🙂", strings.Repeat("x", 513)} {
		call("send", map[string]any{"session_id": id, "command": cmd}, true)
	}
	call("send", map[string]any{"session_id": id, "command": "осмотреться"}, false)
	if got := upstream.WaitCommand(t, time.Second); got != "осмотреться" {
		t.Fatalf("command: %q", got)
	}
	if event := readUntilEvent(t, ws, "terminal.output", time.Second); !strings.Contains(event.Text, "Тихая поляна") {
		t.Fatal(event)
	}
	seen := call("read", map[string]any{"after": out.Cursor, "wait_ms": 500}, false)
	if seen.State == nil || seen.State.Location != "Тихая поляна" || seen.State.Prompt == nil || seen.State.Prompt.HPCurrent != 10 || strings.Contains(seen.Text, "\x1b") || seen.Cursor <= out.Cursor {
		t.Fatalf("read: %+v", seen)
	}
	if got := call("read", map[string]any{"after": seen.Cursor, "wait_ms": 5}, false); got.Text != "" {
		t.Fatal("duplicate output")
	}
	second := dialWebSocket(t, server.URL, "/api/v0/ws/terminal")
	defer second.Close()
	if e := readEvent(t, second); e.Event != "session.status" || !strings.Contains(e.Text, "Тихая поляна") {
		t.Fatalf("missed history: %+v", e)
	}

	if status := postJSON(t, server.URL+"/api/v0/commands/enqueue", map[string]any{"command": "browser-only"}); status != 200 {
		t.Fatal(status)
	}
	if got := upstream.WaitCommand(t, time.Second); got != "browser-only" {
		t.Fatal(got)
	}
	if e := readUntilEvent(t, ws, "queue.accepted", time.Second); strings.Contains(e.Text, "browser-only") {
		t.Fatal("input leaked to websocket")
	}
	if got := call("read", map[string]any{"after": seen.Cursor, "wait_ms": 1500}, false); !strings.Contains(got.Text, "землю") || strings.Contains(got.Text, "browser-only") {
		t.Fatalf("read: %+v", got)
	}
	t.Run("browser route", func(t *testing.T) {
		if status := postJSON(t, server.URL+"/api/v0/commands/enqueue", map[string]any{"session_id": id, "command": "с с с"}); status != 200 {
			t.Fatalf("route status: %d", status)
		}
		for range 3 {
			if got := upstream.WaitCommand(t, time.Second); got != "с" {
				t.Fatalf("step: %q", got)
			}
		}
	})
	t.Run("batch with localized prompts", func(t *testing.T) {
		for _, args := range []map[string]any{
			{"session_id": id, "commands": []string{}},
			{"session_id": id, "command": "с", "commands": []string{"в"}},
			{"session_id": id, "commands": []string{"с", "x\ny"}},
			{"session_id": id, "command": "с", "wait_ms": 30001},
		} {
			call("send", args, true)
		}
		upstream.SetResponse("с", "Улица.\nВыходы: север.\n<20/30зд 10/20ма 98/100дв 77оп> ")
		upstream.SetResponse("в", "Зал.\nУ окна стоит стол.\nВыходы: запад.\nШарик парит здесь. (9)\n<20/30зд 10/20ма 97/100дв 77оп> ")
		upstream.SetResponse("смотреть окно", "Виден двор.\n<19/30зд 10/20ма 97/100дв 55оп Жук:ранен> ")
		got := call("send", map[string]any{"session_id": id, "commands": []string{"с в", "смотреть окно"}, "wait_ms": 2000}, false)
		if got.Queued != 3 || got.TimedOut || got.PromptCount != 3 || got.State == nil || got.State.Location != "Зал." || got.State.Prompt == nil || got.State.Prompt.EXP != 55 || !strings.Contains(got.Text, "Виден двор.") {
			t.Fatalf("batch: %+v", got)
		}
		for _, want := range []string{"с", "в", "смотреть окно"} {
			if cmd := upstream.WaitCommand(t, time.Second); cmd != want {
				t.Fatalf("got %q, want %q", cmd, want)
			}
		}
		if out := call("read", map[string]any{"after": got.Cursor, "wait_ms": 15}, false); !out.TimedOut || out.Text != "" {
			t.Fatalf("duplicate: %+v", out)
		}
	})
	t.Run("timeout preserves output and never retries", func(t *testing.T) {
		upstream.SetResponse("", "partial")
		got := call("send", map[string]any{"session_id": id, "command": "", "wait_ms": 150}, false)
		if got.Text != "partial" || !got.TimedOut || got.Queued != 1 {
			t.Fatalf("timeout: %+v", got)
		}
		if cmd := upstream.WaitCommand(t, time.Second); cmd != "" {
			t.Fatalf("expected Enter, got %q", cmd)
		}
		upstream.connMu.Lock()
		conn := upstream.conn
		upstream.connMu.Unlock()
		if _, err := io.WriteString(conn, " (1/2 3/4 5/6 7 |)"); err != nil {
			t.Fatal(err)
		}
		more := call("read", map[string]any{"after": got.Cursor, "wait_ms": 7000, "min_prompts": 1, "quiet_ms": 30}, false)
		if more.TimedOut || more.PromptCount != 1 || more.Text != " (1/2 3/4 5/6 7 |)" {
			t.Fatalf("continuation: %+v", more)
		}
		upstream.AssertNoCommand(t, 40*time.Millisecond)
	})
	call("disconnect", map[string]any{"session_id": id}, false)
	if status := postJSON(t, server.URL+"/api/v0/session/connect", map[string]any{}); status != 200 {
		t.Fatal(status)
	}
	call("send", map[string]any{"session_id": id, "command": "stale"}, true)
	call("disconnect", map[string]any{"session_id": id}, true)
	fresh := call("read", map[string]any{}, false)
	if !fresh.Connected || fresh.SessionID == id || fresh.Text != "" || fresh.State != nil {
		t.Fatalf("fresh session: %+v", fresh)
	}
	call("disconnect", map[string]any{"session_id": fresh.SessionID}, false)
}

func TestLocalOnly(t *testing.T) {
	handler := NewRouter(config.Config{}, slog.Default())
	for _, path := range []string{"/api/v0/session/connect", "/api/v0/ws/terminal", "/mcp"} {
		for _, host := range []string{"127.0.0.1:8787", "other.invalid"} {
			req := httptest.NewRequest("POST", "http://"+host+path, nil)
			if strings.HasPrefix(host, "127.") {
				req.Header.Set("Origin", "http://other.invalid")
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 403 {
				t.Fatalf("unexpected response for %s%s: %d", host, path, rec.Code)
			}
		}
	}
}
