package httpapi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"golang.org/x/text/encoding/charmap"
)

func combatReading(hp, mana int) string {
	return fmt.Sprintf("\n<%d/250зд %d/332ма 110/184дв 15000оп Барс:ранен> ", hp, mana)
}

func TestHPBelowStrictAndOptional(t *testing.T) {
	a := newAgent(t)
	check := func(until args, want *int) {
		t.Helper()
		r := a.call("read", args{"until": until, "wait_ms": 65})
		if want == nil {
			if !r.TimedOut || r.Wake != nil {
				t.Fatalf("unexpected wake %+v", r.Wake)
			}
		} else {
			a.wantWake(r, true, "hp_below")
			if r.Wake.LowHP == nil || *r.Wake.LowHP != *want {
				t.Fatal(r.Wake)
			}
		}
	}
	below := args{"hp_below": 150, "fight_ends": true}
	a.settle(room("Лес."))
	check(below, nil) // A room without a prompt has no health or mana.
	for _, hp := range []int{151, 150, 149, 0, -7} {
		a.settle(combatReading(hp, 0))
		if hp < 150 {
			check(below, &hp)
		} else {
			check(below, nil)
		}
		if hp < 0 {
			check(args{"hp_below": 0}, &hp)
		} else {
			check(args{"hp_below": 0}, nil)
		}
		check(args{"fight_ends": true}, nil)
	}
	a.upstream.AssertNoCommand(t, 45*time.Millisecond)
}

func TestHPBelowWindow(t *testing.T) {
	for _, tc := range []struct {
		name, burst string
		reasons     []string
	}{
		{"recovered", combatReading(129, 0) + combatReading(188, 52), []string{"hp_below"}},
		{"fight ends on low", prompt(129, 50, "") + combatReading(188, 52), []string{"hp_below", "fight_ends"}},
		{"second event low", prompt(160, 50, "") + combatReading(129, 0) + combatReading(188, 52), []string{"fight_ends", "hp_below"}},
		{"flight", "\n" + flee + prompt(129, 50, "") + combatReading(188, 52), []string{"hp_below", "fight_ends", "fled"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			cursor := a.settle(combatReading(192, 250))
			a.settle(combatReading(150, 70) + tc.burst)
			until := args{"hp_below": 150, "fight_ends": true, "fled": true}
			r := a.call("read", args{"after": cursor, "until": until, "wait_ms": 1500})
			a.wantWake(r, false, tc.reasons...)
			if r.Wake.LowHP == nil || *r.Wake.LowHP != 129 || r.State.Prompt.HPCurrent != 188 || r.State.Prompt.MACurrent != 52 || r.State.Prompt.MAMax != 332 {
				t.Fatal(r.Wake, r.State)
			}
			for _, in := range []args{{"after": r.Cursor, "until": until, "wait_ms": 60}, {"until": until, "wait_ms": 60}} {
				if next := a.call("read", in); next.Wake != nil || !next.TimedOut {
					t.Fatal(next.Wake)
				}
			}
		})
	}
}

func TestHPBelowSplitAndQuiet(t *testing.T) {
	a := newAgent(t)
	line := combatReading(129, 0)
	cursor := a.settle(combatReading(192, 70) + line[:7])
	a.settle(line[7:] + combatReading(180, 100))
	r := a.call("read", args{"after": cursor, "until": args{"hp_below": 150}})
	a.wantWake(r, false, "hp_below")
	if !strings.Contains(r.Wake.Detail, "129/250") || r.State.Prompt.HPCurrent != 180 {
		t.Fatal(r)
	}
	cursor = r.Cursor
	a.settle(prompt(155, 50, ""))
	pending := make(chan readResult, 1)
	go func() {
		out, err := a.try("read", args{"after": cursor, "wait_ms": 2500, "quiet_ms": 350, "until": args{"hp_below": 150, "fight_ends": true}})
		if err != nil {
			a.Error(err)
		}
		pending <- out
	}()
	time.Sleep(70 * time.Millisecond)
	a.push(combatReading(129, 0) + combatReading(180, 100))
	r = <-pending
	a.wantWake(r, false, "fight_ends", "hp_below")
	if r.Wake.LowHP == nil || *r.Wake.LowHP != 129 || !strings.Contains(r.Wake.Detail, "155/") {
		t.Fatal(r.Wake)
	}
}

