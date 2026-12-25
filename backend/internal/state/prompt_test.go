package state

import (
	"slices"
	"strings"
	"testing"
)

const compact = ">245/245з 360/360м 207/207д 5132$ (ночь) 922288оп (...S)>"
const unknown = ">245/245з 360/360м 207/207д 5132$ {враг} 922288оп текст>"

func TestCompactPrompt(t *testing.T) {
	colored := strings.NewReplacer("360/", "\x1b[36m360/", "207/", "\x1b[33m207/", "5132", yellow+"5132", "ночь", "\x1b[32mночь"+reset).Replace(compact)
	const look = "Зал.\nВыходы: вниз.\nЛекарь стоит здесь.\n"
	want := PromptTuple{245, 245, 360, 360, 207, 207, 922288}
	for i := 0; i <= len(colored); i++ {
		p := NewParser()
		q := &Inbox{OutputCursor: 5}
		p.inbox = q
		d := p.Feed(look + colored[:i])
		if i < len(colored) {
			if d.Prompt != nil || q.HasPrompt || q.Unsupported || !p.room.Partial {
				t.Fatalf("premature at %d", i)
			}
			d = p.Feed(colored[i:])
		}
		s := describe(p)
		if !q.HasPrompt || q.Unsupported || q.Details == nil || q.Details.Coins != 5132 || q.Details.Daypart != "ночь" ||
			d.Prompt == nil || *d.Prompt != want || s.Position != PositionUnknown || s.Fight != nil || s.Room.Partial ||
			!slices.Equal(s.Room.Contents, []RoomLine{{Text: "Лекарь стоит здесь.", Count: 1}}) || len(d.Events) != 1 || !d.Events[0].Reply {
			t.Fatalf("split %d: %+v %+v %+v", i, d, s.Room, q.PromptStatus)
		}
		p.Feed("Вы прилегли отдохнуть.\n" + compact + "\n" + compact)
		if describe(p).Position != PositionResting {
			t.Fatal("flag inferred posture")
		}
		p.Feed("ТЯжело вздохнув, вы встаете.\n" + compact + "\n" + compact)
		if describe(p).Position != PositionStanding {
			t.Fatal("lost posture")
		}
	}
	for _, variant := range []string{"утро|И.КS", "день|...H", "вечер|IHDL", "рассвет|НПМКТ", "ночь|...S"} {
		day, flags, _ := strings.Cut(variant, "|")
		line := strings.NewReplacer("ночь", day, "...S", flags).Replace(compact)
		if CountPrompts(line+calmAfter) != 2 || LastPromptFight(line) != nil || NewParser().Parse(line).Prompt == nil {
			t.Fatal(variant)
		}
	}
}

func TestUnsupportedAndQuotedPrompts(t *testing.T) {
	for _, line := range []string{compact, unknown, calmAfter} {
		quote := "Гость говорит вам '" + line + "'\n"
		p := NewParser()
		q := &Inbox{OutputCursor: 3}
		p.inbox = q
		if d := p.Feed(quote); d.Prompt != nil || q.Unsupported || CountPrompts(quote) != 0 || len(q.events) != 1 || q.events[0].Kind != "tell" {
			t.Fatal("quoted prompt")
		}
	}
	for i := 0; i <= len(unknown); i++ {
		p := NewParser()
		q := &Inbox{OutputCursor: 8}
		p.inbox = q
		p.Feed(moat + yellow + unknown[:i])
		p.Feed(unknown[i:] + reset)
		if !q.Unsupported || q.HasPrompt || len(p.room.Contents) != 0 || CountPrompts(unknown) != 0 || LastPromptFight(unknown) != nil {
			t.Fatal(i)
		}
		p.Feed("\n" + calmAfter)
		if q.Unsupported || !q.HasPrompt || q.LastUnknown != 8 || q.Details != nil {
			t.Fatal(q.PromptStatus)
		}
	}
}

func TestSeparateFledWhileChased(t *testing.T) {
	p := NewParser()
	p.inbox = &Inbox{}
	const line = "Вы убегаете из битвы, потеряв 55 очков опыта.\n"
	p.Feed(line + calmAfter + "\nДикий кабан пришел с севера.\nУдар!\n" + line + calmAfter)
	got := p.inbox.Snapshot()
	if len(got.Events) != 2 || got.Through != 2 || got.Events[0].Kind != "fled" || got.Events[1].Kind != "fled" {
		t.Fatal(got)
	}
	if err := p.inbox.Ack(1); err != nil || len(p.inbox.Snapshot().Events) != 1 || p.inbox.Snapshot().Events[0].ID != 2 {
		t.Fatal("lost second flight")
	}
}
