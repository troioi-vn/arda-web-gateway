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
	for _, list := range []string{list, strings.Replace(list, " (Rivendell)", "", 1), strings.Replace(list, "Дольн (Rivendell)", "Разбойничье логово (Bandit's lair)", 1), strings.Replace(list, heading, "В комнатах ордена Семилистника сейчас находятся:", 1)} {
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
}

func TestZoneClearsOnRelocation(t *testing.T) {
	for _, cause := range []string{"fled", "forced_move", "swimming", "in_water"} {
		q := Inbox{}
		q.Zone = &ZoneObservation{Name: "Лес"}
		q.recordHazard(cause, "fixture", "")
		if q.Zone != nil {
			t.Errorf("%s retained a zone", cause)
		}
	}
}