func TestHPBelowManaAndPacedBoundary(t *testing.T) {
	a := newAgent(t)
	a.settle(combatReading(150, 50))
	a.upstream.SetResponse("пнуть", "Ответ."+combatReading(149, 0))
	in := args{"session_id": a.id, "commands": []string{"пнуть", "пнуть"}, "stop_on": args{"hp_below": 150}, "wait_ms": 1500}
	r := a.call("send", in)
	if r.Wake != nil || !slices.Equal(r.Batch.Reasons, []string{"hp_below"}) || len(r.Batch.Sent) != 1 || len(r.Batch.Dropped) != 1 || r.State.Prompt.MACurrent != 0 || r.State.Prompt.MAMax != 332 {
		t.Fatal(r.Batch, r.State)
	}
	r = a.call("send", in)
	a.wantWake(r, true, "hp_below")
	if r.Wake.LowHP == nil || *r.Wake.LowHP != 149 {
		t.Fatal(r.Wake)
	}
	if b := r.Batch; len(b.Sent) != 0 || len(b.Dropped) != 2 || !slices.Equal(a.sent(), []string{"пнуть"}) {
		t.Fatal(b)
	}
	a.upstream.SetResponse("очки", "Ответ.\n"+strings.Replace(compactPrompt, "360/360м", "0/420м", 1))
	r = a.call("send", args{"session_id": a.id, "command": "очки", "wait_ms": 1500})
	if p := r.State.Prompt; p.MACurrent != 0 || p.MAMax != 420 || p.EXP != 922288 {
		t.Fatal(p)
	}
	a.wantWake(a.call("read", args{"until": args{"hp_below": 246}}), true, "hp_below")
}

func TestHPBelowPrivateUnknownAndReconnect(t *testing.T) {
	a := newAgent(t)
	wait := args{"until": args{"hp_below": 150}, "wait_ms": 80}
	a.settle(combatReading(129, 1))
	a.settle("\n" + unsupported)
	r := a.call("read", wait)
	a.wantWake(r, false, "unsupported_prompt")
	if r.State.Prompt != nil {
		t.Fatal(r.State.Prompt)
	}
	a.settle(combatReading(125, 10) + "\nPassword: ")
	r = a.call("read", wait)
	if !r.PrivateInput || r.Wake != nil || r.State.Prompt != nil {
		t.Fatal(r.Wake, r.State)
	}
	private, err := charmap.Windows1251.NewEncoder().String(combatReading(77, 88))
	if err != nil {
		t.Fatal(err)
	}
	a.upstream.connMu.Lock()
	_, err = a.upstream.conn.Write([]byte("\xff\xfb\x01" + private + "\xff\xfc\x01"))
	a.upstream.connMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	a.settle("\nМеню.\n")
	if r = a.call("read", wait); r.Wake != nil || !r.TimedOut || r.State.Prompt != nil {
		t.Fatal(r.Wake, r.State)
	}
	a.settle(combatReading(120, 20))
	a.wantWake(a.call("read", wait), true, "hp_below")
	a.call("disconnect", args{"session_id": a.id})
	a.id = a.call("connect", args{}).SessionID
	if r = a.call("read", wait); r.Wake != nil || !r.TimedOut || r.State != nil {
		t.Fatal(r)
	}
}

func TestHPBelowOneChunkAndEverySplit(t *testing.T) {
	initial := combatReading(192, 310)
	burst := combatReading(129, 0) + combatReading(188, 12)
	for i := 0; i <= len(burst); i++ {
		o := gateway.Output{History: chunksOf(initial, burst[:i], burst[i:])}
		w, _ := replay(o, 1, []condition{hpBelow(150)})
		if w == nil || w.LowHP == nil || *w.LowHP != 129 || w.AlreadyTrue || !strings.Contains(w.Detail, "129/250") {
			t.Fatalf("split %d: %+v", i, w)
		}
	}
}

