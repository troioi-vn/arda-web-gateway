package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
)

// Drive each reply over the simulated socket so identical commands can
// receive different responses. Leave the last actual send unanswered.
func stopBeforeLastReply(a *agent, steps, replies []string, extra string) *batchReport {
	a.Helper()
	a.settle(room("Начало.") + cancelPrompt)
	for _, step := range steps {
		a.upstream.SetResponse(step, "")
	}
	done := make(chan readResult, 1)
	go func() {
		r, err := a.try("send", args{"session_id": a.id, "commands": steps, "wait_ms": 550, "stop_on": args{"move_blocked": true, "in_water": true}})
		if err != nil {
			a.Error(err)
		}
		done <- r
	}()
	for i, want := range steps[:len(replies)+1] {
		if got := a.upstream.WaitCommand(a.T, time.Second); got != want {
			a.Fatalf("wanted %q got %q", want, got)
		}
		if i < len(replies) {
			if i == 0 {
				time.Sleep(60 * time.Millisecond)
			}
			a.push(replies[i] + cancelPrompt)
		} else if extra != "" {
			a.push(extra)
		}
	}
	r := <-done
	b := r.Batch
	n := len(replies) + 1
	if !r.TimedOut || !b.ReplyPending || b.Completed || b.ReplyOutcome != "" || !slices.Equal(b.Sent, steps[:n]) || !slices.Equal(b.Dropped, steps[n:]) {
		a.Fatalf("unexpected stop: %+v", b)
	}
	d := b.Timing
	if d == nil || d.Step != n || d.PriorMS < 50 || d.BeforeSendMS < 0 || d.AwaitMS <= 0 || d.PriorMS+d.BeforeSendMS+d.AwaitMS < 547 {
		a.Fatalf("unexpected timing: %+v", d)
	}
	return b
}

const stoneFailure = "Камешек закатилсЯ в вашу обувь и помешал сосредоточитьсЯ."
const coughLine = "Вы закашлЯлись на середине фразы, заклинание сорвано..."
const swimEnded = "Ваше тело отЯжелело...\n"
const fizzleLine = "На середине фразы волшебнаЯ сила покинула вас."
const noMagic = "Вы не находитесь под действием какой-либо магии."

func TestBatchLateRecall(t *testing.T) {
	for _, tc := range []struct{ name, reply, outcome string }{
		{"already", alreadyLine, "recall_already"},
		{"blind", blindLine, "recall_unconfirmed"},
		{"ambient blind", "\n" + blindLine, ""},
		{"quoted blind", "Гость говорит 'Ваши глаза ничего не видЯт!'\n", ""},
		{"quoted already", "Гость говорит 'Вы уже на месте.'\n", ""},
		{"mixed already", alreadyLine + room("Сад."), ""},
		{"mixed blind", blindLine + alreadyLine, ""},
		{"fresh room", room("Дом."), "recall_room"},
		{"blocked", "\n" + recallDenied + "\n", "recall_blocked"},
		{"stone", stoneFailure + "\n", "recall_fizzled"},
		{"quoted stone", "Гость говорит '" + stoneFailure + "'\n", ""},
		{"ambient stone", "\n" + stoneFailure + "\n", ""},
		{"fizzle", fizzleLine + "\n", "recall_fizzled"},
		{"cough", coughLine + "\n", "recall_fizzled"},
		{"cough and expired spell", coughLine + "\n" + swimEnded, "recall_fizzled"},
		{"expired spell", swimEnded, ""},
		{"expired spell and cough", swimEnded + coughLine + "\n", ""},
		{"quoted cough", "Гость говорит '" + coughLine + "'\n", ""},
		{"cough and speech", coughLine + "\nГость говорит 'Привет.'\n", ""},
		{"cough and room", coughLine + "\n" + swimEnded + room("Двор."), ""},
		{"generic fizzle", "Не удалось.\n", ""},
		{"quoted fizzle", "Гость говорит '" + fizzleLine + "'\n", ""},
		{"mixed fizzle", fizzleLine + "\n" + room("Камень."), ""},
		{"ambient fizzle", "\n" + fizzleLine + "\n", ""},
		{"generic", "Ничего не произошло.\n", ""},
		{"quoted", "Гость говорит '" + recallDenied + "'\n", ""},
		{"ambient", "\n" + room("Рынок."), ""},
		{"conflict", recallDenied + "\n" + room("Двор."), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgentForCharacter(t, "Странник")
			steps := []string{"открыть запад", "запад", "запад", recallCmd}
			b := stopBeforeLastReply(a, steps, []string{"Вы открываете дверь.\n", room("Роща."), room("Тропа.")}, "")
			if b.ReplyToken == "" || b.Timing.Phase != "no_output" {
				t.Fatal(b)
			}
			in := args{"reply_token": b.ReplyToken, "wait_ms": 90}
			a.settle("\n" + cancelPrompt + "Другой ответ.\n" + cancelPrompt + tc.reply + cancelPrompt[:10])
			if r := a.call("read", in); !r.TimedOut || r.ReplyStatus != "pending" || r.ReplyOutcome != "" || strings.Contains(r.Text, "Тропа.") {
				t.Fatal(r)
			}
			a.settle(cancelPrompt[10:])
			want := "matched"
			if tc.outcome == "" {
				want = "pending"
			}
			for range 2 {
				r := a.call("read", in)
				if r.ReplyStatus != want || r.ReplyOutcome != tc.outcome || strings.Contains(r.Text, "Роща.") {
					t.Fatal(r)
				}
			}
			a.upstream.AssertNoCommand(t, 60*time.Millisecond)
		})
	}
}

