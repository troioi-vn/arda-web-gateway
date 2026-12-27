package gateway

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
	"golang.org/x/text/encoding/charmap"
)

const (
	seriesCalm = "<80/126зд 100/100ма 50/140дв 100оп> "
	seriesWar  = "<80/126зд 100/100ма 50/140дв 100оп Волк:ранен> "
	seriesDark = "Темно хоть глаз выколи...\n"
	seriesRoom = "Поляна.\nСветло.\nВыходы: север юг.\n"
)

// pipeGame plays the game over net.Pipe. A pipe has no buffer, so a write by the
// gateway holds its queue until the test reads it. Nobody waits for the answers
// here, which is the slowest waiter there can be. Only the gateway can stop a line.
type pipeGame struct {
	*testing.T
	m    *Manager
	id   string
	game net.Conn
	in   *bufio.Reader
	dial chan net.Conn
}

func newPipeGame(t *testing.T) *pipeGame {
	svc := state.NewService("", slog.New(slog.DiscardHandler))
	p := &pipeGame{T: t, dial: make(chan net.Conn, 1)}
	p.m = NewManager(5*time.Millisecond, 10, slog.New(slog.DiscardHandler), NewMetrics(),
		func(context.Context, string, string) (net.Conn, error) { return <-p.dial, nil },
		func(id string, chunk Chunk, q *state.Inbox) {
			if err := svc.IngestWithCatalog(id, chunk.Text, q, chunk.Rules); err != nil {
				t.Error(err)
			}
		})
	p.connect()
	t.Cleanup(func() { p.game.Close(); _, _, _ = p.m.Disconnect() })
	return p
}

func (p *pipeGame) connect() {
	p.Helper()
	client, game := net.Pipe()
	if err := game.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		p.Fatal(err)
	}
	p.dial <- client
	st, err := p.m.Connect("localhost", 1)
	if err != nil {
		p.Fatal(err)
	}
	p.id, p.game, p.in = st.SessionID, game, bufio.NewReader(game)
	p.say("\n" + seriesCalm)
}

