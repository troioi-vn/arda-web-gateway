package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	waves = "Вы терЯете силы в борьбе с волнами!"
	swim  = "Вы поплыли на юг."
	flee  = "Вы убегаете из битвы, потерЯв 55 очков опыта."
)

func TestWaitAndStopOnHazards(t *testing.T) {
	for _, tc := range []struct{ kind, line string }{
		{"in_water", waves}, {"in_water", "Вы терЯете силы и идете ко дну!"}, {"swimming", swim}, {"fled", flee},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			a := newAgent(t)
			calm := prompt(52, 32, "")
			cursor := a.settle(room("Берег.") + calm)
			conditions := args{tc.kind: true}
			wait := args{"after": cursor, "until": conditions, "wait_ms": 2000}
			pending := make(chan readResult, 1)
			go func() {
				out, err := a.try("read", wait)
				if err != nil {
					t.Error(err)
				}
				pending <- out
			}()
			a.settle("\nГость говорит '" + tc.line + "'" + calm + "\n" + tc.line)
			select {
			case out := <-pending:
				t.Fatalf("quote or partial line woke reader %+v", out.Wake)
			default:
			}
			a.push("\n")
			out := <-pending
			a.wantWake(out, false, tc.kind)
			if !strings.EqualFold(out.Wake.Detail, tc.line) || len(out.Unread.Events) != 1 || out.Unread.Events[0].Kind != tc.kind {
				t.Fatalf("missing alert: %+v %+v", out.Wake, out.Unread)
			}
			// Only matching unread water blocks admission. An unconditional
			// rescue remains available, and fled still watches for new events.
			a.settle(calm)
			a.upstream.SetResponse("вверх", "Хорошо."+calm)
			in := args{"session_id": a.id, "command": "вверх", "stop_on": conditions, "wait_ms": 1400}
			if tc.kind != "fled" {
				blocked := a.call("send", in)
				b := blocked.Batch
				if len(b.Sent) != 0 || b.Completed || b.ReplyPending || !slices.Equal(b.Dropped, []string{"вверх"}) ||
					!slices.Equal(b.Water, []waterStop{{Kind: tc.kind, ID: 1, Cursor: out.Cursor, UnreadAtStart: true}}) {
					t.Fatalf("unexpected admission %+v", b)
				}
				delete(in, "stop_on")
			}
			rescue := a.call("send", in)
			if rescue.Batch != nil && !rescue.Batch.Completed || rescue.Unread.Through != 1 || rescue.Queued != 1 {
				t.Fatal(rescue.Batch)
			}
			a.call("ack", args{"session_id": a.id, "through": 1})
			a.wantWake(a.call("read", wait), false, tc.kind)
			a.upstream.SetResponse("где", "\n"+tc.line+calm)
			report := a.call("send", args{"session_id": a.id, "commands": []string{"где", "скан"}, "stop_on": conditions, "wait_ms": 1400}).Batch
			if !report.ReplyPending || report.ReadAfter == nil || !slices.Equal(report.Reasons, []string{tc.kind}) || !slices.Equal(report.Dropped, []string{"скан"}) || !slices.Equal(a.sent(), []string{"вверх", "где"}) {
				t.Fatalf("ambient warning counted as reply: %+v", report)
			}
		})
	}
}

func TestHazardsAlongsideFightAndRoomChange(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(room("Берег.") + prompt(100, 95, ""))
	a.settle("\n" + swim + "\n\nИзлучина реки.\nВыходы: юг.\nБобер строит плотину.\n" + waves + prompt(52, 32, cub))
	out := a.call("read", args{"after": cursor, "until": args{"fight_starts": true, "swimming": true, "in_water": true}})
	a.wantWake(out, false, "fight_starts", "swimming", "in_water")
	if out.LastRoomChange == nil || out.LastRoomChange.To != "Излучина реки." || len(out.State.Room.Contents) != 1 || len(out.Unread.Events) != 2 {
		t.Fatalf("wrong room or alerts: %+v %+v", out.State.Room, out.Unread)
	}
}

func TestWaterAfterLastAnswer(t *testing.T) {
	a := newAgent(t)
	calm := prompt(112, 80, "")
	a.settle(calm)
	a.upstream.SetResponse("где", zonePage+calm)
	a.upstream.SetResponse("скан", "Осмотр."+calm)
	pending := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "commands": []string{"где", "скан"}, "stop_on": args{"in_water": true}, "wait_ms": 2000})
		if err != nil {
			t.Error(err)
		}
		pending <- out
	}()
	for _, step := range []string{"где", "скан"} {
		if a.upstream.WaitCommand(t, time.Second) != step {
			t.Fatal("out of order")
		}
	}
	time.Sleep(85 * time.Millisecond)
	a.push("\n" + waves + prompt(112, 62, ""))
	b := (<-pending).Batch
	if b.Completed || b.ReplyPending || len(b.Sent) != 2 || len(b.Dropped) != 0 || !slices.Equal(b.Reasons, []string{"in_water"}) {
		t.Fatalf("missed tail: %+v", b)
	}
}

