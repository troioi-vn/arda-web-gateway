package state

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const hobbit = "(Серая Аура)(Пьян)Пьяный хоббит присел пропустить кружечку."
const markedHobbit = "[ЦЕЛЬ] " + hobbit
const hearth = "Около очага.\nВыходы: юг.\n"

func TestMarkedOccupant(t *testing.T) {
	const bird = "(В полете)Альбатрос парит над вашей головой."
	// Putting both hobbits in one room is synthetic. Only the first was
	// seen here. Split colours, the marker, the text and the final prompt.
	const look = hearth + yellow + "[ЦЕЛЬ] (Серая Аура)(Пьян)" + magenta + "Пьяный хоббит присел пропустить кружечку." + reset + "\n" +
		magenta + hobbit + reset + "\n[ЦЕЛЬ] " + bird + "\n" + calmAfter
	want := []RoomLine{
		{Text: markedHobbit, Count: 1, Kind: "creature", QuestTarget: true},
		{Text: hobbit, Count: 1, Kind: "creature"},
		{Text: "[ЦЕЛЬ] " + bird, Count: 1, Kind: "creature", QuestTarget: true},
	}
	for i := 0; i <= len(look); i++ {
		p := NewParser()
		p.Feed(look[:i])
		if r := describe(p).Room; r != nil && r.Partial && r.hasQuestTarget() {
			t.Fatalf("partial at %d: %+v", i, r)
		}
		p.Feed(look[i:])
		r := describe(p).Room
		if r == nil || r.Stale || r.Partial || r.StaleReason != "" || !slices.Equal(r.Contents, want) {
			t.Fatalf("split %d: %+v", i, r)
		}
	}
	for _, line := range []string{"(Красная Аура)[ЦЕЛЬ](В полёте)Альбатрос парит над вашей головой.",
		"[ЦЕЛЬ] (Невидим)(Белая Аура)Шаргаш - веселый домовой - широко ухмыляется вам.", "[ЦЕЛЬ] (В гневе)(Плавает)Мерзкая пиявка плывет.", "[ЦЕЛЬ] (Прозрачно)Призрак парит.", yellow + "[ЦЕЛЬ] (Красная Аура)" + magenta + "Хоббит." + reset} {
		p := NewParser()
		p.Feed(hearth + line + "\n" + calmAfter)
		if !describe(p).Room.hasQuestTarget() {
			t.Error(line)
		}
	}
}

func TestQuestMarkersNeedAnOccupant(t *testing.T) {
	for _, line := range []string{
		"Гость говорит вам '" + markedHobbit + "'", "Маслютик говорит 'Ищите [ЦЕЛЬ] хоббита в месте под названием Двор.'",
		"Вы ударили [ЦЕЛЬ] хоббита.", "Табличка с надписью [ЦЕЛЬ].", "[ЦЕЛЬ] Гость говорит 'Хоббит.'",
		"[ЦЕЛЬ] Пьяный хоббит убит!", "[ЦЕЛЬ] Пьяный хоббит уходит на юг.", "[ЦЕЛЬ] Труп хоббита лежит тут.",
		"[ЦЕЛЬ] Вы ударили хоббита.", "пьяный хоббит                Около очага.", yellow + "[ЦЕЛЬ] Золотое кольцо." + reset,
		"[ЦЕЛЬ]", "[цель] " + hobbit, "(Невидим)(Белая Аура)Шаргаш ухмыляется вам.", "[ЦЕЛЬ] (Невидим)", "[ЦЕЛЬ] (Невидим)Гость говорит 'Хоббит.'", "[ЦЕЛЬ] (Невидим) Вы ударили хоббита.", "[ЦЕЛЬ] Пьяный хоббит атакует вас!", "[ЦЕЛЬ] Гость ударил вас.",
	} {
		p := NewParser()
		p.Feed(hearth + line + "\n" + calmAfter + markedHobbit + "\n" + calmAfter)
		for _, row := range describe(p).Room.Contents {
			if row.QuestTarget {
				t.Errorf("false marker from %q", line)
			}
		}
	}
}

