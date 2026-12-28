package state

import (
	"testing"
	"time"
)

func TestFightDoubt(t *testing.T) {
	const (
		war   = "<412/449зд 475/487ма 311/356дв 4464518оп Бук:ранен> "
		blind = "<412/449зд 475/487ма 311/356дв 4464518оп Кто-то> "
	)
	calm := clockPrompt(5)
	for name, tc := range map[string]struct {
		feed []string
		wait time.Duration
		want string
	}{
		"nothing yet":              {want: FightUnknown},
		"fighting":                 {feed: []string{calm, "\nВы пнули бука.\n" + war}},
		"unseen opponent":          {feed: []string{blind}},
		"over":                     {feed: []string{war, "\nБук мертв!\n" + calm}, want: NotFighting},
		"long calm":                {feed: []string{calm}, wait: time.Hour, want: NotFighting},
		"kill without its prompt":  {feed: []string{war, "\nБук мертв!\n"}, want: FightUnknown},
		"half a line":              {feed: []string{war, "\nБук"}, want: FightUnknown},
		"half a prompt":            {feed: []string{war, "\n<412/449зд 475"}, want: FightUnknown},
		"blank line only":          {feed: []string{war, "\n"}},
		"round completed":          {feed: []string{war, "\nБук ранит", " вас!\n" + war}},
		"another opponent is left": {feed: []string{war, "\nБук мертв!\n<412/449зд 475/487ма 311/356дв 4464518оп Волк:ранен> "}},
		"silence":                  {feed: []string{war}, wait: freshPrompt + time.Second, want: FightUnknown},
		"quoted prompt":            {feed: []string{calm, "\nГость говорит '" + war + "'\n" + calm}, want: NotFighting},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
			q := &Inbox{clock: func() time.Time { return now }}
			svc := &Service{parser: NewParser(), store: newMemoryStore()}
			for _, text := range tc.feed {
				q.OutputCursor++
				if err := svc.Ingest("s", text, q); err != nil {
					t.Fatal(err)
				}
			}
			now = now.Add(tc.wait)
			if got := q.FightDoubt(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