func TestWaterPreflightAndRacingAck(t *testing.T) {
	a := newAgent(t)
	calm := prompt(100, 90, "")
	a.settle(calm)
	before := a.call("read", args{})
	if before.WaterAck == nil || *before.WaterAck != 0 {
		t.Fatal("missing initial zero checkpoint")
	}
	first := a.settle(swim + "\n" + calm)
	a.call("ack", args{"session_id": a.id, "through": 1})
	in := args{"session_id": a.id, "command": "с ю", "stop_on": args{"swimming": true, "in_water": true}, "wait_ms": 1500, "water_ack": *before.WaterAck}
	check := func(want []waterStop) {
		t.Helper()
		out := a.call("send", in)
		b := out.Batch
		if out.Queued != 0 || b.Completed || b.ReplyPending || len(b.Sent) != 0 || !slices.Equal(b.Dropped, []string{"с", "ю"}) || !slices.Equal(b.Water, want) {
			t.Fatalf("%+v", b)
		}
	}
	check([]waterStop{{"swimming", 1, first, true}})
	in["water_ack"] = 999 // No client can skip an unacknowledged warning.
	c := a.settle(waves + "\n" + waves + "\n" + calm)
	a.call("ack", args{"session_id": a.id, "through": 2})
	check([]waterStop{{"in_water", 3, c, true}})
	delete(in, "water_ack")
	check([]waterStop{{"in_water", 3, c, true}})
	a.call("ack", args{"session_id": a.id, "through": 3})
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	for _, d := range []string{"с", "ю"} {
		a.upstream.SetResponse(d, room("Берег.")+calm)
	}
	in["water_ack"] = *a.call("read", args{}).WaterAck
	if b := a.call("send", in).Batch; !b.Completed || !slices.Equal(a.sent(), []string{"с", "ю"}) {
		t.Fatal(b)
	}
}

func TestWaterSurvivesOverflowButNotReconnect(t *testing.T) {
	a := newAgent(t)
	calm := prompt(100, 90, "")
	c := a.settle(calm + swim + "\n")
	a.settle(strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 18) + calm)
	in := args{"session_id": a.id, "command": "смотреть", "stop_on": args{"swimming": true}, "wait_ms": 1800}
	out := a.call("send", in)
	if b := out.Batch; len(b.Sent) != 0 || !slices.Equal(b.Water, []waterStop{{"swimming", 1, c, true}}) ||
		out.Unread.Dropped == 0 || len(out.Unread.EvictedWater) != 1 || out.Unread.EvictedWater[0].Line != swim {
		t.Fatalf("%+v %+v", b, out.Unread)
	}
	a.upstream.SetResponse("смотреть", room("Зал.")+calm)
	in["stop_on"] = args{"in_water": true}
	if b := a.call("send", in).Batch; !b.Completed {
		t.Fatal(b)
	}
	a.call("disconnect", args{"session_id": a.id})
	id := a.call("connect", args{}).SessionID
	in["stop_on"] = args{"swimming": true, "in_water": true}
	if _, err := a.try("send", in); err == nil {
		t.Fatal("old session accepted")
	}
	in["session_id"] = id
	r := a.call("send", in)
	if !r.Batch.Completed || r.Unread.Through != 0 || !slices.Equal(a.sent(), []string{"смотреть", "смотреть"}) {
		t.Fatal(r.Batch)
	}
}

func TestWaterInterruptsLookBeforePrompt(t *testing.T) {
	a := newAgent(t)
	start := a.settle(restPrompt)
	a.upstream.SetResponse("смотреть", "\n"+swim+"\n"+waves+"\n")
	r := a.call("send", args{"session_id": a.id, "commands": []string{"смотреть", "юг"}, "stop_on": args{"swimming": true, "in_water": true}, "wait_ms": 2000})
	b := r.Batch
	if !b.ReplyPending || b.ReadAfter == nil || *b.ReadAfter != start || len(b.Water) != 2 || b.Water[0].UnreadAtStart || b.Water[1].ID != 2 || !slices.Equal(b.Sent, []string{"смотреть"}) {
		t.Fatalf("%+v", b)
	}
	a.settle(room("Берег.") + restPrompt[:12])
	partial := a.call("read", args{"after": *b.ReadAfter, "wait_ms": 80, "min_prompts": 1})
	if !partial.TimedOut || !partial.State.Room.Partial || partial.PromptCount != 0 {
		t.Fatalf("%+v", partial)
	}
	a.push(restPrompt[12:])
	final := a.call("read", args{"after": *b.ReadAfter, "wait_ms": 1500, "min_prompts": 1})
	if final.TimedOut || final.PromptCount != 1 || final.State.Room.Partial || !strings.Contains(final.Text, "Берег.") || !slices.Equal(a.sent(), b.Sent) {
		t.Fatal(final)
	}
}

func TestPendingRecoveryBoundaries(t *testing.T) {
	for name, reply := range map[string]string{
		"truncated":     strings.Repeat(strings.Repeat("x", 400)+"\n", 96),
		"private_input": "Password: ",
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(restPrompt)
			a.upstream.SetResponse("смотреть", reply)
			r := a.call("send", args{"session_id": a.id, "command": "смотреть", "stop_on": args{}, "wait_ms": 900})
			if b := r.Batch; !b.ReplyPending || b.ReadAfter != nil || b.RecoveryUnavailable != name || !slices.Equal(a.sent(), []string{"смотреть"}) {
				t.Fatalf("%s: %+v", name, b)
			}
		})
	}
}