func TestBatchLateRepeatedDirection(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"запад", "запад", "запад", "юг"}, []string{room("Первый зал."), room("Второй зал.")}, "\n"+cancelPrompt)
	if b.ReplyToken == "" || b.Timing.Phase != "unmatched_prompt" {
		t.Fatal(b)
	}
	in := args{"reply_token": b.ReplyToken, "wait_ms": 80}
	if r := a.call("read", in); r.ReplyStatus != "pending" || !r.TimedOut || r.PromptCount != 1 {
		t.Fatal(r)
	}
	a.push(room("Третий зал.") + cancelPrompt)
	r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 800})
	if r.ReplyStatus != "matched" || r.ReplyOutcome != "room_shown" || r.State.Room.Title != "Третий зал." || strings.Contains(r.Text, "Втор") {
		t.Fatal(r)
	}
	a.upstream.AssertNoCommand(t, 100*time.Millisecond)
}

func TestBatchLateRecallWater(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"север", recallCmd, "юг"}, []string{room("Тропа.")}, "")
	a.push(room("Пруд.") + cancelPrompt + "\n" + swim + "\n")
	r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 1500})
	if r.ReplyStatus != "interrupted" || r.ReplyOutcome != "" || r.Wake == nil || !slices.Contains(r.Wake.Reasons, "swimming") {
		t.Fatal(r)
	}
	a.upstream.AssertNoCommand(t, 90*time.Millisecond)
}

func TestBatchLateUnsupported(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"запад", "зачитать свиток", "юг"}, []string{room("Тропа.")}, "")
	if b.ReplyToken != "" || b.ReplyUnavailable != "unsupported_command" || b.ReadAfter == nil {
		t.Fatal(b)
	}
	a.settle(room("Зал.") + cancelPrompt)
	a.upstream.AssertNoCommand(t, 100*time.Millisecond)
}

func TestImmediateFizzleStopsRecall(t *testing.T) {
	for _, failure := range []string{fizzleLine, "Вы не смогли сконцентрироваться.", "Что-то отвлекло вас, и заклинание не удалось."} {
		t.Run(failure, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Двор.") + cancelPrompt)
			a.upstream.SetResponse(recallCmd, failure+"\n"+cancelPrompt)
			r := a.call("send", args{"session_id": a.id, "commands": []string{recallCmd, "вверх"}, "wait_ms": 1500, "stop_on": args{}})
			if b := r.Batch; b.ReplyPending || b.Completed || !strings.EqualFold(b.Detail, failure) || b.ReplyOutcome != "recall_fizzled" ||
				!slices.Equal(b.Reasons, []string{"move_blocked"}) || !slices.Equal(b.Dropped, []string{"вверх"}) || !r.State.Room.Stale ||
				!slices.Equal(a.sent(), []string{recallCmd}) {
				t.Fatal(b)
			}
		})
	}
}

