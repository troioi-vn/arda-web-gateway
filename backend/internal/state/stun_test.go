package state

import (
	"strings"
	"testing"
	"time"
)

const (
	stunHit  = "Снежный барс оглушил вас своим мощным ударом!\n"
	stunNo   = "Вы беспомощны!\n"
	stunOver = "Вы пришли в сознание.\n"
	stunCalm = "<336/363зд 445/445ма 335/335дв 3718079оп 8771мон 6ч> "
	stunWar  = "<317/363зд 445/445ма 335/335дв 3718079оп Снежный барс:ранен> "
)

func TestStunEvidence(t *testing.T) {
	const yes, no, none = "true", "false", ""
	for name, tc := range map[string]struct{ text, position, stunned string }{
		"nothing":        {stunWar, "fighting", none},
		"reported":       {stunWar + "\n" + stunHit + stunWar, "fighting", yes},
		"before prompt":  {stunWar + "\n" + stunHit, "fighting", yes},
		"refusal alone":  {stunWar + stunNo + stunWar, "fighting", yes},
		"repeated":       {stunWar + stunHit + stunWar + stunNo + stunWar + stunNo + stunWar, "fighting", yes},
		"recovered":      {stunWar + stunHit + stunWar + stunNo + stunWar + "\n" + stunOver + stunWar, "fighting", no},
		"again":          {stunWar + stunHit + stunOver + stunHit + stunWar, "fighting", yes},
		"fight ended":    {stunWar + stunHit + stunWar + "\n" + stunCalm, "standing", yes}, // Its end is not a recovery.
		"neuter":         {"Инферно оглушило вас своим мощным ударом!\n" + stunWar, "fighting", yes},
		"feminine":       {"ВолчьЯ стаЯ оглушила вас своим мощным ударом!\n" + stunWar, "fighting", yes},
		"after portal":   {stunCalm + "\nВас начало тошнить...\n\n" + stunOver + stunCalm, "unknown", no},
		"zero health":    {stunWar + stunHit + stunWar + "\nНевозможно, вас сильно оглушило.\n<-1/363зд 445/445ма 335/335дв 3718079оп> ", "unconscious", none},
		"down, then up":  {stunHit + "<0/363зд 445/445ма 335/335дв 3718079оп> \n" + stunOver + stunCalm, "unknown", no},
		"incapacitated":  {"Невозможно, вас сильно оглушило.\n", "unconscious", none},
		"death":          {stunWar + stunHit + "Чьи-то сильные руки волокут ваше безжизненное тело.\n" + stunCalm, "unknown", none},
		"thunder":        {"В небе сверкнуло, и раскат грома оглушил вас.\n" + stunCalm, "unknown", none},
		"thunder during": {stunWar + stunHit + stunOver + "В небе сверкнуло, и раскат грома оглушил вас.\n" + stunWar, "fighting", no},
		"somebody else": {"Снежный барс оглушил ГостЯ своим мощным ударом!\nСфайлфр оглушил безымЯнный ужас мощным ударом по голове!\n" +
			"Мощным ударом по голове вы оглушили лихо!\nСуккуб затрЯсла головой, оглушеннаЯ.\nГость беспомощен!\nГость пришел в сознание.\n" + stunWar, "fighting", none},
		"dizzy":    {"Вас оглушило, голова начала кружитьсЯ...\n" + stunWar, "fighting", none},
		"missed":   {"Снежный барс не оглушил вас своим мощным ударом!\nСнежный барс почти оглушил вас своим мощным ударом!\n" + stunWar, "fighting", none},
		"trailing": {"Снежный барс оглушил вас своим мощным ударом! Шутка.\nВы беспомощны! Шутка.\nВы беспомощны\n" + stunWar, "fighting", none},
		"quotes": {"Гость говорит 'Вы беспомощны!'\nГость говорит вам 'Снежный барс оглушил вас своим мощным ударом!'\n" +
			"Гость: барс оглушил вас своим мощным ударом!\n" + stunWar, "fighting", none},
		"quoted end": {stunHit + "Гость говорит 'Вы пришли в сознание.'\nВы пришли в сознание. Шутка.\n" + stunWar, "fighting", yes},
	} {
		t.Run(name, func(t *testing.T) {
			for split := 0; split <= len(tc.text); split++ {
				s, inbox := &Service{store: newMemoryStore()}, &Inbox{}
				for _, part := range []string{tc.text[:split], tc.text[split:]} {
					if err := s.Ingest("a", part, inbox); err != nil {
						t.Fatal(err)
					}
				}
				var snap Snapshot
				s.parser.describe(&snap)
				got := none
				if snap.Stunned != nil {
					got = map[bool]string{true: yes, false: no}[*snap.Stunned]
				}
				if snap.Position != tc.position || got != tc.stunned || (got == none) != (snap.StunnedSeenAt == "") {
					t.Fatalf("split %d: %s, stunned %q at %q", split, snap.Position, got, snap.StunnedSeenAt)
				}
				// A new kind of event would stop scripts in the middle of a fight.
				for _, e := range inbox.Snapshot().Events {
					if e.Kind != "tell" && (strings.Contains(e.Text, "оглушил") || strings.Contains(e.Text, "беспомощны") || strings.Contains(e.Text, "сознание")) {
						t.Fatal("a stun became an unread event", e)
					}
				}
			}
		})
	}
}

func TestStunBoundaries(t *testing.T) {
	s := &Service{store: newMemoryStore()}
	feed := func(id, text string, q *Inbox) Snapshot {
		t.Helper()
		if err := s.Ingest(id, text, q); err != nil {
			t.Fatal(err)
		}
		snap, _, err := s.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	q := &Inbox{}
	first := feed("a", stunHit+stunWar, q)
	time.Sleep(time.Millisecond)
	if again := feed("a", stunNo+stunWar, q); !*again.Stunned || again.StunnedSeenAt == first.StunnedSeenAt {
		t.Fatal("a repeated refusal must renew the evidence", first.StunnedSeenAt, again.StunnedSeenAt)
	}
	if snap := feed("a", "secret\n", nil); snap.Stunned != nil {
		t.Fatal("private input kept the stun")
	}
	// A line that began in private cannot complete in public.
	feed("a", "Вы бес", nil)
	if snap := feed("a", "помощны!\n"+stunWar, q); snap.Stunned != nil {
		t.Fatal("private line leaked")
	}
	feed("a", stunHit+stunWar, q)
	if snap := feed("b", stunWar, &Inbox{}); snap.Stunned != nil {
		t.Fatal("stun crossed a session")
	}
}

// The line can land between the exits and the prompt.
func TestStunIsNotAnOccupant(t *testing.T) {
	s := &Service{store: newMemoryStore()}
	if err := s.Ingest("a", "Перевал.\nВыходы: север.\n"+stunHit+stunNo+stunOver+stunWar, &Inbox{}); err != nil {
		t.Fatal(err)
	}
	snap, _, _ := s.Snapshot()
	if snap.Room == nil || snap.Room.Title != "Перевал." || len(snap.Room.Contents) != 0 {
		t.Fatalf("%+v", snap.Room)
	}
}
