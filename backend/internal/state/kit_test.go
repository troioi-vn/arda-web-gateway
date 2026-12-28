package state

import "testing"

func TestKitPageIsWhole(t *testing.T) {
	const calm = "<240/271зд 300/380ма 180/259дв 1799613оп 4086мон 1ч> "
	const empty = "<   щит         >    --- \n"
	for text, want := range map[string]bool{
		dualKit + "\n":                   true,
		ownKit + mainHand + empty + "\n": true,
		ownKit + "\n":                    false,
		"\n" + dualKit + "\n":            false,
		mainHand + secondHand + "\n":     false,
		"На Госте надето:\n" + mainHand + "\n":        false,
		"Гость сказал 'На вас надето:'\n" + mainHand:  false,
		"Вам хочется есть!\n" + dualKit:               false,
		dualKit + "Гость уходит на запад.\n":          false,
		ownKit + mainHand + "Вы вздыхаете.\n" + empty: false,
		dualKit + dualKit: false,
		ownKit + "< оружие > <щит> кинжал\n":             false,
		"Вы достали кинжал.\n\n":                         false,
		ownKit + mainHand + "Вам хочется пить!\n" + "\n": false,
	} {
		for _, size := range []int{len(text) + len(calm), 7} {
			p := NewParser()
			p.Feed(calm)
			var kit bool
			for rest := []rune(text + calm); len(rest) > 0; {
				n := min(size, len(rest))
				for _, e := range p.Feed(string(rest[:n])).Events {
					kit = kit || e.Kit
				}
				rest = rest[n:]
			}
			if kit != want {
				t.Errorf("%q in pieces of %d: %v", text, size, kit)
			}
		}
	}
}