// The report of 28 December: a spell ran out in the same pulse. Its event must
// survive, whether or not the client also asked to stop on it.
func TestCoughWithExpiredSpell(t *testing.T) {
	for reason, stop := range map[string]args{"move_blocked": {"move_blocked": true}, "effect_expired": {"move_blocked": true, "effect_expired": true}} {
		t.Run(reason, func(t *testing.T) {
			a := newAgent(t)
			a.settle(room("Двор.") + cancelPrompt)
			a.upstream.SetResponse(recallCmd, coughLine+"\n"+swimEnded+"\n"+cancelPrompt)
			r := a.call("send", args{"session_id": a.id, "commands": []string{recallCmd, "вверх"}, "wait_ms": 1500, "stop_on": stop})
			b := r.Batch
			if b.ReplyPending || b.Completed || r.TimedOut || b.ReplyOutcome != "recall_fizzled" || !slices.Equal(b.Reasons, []string{reason}) ||
				!slices.Equal(b.Dropped, []string{"вверх"}) || !slices.Equal(a.sent(), []string{recallCmd}) {
				t.Fatal(b)
			}
			if u := r.Unread; u == nil || len(u.Events) != 1 || u.Events[0].Kind != "effect_expired" || u.Events[0].Effect != "плавать" {
				t.Fatal(r.Unread)
			}
			if r.State.Room == nil || r.State.Room.Title != "Двор." || !r.State.Room.Stale {
				t.Fatal(r.State.Room)
			}
			a.upstream.AssertNoCommand(t, 100*time.Millisecond)
		})
	}
}

func TestStoneFailureThenRecallRoom(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Двор.") + cancelPrompt)
	send := func(answer string) *batchReport {
		a.upstream.SetResponse(recallCmd, answer+cancelPrompt)
		r := a.call("send", args{"session_id": a.id, "command": recallCmd, "wait_ms": 1700, "stop_on": args{}})
		if r.TimedOut || r.Batch.ReplyPending || !slices.Equal(a.sent(), []string{recallCmd}) {
			t.Fatal(r.Batch)
		}
		return r.Batch
	}
	if b := send(" " + stoneFailure + "\n"); b.ReplyOutcome != "recall_fizzled" || b.Completed || !slices.Contains(b.Reasons, "move_blocked") {
		t.Fatal(b)
	}
	if b := send(room("Штаб-квартира Ордена Семилистника.")); b.ReplyOutcome != "recall_room" || !b.Completed {
		t.Fatal(b)
	}
}

func TestOldSpellFailureCannotConfirmRecall(t *testing.T) {
	a := newAgent(t)
	a.settle(room("Двор.") + cancelPrompt)
	const prior = "колд освежить"
	a.upstream.SetResponse(prior, "")
	a.call("send", args{"session_id": a.id, "command": prior})
	if a.upstream.WaitCommand(t, time.Second) != prior {
		t.Fatal("prior missing")
	}
	token := timedStep(a, recallCmd, fizzleLine+"\n"+cancelPrompt, "unmatched_prompt")
	if r := a.call("read", args{"reply_token": token}); r.ReplyStatus != "pending" || r.ReplyOutcome != "" {
		t.Fatal(r)
	}
	// Nor does it say that the recall left us where we were.
	if room := a.call("read", args{}).State.Room; room == nil || room.StaleReason != "recall_unconfirmed" {
		t.Fatal(room)
	}
	a.push(room("Дом.") + cancelPrompt)
	if r := a.call("read", args{"reply_token": token, "wait_ms": 1200}); r.ReplyStatus != "matched" || r.ReplyOutcome != "recall_room" {
		t.Fatal(r)
	}
}

func TestEmptyEffectsInRoute(t *testing.T) {
	for _, prefix := range []string{"", "\n"} {
		t.Run("prefix"+prefix, func(t *testing.T) {
			a := newAgent(t)
			a.settle(cancelPrompt)
			a.upstream.SetResponse("встать", "Вы уже стоите.\n"+cancelPrompt)
			a.upstream.SetResponse("эффекты", prefix+noMagic+"\n"+cancelPrompt)
			a.upstream.SetResponse("вниз", room("Сад.")+cancelPrompt)
			steps := []string{"встать", "эффекты", "вниз"}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fight_starts": true, "move_blocked": true}, "wait_ms": 1600})
			if !r.Batch.Completed || !slices.Equal(a.sent(), steps) || len(r.Unread.Events) != 0 {
				t.Fatal(r.Batch)
			}
			r = a.call("send", args{"session_id": a.id, "command": "эффекты", "stop_on": args{}, "wait_ms": 1600})
			if !r.Batch.Completed || r.Batch.ReplyOutcome != "no_effects" {
				t.Fatal(r.Batch)
			}
		})
	}
}