// say returns once the gateway has taken the text in.
func (p *pipeGame) say(text string) {
	p.Helper()
	before := p.m.ReadOutput(p.Context(), 0).Cursor
	line, err := charmap.Windows1251.NewEncoder().String(text)
	if err != nil {
		p.Fatal(err)
	}
	if _, err := io.WriteString(p.game, line); err != nil {
		p.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(p.Context(), time.Second)
	defer cancel()
	if out := p.m.ReadOutput(ctx, before); out.Cursor == before {
		p.Fatal("not delivered")
	}
}

func (p *pipeGame) send(lines ...string) Receipt {
	p.Helper()
	r, err := p.m.EnqueueAgent(p.id, lines)
	if err != nil {
		p.Fatal(err)
	}
	return r
}

// got reads the actual bytes of the next lines.
func (p *pipeGame) got(want ...string) {
	p.Helper()
	for _, line := range want {
		raw, err := p.in.ReadString('\n')
		text, _ := charmap.Windows1251.NewDecoder().String(raw)
		if err != nil || text != line+"\n" {
			p.Fatalf("the game received %q %v, want %q", text, err, line)
		}
	}
}

func (p *pipeGame) state(r Receipt, sent int) {
	p.Helper()
	for i, t := range r.Tickets {
		<-t.Left()
		if t.Sent() != (i < sent) {
			p.Errorf("%s: sent %v", r.Lines[i], t.Sent())
		}
	}
}

func TestDarkAnswerStopsTheRest(t *testing.T) {
	route := []string{"смотреть", "скан", "запад"}
	for name, tc := range map[string]struct {
		lines  []string
		answer string
		sent   int
	}{
		"dark":            {route, seriesDark + "Выходы: север.\n" + seriesCalm, 1},
		"dark, one step":  {[]string{"смотреть", "запад"}, seriesDark + seriesCalm, 1},
		"light in it too": {[]string{"Смотреть", "зажечь факел", "запад"}, seriesDark + seriesCalm, 1},
		"lit":             {route, seriesRoom + seriesCalm, 3},
		"dark in a fight": {[]string{"смотреть", "бежать"}, seriesDark + seriesWar, 2},
		"no prompt yet":   {route, seriesDark, 3},
		"quoted":          {route, "Гость говорит '" + seriesDark[:len(seriesDark)-1] + "'\n" + seriesCalm, 3},
		"title follows":   {route, seriesDark + seriesRoom + seriesCalm, 3},
		"another place":   {[]string{"смотреть восток", "скан"}, seriesDark + seriesCalm, 2},
		"no look":         {[]string{"скан", "запад"}, seriesDark + seriesCalm, 2},
		// Another line with a prompt can come first and must not pass for the answer.
		"after noise":      {route, "Вам хочетсЯ есть!\n" + seriesCalm + "Гоблин уходит на юг.\n" + seriesCalm + seriesDark + seriesCalm, 1},
		"lit after noise":  {route, "Вам хочетсЯ есть!\n" + seriesCalm + seriesRoom + seriesCalm, 3},
		"noise in a fight": {route, "Вам хочетсЯ есть!\n" + seriesCalm + seriesDark + seriesWar, 3},
		"look comes last":  {[]string{"скан", "смотреть"}, "Осмотр.\n" + seriesCalm + seriesDark + seriesCalm, 2},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPipeGame(t)
			r := p.send(tc.lines...)
			<-r.Tickets[0].Left()
			// The first line waits in the pipe, so nothing can overtake the answer.
			p.say(tc.answer)
			if depth := p.m.Status().QueueDepth; tc.sent == 1 && depth != 0 {
				t.Errorf("queue depth %d", depth)
			}
			after := p.send("зажечь лампу")
			for _, line := range tc.lines[:tc.sent] {
				p.got(line)
			}
			p.got("зажечь лампу")
			p.state(r, tc.sent)
			p.state(after, 1)
			if dropped := p.m.metrics.Snapshot().QueueDroppedTotal; dropped != int64(len(tc.lines)-tc.sent) {
				t.Errorf("dropped %d", dropped)
			}
		})
	}
}

// Only the rest of the send with the look goes. Lines queued by others before
// and after the verdict keep their order, darkness or not.
func TestDarkAnswerLeavesOtherSends(t *testing.T) {
	p := newPipeGame(t)
	r := p.send("смотреть", "скан", "запад")
	next := p.send("зажечь факел", "скан")
	if _, err := p.m.EnqueueBrowser(p.id, "север", false); err != nil {
		t.Fatal(err)
	}
	<-r.Tickets[0].Left()
	p.say(seriesDark + seriesCalm)
	if depth := p.m.Status().QueueDepth; depth != 3 {
		t.Errorf("queue depth %d", depth)
	}
	single := p.send("юг")
	p.got("смотреть", "зажечь факел", "скан", "север", "юг")
	p.state(r, 1)
	p.state(next, 2)
	p.state(single, 1)
	// A second look starts afresh.
	r = p.send("смотреть", "восток")
	<-r.Tickets[0].Left()
	p.say("Вы зажгли факел.\n" + seriesCalm + "Осмотр.\n" + seriesCalm + seriesRoom + seriesCalm + seriesRoom + seriesCalm)
	p.say(seriesRoom + seriesCalm)
	p.got("смотреть", "восток")
	p.state(r, 2)
}

// The queue has already popped the last line when the darkness comes in. Only the
// writer's own check, made under the same lock, can still stop it.
func TestWriterRefusesPoppedLine(t *testing.T) {
	p := newPipeGame(t)
	r := p.send("смотреть", "запад")
	<-r.Tickets[0].Left()
	queue := p.m.session.queue // Its worker waits in the pipe.
	if ticket, ok := queue.pop(); !ok || ticket != r.Tickets[1] {
		t.Fatal("not the last line")
	}
	p.say(seriesDark + seriesCalm)
	if queue.onSend(r.Tickets[1], "") {
		t.Error("the writer let the step go")
	}
	p.got("смотреть")
}

