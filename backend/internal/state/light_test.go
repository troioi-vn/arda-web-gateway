package state

import (
	"slices"
	"testing"
)

func TestLightCause(t *testing.T) {
	const calm = "<100/125зд 20/20ма 20/40дв 20оп> "
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"dark":          {"Темно хоть глаз выколи...\n" + calm, []string{"light dark_view"}},
		"with exits":    {"За барьером видны мишени.\n\nТемно хоть глаз выколи...\nВыходы: нет.\n" + calm, []string{"light dark_view"}},
		"orb":           {"СветЯщийсЯ шарик гаснет.\n" + calm, []string{"light light_source"}},
		"orb then dark": {"СветЯщийсЯ шарик гаснет.\nТемно хоть глаз выколи...\n" + calm, []string{"light light_source", "light dark_view"}},
		"lamp":          {"Ваша гномскаЯ лампа погасла.\n" + calm, []string{"light light_source"}},
		"other alert":   {"Вам хочетсЯ пить!\n" + calm, []string{"thirst "}},
		"quote":         {"Гость говорит 'Темно хоть глаз выколи...'\n" + calm, nil},
	} {
		for split := range len(tc.text) + 1 {
			s, q := &Service{store: newMemoryStore()}, &Inbox{}
			for _, part := range []string{"РощаЯ.\nВыходы: север.\n" + calm, tc.text[:split], tc.text[split:]} {
				if err := s.Ingest("a", part, q); err != nil {
					t.Fatal(err)
				}
			}
			var got []string
			for _, e := range q.events {
				got = append(got, e.Kind+" "+e.Cause)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("%s at %d: %q", name, split, got)
			}
		}
	}
}
