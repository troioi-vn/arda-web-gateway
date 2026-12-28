package state

import (
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/testgame"
)

func TestHazardPoliciesHaveIndependentExamples(t *testing.T) {
	fixtures := testgame.Hazards()
	for kind, policy := range hazardPolicies {
		var tested bool
		for _, tc := range fixtures {
			if tc.Kind != kind {
				continue
			}
			tested = true
			if policy.watch == 0 || policy.watch&(policy.watch-1) != 0 || policy.watch != hazardPolicies[tc.Option].watch {
				t.Errorf("invalid option for %q", kind)
			}
			q := Inbox{hazards: []Hazard{{Kind: kind, ID: 1, Cursor: 9}}, acknowledged: 1}
			before := int64(0)
			if (len(q.PendingStops(&before)) != 0) != tc.AdmitStop || len(q.PendingStops(nil)) != 0 {
				t.Errorf("wrong preflight policy for %q", kind)
			}
			if !q.BlocksSince(8, policy.watch) || q.BlocksSince(9, policy.watch) || q.BlocksSince(8, ^policy.watch) {
				t.Errorf("wrong writer filter for %q", kind)
			}
		}
		if !tested {
			t.Errorf("missing hazard example for %q", kind)
		}
	}
}
