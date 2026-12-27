package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/athanasius/arda-web-gateway/backend/internal/gateway"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/text/encoding/charmap"
)

type args = map[string]any

// agent is an MCP client playing against a simulated game.
type agent struct {
	*testing.T
	upstream *fakeUpstream
	client   *mcp.ClientSession
	url, id  string
}

func newAgent(t *testing.T) *agent {
	return newAgentForCharacter(t, "")
}

func newAgentForCharacter(t *testing.T, name string) *agent { return newAgentWithCatalog(t, name, nil) }

func newAgentWithCatalog(t *testing.T, name string, rules *catalog.Store) *agent {
	t.Helper()
	return newPacedAgent(t, name, rules, 10*time.Millisecond)
}

// newPacedAgent sets the pause between two lines of the queue.
func newPacedAgent(t *testing.T, name string, rules *catalog.Store, interval time.Duration) *agent {
	t.Helper()
	t.Parallel()
	a := &agent{T: t, upstream: newFakeUpstream(t)}
	t.Cleanup(a.upstream.Close)
	cfg := config.Config{MUDHost: "127.0.0.1", MUDPort: a.upstream.Port(), QueueSendInterval: interval, CharacterName: name}
	server := httptest.NewServer(NewRouterWithCatalog(cfg, slog.New(slog.DiscardHandler), rules))
	t.Cleanup(server.Close)
	a.url = server.URL
	var err error
	a.client, err = mcp.NewClient(&mcp.Implementation{Name: "arda-test", Version: "1"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.client.Close() })
	a.id = a.call("connect", args{}).SessionID
	return a
}

func (a *agent) try(name string, in args) (readResult, error) {
	res, err := a.client.CallTool(context.Background(), &mcp.CallToolParams{Name: "arda_" + name, Arguments: in})
	if err != nil {
		return readResult{}, err
	}
	if res.IsError {
		return readResult{}, fmt.Errorf("tool error: %v", res.Content[0].(*mcp.TextContent).Text)
	}
	var out readResult
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(data, &out)
}

func (a *agent) call(name string, in args) readResult {
	a.Helper()
	out, err := a.try(name, in)
	if err != nil {
		a.Fatal(err)
	}
	return out
}