func TestRoomStaleEvidence(t *testing.T) {
	const look = hearth + markedHobbit + "\n" + calmAfter
	for event, reason := range map[string]string{
		"Хоббит пришел с юга.\n": "arrival", "Хоббит появляется.\n": "arrival",
		"Пьяный хоббит уходит на юг.\n": "departure", "Хоббит исчезает.\n": "departure",
		"Альбатрос летит на юг.\n": "occupant_motion", "Привратник закрывает ворота.\n": "open_close",
		"Вы услышали шорох в древесных кронах, будто злобные голоса смеются над вами.\n": "zone_reset_warning",
		"Вы поплыли на юг.\n": "swimming", spiderFight + "Вы убегаете из битвы!\n": "fled",
		spiderFight + spiderDeath: "death", spiderFight + "Кто-то убит!\n": "death", spiderFight: "fight_ended",
		"Здесь таких нет.\n": "target_gone", "Вы отказались от задания!\n": "quest_changed", unknown: "unsupported_prompt",
	} {
		p := NewParser()
		p.Feed(look)
		before := describe(p).Room
		p.Feed(event + calmAfter + "\n" + calmAfter)
		r := describe(p).Room
		if !r.Stale || r.StaleReason != reason || r.SeenAt != before.SeenAt || r.Contents[0].QuestTarget || r.Contents[0].Text != markedHobbit || !before.Contents[0].QuestTarget {
			t.Errorf("%q: %+v", event, r)
		}
		p.Feed(hearth + hobbit + "\n" + calmAfter)
		if r = describe(p).Room; r.Stale || r.StaleReason != "" || r.Contents[0].QuestTarget {
			t.Errorf("after fresh look: %+v", r)
		}
	}
}

func TestQuestOfferDoesNotAgeRoom(t *testing.T) {
	s := &Service{store: newMemoryStore()}
	q := &Inbox{}
	feed := func(session, text string) {
		t.Helper()
		if err := s.Ingest(session, text, q); err != nil {
			t.Fatal(err)
		}
	}
	feed("one", "Таверна.\nВыходы: запад.\n"+calmAfter)
	// Time limits adjustments to counts, not the freshness flag.
	s.parser.room.adjustUntil = time.Now().Add(-2 * time.Minute)
	seen := s.parser.room.SeenAt
	const offer = "Вы попросили у Маслютика дать вам задание.\nМаслютик говорит 'Ищите хоббита в месте под названием Около очага.!'\n" + deadlineLine + "\n"
	for range 3 {
		s.NoteAction("one", false, "")
		feed("one", offer+calmAfter+strings.Repeat("\n"+calmAfter, 3))
		if r := describe(s.parser).Room; r.Stale || r.StaleReason != "" || r.SeenAt != seen || r.hasQuestTarget() {
			t.Fatal(r)
		}
	}
	s.NoteAction("one", true, "")
	feed("one", "Вы не можете идти в этом направлении.\n"+calmAfter+offer+calmAfter)
	if r := describe(s.parser).Room; !r.Stale || r.StaleReason != "movement_command" || r.SeenAt != seen {
		t.Fatal(r)
	}
	feed("one", hearth+markedHobbit+"\n"+calmAfter)
	s.NoteAction("one", false, "тарантул")
	if r := describe(s.parser).Room; !r.Stale || r.StaleReason != "attack_command" || r.Contents[0].QuestTarget {
		t.Fatal(r)
	}
	feed("two", calmAfter)
	if r := describe(s.parser).Room; r != nil {
		t.Fatal(r)
	}
}

func TestPrivateLineCannotPublishTarget(t *testing.T) {
	for _, split := range []int{1, len(markedHobbit) / 2, len(markedHobbit)} {
		s := &Service{store: newMemoryStore()}
		q := &Inbox{}
		if err := s.Ingest("one", hearth, q); err != nil {
			t.Fatal(err)
		}
		if err := s.Ingest("one", markedHobbit[:split], nil); err != nil {
			t.Fatal(err)
		}
		if err := s.Ingest("one", markedHobbit[split:]+"\n"+calmAfter, q); err != nil {
			t.Fatal(err)
		}
		if r := describe(s.parser).Room; r.hasQuestTarget() {
			t.Fatalf("split %d: private marker", split)
		}
		if err := s.Ingest("one", hearth+markedHobbit+"\n"+calmAfter, q); err != nil {
			t.Fatal(err)
		}
		if !describe(s.parser).Room.hasQuestTarget() {
			t.Fatal("fresh public look missing")
		}
	}
}
