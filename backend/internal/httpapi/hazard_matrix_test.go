package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/testgame"
)

func TestHazardMatrix(t *testing.T) {
	for _, tc := range testgame.Hazards() {
		t.Run(tc.Kind, func(t *testing.T) {
			a := newAgent(t)
			calm := prompt(92, 60, "")
			before := a.settle(calm)
			watch := args{tc.Option: true}
			warning := tc.Text + calm
			a.settle(warning)
			if tc.Kind == "loot_full" {
				// Always a stop in paced batches. No corresponding read option.
				watch = args{}
			} else {
				a.wantWake(a.call("read", args{"after": before, "until": watch}), false, tc.Kind)
			}
			// Even after overflow, new-only conditions must let an escape through.
			a.settle(strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 20) + calm)
			old := a.call("read", args{"until": watch})
			if tc.ReadWake {
				a.wantWake(old, true, tc.Kind)
			} else if old.Wake != nil {
				t.Fatal(old.Wake)
			}
			raw, err := json.Marshal(old.Unread)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if old.Unread.Dropped == 0 {
				t.Fatal("no overflow")
			}
			for _, k := range []string{"evicted_water", "evicted_effect", "evicted_alerts"} {
				if strings.Contains(string(fields[k]), `"kind":"`+tc.Kind+`"`) != (tc.Overflow == k) {
					t.Fatalf("%s = %s", k, fields[k])
				}
			}
			a.upstream.SetResponse("юг", room("Поле.")+calm)
			b := act(a, 1500, watch, "юг").Batch
			if tc.AdmitStop {
				if len(b.Sent) != 0 || len(a.sent()) != 0 || !slices.Equal(b.Reasons, []string{tc.Kind}) {
					t.Fatal(b)
				}
			} else if !b.Completed || !slices.Equal(a.sent(), []string{"юг"}) {
				t.Fatal(b)
			}
			a.call("ack", args{"session_id": a.id, "through": old.Unread.Through})
			a.upstream.SetResponse("север", warning)
			b = act(a, 1500, watch, "север", "юг").Batch
			if !slices.Equal(b.Reasons, []string{tc.Kind}) || !slices.Equal(b.Dropped, []string{"юг"}) || !slices.Equal(a.sent(), []string{"север"}) {
				t.Fatal(b)
			}
		})
	}
}
