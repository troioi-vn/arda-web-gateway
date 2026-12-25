package state

import "testing"

func TestHelpPageBoundaries(t *testing.T) {
	const prompt = "<271/271зд 342/380ма 140/259дв 2660636оп 4721мон 23ч> "
	const page = "\r\n  \x1b[33mРазбойничье логово (Bandit's lair)\x1b[0m\r\nОписание.\r\nбандитов рекомендуется группам игроков не ниже 25 уровня.\r\n\r\n"
	for i := 0; i <= len(page+prompt); i++ {
		p := NewParser()
		p.inbox = &Inbox{}
		p.Feed(prompt)
		input := page + prompt
		first, second := p.Feed(input[:i]), p.Feed(input[i:])
		events := append(first.Events, second.Events...)
		if len(events) != 1 || events[0].Kind != Prompted || events[0].Confirmation != LairHelp || !events[0].Reply || p.inbox.Snapshot().Through != 0 {
			t.Fatalf("split %d: %+v", i, events)
		}
	}
}