// push sends output nobody asked for.
func (a *agent) push(text string) {
	a.Helper()
	data, err := charmap.Windows1251.NewEncoder().String(text)
	if err != nil {
		a.Fatal(err)
	}
	// The upstream accepts the connection in its own goroutine.
	for range 200 {
		a.upstream.connMu.Lock()
		conn := a.upstream.conn
		a.upstream.connMu.Unlock()
		if conn != nil {
			if _, err := io.WriteString(conn, data); err != nil {
				a.Fatal(err)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.Fatal("no upstream connection")
}

// settle pushes text and returns the cursor once it has arrived.
func (a *agent) settle(text string) int64 {
	a.Helper()
	before := a.call("read", args{}).Cursor
	a.push(text)
	return a.call("read", args{"after": before, "wait_ms": 3000, "quiet_ms": 40}).Cursor
}

func (a *agent) sent() []string {
	var got []string
	for {
		select {
		case c := <-a.upstream.commands:
			got = append(got, c.command)
		case <-time.After(60 * time.Millisecond):
			return got
		}
	}
}

func prompt(hp, mv int, fight string) string {
	if fight != "" {
		fight = " " + fight
	}
	return fmt.Sprintf("\n<%d/126зд 100/100ма %d/140дв 100оп%s> ", hp, mv, fight)
}

func (a *agent) wantWake(out readResult, already bool, reasons ...string) {
	a.Helper()
	if out.Wake == nil || !slices.Equal(out.Wake.Reasons, reasons) || out.Wake.AlreadyTrue != already || out.TimedOut {
		a.Fatalf("want %v already=%v, got wake %+v in %+v", reasons, already, out.Wake, out)
	}
}

const cub = "Волчонок:почти мертв"

func TestUntilSeesEventsBetweenCalls(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(prompt(31, 50, ""))
	// The fight comes and goes before the agent reads again.
	a.push("\nОстрыми зубами волчонок ранит вас!\n" + prompt(20, 50, cub))
	a.push("\nВолчонок уходит на север.\n" + prompt(20, 50, ""))
	out := a.call("read", args{"after": cursor, "wait_ms": 5000, "until": args{"fight_starts": true, "hp_drops": true, "hp_below": 10}})
	a.wantWake(out, false, "hp_drops", "fight_starts")
	if !strings.Contains(out.Wake.Detail, "Волчонок") {
		t.Fatalf("detail: %+v", out.Wake)
	}
	// Without a cursor the same history is old news.
	out = a.call("read", args{"wait_ms": 60, "until": args{"fight_starts": true, "hp_drops": true}})
	if out.Wake != nil || !out.TimedOut {
		t.Fatalf("old output woke the reader: %+v", out)
	}
}

func TestUntilWakesWaitingReader(t *testing.T) {
	for name, c := range map[string]struct {
		until args
		quiet string // must not wake it
		wake  string
		want  []string
	}{
		"hp below":     {args{"hp_below": 20}, prompt(20, 50, ""), prompt(19, 50, ""), []string{"hp_below"}},
		"zone reset":   {args{"zone_reset": true}, "\nГость говорит '" + forestWarning + "'\n", forestWarning + "\n", []string{"zone_reset"}},
		"quest ready":  {args{"quest_ready": true}, "\nВаше задание отменено.\n", readyLine + "\n", []string{"quest_ready"}},
		"hp drops":     {args{"hp_drops": true}, prompt(32, 50, ""), prompt(31, 50, ""), []string{"hp_drops"}},
		"rested":       {args{"hp_at_least": 100, "mv_at_least": 140}, prompt(99, 139, ""), prompt(99, 140, ""), []string{"mv_at_least"}},
		"fight starts": {args{"fight_starts": true}, "\nВолчонок пришел с юга.\n" + prompt(31, 50, ""), prompt(31, 50, cub), []string{"fight_starts"}},
		"unconscious":  {args{"incapacitated": true, "hp_below": 0}, prompt(1, 50, cub), prompt(-7, 50, cub), []string{"hp_below", "incapacitated"}},
		"dead": {args{"incapacitated": true}, prompt(5, 50, cub),
			"\n|перестали тревожить вас. Ваша душа устремилась на запад, к далекому |\n", []string{"incapacitated"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			cursor := a.settle(prompt(31, 50, ""))
			result := make(chan readResult, 1)
			go func() {
				out, err := a.try("read", args{"after": cursor, "wait_ms": 8000, "until": c.until})
				if err != nil {
					t.Error(err)
				}
				result <- out
			}()
			a.push(c.quiet)
			select {
			case out := <-result:
				t.Fatalf("woke early: %+v", out.Wake)
			case <-time.After(80 * time.Millisecond):
			}
			// Split inside the prompt, as TCP may do.
			wake := []rune(c.wake)
			a.push(string(wake[:4]))
			time.Sleep(20 * time.Millisecond)
			a.push(string(wake[4:]))
			a.wantWake(<-result, false, c.want...)
		})
	}
}

func TestUntilFightEndsAlreadyTrueAndDisconnect(t *testing.T) {
	a := newAgent(t)
	cursor := a.settle(prompt(31, 50, cub))
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 5000, "until": args{"fight_starts": true}}), true, "fight_starts")
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 5000, "until": args{"hp_below": 40, "hp_at_least": 100}}), true, "hp_below")
	a.push(prompt(31, 50, ""))
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 5000, "until": args{"fight_ends": true}}), false, "fight_ends")
	cursor = a.call("read", args{}).Cursor
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 5000, "until": args{"fight_ends": true}}), true, "fight_ends")
	for _, bad := range []args{
		{"until": args{"fight_starts": true, "fight_ends": true}},
		{"wait_ms": 10, "min_prompts": 1, "until": args{"hp_drops": true}},
	} {
		if _, err := a.try("read", bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	result := make(chan readResult, 1)
	go func() {
		out, err := a.try("read", args{"after": cursor, "wait_ms": 8000, "until": args{}})
		if err != nil {
			t.Error(err)
		}
		result <- out
	}()
	time.Sleep(40 * time.Millisecond)
	a.upstream.connMu.Lock()
	a.upstream.conn.Close()
	a.upstream.connMu.Unlock()
	a.wantWake(<-result, false, "disconnected")
	a.wantWake(a.call("read", args{"after": cursor, "wait_ms": 5000, "until": args{}}), true, "disconnected")
}

func room(name string) string {
	return "\x1b[0m\x1b[0;1;37m" + name + "\x1b[0m\nОписание.\n\x1b[0;1mВыходы: север юг.\n\x1b[0m"
}

func TestBatchStops(t *testing.T) {
	calm := prompt(80, 50, "")
	for name, c := range map[string]struct {
		start         string
		answer        string // to the second of four lines
		stop          args
		reason        string
		sent, dropped int
	}{
		"fight starts":    {calm, room("Ров.") + prompt(80, 49, cub), args{"fight_starts": true}, "fight_starts", 2, 2},
		"no exit":         {calm, "Вы не можете идти в этом направлении.\n" + calm, args{"move_blocked": true}, "move_blocked", 2, 2},
		"closed gate":     {calm, "Выход в ворота закрыт.\n" + calm, args{"move_blocked": true}, "move_blocked", 2, 2},
		"resting":         {calm, "Вы слишком расслабились - встаньте на ноги.\n" + calm, args{"move_blocked": true}, "move_blocked", 2, 2},
		"tired":           {calm, "Вы слишком устали.\n" + calm, args{"too_tired": true}, "too_tired", 2, 2},
		"hp":              {calm, room("Ров.") + prompt(39, 49, ""), args{"hp_below": 40}, "hp_below", 2, 2},
		"target gone":     {calm, "Здесь таких нет.\n" + calm, args{"target_gone": true}, "target_gone", 2, 2},
		"fight ends":      {prompt(80, 50, cub), "Вы пнули волчонка!\n" + calm, args{"fight_ends": true}, "fight_ends", 2, 2},
		"no fight":        {calm, "Это умение пригодится вам во время боя.\n" + calm, args{"fight_ends": true}, "fight_ends", 2, 2},
		"unconscious":     {calm, "Вам очень плохо, и вы не в состоянии этого сделать.\n" + prompt(-2, 50, ""), args{}, "incapacitated", 2, 2},
		"already hurt":    {prompt(30, 50, ""), "", args{"hp_below": 40}, "hp_below", 0, 4},
		"already in one":  {prompt(80, 50, cub), "", args{"fight_starts": true}, "fight_starts", 0, 4},
		"password prompt": {calm, "Password: ", args{"hp_below": 1}, "private_input", 2, 2},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(c.start)
			lines := []string{"шаг1", "шаг2", "шаг3", "шаг4"}
			for _, line := range lines {
				a.upstream.SetResponse(line, "Хорошо.\n"+c.start)
			}
			a.upstream.SetResponse("шаг2", c.answer)
			out := a.call("send", args{"session_id": a.id, "commands": lines, "stop_on": c.stop})
			b := out.Batch
			if b == nil || b.Completed || !slices.Equal(b.Reasons, []string{c.reason}) ||
				!slices.Equal(b.Sent, lines[:c.sent]) || !slices.Equal(b.Dropped, lines[c.sent:]) || out.Queued != c.sent {
				t.Fatalf("batch %+v in %+v", b, out)
			}
			if c.reason != "private_input" && (b.Detail == "" || b.ReplyPending) {
				t.Fatalf("report: %+v", b)
			}
			if got := a.sent(); !slices.Equal(got, lines[:c.sent]) {
				t.Fatalf("the game received %v", got)
			}
		})
	}
}

