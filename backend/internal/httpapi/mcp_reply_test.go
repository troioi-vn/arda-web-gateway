package httpapi

import (
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"slices"
	"strings"
	"testing"
	"time"
)

const effectsPage = "\nВы находитесь под действием эффектов:\nплавать\n"

func timedStep(a *agent, command, response, phase string) string {
	a.Helper()
	a.upstream.SetResponse(command, response)
	out := a.call("send", args{"session_id": a.id, "command": command, "stop_on": args{}, "wait_ms": 300})
	b := out.Batch
	if !out.TimedOut || !b.ReplyPending || b.ReplyToken == "" || b.Timing == nil || b.Timing.Phase != phase ||
		b.Timing.BeforeSendMS+b.Timing.AwaitMS < 298 || b.Timing.AwaitMS < 0 {
		a.Fatalf("unexpected timeout: %+v, timing: %+v", b, b.Timing)
	}
	return b.ReplyToken
}

func TestEffectsAfterBlankLine(t *testing.T) {
	a := newAgentForCharacter(t, "Странник")
	a.settle(compactPrompt)
	a.upstream.SetResponse("смотреть", room("Роща.")+compactPrompt)
	a.upstream.SetResponse("эффекты", effectsPage+compactPrompt)
	for _, cmd := range []string{"смотреть", "эффекты", "смотреть"} {
		got := a.call("send", args{"session_id": a.id, "command": cmd, "stop_on": args{}, "wait_ms": 1200})
		if !got.Batch.Completed || got.Batch.Timing != nil || got.Batch.ReplyToken != "" {
			t.Fatal(got.Batch)
		}
	}
}

func TestFollowOneStep(t *testing.T) {
	for _, tc := range []struct{ cmd, early, phase, reply string }{
		{"смотреть", "", "no_output", room("Роща.")},
		{"эффекты", "\n" + compactPrompt, "unmatched_prompt", effectsPage},
		{"север", room("Роща.") + compactPrompt[:12], "no_prompt", ""},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			a := newAgent(t)
			a.settle(compactPrompt)
			token := timedStep(a, tc.cmd, tc.early, tc.phase)
			if tc.reply != "" {
				a.settle("Гость говорит 'Вы находитесь под действием эффектов:'\n" + compactPrompt + "Другой ответ.\n" + compactPrompt + "\n" + room("Издали.") + compactPrompt + tc.reply + compactPrompt[:12])
			}
			r := a.call("read", args{"reply_token": token, "wait_ms": 60})
			if !r.TimedOut || r.ReplyStatus != "pending" {
				t.Fatal(r)
			}
			a.push(compactPrompt[12:])
			for range 2 {
				r = a.call("read", args{"reply_token": token, "wait_ms": 1200})
				if r.TimedOut || r.ReplyStatus != "matched" || !strings.Contains(r.Text, compactPrompt) {
					t.Fatal(r)
				}
			}
			if got := a.sent(); !slices.Equal(got, []string{tc.cmd}) {
				t.Fatal(got)
			}
		})
	}
}

