package state

import (
	"testing"
	"time"
)

func TestTargetDoubt(t *testing.T) {
	const (
		head   = "<387/464зд 343/500ма 297/358дв 3426543оп "
		varg   = head + "Варг:почти мертв> "
		heron  = head + "Серая цапля:абсолютно здоровa> " // Latin a, as the game sends it.
		unseen = head + "Кто-то> "
		calm   = head + "60мон 5ч> "
		kill   = "\nВарг убит!\nВы получаете 24965 очков опыта (109560 за весь бой).\nВарг падает МЕРТВЫМ.\n"
		look   = "Лес.\nВыходы: север.\n"
	)
	for name, tc := range map[string]struct {
		before, after []string // The token is taken in between.
		private       bool
		wait          time.Duration
		reason, line  string
	}{
		"same prompt":                  {},
		"another round":                {after: []string{"\nВарг ранит вас.\n" + varg}},
		"wounds get worse":             {before: []string{head + "Варг:сильно ранен> "}, after: []string{"\n" + varg}},
		"wounds partly healed":         {after: []string{"\n" + head + "Варг:сильно ранен> "}},
		"first scratch":                {before: []string{head + "Варг:абсолютно здоров> "}, after: []string{"\n" + varg}},
		"somebody walks in":            {after: []string{"\nСерая цапля пришла с запада.\n" + varg}},
		"somebody else flees":          {after: []string{"\nСерая цапля улепетывает прочь!\n" + varg}},
		"kill in chat":                 {after: []string{"\nГость говорит 'Варг убит!'\n" + varg}},
		"tell about a kill":            {after: []string{"\nГость сказал вам 'Варг убит!'\n" + varg}},
		"help on dying":                {after: []string{"\nСМЕРТЬ\nКогда враг убит, вы получаете опыт за весь бой.\nПобежденный падает мертвым.\n" + varg}},
		"prompt in chat":               {after: []string{"\nГость говорит '" + heron + "'\n" + varg}},
		"heron after the kill":         {after: []string{kill + heron}, reason: TargetChanged, line: "Варг убит!"},
		"namesake after the kill":      {after: []string{kill + varg}, reason: TargetChanged, line: "Варг убит!"},
		"kill without experience":      {after: []string{"\nВарг мертв!\n" + varg}, reason: TargetChanged, line: "Варг мертв!"},
		"experience alone":             {after: []string{"\nВы получаете 1 очко опыта (1 за весь бой).\n" + varg}, reason: TargetChanged, line: "Вы получаете 1 очко опыта (1 за весь бой)."},
		"full name in the verdict":     {after: []string{"\nЧерный варг убит!\n" + varg}, reason: TargetChanged, line: "Черный варг убит!"},
		"namesake after a flight":      {after: []string{"\nВарг улепетывает прочь!\n" + varg}, reason: TargetChanged, line: "Варг улепетывает прочь!"},
		"we fled and were caught":      {after: []string{"\nВы убегаете из битвы.\n" + varg}, reason: TargetChanged, line: "Вы убегаете из битвы."},
		"silent switch":                {after: []string{"\n" + heron}, reason: TargetChanged, line: heron[:len(heron)-1]},
		"switch and back":              {after: []string{"\n" + heron, "\n" + varg}, reason: TargetChanged, line: varg[:len(varg)-1]},
		"switch and back in one piece": {after: []string{"\n" + heron + "\n" + varg}, reason: TargetChanged, line: varg[:len(varg)-1]},
		"a body without a scratch":     {after: []string{"\n" + head + "Варг:абсолютно здоров> "}, reason: TargetChanged, line: head + "Варг:абсолютно здоров>"},
		"calm and back":                {after: []string{"\n" + calm, "\n" + varg}, reason: TargetChanged, line: calm[:len(calm)-1]},
		"over":                         {after: []string{kill + calm}, reason: NotFighting},
		"unseen":                       {after: []string{"\n" + unseen}, reason: TargetUnknown, line: unseen[:len(unseen)-1]},
		"unseen and back":              {after: []string{"\n" + unseen, "\n" + varg}, reason: TargetChanged, line: unseen[:len(unseen)-1]},
		"kill without its prompt":      {after: []string{"\nВарг убит!\n"}, reason: FightUnknown},
		"half a prompt":                {after: []string{"\n" + head}, reason: FightUnknown},
		"silence":                      {wait: freshPrompt + time.Second, reason: FightUnknown},
		"compact prompt":               {after: []string{"\n>494/841з 126/130м 358/377д 19212$ (ночь) 3730589оп (...S)>"}, reason: FightUnknown},
		"compact prompt and back":      {after: []string{"\n>494/841з 126/130м 358/377д 19212$ (ночь) 3730589оп (...S)>", "\n" + varg}, reason: TargetChanged},
		"unsupported and back":         {after: []string{"\n<387/464зд | 343/500ма | 297/358дв | Варг>", "\n" + varg}, reason: TargetChanged},
		"private input in between":     {private: true, after: []string{"\n" + varg}, reason: TargetChanged},
		"another room":                 {before: []string{"Поляна.\nВыходы: юг.\n" + varg}, after: []string{"\n" + look + varg}, reason: TargetChanged},
	} {
		run := func(t *testing.T, split func(string) []string) {
			now := time.Date(2026, 12, 28, 0, 2, 26, 0, time.UTC)
			q := &Inbox{clock: func() time.Time { return now }}
			svc := &Service{parser: NewParser(), store: newMemoryStore()}
			feed := func(texts []string) {
				for _, text := range texts {
					for _, part := range split(text) {
						q.OutputCursor++
						if err := svc.Ingest("s", part, q); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if tc.before == nil {
				tc.before = []string{varg}
			}
			feed(tc.before)
			id := q.Target().ID
			if id == 0 {
				t.Fatal("no target")
			}
			if tc.private {
				q.EndBlock()
				q.ForgetHidden()
			}
			feed(tc.after)
			now = now.Add(tc.wait)
			reason, line := q.Target().Doubt(id, q.FightDoubt())
			if reason != tc.reason || tc.line != "" && line != tc.line {
				t.Fatalf("got %q %q, want %q %q", reason, line, tc.reason, tc.line)
			}
			if reason, _ := q.Target().Doubt(q.Target().last+1, ""); reason != TargetInvalid {
				t.Fatal("a token from the future", reason)
			}
		}
		t.Run(name, func(t *testing.T) { run(t, func(s string) []string { return []string{s} }) })
		t.Run(name+", rune by rune", func(t *testing.T) {
			run(t, func(s string) (parts []string) {
				for _, r := range s {
					parts = append(parts, string(r))
				}
				return parts
			})
		})
	}
}
