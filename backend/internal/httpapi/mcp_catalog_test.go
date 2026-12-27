package httpapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/athanasius/arda-web-gateway/backend/internal/reply"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

func testCatalog(t *testing.T) *catalog.Set {
	t.Helper()
	b, err := os.ReadFile("../catalog/phrases.txt")
	if err != nil {
		t.Fatal(err)
	}
	data := strings.Replace(string(b), "\nEND", "\nzone|Роща|Сосны шумели.|fixture\nstart|плавать|Волна поднимает вас.|fixture\nnotice|ветер|Тихий ветер стих.|fixture\nEND", 1)
	path := filepath.Join(t.TempDir(), "phrases.txt")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := catalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.CheckCatalog(next); err != nil {
		t.Fatal(err)
	}
	return next
}

func TestCatalogHistory(t *testing.T) {
	next := testCatalog(t)
	for _, line := range []string{"Сосны шумели.", "Тихий ветер стих.", "Волна поднимает вас."} {
		move := reply.Classify("север", true)
		h := reply.History{Sends: []*reply.Intent{&move}}
		for _, tc := range []struct {
			first, last *catalog.Set
			want        int
		}{
			{next, nil, 0}, {nil, next, -1},
		} {
			// The newline and prompt arrive in different versions.
			chunks := []gateway.Chunk{{Text: line, Rules: tc.first}, {Text: "\n" + restPrompt[:8], Rules: tc.last}, {Text: restPrompt[8:], Rules: tc.first}}
			_, log := replay(gateway.Output{History: chunks}, 0, nil)
			if got := h.AnswerIndex(&move, time.Second, log.prompts); got != tc.want {
				t.Fatal(line, got, tc.want)
			}
		}
	}
}

func TestCatalogRouteGuard(t *testing.T) {
	for _, line := range []string{"Сосны шумели.", "Тихий ветер стих.", "Волна поднимает вас."} {
		t.Run(line, func(t *testing.T) {
			var rules catalog.Store
			rules.Replace(testCatalog(t))
			a := newAgentWithCatalog(t, "", &rules)
			a.settle(restPrompt)
			a.upstream.SetResponse("север", line+"\n"+restPrompt)
			result := act(a, 600, args{"fight_starts": true}, "север", "юг")
			if result.Batch.Completed || len(result.Batch.Dropped) != 1 || len(a.sent()) != 1 {
				t.Fatal(result.Batch)
			}
		})
	}
}

func TestCatalogMCPLive(t *testing.T) {
	var rules catalog.Store
	a := newAgentWithCatalog(t, "", &rules)
	next := testCatalog(t)
	cursor := a.settle(restPrompt + "Сосны шумели.\nТихий ветер стих.\n" + restPrompt)
	rules.Replace(next)
	if r := a.call("read", args{}); r.Cursor != cursor || r.Unread.Through != 0 {
		t.Fatal(r.Unread)
	}
	a.settle("Сосны шумели.\nВолна поднимает вас.\nТихий ветер стих.\n" + restPrompt)
	rules.Replace(catalog.Default())
	r := a.call("read", args{"after": cursor, "until": args{"effect_expired": true}})
	a.wantWake(r, false, "effect_expired")
	if r.SessionID != a.id || r.Unread.Through != 2 || len(r.Spells) != 1 || r.Unread.Events[0].Zone != "Роща" || r.Unread.Events[1].Effect != "ветер" {
		t.Fatal(r.Unread, r.Spells)
	}
	a.settle(strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 24) + restPrompt)
	r = act(a, 1500, args{"effect_expired": true}, "север", "юг")
	if r.Batch.Completed || len(r.Batch.Sent) != 0 || len(a.sent()) != 0 || len(r.Unread.EvictedAlerts) != 1 || r.Unread.EvictedAlerts[0].Effect != "ветер" {
		t.Fatal(r.Batch, r.Unread)
	}
}
