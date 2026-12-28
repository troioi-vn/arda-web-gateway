package httpapi

import "testing"

// The attack got only a combat prompt, then the enemy fled, so its line stays open for ten seconds.
func TestKitAfterUnansweredAttack(t *testing.T) {
	const (
		calm = "<464/464зд 483/500ма 254/358дв 5993914оп 4086мон 1ч> "
		war  = "\n<464/464зд 483/500ма 254/358дв 5993914оп Подлый человек:абсолютно здоров> \nПодлый человек убегает, сверкаЯ пЯтками!\n\n" + calm
		kit  = "На вас надето:\n<   оружие      >   (О) (*Волшебное*)кинжал\n<   щит         >    ---\n< второе оружие >   кинжал\n\n" + calm
	)
	for name, tc := range map[string]struct {
		before, command, reply string
		done                   bool
	}{
		"attack":       {"убить подлый", "экипировка все", kit, true},
		"short form":   {"убить подлый", "экипировка", kit, true},
		"kick":         {"лЯгнуть", "экипировка все", kit, true},
		"abbreviation": {"убить подлый", "экип", kit, false},
		"other text":   {"убить подлый", "экипировка все", "Вы достали кинжал.\n\n" + calm, false},
		"interrupted":  {"убить подлый", "экипировка все", "На вас надето:\n<   оружие      >   кинжал\nГость уходит на запад.\n\n" + calm, false},
		"no rows":      {"убить подлый", "экипировка все", "На вас надето:\n\n" + calm, false},
		"step":         {"запад", "экипировка все", kit, false},
		"spell":        {"колд исцеление", "экипировка все", kit, false},
		"older list":   {"экипировка", "экипировка все", kit, false},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(calm)
			a.upstream.SetResponse(tc.before, war)
			a.call("send", args{"session_id": a.id, "commands": []string{tc.before}, "wait_ms": 100})
			a.upstream.SetResponse(tc.command, tc.reply)
			b := act(a, 400, args{"fight_starts": true}, tc.command).Batch
			if b.Completed != tc.done || b.ReplyPending == tc.done {
				t.Fatalf("%+v", b)
			}
		})
	}
}
