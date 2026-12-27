package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	noMagicLine = "В этом месте магиЯ не работает."
	healCmd     = "колд исцеление"
)

func TestPlaceWithoutMagic(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Берлога.") + cancelPrompt)
	a.upstream.SetResponse(recallCmd, noMagicLine+"\n\n"+cancelPrompt)
	a.upstream.SetResponse(healCmd, noMagicLine+"\n\n"+cancelPrompt)
	a.upstream.SetResponse("юг", room("Двор.")+cancelPrompt)
	for range 2 {
		b := act(a, 1200, args{}, recallCmd, "юг").Batch
		if b.ReplyOutcome != "recall_blocked" || b.ReplyPending || !strings.EqualFold(b.Detail, noMagicLine) || !slices.Equal(b.Reasons, []string{"move_blocked"}) || !slices.Equal(b.Dropped, []string{"юг"}) {
			t.Fatalf("%+v", b)
		}
		// The place stays known, never as a new observation.
		r := a.call("send", args{"session_id": a.id, "command": recallCmd, "wait_ms": 1500})
		if r.ReplyOutcome != "recall_blocked" || r.Batch != nil || r.State.Location != "Берлога." || r.State.Room.StaleReason != "movement_command" || len(r.Unread.Events) != 0 {
			t.Fatalf("%+v %+v", r, r.State.Room)
		}
	}
	if r := a.call("send", args{"session_id": a.id, "command": healCmd, "wait_ms": 1500}); r.ReplyOutcome != "spell_failed" {
		t.Fatalf("%+v", r)
	}
	// As with any refused spell but recall, the next line still goes out.
	if r := act(a, 1500, args{}, healCmd, "юг"); !r.Batch.Completed || r.Batch.ReplyOutcome != "room_shown" || r.State.Room.Title != "Двор." {
		t.Fatalf("%+v", r.Batch)
	}
}

func TestLateRefusalInPlaceWithoutMagic(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Берлога.") + cancelPrompt)
	a.upstream.SetResponse(recallCmd, "")
	b := act(a, 300, args{}, recallCmd, "юг").Batch
	if b.ReplyToken == "" || !b.ReplyPending {
		t.Fatalf("%+v", b)
	}
	a.settle(noMagicLine + "\n\n" + cancelPrompt)
	for range 2 {
		r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 500})
		if r.ReplyStatus != "matched" || r.ReplyOutcome != "recall_blocked" {
			t.Fatalf("%+v", r)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if sent := a.sent(); slices.Contains(sent, "юг") {
		t.Fatal(sent)
	}
}

// Only the whole line, alone and right after a prompt, is a refusal.
func TestOtherTextsAboutMagic(t *testing.T) {
	for name, text := range map[string]string{
		"speech":     "Гость говорит '" + noMagicLine + "'\n",
		"longer":     noMagicLine + " Совсем.\n",
		"shorter":    strings.TrimSuffix(noMagicLine, ".") + "\n",
		"other room": "В этой комнате магиЯ не работает.\n",
		"later line": "Гость машет рукой.\n" + noMagicLine + "\n",
		"conflict":   noMagicLine + "\nЧто-то произошло.\n",
		"ambient":    "\n" + noMagicLine + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Берлога.") + cancelPrompt)
			a.upstream.SetResponse(recallCmd, text+cancelPrompt)
			b := act(a, 300, args{}, recallCmd, "юг").Batch
			if b.ReplyOutcome != "" || !b.ReplyPending || !slices.Equal(b.Reasons, []string{"wait_expired"}) || !slices.Equal(b.Dropped, []string{"юг"}) {
				t.Fatalf("%+v", b)
			}
		})
	}
	a := newAgent(t)
	a.settle(room("Берлога.") + cancelPrompt)
	described := "Двор.\n" + noMagicLine + "\nВыходы: север юг.\n"
	a.upstream.SetResponse(recallCmd, described+cancelPrompt)
	if b := act(a, 1200, args{}, recallCmd).Batch; b.ReplyOutcome != "recall_room" {
		t.Fatalf("%+v", b)
	}
	// Without a spell it answers nothing that was asked.
	a.upstream.SetResponse("смотреть", noMagicLine+"\n"+cancelPrompt)
	if b := act(a, 300, args{}, "смотреть").Batch; b.ReplyOutcome != "" || !b.ReplyPending {
		t.Fatalf("%+v", b)
	}
}
