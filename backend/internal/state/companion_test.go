package state

import (
	"strings"
	"testing"
)

const (
	leading = "Пони уже следует за вами.\n" + calmAfter
	road    = "Дорога у моста.\nВыходы: восток запад.\n"
	arrival = "Пони пришел с запада.\n"
	bridge  = "Брендидуинский мост.\nВыходы: запад восток.\n"
)

func TestPonyCheckpoints(t *testing.T) {
	for i := 0; i <= len(arrival+calmAfter); i++ {
		q := &Inbox{OutputCursor: 1}
		p := NewParser()
		p.inbox = q
		p.Feed(leading + road + arrival + calmAfter + bridge + (arrival + calmAfter)[:i])
		p.Feed((arrival + calmAfter)[i:] + road + arrival + calmAfter + bridge)
		if q.LastCompanionWarning() != nil || q.Snapshot().Through != 0 {
			t.Fatalf("split %d: false alarm", i)
		}
		q.OutputCursor++
		p.Feed(calmAfter)
		p.Feed(arrival + calmAfter + strings.Repeat(road+calmAfter+bridge+calmAfter, 12))
		got := q.Snapshot()
		if got.Through != 1 || got.Events[0].Kind != "companion_lost" || got.Events[0].LastRoom != "Дорога у моста." {
			t.Fatalf("split %d: %+v", i, got)
		}
		if err := q.Ack(got.Through); err != nil {
			t.Fatal(err)
		}
		if w := q.LastCompanionWarning(); w == nil || w.Cursor != 2 || !strings.Contains(w.Detail, got.Events[0].LastRoom) {
			t.Fatalf("lost stop on ack: %+v", w)
		}
	}
}

func TestPonyNeedsEvidence(t *testing.T) {
	for name, text := range map[string]string{
		"intent alone": leading + road + calmAfter + bridge + calmAfter,
		"other pony":   road + arrival + calmAfter + bridge + calmAfter,
		"quoted":       leading + road + "Гость говорит 'Пони пришел с запада.'\n" + calmAfter + bridge + calmAfter,
		"outside room": leading + road + calmAfter + arrival + calmAfter + bridge + calmAfter,
		"ride":         leading + road + arrival + calmAfter + "Вы сели верхом на пони.\n" + calmAfter + bridge + calmAfter,
		"tie":          leading + road + arrival + calmAfter + "Вы привязали пони.\n" + calmAfter + bridge + calmAfter,
		"look":         leading + road + arrival + calmAfter + road + calmAfter,
		"no exits":     leading + road + arrival + calmAfter + "Мост.\n" + calmAfter,
		"dark":         leading + road + arrival + calmAfter + "Темно хоть глаз выколи...\n" + calmAfter + bridge + calmAfter,
		"orphan exits": leading + road + arrival + calmAfter + "Выходы: юг.\n" + calmAfter + bridge + calmAfter,
	} {
		t.Run(name, func(t *testing.T) {
			q := &Inbox{}
			p := NewParser()
			p.inbox = q
			p.Feed(text)
			if w := q.LastCompanionWarning(); w != nil {
				t.Fatalf("unexpected warning %+v", w)
			}
		})
	}
}

func TestPonyPushNeedsBothLines(t *testing.T) {
	const first = "Вы толкнули пони.\n"
	const second = "Пони выпихнут на восток.\n"
	for _, tc := range []struct {
		lines  string
		pushed bool
	}{
		{first + second, true}, {first, false}, {second, false}, {first + calmAfter + second, false},
		{"Гость говорит 'Вы толкнули пони.'\n" + second, false},
	} {
		p := NewParser()
		q := &Inbox{OutputCursor: 1}
		p.inbox = q
		p.Feed(leading + road + arrival + calmAfter)
		for _, r := range tc.lines {
			p.Feed(string(r))
		}
		p.Feed(calmAfter + bridge + calmAfter)
		if (q.LastCompanionWarning() == nil) != tc.pushed {
			t.Fatalf("%q: %+v", tc.lines, q.LastCompanionWarning())
		}
		if tc.pushed {
			p.Feed(road + arrival + calmAfter + bridge + calmAfter)
			if q.Snapshot().Through != 1 {
				t.Fatal("did not resume tracking")
			}
		}
	}
}
