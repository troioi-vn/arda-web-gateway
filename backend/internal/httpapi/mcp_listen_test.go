package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/config"
)

// An open listen stream would hold http.Server.Shutdown until its deadline,
// long after the game session is gone.
func TestListenHoldsNoRequestOpen(t *testing.T) {
	server := httptest.NewServer(NewRouter(config.Config{}, slog.New(slog.DiscardHandler)))
	defer server.Close()
	post := func(method, params string) string {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
			`"io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"}}` + params + `}}`
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
		req.Header.Set("Mcp-Method", method)
		client := &http.Client{Timeout: 2 * time.Second}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var got strings.Builder
		if err := res.Write(&got); err != nil {
			t.Fatalf("%s never ended: %v", method, err)
		}
		return got.String()
	}
	if got := post("server/discover", ""); !strings.Contains(got, `"tools":{}`) || strings.Contains(got, "listChanged") {
		t.Fatal(got)
	}
	// A client that asks anyway gets an answer, not a stream.
	if got := post("subscriptions/listen", `,"notifications":{"toolsListChanged":true}`); !strings.Contains(got, `"result"`) {
		t.Fatal(got)
	}
}
