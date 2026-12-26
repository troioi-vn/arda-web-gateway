package state

import "testing"

func TestDescriptionIsNotADoor(t *testing.T) {
	const prompt = "<242/290зд 258/395ма 128/263дв 2633329оп 4820мон 23ч> "
	fir := "Ель закрывает проход своими колючими ветвями."
	for _, line := range []string{"(Серая Аура)" + fir, fir} {
		p := NewParser()
		for range 2 {
			p.Feed("В самом сердце старого леса.\nТемно.\nВыходы: север восток юг запад.\n" + line + "\n\n" + prompt)
			if p.room.Stale || len(p.room.Contents) != 1 || p.room.Contents[0].Text != line {
				t.Fatalf("%q: %+v", line, p.room)
			}
		}
		for _, door := range []string{"Гость закрывает дверь.", "Вы открываете дверь.", "Гость закрывает проход."} {
			p.room.Stale = false
			p.Feed("\n" + door + "\n" + prompt)
			if !p.room.Stale || p.room.StaleReason != "open_close" {
				t.Fatalf("%q: %+v", door, p.room)
			}
			p.room.StaleReason = ""
		}
	}
	// A trail is not somebody leaving.
	p := NewParser()
	p.Feed("Поле.\nРовно.\nВыходы: север восток.\n" + prompt + "Следы уходЯт на восток.\n" + prompt)
	if p.room.Stale {
		t.Fatalf("%+v", p.room)
	}
	p.Feed("\nГость уходит на восток.\n" + prompt)
	if p.room.StaleReason != "departure" {
		t.Fatalf("%+v", p.room)
	}
}