func TestBatchWaitsForItsOwnAnswer(t *testing.T) {
	a := newAgent(t)
	a.settle(prompt(80, 50, cub))
	a.upstream.SetResponse("пнуть", "") // The skill delays its answer.
	a.upstream.SetResponse("очки", "")
	result := make(chan readResult, 1)
	go func() {
		out, err := a.try("send", args{"session_id": a.id, "commands": []string{"пнуть", "пнуть", "пнуть"}, "stop_on": args{"fight_ends": true}})
		if err != nil {
			t.Error(err)
		}
		result <- out
	}()
	if got := a.upstream.WaitCommand(t, 3*time.Second); got != "пнуть" {
		t.Fatal(got)
	}
	// A combat round has a prompt too, but it answers nothing.
	a.push("\nВолчонок промахнулся.\n" + prompt(80, 50, cub))
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	// The player's line goes past the waiting batch.
	if status := postJSON(t, a.url+"/api/v0/commands/enqueue", args{"command": "очки"}); status != 200 {
		t.Fatal(status)
	}
	if got := a.upstream.WaitCommand(t, time.Second); got != "очки" {
		t.Fatalf("player waited behind the batch: %q", got)
	}
	if _, err := a.try("send", args{"session_id": a.id, "command": "с", "stop_on": args{}}); err == nil {
		t.Fatal("two paced batches at once")
	}
	select {
	case out := <-result:
		t.Fatalf("finished early: %+v", out.Batch)
	case <-time.After(40 * time.Millisecond):
	}
	a.push("Вы пнули волчонка!\n" + prompt(80, 50, cub))
	if got := a.upstream.WaitCommand(t, time.Second); got != "пнуть" {
		t.Fatal(got)
	}
	// The game answers in order, so this one belongs to the player.
	a.push("Очки.\n" + prompt(80, 50, cub))
	a.upstream.AssertNoCommand(t, 80*time.Millisecond)
	a.push("\nВолчонок уходит на север.\n" + prompt(80, 50, ""))
	out := <-result
	if b := out.Batch; !slices.Equal(b.Reasons, []string{"fight_ends"}) || len(b.Sent) != 2 || len(b.Dropped) != 1 || !b.ReplyPending {
		t.Fatalf("batch: %+v", out.Batch)
	}
	a.upstream.AssertNoCommand(t, 60*time.Millisecond)
}

