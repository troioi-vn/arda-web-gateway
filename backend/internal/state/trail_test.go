package state

import (
	"reflect"
	"testing"
)

func TestTrailIsNotADeparture(t *testing.T) {
	const (
		prompt = "<449/449зд 461/487ма 344/356дв 3140463оп 10870мон 13ч> "
		look   = "УдачнаЯ улица.\nШумно.\nВыходы: север юго-восток.\n" + magenta + "Черный муравей ползает по земле." + reset + "\n" + magenta + "Волки рычат." + reset + "\n\n" + prompt
		leaves = "Черный муравей уходит на юго-восток.\n"
	)
	room := func(text ...string) Room {
		p := NewParser()
		p.Feed(look)
		for _, s := range text {
			p.Feed(s)
		}
		r := *p.room.clone()
		r.SeenAt = ""
		return r
	}
	fresh, left := room(), room("\n"+leaves+"\n"+prompt)
	if fresh.Stale || len(fresh.Contents) != 2 || !left.Stale || left.StaleReason != "departure" || len(left.Contents) != 1 {
		t.Fatalf("%+v %+v", fresh, left)
	}
	same := func(name string, got, want Room) {
		t.Helper()
		// Only the clock may differ, never whether the look can still be adjusted.
		expired := got.adjustUntil.IsZero() != want.adjustUntil.IsZero()
		got.adjustUntil = want.adjustUntil
		if expired || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	for _, to := range []string{"на север", "на юг", "на восток", "на запад", "на северо-восток", "на северо-запад", "на юго-восток", "на юго-запад", "вниз", "вверх"} {
		trail := "Следы уходЯт " + to + ".\n"
		if trailReply("следы уходят "+to+".") != "trail_found" {
			t.Error(to)
		}
		same(to, room(trail+"\n"+prompt), fresh)
		same(to+" in pieces", room(trail[:len(trail)-9], trail[len(trail)-9:]+"\n"+prompt), fresh)
		// It neither hides a real departure nor clears an older one.
		same(to+" then leaves", room(trail+leaves+"\n"+prompt), left)
		same("leaves then "+to, room(leaves+trail+"\n"+prompt), left)
		same("left, then "+to, room("\n"+leaves+"\n"+prompt, trail+"\n"+prompt), left)
	}
	for _, line := range []string{"Волки уходЯт на юго-восток.", "Старые следы уходЯт на юго-восток.", "Следопыты уходЯт на юг.", "Волки уходЯт вниз.", "Старые следы уходЯт вниз.", "Гость уходит вниз.", "Волки уходЯт вверх.", "Старые следы уходЯт вверх.", "Гость уходит вверх.", "Следы ненадолго уходЯт вверх.", "Гость уходит на северо-запад."} {
		if r := room("\n" + line + "\n\n" + prompt); r.StaleReason != "departure" {
			t.Errorf("%s: %+v", line, r)
		}
	}
	for _, line := range []string{"следы уходят на юго.", "следы уходят на юго-север.", "следы уходят на северо-юг.", "следы уходят на восток-юг.", "следы уходят на юго-восток", "следы уходят на юго-восток. или нет.",
		"гость говорит 'следы уходят на юго-восток.'", "следы уходит на юго-восток.", "мадам уходит на юго-восток.",
		"следы уходят вниз", "следы уходят вниз. или нет.", "следы уходят на вниз.", "следы ведут вниз.", "следы уходят вниз на юг.", "следы уходят вверх", "следы уходят вверх. или нет.", "следы уходят на вверх.", "следы ведут вверх.", "следы уходит вверх.", "гость говорит 'следы уходят вверх.'", "следы уходит вниз.", "гость говорит 'следы уходят вниз.'"} {
		if got := trailReply(line); got != "" {
			t.Errorf("%s: %s", line, got)
		}
	}
	for _, to := range []string{"вниз", "вверх"} {
		same("quote "+to, room("\nГость говорит 'Следы уходЯт "+to+".'\n\n"+prompt), fresh)
	}
	// In a scan the same words are no description of a side, and a real
	// departure next to them still counts.
	const scan = "Вы смотрите в разных направлениЯх и видите:\n===( юго-восток )===\n"
	same("scan, trail, leaves", room(scan+"Следы уходЯт вниз.\n"+leaves+"\n"+prompt), left)
	same("quote", room("\nГость говорит 'Следы уходЯт на юго-восток.'\n\n"+prompt), fresh)
}