func TestLateEmptyEffects(t *testing.T) {
	a := newAgent(t)
	b := stopBeforeLastReply(a, []string{"встать", "эффекты", "вниз"}, []string{"Вы уже стоите.\n"}, "\n"+cancelPrompt)
	a.settle("Гость говорит '" + noMagic + "'\n" + cancelPrompt + "\n" + noMagic + "\n" + cancelPrompt[:8])
	in := args{"reply_token": b.ReplyToken, "wait_ms": 250}
	if r := a.call("read", in); r.ReplyStatus != "pending" || !r.TimedOut {
		t.Fatal(r)
	}
	a.push(cancelPrompt[8:])
	if r := a.call("read", in); r.ReplyStatus != "matched" || r.ReplyOutcome != "no_effects" || len(r.Unread.Events) != 0 {
		t.Fatal(r)
	}
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
}

func TestLateConfirmationAfterMove(t *testing.T) {
	for _, tc := range []struct{ command, line, outcome string }{
		{"сохранить", savedLine, "saved"},
		{cancelQuest, cancelLine, "quest_cancelled"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			a := newAgent(t)
			b := stopBeforeLastReply(a, []string{"запад", tc.command, "юг"}, []string{room("Дом.")}, "")
			a.push("\n" + tc.line + "\n" + cancelPrompt)
			if r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 1200}); r.ReplyStatus != "matched" || r.ReplyOutcome != tc.outcome {
				t.Fatal(r)
			}
			a.upstream.AssertNoCommand(t, 100*time.Millisecond)
		})
	}
}

func TestAttackAfterFailedSpell(t *testing.T) {
	const spruce = "<256/271зд 265/380ма 127/259дв 2344214оп Ель:абсолютно здоровa> "
	const tick = "<248/271зд 265/380ма 125/259дв 2338640оп Ель:имеет несколько царапин> "
	for _, tc := range []struct{ name, prefix, strike, why string }{
		{"tick before two prompts", "", "\n" + restPrompt + "\n", "no_reply_block"},
		{"older cast", "\n", "Удар.\n", "earlier_step"},
		{"separate replies", "", "Удар.\n", ""},
		{"unrelated effects", "", "Вы не находитесь под действием какой-либо магии.\n", "incompatible_reply"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(restPrompt)
			const cast = "колд плавать"
			const whip = "колд электрокнут"
			steps := []string{"убить ель", whip, whip, whip}
			a.upstream.SetResponse(cast, tc.prefix+"Вы не смогли сконцентрироваться.\n"+restPrompt)
			prev := a.call("send", args{"session_id": a.id, "command": cast, "wait_ms": 1200})
			a.upstream.SetResponse(steps[0], tc.strike+spruce+"\n"+tick)
			a.upstream.SetResponse(whip, "Удар.\n"+tick)
			wait := 450
			if tc.why == "" {
				wait = 2400
			}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fled": true}, "wait_ms": wait})
			b := r.Batch
			if tc.why == "" {
				if !b.Completed || !slices.Equal(a.sent(), append([]string{cast}, steps...)) {
					t.Fatal(b)
				}
				return
			}
			d := b.Timing
			if !b.ReplyPending || b.Completed || !slices.Equal(b.Sent, steps[:1]) || !slices.Equal(b.Dropped, steps[1:]) || !slices.Equal(a.sent(), []string{cast, steps[0]}) {
				t.Fatal(b)
			}
			if d == nil || d.Phase != "unmatched_prompt" || d.Unmatched != tc.why || d.DispatchCursor == nil || *d.DispatchCursor != prev.Cursor {
				t.Fatalf("timing %+v, previous cursor %d", d, prev.Cursor)
			}
		})
	}
}

