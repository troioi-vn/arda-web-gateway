package state

import (
	"strings"
	"testing"
)

func TestZoneListSplitAndPrivacy(t *testing.T) {
	const final = "<80/126зд 100/100ма 14/140дв 100оп> "
	const heading = "В зоне Дольн (Rivendell) сейчас находятся:"
	const row = "Пример                               Одинокая сосна."
	const list = "\n" + white + heading + reset + "\n" + white + row + reset + "\n" + row + "\n" + final
	for i := 0; i <= len(list); i++ {
		p := NewParser()
		p.inbox = &Inbox{}
		p.Feed("Берег.\nВыходы: юг.\n" + final)
		first := p.Feed(list[:i])
		second := p.Feed(list[i:])
		events := append(first.Events, second.Events...)
		if len(events) != 1 || events[0].Kind != Prompted || !events[0].Reply || events[0].Confirmation != ZoneList {
			t.Fatalf("split %d: %+v", i, events)
		}
		if first.Location != "" || second.Location != "" || len(first.Equipment)+len(second.Equipment) != 0 || p.inbox.Snapshot().Through != 0 ||
			p.room.Title != "Берег." || len(p.room.Contents) > 0 || strings.Contains(events[0].Line, "Пример") {
			t.Fatalf("split %d: list entered state or inbox", i)
		}
	}
}