// The boundary that stays: a line whose turn comes before the answer is gone.
// The answer still stops everything behind it.
func TestLateDarkAnswerStopsWhatIsLeft(t *testing.T) {
	p := newPipeGame(t)
	r := p.send("смотреть", "скан", "запад")
	p.got("смотреть")
	<-r.Tickets[1].Left()
	p.say(seriesDark + seriesCalm)
	p.send("зажечь лампу")
	p.got("скан", "зажечь лампу")
	p.state(r, 2)
}

func TestDarkAnswerInPieces(t *testing.T) {
	answer := seriesDark + seriesCalm
	for _, i := range []int{1, 20, len(seriesDark), len(seriesDark) + 9, len(answer) - 2, len(answer) - 1} {
		for !strings.ContainsRune(" <\nабвгдежзийклмнопрстуфхцчшщъыьэюТ>0123456789./", []rune(answer[i:] + " ")[0]) {
			i++
		}
		p := newPipeGame(t)
		r := p.send("смотреть", "запад")
		<-r.Tickets[0].Left()
		p.say(answer[:i])
		p.say(answer[i:])
		p.send("зажечь лампу")
		p.got("смотреть", "зажечь лампу")
		p.state(r, 1)
	}
}

// A paced batch and a password prompt keep their own rules, and a new session
// starts without the old series.
func TestDarkAnswerAndSessions(t *testing.T) {
	p := newPipeGame(t)
	r := p.send("смотреть", "скан", "запад")
	<-r.Tickets[0].Left()
	old := p.game
	if _, dropped, err := p.m.Disconnect(); err != nil || dropped != 2 {
		t.Fatal(dropped, err)
	}
	old.Close()
	p.state(r, 1)
	p.connect()
	p.say(seriesDark + seriesCalm)
	r = p.send("скан", "запад")
	p.got("скан", "запад")
	p.state(r, 2)

	step, err := p.m.EnqueueStep(p.id, "смотреть", StepGuard{})
	if err != nil {
		t.Fatal(err)
	}
	<-step.Tickets[0].Left()
	other, err := p.m.EnqueueStep(p.id, "скан", StepGuard{})
	if err != nil {
		t.Fatal(err)
	}
	p.say("Осмотр.\n" + seriesCalm + "Осмотр.\n" + seriesCalm + seriesDark + seriesCalm)
	p.got("смотреть", "скан")
	p.state(other, 1)
	if s := slices.IndexFunc(append(step.Tickets, other.Tickets...), func(t *Ticket) bool { return t.series != nil }); s >= 0 {
		t.Error("a paced step joined a series")
	}
}

// The verdict is reached under the manager's lock, so its cost matters.
func BenchmarkReplayFullTranscript(b *testing.B) {
	var t transcript
	t.changed = make(chan struct{})
	for range 400 {
		t.append(Chunk{Text: seriesRoom + "Длинное описание местности, которое занимает место.\n\n" + seriesCalm})
	}
	out := Output{History: t.chunks, Start: t.cursor - int64(len(t.chunks))}
	for b.Loop() {
		out.replay()
	}
}

// The look got an answer without a room, and then a step met darkness. That is
// the darkness of another place, and a route goes on there as before.
func TestDarknessFurtherOnIsAnotherPlace(t *testing.T) {
	for _, step := range []string{"запад", "смотреть восток"} {
		p := newPipeGame(t)
		r := p.send("смотреть", step, "юг")
		p.got("смотреть")
		<-r.Tickets[1].Left()
		p.say("Осмотр.\n" + seriesCalm + seriesDark + seriesCalm)
		p.got(step, "юг")
		p.state(r, 3)
	}
}
