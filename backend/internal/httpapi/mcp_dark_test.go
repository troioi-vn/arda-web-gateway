package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	darkness = "Темно хоть глаз выколи...\n"
	darkHere = darkness + "Выходы: север юг.\nВ углу стоит вешалка.\n"
	litRoom  = "Просека.\nВыходы: север юг.\n"
)

func TestDarkLookStopsPacedBatch(t *testing.T) {
	calm, fight := prompt(80, 50, ""), prompt(80, 50, cub)
	chat := "\nГость сказал 'Привет'\n"
	for name, c := range map[string]struct {
		lines   []string
		answers []string
		sent    int
		reasons []string
		outcome string
	}{
		"reported":      {[]string{"смотреть", "скан"}, []string{darkHere + calm}, 1, []string{"dark"}, "dark"},
		"bare line":     {[]string{"смотреть", "скан"}, []string{darkness + calm}, 1, []string{"dark"}, "dark"},
		"last step":     {[]string{"скан", "смотреть"}, []string{"Рядом никого нет.\n" + calm, darkHere + calm}, 2, []string{"dark"}, "dark"},
		"after chat":    {[]string{"смотреть", "скан"}, []string{chat + darkHere + calm}, 1, []string{"dark"}, "dark"},
		"in a fight":    {[]string{"смотреть", "скан"}, []string{darkHere + fight}, 1, []string{"dark"}, "dark"},
		"lit":           {[]string{"смотреть", "скан"}, []string{litRoom + calm, "Рядом никого нет.\n" + calm}, 2, nil, ""},
		"light is back": {[]string{"смотреть", "скан"}, []string{darkness + litRoom + calm, "Рядом никого нет.\n" + calm}, 2, nil, ""},
		// The words name another place here, so they stop nothing.
		"directed":     {[]string{"смотреть восток", "скан"}, []string{darkHere + calm, "Рядом никого нет.\n" + calm}, 2, nil, ""},
		"movement":     {[]string{"север", "скан"}, []string{darkHere + calm, "Рядом никого нет.\n" + calm}, 2, nil, ""},
		"view, look":   {[]string{"смотреть восток", "смотреть"}, []string{"За барьером видны мишени.\n\n" + darkHere + calm, litRoom + calm}, 2, nil, "room_shown"},
		"orb went out": {[]string{"смотреть", "скан"}, []string{"\nСветящийся шарик гаснет.\n" + calm + litRoom + calm, "Рядом никого нет.\n" + calm}, 2, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(calm)
			for i, answer := range c.answers {
				a.upstream.SetResponse(c.lines[i], answer)
			}
			out := a.call("send", args{"session_id": a.id, "commands": c.lines, "stop_on": args{}, "wait_ms": 5000})
			b := out.Batch
			if !slices.Equal(b.Sent, c.lines[:c.sent]) || !slices.Equal(b.Dropped, c.lines[c.sent:]) || !slices.Equal(b.Reasons, c.reasons) ||
				b.ReplyPending || b.Completed != (c.reasons == nil) || b.ReplyOutcome != c.outcome || out.TimedOut {
				t.Fatalf("%+v", b)
			}
			if got := a.sent(); !slices.Equal(got, c.lines[:c.sent]) {
				t.Fatalf("the game received %v", got)
			}
			if c.outcome == "dark" && (out.State.Location != "" || out.State.Room != nil && out.State.Room.Title != "" || b.Detail != strings.TrimSpace(darkness)) {
				t.Fatalf("%+v %+v", out.State, b)
			}
		})
	}
}

func TestDarkLookNeedsItsOwnAnswer(t *testing.T) {
	for name, answer := range map[string]string{
		"quote":       "Гость говорит 'Темно хоть глаз выколи...'\n",
		"trailing":    "Темно хоть глаз выколи... Шутка.\n",
		"other reply": "Крепкий деревянный барьер.\n",
		"orb":         "\nСветящийся шарик гаснет.\n",
		"later line":  "Крепкий деревянный барьер.\n" + darkness,
		"new block":   "\n" + darkness, // Unsolicited, as after a late move.
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			calm := prompt(80, 50, "")
			a.settle(calm)
			a.upstream.SetResponse("смотреть", answer+calm)
			out := a.call("send", args{"session_id": a.id, "commands": []string{"смотреть", "скан"}, "stop_on": args{}, "wait_ms": 900})
			b := out.Batch
			if !b.ReplyPending || b.ReplyOutcome != "" || !slices.Equal(b.Reasons, []string{"wait_expired"}) || b.ReplyToken == "" {
				t.Fatalf("%+v", b)
			}
			// The token keeps working when the darkness comes late.
			if late := a.call("read", args{"reply_token": b.ReplyToken}); late.ReplyStatus != "pending" {
				t.Fatalf("%+v", late)
			}
			a.push(darkHere + calm)
			if late := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 2000}); late.ReplyStatus != "matched" || late.ReplyOutcome != "dark" {
				t.Fatalf("%q %q", late.ReplyStatus, late.ReplyOutcome)
			}
		})
	}
}

