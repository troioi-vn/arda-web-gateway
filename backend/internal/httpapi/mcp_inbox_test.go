package httpapi

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"
)

func TestInboxIndependentOfTranscriptAndSendMode(t *testing.T) {
	a := newAgent(t)
	calm := prompt(80, 50, "")
	a.settle(calm + "Гость говорит вам ' пошли'\nО нет! Ваши мышцы превращаются в КАМЕНЬ!\nВам хочется есть!\n")
	// Wait for the last prompt, since a quiet window can expire mid-burst.
	a.push(strings.Repeat(strings.Repeat("x", 400)+"\n", 90) + calm)
	var cursor int64
	deadline := time.Now().Add(5 * time.Second)
	for {
		recent := a.call("read", args{})
		if strings.HasSuffix(recent.Text, calm) && !strings.Contains(recent.Text, "пошли") {
			cursor = recent.Cursor
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing final prompt")
		}
		time.Sleep(10 * time.Millisecond)
	}
	out := a.call("read", args{"after": cursor})
	if out.Text != "" || out.Unread == nil || out.Unread.Through != 3 || len(out.Unread.Events) != 3 {
		t.Fatalf("empty read: %+v", out.Unread)
	}
	for i, kind := range []string{"tell", "paralysis", "hunger"} {
		if out.Unread.Events[i].Kind != kind {
			t.Fatalf("event %d: %+v", i, out.Unread)
		}
	}
	check := func(next readResult) {
		t.Helper()
		if !reflect.DeepEqual(next.Unread, out.Unread) {
			t.Fatalf("inbox changed: %+v", next.Unread)
		}
	}
	stale := a.call("read", args{"after": 1})
	if !stale.Truncated || strings.Contains(stale.Text, "пошли") {
		t.Fatal("test requires evicted output")
	}
	check(stale)
	check(a.call("read", args{"after": cursor, "until": args{"hp_at_least": 20}}))
	a.upstream.SetResponse("тест", "Хорошо.\n"+calm)
	check(a.call("send", args{"session_id": a.id, "command": "тест"}))
	a.upstream.WaitCommand(t, time.Second)
	check(a.call("read", args{"after": cursor, "wait_ms": 2000, "quiet_ms": 40}))
	check(a.call("send", args{"session_id": a.id, "command": "тест", "wait_ms": 3000}))
	check(a.call("send", args{"session_id": a.id, "command": "тест", "stop_on": args{}, "wait_ms": 3000}))
}

func TestInboxAckOnlyThroughReviewedOccurrence(t *testing.T) {
	a := newAgent(t)
	a.settle("Вам хочется есть!\n")
	first := a.call("read", args{}).Unread
	a.settle("Вам хочется есть!\nВы хотите пить!\n")
	for _, bad := range []args{
		{"through": 1}, {"session_id": "stale", "through": 1}, {"session_id": a.id, "through": 0},
		{"session_id": a.id, "through": -1}, {"session_id": a.id, "through": 4},
	} {
		if _, err := a.try("ack", bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if got := a.call("read", args{}).Unread; len(got.Events) != 2 || got.Events[0].Count != 2 || got.Through != 3 {
		t.Fatal(got)
	}
	for range 2 {
		got := a.call("ack", args{"session_id": a.id, "through": first.Through}).Unread
		if len(got.Events) != 2 || got.Events[0].ID != 2 || got.Events[0].Count != 1 || got.Through != 3 {
			t.Fatal(got)
		}
	}
	a.call("ack", args{"session_id": a.id, "through": 3})
	if got := a.call("read", args{}); len(got.Unread.Events) != 0 || !strings.Contains(got.Text, "хочется") {
		t.Fatal(got)
	}
	a.upstream.AssertNoCommand(t, 50*time.Millisecond)
}

func TestInboxPrivateAndReconnect(t *testing.T) {
	a := newAgent(t)
	a.settle("Вы хотите пить!\n")
	a.settle("Password: ")
	if _, err := a.try("ack", args{"session_id": a.id, "through": 1}); err == nil {
		t.Fatal("ack during private input")
	}
	a.settle("Вам хочется есть!\n")
	// WILL ECHO, a private line and WONT ECHO can share a single read.
	data, err := charmap.Windows1251.NewEncoder().String("Кто-то говорит вам 'скрыто'\n")
	if err != nil {
		t.Fatal(err)
	}
	a.upstream.connMu.Lock()
	_, err = a.upstream.conn.Write([]byte("\xff\xfb\x01" + data + "\xff\xfc\x01"))
	a.upstream.connMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	a.settle("\nВам хочется есть!\nКто-то говорит вам '")
	a.call("disconnect", args{"session_id": a.id})
	if got := a.call("read", args{}).Unread; len(got.Events) != 2 || got.Events[1].Kind != "hunger" {
		t.Fatal(got)
	}
	// Wait for push to see the next socket, never the previous one.
	a.upstream.connMu.Lock()
	a.upstream.conn = nil
	a.upstream.connMu.Unlock()
	newID := a.call("connect", args{}).SessionID
	if got := a.call("read", args{}).Unread; len(got.Events) != 0 {
		t.Fatal("old events", got)
	}
	a.settle("остаток'\nВам хочется есть!\n")
	if _, err := a.try("ack", args{"session_id": a.id, "through": 1}); err == nil {
		t.Fatal("ack from previous session")
	}
	if got := a.call("read", args{}); got.SessionID != newID || got.Unread.Through != 1 || got.Unread.Events[0].Kind != "hunger" {
		t.Fatal(got)
	}
}

func TestInboxReceivesEventsDuringBatch(t *testing.T) {
	a := newAgent(t)
	calm := prompt(80, 50, "")
	a.settle(room("Ров.") + calm)
	a.upstream.SetResponse("тест", "Издали слышен шум голосов.\n"+calm)
	out := a.call("send", args{"session_id": a.id, "command": "тест", "stop_on": args{}, "wait_ms": 3000})
	if out.Batch == nil || !out.Batch.Completed || len(out.Unread.Events) != 1 {
		t.Fatalf("batch %+v, inbox %+v", out.Batch, out.Unread)
	}
	event := out.Unread.Events[0]
	if event.Kind != "zone_reset" || event.LastRoom != "Ров." || event.ID != 1 {
		t.Fatalf("unexpected warning: %+v", event)
	}
	// Race a second occurrence with ack. Either operation may win the lock.
	done := make(chan error, 1)
	go func() {
		_, err := a.try("ack", args{"session_id": a.id, "through": out.Unread.Through})
		done <- err
	}()
	a.settle("Издали слышен шум голосов.\n")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := a.call("read", args{}).Unread
	if len(got.Events) != 1 || got.Events[0].ID != 2 || got.Events[0].Count != 1 {
		t.Fatalf("new warning lost or replayed: %+v", got)
	}
}
