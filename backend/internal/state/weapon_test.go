package state

import (
	"testing"
	"time"
)

const (
	knocked    = "Липа выбила оружие у вас из рук!\n"
	ownKit     = "На вас надето:\n"
	mainHand   = "<   оружие      >   (О) (Светится белым)(*Волшебное*)(Светится)арнорский палаш\n"
	secondHand = "< второе оружие >   (О) (Светится белым)(*Волшебное*)хрустальный кинжал\n"
	buckler    = "<     щит       >   стальной щит\n"
	dualKit    = ownKit + mainHand + secondHand
	noMain     = "<   оружие      >    --- \n"
	noSecond   = "< второе оружие >    --- \n"
	noShield   = "<   щит         >    --- \n"
	noHeld     = "< зажато в руке >    --- \n"
	noThrown   = "< метательное   >    --- \n"
	// The order of the report from 28.12, 01:15 UTC.
	fullDual   = ownKit + noShield + mainHand + noHeld + secondHand + noThrown
	fullSingle = ownKit + noShield + mainHand + noHeld + noSecond + noThrown
	armed      = "Вы взяли в руки арнорский палаш.\n"
)

func TestWeaponEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		clears              bool
	}{
		{"main alone unknown", "", ownKit + mainHand, false},
		{"main alone known", ownKit + mainHand, ownKit + mainHand, true},
		{"shield alone", ownKit + buckler + mainHand, ownKit + buckler, false},
		{"shield restored", "", ownKit + buckler + mainHand, true},
		{"two weapons reversed", "", ownKit + secondHand + mainHand, true},
		{"still one", dualKit, ownKit + "<   оружие      > хрустальный кинжал\n", false},
		{"still second", dualKit, ownKit + secondHand, false},
		{"prior page", dualKit, mainHand + secondHand, false},
		{"separate pages", dualKit, ownKit + mainHand + compact + "\n" + ownKit + secondHand, false},
		{"foreign", dualKit, "На нём надето:\n" + mainHand + secondHand, false},
		{"interrupted", dualKit, ownKit + mainHand + "Гость говорит 'привет'\n" + secondHand, false},
		{"duplicate slot", "", dualKit + mainHand, false},
		{"empty item", "", ownKit + mainHand + "< второе оружие > (О)\n", false},
		{"broken row", "", dualKit + "< щит", false},
		{"bad prompt", "", dualKit + unknown + "\n", false},
		{"pickup", "", "Вы взяли хрустальный кинжал.\n", false},
		{"failure", "", "Вы не можете удержать арнорский палаш в руках, положите что-нибудь в сумку.\n", false},
		{"command", "", "вооружиться палаш\n", false},
		{"quote", "", "Гость говорит вам 'Вы взяли в руки арнорский палаш.'\n", false},
		{"wield", "", armed, true},
		{"new loss after equip", "", armed + knocked, false},
		{"loss mid-list", "", ownKit + mainHand + knocked + secondHand, false},
		{"repeat", "", knocked + armed, false},
		{"repeat single", ownKit + mainHand, knocked + armed + ownKit + mainHand, true},
		{"changed kit", ownKit + mainHand, ownKit + secondHand + compact + "\n" + ownKit + mainHand, false},
		{"repeat then verified", "", knocked + dualKit, true},
		{"all slots, two blades", "", fullDual, true},
		{"all slots, repeated loss", fullDual, knocked + knocked + fullDual, true},
		{"all slots, shield", "", ownKit + buckler + mainHand + noHeld + noSecond + noThrown, true},
		{"all slots, one blade, kit unknown", "", fullSingle, false},
		{"all slots, one blade twice", "", fullSingle + compact + "\n" + fullSingle, false},
		{"all slots, one blade of two", fullDual, fullSingle, false},
		{"all slots, one blade of a shield pair", ownKit + buckler + mainHand + noSecond, fullSingle, false},
		{"all slots, one blade of one", fullSingle, fullSingle, true},
		{"all slots, main hand empty", fullDual, ownKit + noShield + noMain + secondHand, false},
		{"all slots, only a shield", "", ownKit + buckler + noMain + noSecond, false},
		{"all slots, both hands empty", "", ownKit + noShield + noMain + noSecond, false},
		{"empty and filled second", "", ownKit + mainHand + noSecond + secondHand, false},
		{"filled and empty second", "", dualKit + noSecond, false},
		{"empty and filled main", "", ownKit + noMain + mainHand + secondHand, false},
		{"empty shield twice", "", ownKit + noShield + dualKit[len(ownKit):] + noShield, false},
		{"two dashes", "", ownKit + mainHand + "<   щит         >    -- \n" + secondHand, false},
		{"four dashes", "", ownKit + mainHand + "<   щит         >    ---- \n" + secondHand, false},
		{"dashes and a word", "", ownKit + mainHand + "< второе оружие >    --- кинжал\n", false},
		{"flagged dashes", "", ownKit + mainHand + "<   щит         >   (О) ---\n" + secondHand, false},
		{"no slot name", "", ownKit + mainHand + "<               >    --- \n" + secondHand, false},
		{"bare dashes", "", ownKit + mainHand + "---\n" + secondHand, false},
		{"all slots, interrupted", "", ownKit + noShield + mainHand + "Гость говорит 'привет'\n" + noHeld + secondHand, false},
		{"all slots, foreign", "", "На Госте надето:\n" + fullDual[len(ownKit):], false},
		{"all slots, separate pages", "", ownKit + noShield + mainHand + noSecond + compact + "\n" + ownKit + noShield + noMain + secondHand, false},
		{"all slots before the loss", fullDual, "", false},
		{"loss inside all slots", "", ownKit + noShield + mainHand + knocked + noHeld + secondHand, false},
		{"loss after all slots", "", fullDual + knocked, false},
		{"all slots, bad prompt", "", fullDual + unknown + "\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser()
			q := &Inbox{}
			p.inbox = q
			p.Feed(tc.before + compact + "\n" + knocked + tc.after + compact)
			if (q.WeaponCheck() == nil) != tc.clears || q.Snapshot().Through == 0 {
				t.Fatalf("%+v, %+v", q.weapons, q.Snapshot())
			}
		})
	}
}

