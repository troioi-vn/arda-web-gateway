package httpapi

import (
	"slices"
	"testing"
	"time"
)

func TestThornsAloneCannotAdvanceRoute(t *testing.T) {
	const thorns = "Вы никак не можете освободиться от цепких веток...\n"
	const scan = "Вы смотрите в разных направлениЯх и видите:\n===( восток )===\nДорога.\n"
	for name, tc := range map[string]struct {
		output  string
		advance bool
	}{
		"prompt":        {thorns + cancelPrompt, false},
		"repeated":      {thorns + thorns + cancelPrompt, false},
		"scan follows":  {thorns + scan + cancelPrompt, true},
		"next block":    {thorns + cancelPrompt + scan + cancelPrompt, true},
		"ordinary scan": {scan + cancelPrompt, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Роща.") + cancelPrompt)
			a.upstream.SetResponse("скан", tc.output)
			a.upstream.SetResponse("восток", room("Поле.")+cancelPrompt)
			steps := []string{"скан", "восток"}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{}, "wait_ms": 550})
			b := r.Batch
			if tc.advance {
				if !b.Completed || !slices.Equal(a.sent(), steps) {
					t.Fatal(b)
				}
			} else {
				if b.Completed || !b.ReplyPending || !slices.Equal(b.Dropped, steps[1:]) || !slices.Equal(a.sent(), steps[:1]) {
					t.Fatal(b)
				}
				a.push(scan + cancelPrompt)
				a.upstream.AssertNoCommand(t, 90*time.Millisecond)
			}
		})
	}
}