func TestHPBelowPrivatePrefix(t *testing.T) {
	line := combatReading(125, 77)
	o := gateway.Output{PrivateThrough: 1, History: chunksOf(line[:7], line[7:])}
	if w, _ := replay(o, 1, []condition{hpBelow(150)}); w != nil {
		t.Fatal("private prefix woke reader", w)
	}
}

func TestHPBelowWhenPromptScrolledAway(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(combatReading(129, 0))
	// A pause in a loaded machine is not the end of the output, so wait for the marker.
	a.push(strings.Repeat("test output\n", 3100) + "end of output\n")
	seen := ""
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(seen, "end of output"); {
		if time.Now().After(deadline) {
			t.Fatal("the pushed output never arrived whole")
		}
		part := a.call("read", args{"after": cursor, "wait_ms": 1000, "quiet_ms": 40})
		seen, cursor = seen+part.Text, part.Cursor
	}
	r := a.call("read", args{"until": args{"hp_below": 150}, "wait_ms": 500})
	a.wantWake(r, true, "hp_below")
	if r.Wake.LowHP == nil || *r.Wake.LowHP != 129 || r.Wake.Detail != "" || r.State.Prompt.MACurrent != 0 {
		t.Fatal(r.Wake)
	}
}

func TestHPBelowWaitEndsAtDisconnect(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(combatReading(192, 52))
	old := a.id
	pending := make(chan readResult, 1)
	go func() {
		r, err := a.try("read", args{"after": cursor, "wait_ms": 4000, "until": args{"hp_below": 150}})
		if err != nil {
			a.Error(err)
		}
		pending <- r
	}()
	a.upstream.AssertNoCommand(t, 100*time.Millisecond)
	a.call("disconnect", args{"session_id": old})
	a.upstream.connMu.Lock()
	a.upstream.conn = nil
	a.upstream.connMu.Unlock()
	a.id = a.call("connect", args{}).SessionID
	a.settle(combatReading(40, 10))
	r := <-pending
	if r.Connected || r.SessionID != old || r.Wake == nil || r.Wake.LowHP != nil || !slices.Equal(r.Wake.Reasons, []string{"disconnected"}) {
		t.Fatal(r)
	}
	a.wantWake(a.call("read", args{"until": args{"hp_below": 150}}), true, "hp_below")
}

func TestInitialHPWithUnreadWater(t *testing.T) {
	a := newAgent(t)
	a.settle(prompt(85, 0, "") + waves + "\n")
	r := act(a, 1200, args{"hp_below": 170, "in_water": true}, "юг", "юг")
	a.wantWake(r, true, "hp_below")
	if r.Wake.LowHP == nil || *r.Wake.LowHP != 85 || len(r.Batch.Sent) != 0 || !slices.Contains(r.Batch.Reasons, "in_water") || !slices.Contains(r.Batch.Reasons, "hp_below") || len(r.Batch.Water) != 1 {
		t.Fatal(r.Batch, r.Wake)
	}
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
}

func TestUnknownHPBeforePacedSend(t *testing.T) {
	a := newAgent(t)
	a.upstream.SetResponse("смотреть", room("Двор.")+prompt(170, 50, ""))
	r := act(a, 1200, args{"hp_below": 170}, "смотреть")
	if r.Wake != nil || !r.Batch.Completed || !slices.Equal(a.sent(), []string{"смотреть"}) {
		t.Fatal(r.Batch, r.Wake)
	}
}

// An earlier incomplete page cannot answer a new look. No public HP has
// been measured yet, so hp_below must not block dispatch or claim the stop.
func TestIncompletePageBeforeFirstHP(t *testing.T) {
	a := newAgent(t)
	a.settle("Добро пожаловать.\n")
	a.upstream.SetResponse("смотреть", room("Двор.")+prompt(170, 50, ""))
	r := act(a, 550, args{"hp_below": 170}, "смотреть", "юг")
	if r.Wake != nil || !r.Batch.ReplyPending || !slices.Equal(r.Batch.Reasons, []string{"wait_expired"}) || !slices.Equal(a.sent(), []string{"смотреть"}) || !slices.Equal(r.Batch.Dropped, []string{"юг"}) {
		t.Fatal(r.Batch, r.Wake)
	}
}