func TestBatchCompletesAndExpandsRoutes(t *testing.T) {
	a := newAgent(t)
	a.settle(prompt(80, 50, ""))
	a.upstream.SetResponse("с", room("Улица.")+prompt(80, 49, ""))
	a.upstream.SetResponse("в", room("Зал.")+prompt(80, 48, ""))
	out := a.call("send", args{"session_id": a.id, "command": "с с в", "wait_ms": 5000, "stop_on": args{"fight_starts": true, "move_blocked": true}})
	if b := out.Batch; b == nil || !b.Completed || len(b.Sent) != 3 || len(b.Dropped) != 0 || out.TimedOut || out.State.Location != "Зал." ||
		out.State.Room == nil || len(out.State.Room.Exits) != 2 || strings.Count(out.Text, "Выходы") != 3 {
		t.Fatalf("batch: %+v in %+v", out.Batch, out)
	}
	for _, bad := range []args{
		{"session_id": "stale", "command": "с", "stop_on": args{}},
		{"session_id": a.id, "commands": []string{"с", "x\ny"}, "stop_on": args{}},
		{"session_id": a.id, "command": strings.Repeat("с ", 21), "stop_on": args{}},
	} {
		if _, err := a.try("send", bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if got := a.sent(); !slices.Equal(got, []string{"с", "с", "в"}) {
		t.Fatalf("the game received %v", got)
	}
}

func TestBatchStopsWithoutAnAnswer(t *testing.T) {
	a := newAgent(t)
	a.settle(prompt(80, 50, ""))
	a.upstream.SetResponse("с", "")
	send := args{"session_id": a.id, "command": "с с", "wait_ms": 120, "stop_on": args{"fight_starts": true}}
	out := a.call("send", send)
	if b := out.Batch; !out.TimedOut || !slices.Equal(b.Reasons, []string{"wait_expired"}) || !b.ReplyPending || b.LastPromptFight != nil || len(b.Sent) != 1 || len(b.Dropped) != 1 {
		t.Fatalf("batch: %+v", out.Batch)
	}
	if active := a.call("read", args{}).ActiveBatch; active != nil {
		t.Fatalf("timed-out batch still active: %+v", active)
	}
	if got := a.sent(); !slices.Equal(got, []string{"с"}) {
		t.Fatalf("the game received %v", got)
	}
}

// The real answer timeout is too long for a test, so run the batch directly.
func TestBatchAnswerTimeoutAndDisconnect(t *testing.T) {
	t.Parallel()
	upstream := newFakeUpstream(t)
	defer upstream.Close()
	upstream.SetResponse("с", "")
	m := gateway.NewManager(10*time.Millisecond, 20, slog.New(slog.DiscardHandler), gateway.NewMetrics(), nil, nil)
	for _, reason := range []string{"reply_timeout", "disconnected"} {
		st, err := m.Connect("127.0.0.1", upstream.Port())
		if err != nil {
			t.Fatal(err)
		}
		b := batch{manager: m, session: st.SessionID, lines: []string{"с", "с"}, timeout: 80 * time.Millisecond}
		if reason == "disconnected" {
			b.timeout = 5 * time.Second
			time.AfterFunc(80*time.Millisecond, func() { m.Disconnect() })
		}
		report, err := b.run(t.Context())
		if err != nil || !slices.Equal(report.Reasons, []string{reason}) || !report.ReplyPending || len(report.Sent) != 1 || len(report.Dropped) != 1 {
			t.Fatalf("%s: %+v %v", reason, report, err)
		}
		m.Disconnect()
	}
}

// Lines answered just before a batch must not claim the batch's own answers.
func TestBatchAfterAnsweredCommands(t *testing.T) {
	calm := prompt(80, 50, "")
	start := func(t *testing.T) *agent {
		a := newAgent(t)
		a.settle(calm)
		a.upstream.SetResponse("встать", "Вы уже стоите.\n"+calm)
		a.upstream.SetResponse("надеть шарик", "Вы зажгли шарик.\n"+calm)
		a.upstream.SetResponse("ю", room("Ров.")+calm)
		if out := a.call("send", args{"session_id": a.id, "commands": []string{"встать", "надеть шарик"}, "wait_ms": 3000}); out.PromptCount != 2 {
			t.Fatalf("setup: %+v", out)
		}
		return a
	}
	t.Run("completes", func(t *testing.T) {
		a := start(t)
		out := a.call("send", args{"session_id": a.id, "command": "ю ю", "wait_ms": 1500, "stop_on": args{"move_blocked": true}})
		if b := out.Batch; !b.Completed || len(b.Sent) != 2 || b.ReplyPending {
			t.Fatalf("batch: %+v", b)
		}
	})
	t.Run("stops with its answer known", func(t *testing.T) {
		a := start(t)
		a.upstream.SetResponse("ю", "Вы не можете идти в этом направлении.\n"+calm)
		out := a.call("send", args{"session_id": a.id, "command": "ю ю", "wait_ms": 1500, "stop_on": args{"move_blocked": true}})
		if b := out.Batch; !slices.Equal(b.Reasons, []string{"move_blocked"}) || len(b.Sent) != 1 || b.ReplyPending {
			t.Fatalf("batch: %+v", b)
		}
	})
	t.Run("right after the score", func(t *testing.T) {
		a := start(t)
		a.upstream.SetResponse("очки", "\nСтранник.\nСложение : 17(17)  Вы стоите\n"+calm)
		a.call("send", args{"session_id": a.id, "command": "очки", "wait_ms": 3000})
		out := a.call("send", args{"session_id": a.id, "commands": []string{"ю", "очки", "ю"}, "wait_ms": 2000, "stop_on": args{}})
		if b := out.Batch; !b.Completed || len(b.Sent) != 3 {
			t.Fatalf("batch: %+v", b)
		}
	})
	t.Run("ambient prompt is still no answer", func(t *testing.T) {
		a := start(t)
		a.upstream.SetResponse("ю", "\nВолчонок пришел с юга.\n"+calm)
		out := a.call("send", args{"session_id": a.id, "command": "ю ю", "wait_ms": 300, "stop_on": args{}})
		if fight := out.Batch.LastPromptFight; fight == nil || *fight {
			t.Fatalf("missing calm prompt: %+v", out.Batch)
		}
		if b := out.Batch; !slices.Equal(b.Reasons, []string{"wait_expired"}) || len(b.Sent) != 1 || !b.ReplyPending {
			t.Fatalf("batch: %+v", b)
		}
	})
	t.Run("an open earlier line is answered first", func(t *testing.T) {
		a := start(t)
		a.upstream.SetResponse("пнуть", "")
		a.call("send", args{"session_id": a.id, "command": "пнуть"})
		// The next answer belongs to the kick, although it arrives after ю.
		a.upstream.SetResponse("ю", "Вы пнули волчонка!\n"+calm)
		out := a.call("send", args{"session_id": a.id, "command": "ю ю", "wait_ms": 300, "stop_on": args{}})
		if b := out.Batch; !slices.Equal(b.Reasons, []string{"wait_expired"}) || len(b.Sent) != 1 || !b.ReplyPending {
			t.Fatalf("batch: %+v", b)
		}
	})
}