func TestWeaponPageFragments(t *testing.T) {
	for _, page := range []string{
		ownKit + "\x1b[33m" + mainHand + "\x1b[0m" + secondHand + compact,
		ownKit + noShield + "\x1b[33m" + mainHand + "\x1b[0m" + noHeld + secondHand + noThrown + compact,
	} {
		testWeaponPageFragments(t, page)
	}
}

func testWeaponPageFragments(t *testing.T, page string) {
	t.Helper()
	for i := 0; i < len(page); i++ {
		p := NewParser()
		q := &Inbox{}
		p.inbox = q
		p.Feed(knocked + page[:i])
		if w := q.WeaponCheck(); w == nil || w.LastRoom != "" {
			t.Fatalf("premature at %d: %+v", i, w)
		}
		p.Feed(page[i:])
		if q.WeaponCheck() != nil {
			t.Fatalf("split at %d", i)
		}
	}
}

func TestWeaponCheckBoundaries(t *testing.T) {
	p := NewParser()
	now := time.Unix(89, 0)
	q := &Inbox{CharacterName: "Гость", clock: func() time.Time { return now }}
	p.inbox = q
	p.Feed("Роща.\nВыходы: юг.\n" + compact + "\n" + knocked)
	first := q.WeaponCheck()
	if first == nil || first.LastRoom != "Роща." || first.ReceivedAt != q.events[0].ReceivedAt {
		t.Fatal(first)
	}
	now = now.Add(time.Second)
	p.Feed(compact + "\nДвор.\nВыходы: север.\n" + compact + "\n" + knocked + dualKit)
	q.ForgetHidden()
	p.Feed(compact)
	second := q.WeaponCheck()
	if second == nil || second.LastRoom != "Двор." || first.LastRoom != "Роща." || first.ReceivedAt == second.ReceivedAt || len(q.events) != 1 || q.events[0].Count != 2 {
		t.Fatal(first, second, q.events)
	}
	if err := q.Ack(1); err != nil || q.WeaponCheck() != second || len(q.PendingStops(nil)) != 1 {
		t.Fatal(err, q.events)
	}
	if err := q.Ack(2); err != nil || q.WeaponCheck() != second || len(q.PendingStops(nil)) != 0 {
		t.Fatal(err, q.events)
	}
	p.Feed("\n*: Гость" + departureSuffix + "\n" + compact)
	if q.WeaponCheck() != nil {
		t.Fatal("retained after character exit")
	}
}