func TestBareAttackStopsWithoutConfirmation(t *testing.T) {
	const fight = "<268/271зд 337/380ма 206/259дв 2111043оп КорЯваЯ осина:абсолютно здоровa> "
	const tick = "<265/271зд 337/380ма 205/259дв 2103616оп КорЯваЯ осина:имеет несколько царапин> "
	for _, tc := range []struct {
		name, before, command, reply, want string
		stop                               args
	}{
		{"short target", restPrompt, "убить ель", prompt(90, 70, "Ель:ранена"), "attack_unconfirmed", args{}},
		{"eye attacker", restPrompt, "убить снага", prompt(90, 70, "Снага:ранен"), "attack_unconfirmed", args{}},
		{"slime", restPrompt, "убить слизень", prompt(90, 70, "Слизень:ранен"), "attack_unconfirmed", args{}},
		{"first prompt alone", restPrompt, "убить осина", fight, "attack_unconfirmed", args{"fled": true}},
		{"same packet", restPrompt, "убить осина", fight + "\nВетка осины больно бьет вас по руке.\nУдаром лезвиЯ вы разрезаете корЯвую осину!\n\n" + tick, "attack_unconfirmed", args{"fled": true}},
		{"later text looks direct", restPrompt, "убить осина", fight + "Удар.\n" + tick, "attack_unconfirmed", args{}},
		{"safety first", restPrompt, "убить осина", fight, "fight_starts", args{"fight_starts": true}},
		{"low hp", prompt(268, 206, ""), "убить осина", fight + tick, "hp_below", args{"hp_below": 266}},
		{"different opponent", restPrompt, "убить ель", fight, "wait_expired", args{}},
		{"partial word", restPrompt, "убить сина", fight, "wait_expired", args{}},
		{"already fighting", fight, "убить осина", tick, "wait_expired", args{}},
		{"not an attack", restPrompt, "скан", fight, "wait_expired", args{}},
		{"unknown target", restPrompt, "убить осина", prompt(98, 25, "Кто-то"), "wait_expired", args{}},
		{"tick before combat", restPrompt, "убить осина", restPrompt + fight, "wait_expired", args{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent(t)
			start := a.settle(tc.before)
			a.upstream.SetResponse(tc.command, tc.reply)
			steps := []string{tc.command, "колд электрокнут", "колд электрокнут", "колд электрокнут"}
			r := a.call("send", args{"session_id": a.id, "commands": steps, "wait_ms": 450, "stop_on": tc.stop})
			b := r.Batch
			if !slices.Equal(b.Reasons, []string{tc.want}) || b.Completed || !b.ReplyPending || b.ReplyOutcome != "" ||
				!slices.Equal(b.Dropped, steps[1:]) || !slices.Equal(b.Sent, steps[:1]) || !slices.Equal(a.sent(), steps[:1]) {
				t.Fatalf("%+v %q", b, r.Text)
			}
			if tc.want == "attack_unconfirmed" && (b.ReadAfter == nil || *b.ReadAfter != start || r.TimedOut || b.Timing != nil || b.ReplyToken != "") {
				t.Fatal(b)
			}
		})
	}
}

func chunksOf(parts ...string) []gateway.Chunk {
	var chunks []gateway.Chunk
	for _, s := range parts {
		chunks = append(chunks, gateway.Chunk{Text: s})
	}
	return chunks
}

func TestBareAttackNeedsPublicBaselineAndFreshPrompt(t *testing.T) {
	fight := prompt(250, 66, "Корявая осина:раненa")
	for _, tc := range []struct {
		name              string
		history           []string
		dispatch, private int64
		want              bool
	}{
		{"no baseline", []string{fight}, 0, 0, false},
		{"compact", []string{compactPrompt, fight}, 1, 0, false},
		{"hidden", []string{restPrompt, fight}, 1, 1, false},
		{"split before send", []string{restPrompt, fight[:9], fight[9:]}, 2, 0, false},
		{"split after send", []string{restPrompt, fight[:9], fight[9:]}, 1, 0, true},
		{"prior step", []string{restPrompt, "Ответ.\n" + restPrompt, fight}, 2, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, log := replay(gateway.Output{History: chunksOf(tc.history...), PrivateThrough: tc.private}, 0, nil)
			if got := log.bareAttack("убить осина", tc.dispatch); got != tc.want {
				t.Fatalf("got %v, log %+v", got, log)
			}
		})
	}
}