func TestDarkLookCutsAnOrdinarySend(t *testing.T) {
	calm, fight := prompt(80, 50, ""), prompt(80, 50, cub)
	for name, c := range map[string]struct {
		lines  []string
		answer string
		sent   int
	}{
		"dark":       {[]string{"смотреть", "скан", "запад"}, darkHere + calm, 1},
		"noise":      {[]string{"смотреть", "скан", "запад"}, "Вам хочетсЯ есть!\n" + calm + darkHere + calm, 1},
		"escape":     {[]string{"смотреть", "бежать"}, darkHere + fight, 2}, // Never held back in a fight.
		"lit":        {[]string{"смотреть", "скан"}, litRoom + calm, 2},
		"directed":   {[]string{"смотреть восток", "скан"}, darkHere + calm, 2},
		"quote":      {[]string{"смотреть", "скан"}, "Гость говорит 'Темно хоть глаз выколи...'\n" + calm, 2},
		"only looks": {[]string{"смотреть"}, darkHere + calm, 1},
	} {
		t.Run(name, func(t *testing.T) {
			// An answer must beat the next line, also on a busy computer.
			a := newPacedAgent(t, "", nil, 250*time.Millisecond)
			a.settle(calm)
			for _, line := range c.lines[1:] {
				a.upstream.SetResponse(line, "Хорошо.\n"+calm)
			}
			a.upstream.SetResponse(c.lines[0], c.answer)
			out := a.call("send", args{"session_id": a.id, "commands": c.lines, "wait_ms": 3000})
			if got := a.sent(); !slices.Equal(got, c.lines[:c.sent]) || out.Queued != c.sent || out.TimedOut {
				t.Fatalf("the game received %v, %+v", got, out)
			}
			if c.sent == len(c.lines) {
				if out.Batch != nil {
					t.Fatalf("%+v", out.Batch)
				}
				return
			}
			b := out.Batch
			if b == nil || b.Completed || b.ReplyPending || b.ReplyOutcome != "dark" || !slices.Equal(b.Reasons, []string{"dark"}) ||
				!slices.Equal(b.Sent, c.lines[:c.sent]) || !slices.Equal(b.Dropped, c.lines[c.sent:]) || out.QueueDepth != 0 {
				t.Fatalf("%+v", b)
			}
		})
	}
}

// Nobody waits for the answer here, so only the gateway itself can drop the rest.
func TestDarkLookWithoutWaiting(t *testing.T) {
	calm := prompt(80, 50, "")
	for name, c := range map[string]struct {
		answer string
		want   []string
	}{
		"dark": {darkHere + calm, []string{"смотреть", "зажечь лампа"}},
		"lit":  {litRoom + calm, []string{"смотреть", "скан", "запад", "зажечь лампа"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newPacedAgent(t, "", nil, 250*time.Millisecond)
			a.settle(calm)
			a.upstream.SetResponse("смотреть", c.answer)
			out := a.call("send", args{"session_id": a.id, "commands": []string{"смотреть", "скан", "запад"}, "wait_ms": 0})
			if out.Queued != 3 || out.Batch != nil {
				t.Fatalf("%+v", out)
			}
			// A later send is a decision of its own and keeps its turn.
			a.call("send", args{"session_id": a.id, "command": "зажечь лампа", "wait_ms": 0})
			var got []string
			for deadline := time.Now().Add(5 * time.Second); !slices.Contains(got, "зажечь лампа") && time.Now().Before(deadline); {
				got = append(got, a.sent()...)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("the game received %v", got)
			}
			if out := a.call("read", args{}); out.QueueDepth != 0 {
				t.Fatalf("%d lines left", out.QueueDepth)
			}
		})
	}
}
