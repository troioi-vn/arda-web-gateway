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

func TestVisionOrderAndSplits(t *testing.T) {
	const seen = "<220/306зд 350/402ма 150/170дв 100оп Бук:ранен> "
	const hidden = "<210/306зд 350/402ма 150/170дв 100оп Кто-то> "
	const cure = "Вы излечились от слепоты.\n"
	const hit = "Удар в глаз бука повреждает вас!\n"
	for _, tc := range []struct{ input, want string }{
		{calmPrompt, "unknown"}, {hidden, "unknown"}, {seen + "Удар в глаз бука не попадает в вас.\n" + hidden, "unknown"},
		{seen + cure + seen + hit + hidden, "maybe_blinded"}, {seen + cure + hit + hidden, "maybe_blinded"},
		{seen + hit + cure + hidden, "clear"}, {seen + hit + hidden + cure + calmPrompt, "clear"},
		{seen + hit + hidden + calmPrompt, "maybe_blinded"}, {seen + hit + hidden + seen, "clear"},
		{seen + hit + "Вы ослепли!\n" + hidden, "blinded"}, {"Вы ослепли!\n" + seen, "blinded"},
		{seen + hit + hidden + "Гость говорит 'Вы прозрели.'\n" + calmPrompt, "maybe_blinded"},
	} {
		for i := 0; i <= len(tc.input); i++ {
			q, p, _ := liveInbox()
			p.Feed(tc.input[:i])
			if n := q.Snapshot().Through; n != 0 {
				if err := q.Ack(n); err != nil {
					t.Fatal(err)
				}
			}
			p.Feed(tc.input[i:])
			if got := q.Vision(); got != tc.want {
				t.Fatalf("split %d, want %s, got %s in %q", i, tc.want, got, tc.input)
			}
		}
	}
}

// These descriptions can arrive without any command. A title and exits
// can even be misattributed to an unrelated line. Neither a parsed room
// nor the shape of a scan establishes that the character can see.
func TestVisionNeedsIndependentEvidence(t *testing.T) {
	const (
		room   = "Роща.\nСветло.\nВыходы: север юг.\n"
		scan   = "Вы смотрите в разных направлениях и видите:\n===( север )===\nДорога.\n"
		hidden = "<188/188зд 100/100ма 75/140дв 176189оп Кто-то> "
		known  = "<188/188зд 100/100ма 75/140дв 176189оп Волк:ранен> "
	)
	for name, sample := range map[string]string{
		"room":             room + calmPrompt,
		"coloured":         white + "Роща." + reset + "\nСветло.\nВыходы: юг.\n" + calmPrompt,
		"scan":             scan + calmPrompt,
		"partial room":     room,
		"partial scan":     scan + calmPrompt[:10],
		"darkness":         room + calmPrompt + "Темно хоть глаз выколи...\n" + calmPrompt,
		"chat":             "Гость говорит 'Вы прозрели.'\nГость говорит 'Выходы: север.'\n" + calmPrompt,
		"false title":      "Волк рычит.\nВыходы: север.\n" + calmPrompt,
		"old room":         room + calmPrompt + "Гость уходит на юг.\n" + calmPrompt,
		"missing title":    "Выходы: юг.\n" + calmPrompt,
		"unknown opponent": room + hidden,
	} {
		t.Run(name, func(t *testing.T) {
			for want, initial := range map[string]string{
				"unknown":       calmPrompt,
				"blinded":       "Вы ослепли!\n" + calmPrompt,
				"maybe_blinded": known + "Удар в глаз волка повреждает вас!\n" + hidden + calmPrompt,
			} {
				q, p, _ := liveInbox()
				p.Feed(initial)
				if got := q.Vision(); got != want {
					t.Fatalf("initial %s, want %s", got, want)
				}
				if n := q.Snapshot().Through; n != 0 {
					if err := q.Ack(n); err != nil {
						t.Fatal(err)
					}
				}
				p.Feed(sample)
				if got := q.Vision(); got != want {
					t.Errorf("after description %s, want %s", got, want)
				}
				if slices.Contains(kinds(q), "sight_restored") {
					t.Error("spurious recovery")
				}
			}
		})
	}
}
