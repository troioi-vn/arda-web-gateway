package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

type sentCommand struct {
	command string
	at      time.Time
}

func TestCommandQueueBurstOrderAndRateLimit(t *testing.T) {
	t.Parallel()

	interval := 40 * time.Millisecond
	sent := make(chan sentCommand, 10)

	queue := NewCommandQueue("s-test", 20, interval, func(_ context.Context, command string) error {
		sent <- sentCommand{command: command, at: time.Now()}
		return nil
	}, slog.Default(), NewMetrics(), nil)

	queue.Start()
	defer queue.StopAndDrop()

	for i := 0; i < 10; i++ {
		command := fmt.Sprintf("cmd-%d", i)
		if _, err := queue.Enqueue(command); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}

	results := make([]sentCommand, 0, 10)
	timeout := time.After(2 * time.Second)
	for len(results) < 10 {
		select {
		case cmd := <-sent:
			results = append(results, cmd)
		case <-timeout:
			t.Fatalf("timed out waiting for sent commands, got %d", len(results))
		}
	}

	gotOrder := make([]string, 0, 10)
	wantOrder := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		wantOrder = append(wantOrder, fmt.Sprintf("cmd-%d", i))
		gotOrder = append(gotOrder, results[i].command)
	}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("commands out of order\nwant: %v\ngot:  %v", wantOrder, gotOrder)
	}

	for i := 1; i < len(results); i++ {
		delta := results[i].at.Sub(results[i-1].at)
		if delta < interval-15*time.Millisecond {
			t.Fatalf("command %d sent too quickly: delta=%s interval=%s", i, delta, interval)
		}
	}
}

func TestCommandQueueRejectsWhenFull(t *testing.T) {
	t.Parallel()

	queue := NewCommandQueue("s-test", 3, time.Second, func(_ context.Context, _ string) error {
		return nil
	}, slog.Default(), NewMetrics(), nil)

	for i := 0; i < 3; i++ {
		if _, err := queue.Enqueue("x"); err != nil {
			t.Fatalf("unexpected enqueue error: %v", err)
		}
	}

	depth, err := queue.Enqueue("overflow")
	if err == nil {
		t.Fatalf("expected queue full error")
	}
	if err != ErrQueueFull {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}
	if depth != 3 {
		t.Fatalf("expected depth 3, got %d", depth)
	}
}

func TestCommandQueueStopDropsPending(t *testing.T) {
	t.Parallel()

	queue := NewCommandQueue("s-test", 20, time.Hour, func(_ context.Context, _ string) error {
		return nil
	}, slog.Default(), NewMetrics(), nil)
	queue.Start()

	for i := 0; i < 5; i++ {
		if _, err := queue.Enqueue("x"); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}

	dropped := queue.StopAndDrop()
	if dropped != 5 {
		t.Fatalf("expected 5 dropped commands, got %d", dropped)
	}
	if depth := queue.Depth(); depth != 0 {
		t.Fatalf("expected depth 0 after stop, got %d", depth)
	}
}