func TestFollowBoundaries(t *testing.T) {
	for _, mode := range []string{"private", "reconnect", "truncated", "other send", "water", "fight"} {
		t.Run(mode, func(t *testing.T) {
			a := newAgent(t)
			a.settle(compactPrompt)
			token := timedStep(a, "смотреть", "", "no_output")
			for _, bad := range []args{{"reply_token": token, "after": 1}, {"reply_token": token, "until": args{}}, {"reply_token": token, "min_prompts": 1}, {"reply_token": ""}} {
				if _, err := a.try("read", bad); err == nil {
					t.Fatal("accepted", bad)
				}
			}
			in := args{"reply_token": token, "wait_ms": 1800}
			switch mode {
			case "private":
				a.settle("Password: ")
				a.settle("\n" + room("Двор.") + compactPrompt)
			case "reconnect":
				a.call("disconnect", args{"session_id": a.id})
				a.call("connect", args{})
			case "truncated":
				a.settle(strings.Repeat(strings.Repeat("x", 400)+"\n", 96))
			default:
				done := make(chan readResult, 1)
				go func() {
					r, err := a.try("read", in)
					if err != nil {
						a.Error(err)
					}
					done <- r
				}()
				if got := a.upstream.WaitCommand(t, time.Second); got != "смотреть" {
					t.Fatal(got)
				}
				a.upstream.AssertNoCommand(t, 50*time.Millisecond)
				switch mode {
				case "other send":
					a.upstream.SetResponse("юг", "")
					a.call("send", args{"session_id": a.id, "command": "юг"})
				case "water":
					a.push("\n" + swim + "\n")
				case "fight":
					a.push("\n" + prompt(97, 82, "Жук:ранен"))
				}
				select {
				case r := <-done:
					if mode != "other send" {
						if r.ReplyStatus != "interrupted" || r.Wake == nil || r.TimedOut {
							t.Fatal(r)
						}
						if mode == "water" {
							a.call("ack", args{"session_id": a.id, "through": r.Unread.Through})
							if again := a.call("read", in); again.ReplyStatus != "interrupted" || !slices.Contains(again.Wake.Reasons, "swimming") {
								t.Fatal(again)
							}
						}
						return
					}
					if r.ReplyStatus != "unavailable" || r.Text != "" {
						t.Fatal(r)
					}
					a.settle(room("Двор.") + compactPrompt)
				case <-time.After(950 * time.Millisecond):
					t.Fatal("waiter failed to wake")
				}
			}
			r := a.call("read", in)
			if r.ReplyStatus != "unavailable" || r.Text != "" || r.State != nil || r.PromptCount != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestTimeoutBeforeDispatchAndBrowserOvertake(t *testing.T) {
	t.Parallel()
	up := newFakeUpstream(t)
	defer up.Close()
	log, logs := newTestLogger()
	m := gateway.NewManager(300*time.Millisecond, 10, log, gateway.NewMetrics(), nil, nil)
	st, err := m.Connect("127.0.0.1", up.Port())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	var p pacedBatches
	in := sendInput{SessionID: st.SessionID, StopOn: &stopInput{}, WaitMS: 40}
	cmd := "эффекты"
	up.SetResponse(cmd, "")
	r, err := p.pacedTurn(t.Context(), m, stubStateSnapshotter{}, in, []string{cmd})
	if err != nil || !r.TimedOut || r.Batch.Timing == nil || r.Batch.Timing.Phase != "not_sent" || r.Batch.Timing.AwaitMS != 0 ||
		r.Batch.ReplyToken != "" || !slices.Equal(r.Batch.Dropped, []string{cmd}) {
		t.Fatalf("unexpected queue timeout: %+v %v", r.Batch, err)
	}
	up.AssertNoCommand(t, 320*time.Millisecond)
	in.WaitMS = 460
	r, err = p.pacedTurn(t.Context(), m, stubStateSnapshotter{}, in, []string{cmd})
	if err != nil || !r.TimedOut || r.Batch.ReplyToken == "" || r.Batch.Timing.Phase != "no_output" {
		t.Fatalf("unexpected dispatch timeout: %+v %v", r.Batch, err)
	}
	if up.WaitCommand(t, time.Second) != cmd {
		t.Fatal("missing step")
	}
	up.SetResponse("юг", "")
	if _, err := m.EnqueueBrowser(st.SessionID, "юг", false); err != nil {
		t.Fatal(err)
	}
	if up.WaitCommand(t, time.Second) != "юг" {
		t.Fatal("missing browser line")
	}
	recovered := readTurn(t.Context(), m, stubStateSnapshotter{}, readInput{After: r.Cursor, follow: p.late.Load()}, "")
	if recovered.ReplyStatus != "unavailable" || recovered.Cursor != r.Cursor || recovered.Text != "" {
		t.Fatal(recovered)
	}
	m.Disconnect()
	if strings.Contains(logs.String(), cmd) || strings.Contains(logs.String(), r.Batch.ReplyToken) {
		t.Fatal("command or recovery token in logs")
	}
}

func TestFollowCannotClaimEarlierRoom(t *testing.T) {
	a := newAgent(t)
	a.settle(compactPrompt)
	a.upstream.SetResponse("север", "")
	a.call("send", args{"session_id": a.id, "command": "север"})
	if a.upstream.WaitCommand(t, time.Second) != "север" {
		t.Fatal("missing movement")
	}
	token := timedStep(a, "смотреть", room("Двор.")+compactPrompt, "unmatched_prompt")
	if r := a.call("read", args{"reply_token": token}); r.ReplyStatus != "pending" || r.PromptCount != 1 {
		t.Fatal(r)
	}
	a.push(room("Зал.") + compactPrompt)
	if r := a.call("read", args{"reply_token": token, "wait_ms": 1000}); r.ReplyStatus != "matched" || r.PromptCount != 2 {
		t.Fatal(r)
	}
}
