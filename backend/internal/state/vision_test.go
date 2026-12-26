package state

import (
	"slices"
	"testing"
)

func TestProbableBlindness(t *testing.T) {
	const (
		known  = "<216/271зд 127/380ма 148/259дв 1561490оп Снага:имеет несколько глубоких ран> "
		unseen = "<191/271зд 127/380ма 146/259дв 1561490оп Кто-то> "
		slash  = "\nУдаром лезвия снага разрезает вас!\n"
		strike = "Удар в глаз снаги повреждает вас!\n"
		cured  = "\nВы излечились от слепоты.\n"
	)
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"seen in play":      {known + slash + strike + unseen + "\n" + unseen + cured + known, []string{"maybe_blinded", "sight_restored"}},
		"second sample":     {"<216/271зд 127/380ма 148/259дв 1561490оп Упрямый козел:слегка ранен> \nУдар в глаз упрямого козла слегка повреждает вас!\n" + unseen, []string{"maybe_blinded"}},
		"second strike":     {known + slash + strike + unseen + strike + unseen, []string{"maybe_blinded"}},
		"after recovery":    {known + strike + unseen + cured + known + strike + unseen, []string{"maybe_blinded", "sight_restored", "maybe_blinded"}},
		"silent recovery":   {known + strike + unseen + "\n" + known + strike + unseen, []string{"maybe_blinded", "maybe_blinded"}},
		"announced":         {known + "Удар в глаз снаги царапает вас.\nВы ослепли!\n" + unseen, []string{"blinded"}},
		"announced later":   {known + strike + unseen + "\nВы ослепли!\n" + unseen, []string{"maybe_blinded", "blinded"}},
		"name stays":        {known + slash + strike + known, nil},
		"dodged":            {known + "Вы уклонились, но все же удар в глаз снаги слегка повреждает вас!\n" + unseen, nil},
		"missed":            {known + "Удар в глаз снаги не попадает в вас.\n" + unseen, nil},
		"missed by a mile":  {known + "Удар в глаз снаги промахиваетсЯ мимо вас.\n" + unseen, nil},
		"someone else":      {known + "Удар в глаз снаги повреждает Гостя!\n" + unseen, nil},
		"quote":             {known + "Гость говорит '" + strike[:len(strike)-1] + "'\n" + unseen, nil},
		"no strike":         {known + slash + unseen, nil},
		"earlier block":     {known + strike + known + slash + unseen, nil},
		"no known opponent": {calmPrompt + strike + unseen, nil},
		"fight ended":       {known + strike + calmPrompt + unseen, nil},
		"new room":          {known + strike + "Роща.\nВыходы: север.\n" + unseen, nil},
		"unsupported":       {known + "<1/2зд 3/4ма 5/6xx 7оп> " + strike + unseen, nil},
	} {
		t.Run(name, func(t *testing.T) {
			for i := 0; i <= len(tc.text); i += 5 {
				p, q := NewParser(), &Inbox{}
				p.inbox = q
				p.Feed(tc.text[:i])
				p.Feed(tc.text[i:])
				if got := kinds(q); !slices.Equal(got, tc.want) {
					t.Fatalf("split %d: got %v, want %v", i, got, tc.want)
				}
			}
		})
	}
	q := &Inbox{}
	s := &Service{store: newMemoryStore()}
	for _, part := range []struct {
		id, text string
		inbox    *Inbox
	}{{"a", known, q}, {"b", strike + unseen, q}} {
		if part.id == "b" {
			q = &Inbox{}
			part.inbox = q
		}
		if err := s.Ingest(part.id, part.text, part.inbox); err != nil {
			t.Fatal(err)
		}
	}
	q.EndBlock()
	if len(q.events) != 0 {
		t.Fatal("crossed a session")
	}
	// Private input between the name and the strike breaks continuity.
	p := NewParser()
	p.inbox = q
	p.Feed(known)
	q.EndBlock()
	p.Feed(strike + unseen)
	if len(q.events) != 0 {
		t.Fatal("crossed private input")
	}
}