func TestCommandQueueSendFailureIncrementsMetricAndCallsFailureHook(t *testing.T) {
	t.Parallel()

	metrics := NewMetrics()
	failures := make(chan sentCommand, 1)

	queue := NewCommandQueue(
		"s-test",
		20,
		10*time.Millisecond,
		func(_ context.Context, _ string) error {
			return errors.New("write timeout")
		},
		slog.Default(),
		metrics,
		func(command string, _ error, queueDepth int, queueMax int) {
			failures <- sentCommand{
				command: fmt.Sprintf("%s:%d/%d", command, queueDepth, queueMax),
				at:      time.Now(),
			}
		},
	)

	queue.Start()
	defer queue.StopAndDrop()

	if _, err := queue.Enqueue("look"); err != nil {
		t.Fatalf("enqueue command: %v", err)
	}

	select {
	case failure := <-failures:
		if failure.command != "look:0/20" {
			t.Fatalf("unexpected failure payload: %q", failure.command)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected failure hook to be called")
	}

	snapshot := metrics.Snapshot()
	if snapshot.QueueSendFailedTotal != 1 {
		t.Fatalf("expected queue send failed metric=1, got %d", snapshot.QueueSendFailedTotal)
	}
}

func TestWithdrawRemovesOnlyItsOwnLine(t *testing.T) {
	t.Parallel()
	metrics := NewMetrics()
	queue := NewCommandQueue("s-test", 5, time.Hour, nil, slog.Default(), metrics, nil)
	tickets, _, err := queue.enqueue([]string{"player", "agent", "player"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !queue.Withdraw(tickets[1]) || queue.Withdraw(tickets[1]) {
		t.Fatal("expected exactly one withdrawal")
	}
	<-tickets[1].Left()
	if tickets[1].Sent() || queue.Depth() != 2 || metrics.Snapshot().QueueDroppedTotal != 1 {
		t.Fatalf("ticket %+v, depth %d", tickets[1], queue.Depth())
	}
	for range 2 {
		if got, ok := queue.pop(); !ok || got.command != "player" {
			t.Fatalf("lost a player line: %+v", got)
		}
	}
}

func TestAnswersMatchLinesInOrder(t *testing.T) {
	t.Parallel()
	now := time.Now()
	at := func(ago time.Duration, cursor int64) *Ticket { return &Ticket{sentAt: now.Add(-ago), cursor: cursor} }
	forgotten, player, mine := at(time.Minute, 5), at(time.Second, 10), at(0, 10)
	out := Output{sends: []*Ticket{forgotten, player, mine}}
	for _, c := range []struct {
		answers []int64
		want    bool
	}{{nil, false}, {[]int64{8, 10}, false}, {[]int64{11}, false}, {[]int64{11, 11}, true}, {[]int64{9, 12, 14}, true}} {
		var answers []Answer
		for _, cursor := range c.answers {
			answers = append(answers, Answer{Start: cursor})
		}
		if got := out.AnswerIndex(mine, 10*time.Second, answers) >= 0; got != c.want {
			t.Errorf("answers %v: %v", c.answers, got)
		}
	}
	// The answer to the player's line has left the transcript.
	player.cursor, out.Start = 3, 10
	if out.AnswerIndex(mine, 10*time.Second, []Answer{{Start: 11}}) != 0 {
		t.Error("an unmatched old line blocks new ones")
	}
}

func TestSaveKeepsOlderAttemptsBeyondTimeout(t *testing.T) {
	now := time.Now()
	earlier := &Ticket{sentAt: now.Add(-time.Minute), cursor: 10, confirmation: state.Saved}
	later := &Ticket{sentAt: now, cursor: 11, confirmation: state.Saved}
	out := Output{sends: []*Ticket{earlier, later}}
	answers := []Answer{{Start: 12, Confirmation: state.Saved}, {Start: 12, Confirmation: state.Saved}}
	if out.AnswerIndex(later, 10*time.Second, answers[:1]) != -1 || out.AnswerIndex(later, 10*time.Second, answers) != 1 {
		t.Fatal("a late save confirmation advanced the wrong ticket")
	}
}

func TestOldHelpOwnsItsPage(t *testing.T) {
	now := time.Now()
	old := &Ticket{sentAt: now.Add(-time.Minute), cursor: 10, help: true, confirmation: state.LairHelp}
	current := &Ticket{sentAt: now, cursor: 11, help: true, confirmation: state.LairHelp}
	out := Output{sends: []*Ticket{old, current}}
	page := Answer{Start: 12, Confirmation: state.LairHelp}
	if out.AnswerIndex(current, 10*time.Second, []Answer{page}) != -1 ||
		out.AnswerIndex(current, 10*time.Second, []Answer{page, page}) != 1 {
		t.Fatal("late page advanced the wrong request")
	}
	out.sends = []*Ticket{current}
	out.PrivateThrough = 12
	if out.AnswerIndex(current, 10*time.Second, []Answer{page}) != -1 {
		t.Fatal("matched across private input")
	}
}
