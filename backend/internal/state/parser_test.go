package state

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLastPromptFight(t *testing.T) {
	const fight = "<185/188зд 100/100ма 150/170дв 176189оп Сколопендра:раненa> "
	const calm = "<188/188зд 100/100ма 150/170дв 176189оп 31мон 7ч> "
	for _, text := range []string{"", "Гость говорит вам '" + fight + "'", fight[:25], "(10/10 8/8 4/4 100 |)"} {
		if LastPromptFight(text) != nil {
			t.Errorf("unexpected combat evidence in %q", text)
		}
	}
	for text, want := range map[string]bool{calm + "\n" + fight: true, fight + "\n" + calm: false} {
		if got := LastPromptFight(text); got == nil || *got != want {
			t.Errorf("expected fight=%v in %q", want, text)
		}
	}
}

func TestParserPromptTupleFromFixture(t *testing.T) {
	t.Parallel()

	text := loadFixture(t, "prompt_hp_ma_mv_exp_variants.txt")
	parser := NewParser()
	delta := parser.Parse(text)

	want := &PromptTuple{
		HPCurrent: 120,
		HPMax:     150,
		MACurrent: 88,
		MAMax:     90,
		MVCurrent: 60,
		MVMax:     77,
		EXP:       4512,
	}
	if !reflect.DeepEqual(delta.Prompt, want) {
		t.Fatalf("prompt tuple mismatch\nwant: %#v\ngot:  %#v", want, delta.Prompt)
	}
}

func TestParserStatusTagsFromFixture(t *testing.T) {
	t.Parallel()

	text := loadFixture(t, "aura_state_prefix_variants_ru.txt")
	parser := NewParser()
	delta := parser.Parse(text)

	want := []string{"Белая Аура", "В полете", "Светится"}
	if !reflect.DeepEqual(delta.StatusTags, want) {
		t.Fatalf("status tags mismatch\nwant: %#v\ngot:  %#v", want, delta.StatusTags)
	}
}

func TestParserEquipmentFromFixture(t *testing.T) {
	t.Parallel()

	text := loadFixture(t, "equipment_slots_variants_ru.txt")
	parser := NewParser()
	delta := parser.Parse(text)

	want := map[string]string{
		"head":      "рогатый шлем",
		"neck":      "амулет следопыта",
		"body":      "кольчуга странника",
		"shoulders": "плащ рейнджера",
		"wield":     "эльфийский клинок",
		"shield":    "круглый щит",
		"held":      "гномская лампа",
	}
	if !reflect.DeepEqual(delta.Equipment, want) {
		t.Fatalf("equipment mismatch\nwant: %#v\ngot:  %#v", want, delta.Equipment)
	}
}

func TestParserLocationFromFixture(t *testing.T) {
	t.Parallel()

	text := loadFixture(t, "cp1251_plain_room.txt")
	parser := NewParser()
	delta := parser.Parse(text)

	want := "Таверна \"Гарцующий пони\""
	if delta.Location != want {
		t.Fatalf("location mismatch\nwant: %q\ngot:  %q", want, delta.Location)
	}
}

func loadFixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "parser", name)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(content)
}

func TestWelcomeBannerIsNotARoom(t *testing.T) {
	if got := NewParser().Parse("   Y Y Y Y Y\n   ccccccc\nViberite kodirovku: 1 - CP1251\nВведите ваше имя: "); !got.Empty() {
		t.Fatalf("banner became state: %+v", got)
	}
}

func TestLocalizedPromptAndLatestRoom(t *testing.T) {
	const text = "У моста.\nВыходы: запад.\n<30/30зд 55/100ма 80/90дв 201оп> " +
		"\x1b[36mОбщий зал таверны.\x1b[0m\nВ углу горит камин.\nВыходы: юг.\n" +
		"Светящийся шарик парит в воздухе. (9)\n" +
		"<\x1b[31m-2\x1b[0m/49зд 33/100ма 7/120дв 123оп Серый жук:сильно ранен> "
	want := PromptTuple{-2, 49, 33, 100, 7, 120, 123}
	if got := CountPrompts(ansiRegex.ReplaceAllString(text, "")); got != 2 {
		t.Fatalf("prompt count %d", got)
	}
	// Split in every possible position, including inside an ANSI sequence.
	for i := range text {
		p := NewParser()
		var snap Snapshot
		mergeSnapshot(&snap, p.Feed(text[:i]))
		mergeSnapshot(&snap, p.Feed(text[i:]))
		if snap.Prompt == nil || *snap.Prompt != want || snap.Location != "Общий зал таверны." {
			t.Fatalf("split %d: %+v, prompt %+v", i, snap, snap.Prompt)
		}
	}
}

func TestIncompletePromptAndRoomNoise(t *testing.T) {
	p := NewParser()
	for _, line := range []string{
		"Светящийся шарик парит в воздухе. (9)",
		"Вы парировали выпад мухи!",
		"Совет: проверьте выходы",
		"Оружие: метательное | 0% | 85% | любая",
		"<30/49зд 100/100ма 74/120дв 123оп",
	} {
		if got := p.Parse(line); !got.Empty() {
			t.Errorf("%q became state: %+v", line, got)
		}
	}
}

func TestSessionDoesNotInheritPendingRoomOrPrompt(t *testing.T) {
	s := &Service{parser: NewParser(), store: newMemoryStore()}
	if err := s.Ingest("one", "Первый зал.\n<9/10зд ", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Ingest("two", "1/2ма 3/4дв 5оп>\nВыходы: юг.\n", nil); err != nil {
		t.Fatal(err)
	}
	if snap, found, err := s.Snapshot(); err != nil || found {
		t.Fatalf("leaked state: %+v %v", snap, err)
	}
}
