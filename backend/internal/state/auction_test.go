package state

import "testing"

func TestEmptyAuctionStandsAlone(t *testing.T) {
	const none = "Пока никто ничего не выставлял на аукцион.\n"
	const prompt = "<478/478зд 525/539ма 318/365дв 6730954оп 662мон 14ч> "
	for text, want := range map[string]bool{
		none: true, "\n" + none: true, "\n\n" + none: true,
		"\x1b[1;33m" + none[:len(none)-1] + "\x1b[0m\n": true,

		"Пока никто ничего не выставлял на аук\n":                        false,
		"\nПока никто ничего не выставлял на\nаукцион.\n":                false,
		"\nПока никто ничего не выставлял на аукцион. Да.\n":             false,
		"\nГость говорит 'Пока никто ничего не выставлял на аукцион.'\n": false,
		"\nГость говорит 'Слушай.\n" + none + "Вот.'\n":                  false,
		"\nГость: " + none: false,
		"\nАукцион: пирог с грибами: выставлЯетсЯ первый раз (Ставок Нет).\n": false,
		"\nАукцион: Нет ставок на пирог с грибами - лот снЯт с аукциона.\n":   false,
		"\nАукцион: пирог: выставлЯетсЯ первый раз.\n" + none:                 false,
		"\n" + none + "Аукцион: пирог: выставлЯетсЯ первый раз.\n":            false,
		"\n" + none + "\n" + none: false,
		"\n" + none + "Стражник вытолкал вас за дверь.\n": false,
		"\n": false,
	} {
		raw := text + "\n" + prompt
		for i := range len(raw) + 1 {
			p, got, prompts := NewParser(), false, 0
			for _, part := range []string{raw[:i], raw[i:]} {
				for _, e := range p.Feed(part).Events {
					if e.Kind == Prompted {
						prompts++
						got = e.NoLots
						if got && !e.Reply {
							t.Fatalf("%q split at %d: not an answer", text, i)
						}
					}
				}
			}
			if got != want || prompts != 1 {
				t.Fatalf("%q split at %d: %v, %d prompts", text, i, got, prompts)
			}
		}
	}
}
