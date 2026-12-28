package state

import (
	"reflect"
	"testing"
)

func TestPipeIsNotADeparture(t *testing.T) {
	const (
		prompt = "<449/449зд 487/487ма 356/356дв 2259827оп 11366мон 21ч> "
		title  = "ПрЯмой туннель.\n"
		text   = "Сильный ветер бьет вам в лицо. В глазах режет, и любаЯ гримаса вызывает \nнестерпимую боль. Этот участок туннелЯ прЯмой и ровный, зато вдоль гладко \nобработанных стен тЯнутсЯ какие-то трубы - можно держатьсЯ за них, чтобы \nне снесло.\n"
		exits  = "Выходы: восток запад.\n"
		pipe   = "БольшаЯ труба выходит из пола и уходит в потолок.\n"
		orc    = magenta + "Черный муравей ползает по земле." + reset + "\n"
		leaves = "Черный муравей уходит на запад.\n"
		look   = title + text + exits + pipe
		end    = "\n" + prompt
	)
	run := func(chunks ...string) *Parser {
		p := NewParser()
		for _, s := range chunks {
			p.Feed(s)
		}
		return p
	}
	room := func(chunks ...string) Room {
		p := run(chunks...)
		if p.room == nil {
			t.Fatalf("no room after %q", chunks)
		}
		r := *p.room.clone()
		r.SeenAt = ""
		return r
	}
	has := func(r Room, text string) bool {
		for _, line := range r.Contents {
			if line.Text == text {
				return true
			}
		}
		return false
	}
	const shown = "БольшаЯ труба выходит из пола и уходит в потолок."
	fresh := room(look + end)
	if fresh.Stale || fresh.Partial || len(fresh.Changes) > 0 || fresh.Title != "ПрЯмой туннель." || len(fresh.Exits) != 2 || len(fresh.Contents) != 1 || !has(fresh, shown) {
		t.Fatalf("%+v", fresh)
	}
	for i := range len(look) {
		r := room(look[:i], look[i:]+end)
		r.adjustUntil = fresh.adjustUntil
		if !reflect.DeepEqual(r, fresh) {
			t.Fatalf("split at %d: %+v", i, r)
		}
	}
	for name, chunks := range map[string][]string{
		"next to a creature": {title + text + exits + orc + pipe + end},
		"above a creature":   {look + orc + end},
		"looked again":       {look + end, look + end},
		"a new look":         {look + end, "\n" + leaves + end, look + end},
		"walked in":          {"Поворот.\nВыходы: запад.\n" + end, look + end},
	} {
		if r := room(chunks...); r.Stale || len(r.Changes) > 0 || !has(r, shown) {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// It is neither the title nor a doubt about the title of a room below it.
	if p := run(look); p.roomTitle != "" || p.room.Stale {
		t.Errorf("%q %+v", p.roomTitle, p.room)
	}

	for name, chunks := range map[string][]string{
		"leaves first":       {title + text + exits + leaves + pipe + end},
		"leaves next":        {look + leaves + end},
		"after an empty one": {look + "\n" + leaves + end},
		"after the prompt":   {look + orc + end, "\n" + leaves + end},
	} {
		r := room(chunks...)
		if r.StaleReason != "departure" || !reflect.DeepEqual(r.Changes, []string{"Черный муравей уходит на запад."}) || !has(r, shown) {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// Outside the list below the exits the words keep their usual meaning.
	for name, chunks := range map[string][]string{
		"after the prompt":     {look + end, "\n" + pipe + end},
		"direct":               {look + end, pipe + end},
		"after an empty line":  {title + text + exits + "\n" + pipe + end},
		"empty, then an item":  {title + text + exits + "\n" + orc + pipe + end},
		"no title":             {exits + pipe + end},
		"above the new exits":  {"Поворот.\nВыходы: запад.\n" + end, pipe + end},
		"longer":               {title + text + exits + "СтараЯ большаЯ труба выходит из пола и уходит в потолок.\n" + end},
		"another pipe":         {title + text + exits + "МаленькаЯ труба выходит из пола и уходит в потолок.\n" + end},
		"another way":          {title + text + exits + "БольшаЯ труба выходит из пола и уходит в стену.\n" + end},
		"only the second half": {title + text + exits + "БольшаЯ труба уходит в потолок.\n" + end},
		"creature":             {title + text + exits + "Гоблин уходит в потолок.\n" + end},
	} {
		if r := room(chunks...); r.StaleReason != "departure" || len(r.Changes) != 1 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// An older doubt survives the line alone.
	before := room(look+end, "\n"+leaves+end)
	after := room(look+end, "\n"+leaves+end, "\n"+pipe+end)
	if after.StaleReason != "departure" || len(after.Changes) != len(before.Changes)+1 {
		t.Errorf("%+v, then %+v", before, after)
	}
	quoted := room(look+end, "\nГость говорит '"+pipe[:len(pipe)-1]+"'\n"+end)
	if quoted.Stale || len(quoted.Contents) != 1 {
		t.Errorf("%+v", quoted)
	}
	if r := room(title + text + exits + "Гость говорит '" + pipe[:len(pipe)-1] + "'\n" + end); r.Stale || has(r, shown) {
		t.Errorf("%+v", r)
	}
	// A fall in the same block still wins.
	fall := "...ваши ноги подкосились от ужаса, и вы почувствовали, что проваливаетесь под землю.\n"
	for _, s := range []string{look + fall + end, title + text + exits + fall + pipe + end} {
		if r := room(s); !r.Stale || len(r.Exits) != 0 || r.StaleReason == "" {
			t.Errorf("%+v", r)
		}
	}
}
