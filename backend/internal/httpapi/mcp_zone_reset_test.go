package httpapi

import (
	"strings"
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

const forestWarning = "Вы услышали шорох в древесных кронах, будто злобные голоса смеются над вами."

func TestZoneResetWait(t *testing.T) {
	a := newAgent(t)
	wait := func(after int64) readResult {
		return a.call("read", args{"after": after, "until": args{"zone_reset": true}, "wait_ms": 50})
	}
	cursor := a.settle(restPrompt + "Издали слышен шум голосов.\n")
	a.settle("Гость говорит '" + forestWarning + "'\nТаинственный шорох доносится со всех сторон...\n" + forestWarning + " Почти.\n" + forestWarning)
	for _, after := range []int64{cursor, 0} {
		r := wait(after)
		if r.Wake != nil || !r.TimedOut || r.Unread.Through != 1 {
			t.Fatal(r.Wake, r.Unread)
		}
		cursor = r.Cursor
	}
	// The terminating newline landed just after the timeout. The same
	// cursor can recover it again, without generating another inbox ID.
	a.settle("\n")
	for range 2 {
		r := wait(cursor)
		a.wantWake(r, false, "zone_reset")
		if r.Wake.Detail != forestWarning || r.Unread.Through != 2 || len(r.Unread.Events) != 2 || r.Unread.Events[1].Zone != "Древлепуща" {
			t.Fatal(r.Wake, r.Unread)
		}
	}
	if r := wait(0); r.Wake != nil || !r.TimedOut || r.Unread.Through != 2 {
		t.Fatal(r.Wake, r.Unread)
	}
	end := a.settle("Ветер завывает среди скал!\nВетер завывает среди скал!\n" + readyLine + "\n")
	mixed := a.call("read", args{"after": cursor, "until": args{"zone_reset": true, "quest_ready": true}})
	a.wantWake(mixed, false, "quest_ready", "zone_reset")
	if mixed.Unread.Through != 5 || len(mixed.Unread.Events) != 5 {
		t.Fatal(mixed.Unread)
	}
	if r := wait(end); r.Wake != nil || !r.TimedOut {
		t.Fatal(r.Wake)
	}
	a.settle(strings.Repeat("Вам хочется есть!\nВы хотите пить!\n", 20))
	overflow := wait(cursor)
	a.wantWake(overflow, false, "zone_reset")
	if overflow.Unread.Dropped == 0 || overflow.Wake.Detail != "Ветер завывает среди скал!" {
		t.Fatal(overflow.Wake, overflow.Unread)
	}
	if len(a.sent()) != 0 {
		t.Fatal("passive wait wrote to game")
	}
}

func TestZoneResetUsesArrivalCatalog(t *testing.T) {
	var store catalog.Store
	set := testCatalog(t)
	a := newAgentWithCatalog(t, "", &store)
	start := a.settle(restPrompt)
	read := func() readResult { return a.call("read", args{"after": start, "until": args{"zone_reset": true}}) }
	a.settle("Сосны шумели.\nСосны ")
	store.Replace(set)
	if r := read(); r.Wake != nil || r.Unread.Through != 0 {
		t.Fatal(r.Wake, r.Unread)
	}
	a.settle("шумели.\n")
	store.Replace(catalog.Default())
	a.settle("Сосны шумели.\n")
	r := read()
	a.wantWake(r, false, "zone_reset")
	if r.Unread.Through != 1 || r.Unread.Events[0].Zone != "Роща" {
		t.Fatal(r.Unread)
	}
	a.settle("Password: ")
	a.settle("\n" + restPrompt)
	if r := read(); r.Wake != nil {
		t.Fatal("warning crossed private boundary", r.Wake)
	}
}

func TestZoneResetCatalogCoverage(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(restPrompt)
	var count int64
	for _, rule := range catalog.Default().Rules() {
		if rule.Kind != catalog.Zone {
			continue
		}
		count++
		// Escape the CP1251 IAC byte for the simulated Telnet stream.
		a.push(strings.ReplaceAll(rule.Phrase, "я", "яя") + "\n")
		r := a.call("read", args{"after": cursor, "until": args{"zone_reset": true}, "wait_ms": 2000})
		a.wantWake(r, false, "zone_reset")
		events := r.Unread.Events
		if r.Unread.Through != count || events[len(events)-1].Zone != rule.Name || !strings.EqualFold(r.Wake.Detail, rule.Phrase) {
			t.Fatal(rule.Name, r.Wake, r.Unread)
		}
		cursor = r.Cursor
	}
}

func TestZoneResetQuietWindow(t *testing.T) {
	a := newAgent(t)
	start := a.settle(restPrompt)
	a.settle("Издали слышен шум голосов.\n")
	// A second notice can arrive while quiet_ms extends the same wait.
	done := make(chan readResult, 1)
	go func() {
		r, err := a.try("read", args{"after": start, "until": args{"zone_reset": true}, "wait_ms": 2000, "quiet_ms": 250})
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	a.push("Ветер завывает среди скал.\n")
	r := <-done
	a.wantWake(r, false, "zone_reset")
	if r.Unread.Through != 2 || len(r.Unread.Events) != 2 {
		t.Fatal(r.Unread)
	}
	if next := a.call("read", args{"after": r.Cursor, "until": args{"zone_reset": true}}); next.Wake != nil || next.Unread.Through != 2 {
		t.Fatal(next.Wake, next.Unread)
	}
}