func TestLeftHandChangesSingleWeaponEvidence(t *testing.T) {
	const left = "Вы взяли хрустальный кинжал в левую руку.\n"
	const loss = "Колченогий горбун выбил оружие у вас из рук!\n"
	for _, tc := range []struct {
		name, before, after string
		pending             bool
	}{
		{"left before loss", left, ownKit + mainHand, true},
		{"left after loss", "", left + ownKit + mainHand, true},
		{"two losses", left, loss + armed + ownKit + mainHand, true},
		{"repeated left", "", left + left, true},
		{"partial", "", "Вы взяли хрустальный кинжал в левую руку", true},
		{"chat", "Гость говорит вам 'Вы взяли хрустальный кинжал в левую руку.'\n", ownKit + mainHand, false},
		{"refusal", "Вы не взяли хрустальный кинжал в левую руку.\n", ownKit + mainHand, false},
		{"pickup", "Вы взяли хрустальный кинжал.\n", ownKit + mainHand, false},
		{"extra text", "Вы взяли хрустальный кинжал в левую руку. (цитата)\n", ownKit + mainHand, false},
		{"other player", "Гость взял хрустальный кинжал в левую руку.\n", ownKit + mainHand, false},
		{"verified shield", left, ownKit + mainHand + buckler, false},
		{"verified pair", left, loss + left + dualKit, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &Inbox{}
			p := NewParser()
			p.inbox = q
			p.Feed(ownKit + mainHand + compact + "\n" + tc.before + loss + tc.after + compact)
			if (q.WeaponCheck() != nil) != tc.pending {
				t.Fatal(q.weapons)
			}
		})
	}
}

func TestRepeatedDisarmAndRecall(t *testing.T) {
	const loss = "Колченогий горбун выбил оружие у вас из рук!\n"
	const left = "Вы взяли хрустальный кинжал в левую руку.\n"
	q := &Inbox{}
	p := NewParser()
	p.inbox = q
	p.Feed("Высокогорный луг.\nВыходы: восток.\n" + compact + "\n" + dualKit + compact + "\n" + loss + loss)
	if q.Snapshot().Through != 2 || len(q.events) != 1 || q.events[0].Count != 2 {
		t.Fatal(q.Snapshot())
	}
	if err := q.Ack(2); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		armed, "Вы взяли хрустальный кинжал.\n", loss,
		"Вы взяли в руки хрустальный кинжал.\n", loss,
		"Колченогий горбун убит!\n" + compact,
		"\nЗал.\nВыходы: запад.\n" + compact,
		"\n" + left + left, armed + armed, ownKit + mainHand + compact,
	} {
		p.Feed(line)
		if c := q.WeaponCheck(); c == nil || c.LastRoom != "Высокогорный луг." {
			t.Fatalf("after %q: %+v", line, c)
		}
	}
	if q.Snapshot().Through != 4 {
		t.Fatal(q.Snapshot())
	}
	p.Feed("\n" + dualKit + compact)
	if q.WeaponCheck() != nil || q.Snapshot().Through != 4 || len(q.PendingStops(nil)) != 1 {
		t.Fatal("gear evidence must leave unread stops intact")
	}
}
