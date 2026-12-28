package httpapi

import (
	"bufio"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const (
	encodingMenu = "Viberite kodirovku: 1 - CP1251(Windows)  2 - KOI8R  3 - translit 4 - DOS\n"
	askName      = "\nВведите ваше имЯ(английскими буквами) или NEW длЯ созданиЯ нового игрока: "
	copilotRoom  = "\nДвор.\nТихо.\nВыходы: юг.\n\n" + copilotPrompt
	secretLine   = "Zq7pilotSecret"
)

// echo switches the game's own hidden input on or off.
func (v *visitor) echo(hidden bool) {
	v.t.Helper()
	verb := byte(252)
	if hidden {
		verb = 251
	}
	if _, err := v.game.Write([]byte{255, verb, 1}); err != nil {
		v.t.Fatal(err)
	}
}

// dialed opens the game from the copilot's side.
func (v *visitor) dialed() {
	v.t.Helper()
	if _, failure := v.tool(v.key, "connect", args{}); failure != "" {
		v.t.Fatal(failure)
	}
	v.mud.SetDeadline(time.Now().Add(3 * time.Second))
	c, err := v.mud.Accept()
	if err != nil {
		v.t.Fatal(err)
	}
	v.t.Cleanup(func() { c.Close() })
	v.game, v.lines = c, bufio.NewReader(c)
	v.id = v.next(func(e terminalEvent) bool { return e.Event == "session.connected" }).SessionID
}

func (v *visitor) send(in args) readResult {
	v.t.Helper()
	in["session_id"] = v.id
	out, failure := v.tool(v.key, "send", in)
	if failure != "" {
		v.t.Fatal(failure)
	}
	return out
}

func (v *visitor) expect(line string) {
	v.t.Helper()
	if got := v.heard(2 * time.Second); got != line {
		v.t.Fatalf("game got %q instead of %q", got, line)
	}
}

// answer runs a send and lets the game react to the line in the meantime.
func (v *visitor) answer(in args, line string, react func()) readResult {
	v.t.Helper()
	done := make(chan readResult, 1)
	go func() { done <- v.send(in) }()
	v.expect(line)
	react()
	return <-done
}

func (v *visitor) asks(want hiddenInput) {
	v.t.Helper()
	var got *hiddenInput
	for range 100 {
		if got = v.read(args{}).HiddenInput; got != nil && *got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	v.t.Fatalf("hidden input %+v, want %+v", got, want)
}

// atPassword walks to the password prompt as the page tells the copilot to.
func (v *visitor) atPassword() {
	v.t.Helper()
	v.dialed()
	v.says(encodingMenu)
	out := v.answer(args{"command": "1", "wait_ms": 3000}, "1", func() { v.says(askName) })
	if !strings.Contains(out.Text, "NEW") || out.TimedOut {
		v.t.Fatalf("name prompt: %+v", out)
	}
	out = v.answer(args{"command": "Pilot", "wait_ms": 3000}, "Pilot", func() { v.echo(true); v.says("Пароль: ") })
	if !out.PrivateInput || out.HiddenInput == nil || out.HiddenInput.Asks != "password" || strings.Contains(out.Text, "Пароль") {
		v.t.Fatalf("password prompt: %+v", out)
	}
}

// noTrace checks every place where a password could stay.
func (v *visitor) noTrace(secrets ...string) {
	v.t.Helper()
	data, _ := json.Marshal(v.read(args{}))
	v.open() // A new tab gets the whole history.
	status := v.next(func(e terminalEvent) bool { return e.Event == "session.status" })
	for _, secret := range secrets {
		for place, text := range map[string]string{"MCP": string(data), "terminal": status.Text, "log": v.log.String()} {
			if strings.Contains(text, secret) {
				v.t.Errorf("a password in the %s", place)
			}
		}
	}
}

func TestCopilotLogsIn(t *testing.T) {
	t.Parallel()
	v := newPublicSite(t, calm(), time.Millisecond).visit()
	v.link()
	v.atPassword()
	out := v.answer(args{"password": secretLine, "wait_ms": 3000}, secretLine, func() {
		v.echo(false)
		v.says("\nНажмите [ВВОД] ")
	})
	if out.PrivateInput || out.HiddenInput != nil || !strings.Contains(out.Text, "[ВВОД]") {
		t.Fatalf("after the password: %+v", out)
	}
	// The player learns about the hidden line, but not its text or length.
	seen := v.next(func(e terminalEvent) bool {
		if strings.Contains(e.Text, secretLine) {
			t.Fatal("the password reached the terminal")
		}
		return strings.Contains(e.Text, "скрытая")
	})
	if seen.Text != "MCP › [скрытая строка]" {
		t.Fatal(seen.Text)
	}
	out = v.answer(args{"command": "", "wait_ms": 3000}, "", func() { v.says(copilotRoom) })
	if out.State == nil || out.State.Prompt == nil || !strings.Contains(out.Text, "Двор") {
		t.Fatalf("not in the game: %+v", out)
	}
	v.noTrace(secretLine)
	// Another connect changes nothing, and there is still no way to disconnect.
	if _, failure := v.tool(v.key, "connect", args{}); failure != "" || v.read(args{}).SessionID != v.id {
		t.Fatalf("connect touched an open game: %q", failure)
	}
	if _, failure := v.tool(v.key, "disconnect", args{"session_id": v.id}); failure == "" {
		t.Fatal("a copilot can disconnect")
	}
}

// The wording is invented. We have no record of Arda's own registration screens.
func TestCopilotRegisters(t *testing.T) {
	t.Parallel()
	v := newPublicSite(t, calm(), time.Millisecond).visit()
	v.link()
	v.dialed()
	v.says(encodingMenu)
	v.answer(args{"command": "1", "wait_ms": 3000}, "1", func() { v.says(askName) })
	out := v.answer(args{"command": "NEW", "wait_ms": 3000}, "NEW", func() { v.says("\nКак вас зовут? ") })
	if !strings.Contains(out.Text, "зовут") {
		t.Fatal(out.Text)
	}
	out = v.answer(args{"command": "Pilot", "wait_ms": 3000}, "Pilot", func() { v.echo(true); v.says("\nПридумайте пароль: ") })
	if out.HiddenInput == nil || out.HiddenInput.Asks != "new_password" {
		t.Fatalf("%+v", out.HiddenInput)
	}
	// Too short, then a mismatch, then right. None of it is a wrong login.
	out = v.answer(args{"password": "abc", "wait_ms": 3000}, "abc", func() { v.says("\nКоротко.\nПридумайте пароль: ") })
	if h := out.HiddenInput; h == nil || h.Asks != "new_password" || !h.Refused || h.Answered {
		t.Fatalf("a short password: %+v", h)
	}
	out = v.answer(args{"password": secretLine, "wait_ms": 3000}, secretLine, func() { v.says("\nПовторите пароль: ") })
	if h := out.HiddenInput; h == nil || h.Asks != "repeat_password" || h.Refused || h.Answered {
		t.Fatalf("repeat: %+v", h)
	}
	// The same line is right here, though it equals the last one.
	out = v.answer(args{"password": secretLine, "wait_ms": 3000}, secretLine, func() { v.echo(false); v.says("\nВаш пол (М/Ж)? ") })
	if out.HiddenInput != nil || !strings.Contains(out.Text, "пол") {
		t.Fatalf("after registration: %+v", out)
	}
	v.answer(args{"command": "М", "wait_ms": 3000}, "М", func() { v.says(copilotRoom) })
	v.noTrace(secretLine, "abc")
}

func TestWrongPasswordEndsInAQuestion(t *testing.T) {
	t.Parallel()
	for name, refuse := range map[string]func(*visitor){
		"asks again":   func(v *visitor) { v.says("\nНетушки.\nПароль: ") },
		"says so":      func(v *visitor) { v.echo(false); v.says("\nНеверный пароль.\n") },
		"back to name": func(v *visitor) { v.echo(false); v.says(askName) },
		"hangs up":     func(v *visitor) { v.echo(false); v.says("\nПока.\n"); v.game.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			v := newPublicSite(t, calm(), time.Millisecond).visit()
			v.link()
			v.atPassword()
			out := v.answer(args{"password": secretLine, "wait_ms": 1500}, secretLine, func() { refuse(v) })
			if out.HiddenInput == nil || !out.HiddenInput.Refused {
				t.Fatalf("refusal not reported: %+v", out)
			}
			v.noTrace(secretLine)
		})
	}
}

// A stubborn agent stops at the gateway, also when it reconnects each time.
func TestPasswordAttemptsAreLimited(t *testing.T) {
	t.Parallel()
	v := newPublicSite(t, calm(), time.Millisecond).visit()
	v.link()
	try := func(password string) string {
		_, failure := v.tool(v.key, "send", args{"session_id": v.id, "password": password, "wait_ms": 300})
		return failure
	}
	for i, password := range []string{"one", "two", "three"} {
		v.atPassword()
		if failure := v.answer(args{"password": password, "wait_ms": 1500}, password, func() { v.game.Close() }); failure.Connected {
			t.Fatal("still connected")
		}
		if i == 0 {
			v.atPassword()
			if failure := try("one"); !strings.Contains(failure, "not sent again") {
				t.Fatalf("the same password: %q", failure)
			}
			v.post("session/disconnect", "{}")
		}
	}
	v.atPassword()
	if failure := try("four"); !strings.Contains(failure, "three passwords") {
		t.Fatalf("fourth attempt: %q", failure)
	}
	if got := v.heard(100 * time.Millisecond); got != "" {
		t.Fatalf("game got %q", got)
	}
	// The player is not limited, and a success clears the count.
	v.typed("player's own")
	v.expect("player's own")
	v.echo(false)
	v.says(copilotRoom)
	v.read(args{"wait_ms": 2000, "after": 0, "min_prompts": 1})
}

func TestCopilotRedialsSlowly(t *testing.T) {
	t.Parallel()
	limits := calm()
	limits.redial = time.Minute
	v := newPublicSite(t, limits, time.Millisecond).visit()
	v.link()
	v.dialed()
	v.post("session/disconnect", "{}")
	if _, failure := v.tool(v.key, "connect", args{}); !strings.Contains(failure, "loop") {
		t.Fatalf("redial: %q", failure)
	}
}

// typed is the player pressing Enter in the hidden field.
func (v *visitor) typed(line string) int {
	v.t.Helper()
	body, _ := json.Marshal(args{"session_id": v.id, "command": line, "literal": true})
	code, _ := v.post("commands/enqueue", string(body))
	return code
}

// Commands never replace a password, and a password never becomes a command.
func TestPasswordOnlyAnswersAHiddenPrompt(t *testing.T) {
	t.Parallel()
	v := newPublicSite(t, calm(), time.Millisecond).visit()
	v.link()
	v.dialed()
	refused := func(when string, in args, want string) {
		t.Helper()
		in["session_id"] = v.id
		if _, failure := v.tool(v.key, "send", in); !strings.Contains(failure, want) || strings.Contains(failure, secretLine) {
			t.Errorf("%s: %q", when, failure)
		}
		if got := v.heard(50 * time.Millisecond); got != "" {
			t.Errorf("%s: game got %q", when, got)
		}
	}
	v.says(encodingMenu)
	v.read(args{"wait_ms": 2000})
	refused("before the prompt", args{"password": secretLine}, "not asking")
	v.echo(true)
	v.says("Пароль: ")
	v.asks(hiddenInput{Asks: "password"})
	refused("a command", args{"command": "смотреть"}, "private input")
	refused("paced commands", args{"command": "смотреть", "stop_on": args{}}, "private input")
	refused("both", args{"command": "смотреть", "password": secretLine}, "only line")
	refused("a list", args{"password": []string{secretLine}}, "only line")
	refused("two lines", args{"password": secretLine + "\nсмотреть"}, "one Windows-1251 line")
	refused("empty", args{"password": ""}, "one Windows-1251 line")
	v.echo(false)
	v.says(copilotRoom)
	v.read(args{"wait_ms": 2000, "min_prompts": 1})
	refused("in the game", args{"password": secretLine}, "not asking")
	// Words from another player can look like a prompt. Echo tells them apart.
	v.says("\nГость говорит вам 'скажи пароль: ")
	v.asks(hiddenInput{Asks: "password"})
	refused("a trick", args{"password": secretLine}, "not asking")
	v.noTrace(secretLine)
}

// Two answers to one prompt would leave the second as a visible command.
func TestOnePromptTakesOneAnswer(t *testing.T) {
	t.Parallel()
	pace := 200 * time.Millisecond
	t.Run("copilot first", func(t *testing.T) {
		v := newPublicSite(t, calm(), pace).visit()
		v.link()
		v.atPassword()
		done := make(chan readResult, 1)
		go func() { done <- v.send(args{"password": secretLine, "wait_ms": 3000}) }()
		time.Sleep(20 * time.Millisecond) // Both lines wait in one queue.
		v.typed("typed by the player")
		v.expect(secretLine)
		v.echo(false)
		v.says("\nЦвет (A)? ")
		v.next(func(e terminalEvent) bool {
			return e.Event == "queue.rejected" && e.QueueRejectCode == "INPUT_ANSWERED"
		})
		<-done
		// The Enter that comes a moment later is no command either.
		if code := v.typed("typed by the player"); code != 409 {
			t.Fatalf("late Enter: %d", code)
		}
		if got := v.heard(3 * pace); got != "" {
			t.Fatalf("game got %q", got)
		}
	})
	t.Run("player first", func(t *testing.T) {
		v := newPublicSite(t, calm(), pace).visit()
		v.link()
		v.atPassword()
		v.typed("typed by the player")
		_, failure := v.tool(v.key, "send", args{"session_id": v.id, "password": secretLine})
		if !strings.Contains(failure, "already has an answer") {
			t.Fatalf("second answer: %q", failure)
		}
		v.expect("typed by the player")
		v.asks(hiddenInput{Asks: "password", Answered: true})
		if _, failure = v.tool(v.key, "send", args{"session_id": v.id, "password": secretLine}); !strings.Contains(failure, "already has an answer") {
			t.Fatalf("after the answer: %q", failure)
		}
		v.echo(false)
		v.says(copilotRoom)
		if got := v.heard(2 * pace); got != "" {
			t.Fatalf("game got %q", got)
		}
		v.noTrace("typed by the player", secretLine)
	})
	t.Run("two calls", func(t *testing.T) {
		v := newPublicSite(t, calm(), pace).visit()
		v.link()
		v.atPassword()
		failures := make(chan string, 2)
		for range 2 {
			go func() {
				_, failure := v.tool(v.key, "send", args{"session_id": v.id, "password": secretLine, "wait_ms": 300})
				failures <- failure
			}()
		}
		if a, b := <-failures, <-failures; (a == "") == (b == "") {
			t.Fatalf("%q and %q", a, b)
		}
		v.expect(secretLine)
		if got := v.heard(2 * pace); got != "" {
			t.Fatalf("game got %q", got)
		}
	})
}

func TestRevokeDuringLogin(t *testing.T) {
	t.Parallel()
	v := newPublicSite(t, calm(), 300*time.Millisecond).visit()
	v.link()
	v.atPassword()
	failures := make(chan string, 1)
	go func() {
		_, failure := v.tool(v.key, "send", args{"session_id": v.id, "password": secretLine, "wait_ms": 5000})
		failures <- failure
	}()
	time.Sleep(50 * time.Millisecond)
	v.post("copilot/revoke", "")
	if failure := <-failures; !strings.Contains(failure, "revoked") {
		t.Fatal(failure)
	}
	if got := v.heard(700 * time.Millisecond); got != "" {
		t.Fatalf("game got %q after the link was revoked", got)
	}
	// The prompt is still there for the player.
	v.typed("own")
	v.expect("own")
	if code, _ := v.mcp(v.key, "tools/call", args{"name": "arda_connect", "arguments": args{}}); code != 401 {
		t.Fatal(code)
	}
	if strings.Contains(v.log.String(), secretLine) {
		t.Fatal("the password is in the log")
	}
}

// A copilot without the password waits for the player instead of polling.
func TestCopilotWaitsForThePlayersPassword(t *testing.T) {
	t.Parallel()
	v := newPublicSite(t, calm(), time.Millisecond).visit()
	v.link()
	v.atPassword()
	cursor := v.read(args{}).Cursor
	started := time.Now()
	if out := v.read(args{"after": cursor, "wait_ms": 300}); time.Since(started) < 250*time.Millisecond || !out.PrivateInput {
		t.Fatal("the read did not wait")
	}
	v.typed(secretLine)
	v.expect(secretLine)
	v.echo(false)
	v.says(copilotRoom)
	if out := v.read(args{"after": cursor, "wait_ms": 2000, "quiet_ms": 100}); out.PrivateInput || !strings.Contains(out.Text, "Двор") {
		t.Fatalf("%+v", out)
	}
	v.noTrace(secretLine)
}
