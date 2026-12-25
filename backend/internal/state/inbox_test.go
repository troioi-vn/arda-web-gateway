package state

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestImportantLines(t *testing.T) {
	for kind, lines := range map[string][]string{
		"tell":      {"Странник говорит вам ' пошли'", "Хозяин таверны говорит вам 'Вы отравлены.'", "Кто-то шепчет вам на ухо 'привет'"},
		"poison":    {"Вы отравлены.", "Змея отравила вас!"},
		"curse":     {"Ужасное проклЯтье пало на вас!", "Вы проклЯты!"},
		"paralysis": {"О нет! Ваши мышцы превращаются в КАМЕНЬ!"},
		"disease":   {"Вы заболели чумой."},
		"hunger":    {"Вам хочется есть!", "Вам хочется есть.", "Вы проснулись от голода.", "Вы страдаете от голода."},
		"thirst":    {"Вы хотите пить!", "У вас пересохло во рту."},
		"fatigue":   {"Вы чувствуете усталость.", "Вы слишком устали."},
		"light":     {"СтараЯ маслЯнаЯ лампа гаснет.", "Светящийся шарик гаснет.", "Темно хоть глаз выколи..."},
		"spell":     {"Вы больше не видите невидимое.", "Обжигающее пламЯ, окружавшее вас, погасло.", "СветЯщаЯсЯ аура вокруг вашего тела исчезла."},
		"quest":     {"Вы почти выполнили задание.", "Ваше задание почти выполнено!", "Вы не успели выполнить задание в срок!", "Поторопитесь с выполнением заданиЯ, времЯ истекает!", "Маслютик говорит 'В награду Я даю вам 5 QP и 21 монету.'"},
		"admin":     {"[Администрация] Новости.", "Внимание! Перезагрузка сервера через 5 минут."},
		"": {"Вы обратились к гостю 'Странник говорит вам слева'", "Гость говорит 'Вам хочется есть!'", "Гость говорит 'Издали слышен шум голосов.'",
			"Гость хочет пить.", "Гость проcнулся от голода.", "Вы больше не хотите пить.", "Вы объелись.", "К вам пришло чувство сытости.",
			"Совет: Вы отравлены, ослеплены, прокляты?", "Старый гном отравлен.", "Яд", "У вас нет задания.", "*: Гость вступил в мир Арды.",
			"Шумная улица.", "Вы чувствуете опасность каждой клеточкой тела. Лучше выбраться отсюда поскорее!",
			"Таинственный шорох доносится со всех сторон - лучше поскорее убраться отсюда!", "Северо-восточный ветер доносит до вас запах болотной тины."},
	} {
		for _, line := range lines {
			var q Inbox
			q.record(line, nil)
			if kind == "" && len(q.events) == 0 {
				continue
			}
			if len(q.events) != 1 || q.events[0].Kind != kind || q.events[0].Text != line {
				t.Errorf("%q: want %q, got %+v", line, kind, q.events)
			}
		}
	}
}

func TestZoneWarnings(t *testing.T) {
	for phrase, zone := range map[string]string{
		"Комочки земли сыплютсЯ вам за шиворот.":                                        "Заброшенная нора",
		"Издали слышен шум голосов":                                                     "Брыль",
		"Издали слышен шум голосов.":                                                    "Брыль",
		"Шорох маленьких ножек, скребущих пол, слышится из темного угла.":               "Забытый приют",
		"Где-то неподалеку залаяли собаки.":                                             "Усадьба Мэггота",
		"Холодный северо-восточный ветер доносит до вас грохот сходящих снежных лавин.": "Ледяная пустошь",
		"Ветер завывает среди скал.":                                                    "Маленькая долина (архив)",
	} {
		var q Inbox
		q.record(phrase, &Room{Title: "Ров."})
		q.record(phrase, nil)
		events := q.Snapshot().Events
		if len(events) != 2 || events[0].Kind != "zone_reset" || events[0].Text != phrase || !strings.HasPrefix(events[0].Zone, zone) ||
			events[0].LastRoom != "Ров." || events[1].LastRoom != "" || events[1].ID != 2 {
			t.Errorf("%q: %+v", phrase, events)
		}
	}
}

func TestInboxStream(t *testing.T) {
	s := &Service{parser: NewParser(), store: newMemoryStore()}
	var q Inbox
	const prompt = "<188/188зд 100/100ма 75/140дв 176189оп 31мон 7ч> "
	const warning = "Издали слышен шум голосов."
	// One read contains both a warning and the move away from that room.
	for _, chunk := range []string{
		"Ров.\nВыходы: восток.\n" + prompt[:10], prompt[10:] + "\x1b[3", "2mИздали слышен шум ",
		"голосов.\x1b[0m\n" + prompt + "Тракт.\nВыходы: запад.\n" + prompt + "Вы хотите пить!\n",
		"Вы находитесь под действием эффектов:\nдоспех\nЯд    \n" + prompt + "Яд\n",
	} {
		if err := s.Ingest("id", chunk, &q); err != nil {
			t.Fatal(err)
		}
	}
	events := q.Snapshot().Events
	if len(events) != 3 || events[0].LastRoom != "Ров." || events[0].Text != warning || events[1].Kind != "thirst" || events[2].Kind != "poison" {
		t.Fatalf("%+v", events)
	}
	if _, err := time.Parse(time.RFC3339Nano, events[0].ReceivedAt); err != nil {
		t.Fatal(err)
	}
}

func TestInboxRetentionAndPartialAck(t *testing.T) {
	var q Inbox
	q.record("Вам хочется есть!", nil)
	first := q.Snapshot()
	q.record("Вам хочется есть!", nil)
	if first.Events[0].Count != 1 || first.Events[0].ID != 1 || q.Snapshot().Events[0].Count != 2 {
		t.Fatal("mutable snapshot or repeat lost")
	}
	for n := range maxAlerts {
		q.record(fmt.Sprintf("Кто-то говорит вам '%d'", n), nil)
	}
	if got := q.Snapshot(); len(got.Events) != maxAlerts || got.Dropped != 2 {
		t.Fatal(got)
	}
	if err := q.Ack(first.Through); err != nil || q.Snapshot().Dropped != 1 {
		t.Fatal(err, q.Snapshot())
	}
	if err := q.Ack(3); err != nil || q.Snapshot().Dropped != 0 || q.Snapshot().Events[0].ID != 4 {
		t.Fatal(err, q.Snapshot())
	}
	if err := q.Ack(q.latest); err != nil || len(q.Snapshot().Events) != 0 {
		t.Fatal(err, q.Snapshot())
	}
	q.record("Кто-то говорит вам '\x1b"+strings.Repeat("ю", 4000)+"'", nil)
	line := q.Snapshot().Events[0].Text
	if !utf8.ValidString(line) || strings.Contains(line, "\x1b") || utf8.RuneCountInString(line) != maxAlertRunes+1 {
		t.Fatal("unsafe text")
	}
}
