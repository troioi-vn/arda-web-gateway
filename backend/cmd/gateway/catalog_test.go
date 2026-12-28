package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

func TestCatalogStartupFailureAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "active.txt")
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	var store catalog.Store
	reload(&store, path, logger)
	if store.Current() != catalog.Default() || !strings.Contains(logs.String(), catalog.Default().ID()) {
		t.Fatal(logs.String())
	}
	data, err := os.ReadFile("../../internal/catalog/phrases.txt")
	if err != nil {
		t.Fatal(err)
	}
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(strings.Replace(string(data), "\nEND", "\nzone|Гора|Гремит гром.|test\nEND", 1))
	reload(&store, path, logger)
	active := store.Current()
	if active.ID() == catalog.Default().ID() {
		t.Fatal(logs.String())
	}
	var restart catalog.Store
	reload(&restart, path, logger)
	if restart.Current().ID() != active.ID() {
		t.Fatal("valid edits lost on restart")
	}
	put("broken")
	logs.Reset()
	reload(&store, path, logger)
	if store.Current() != active || !strings.Contains(logs.String(), active.ID()) {
		t.Fatal(logs.String())
	}
	var fresh catalog.Store
	reload(&fresh, path, logger)
	if fresh.Current() != catalog.Default() {
		t.Fatal("no embedded fallback")
	}
	reload(&store, "", logger)
	if store.Current() != catalog.Default() {
		t.Fatal("unconfigured startup")
	}
}
