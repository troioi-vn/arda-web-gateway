package httpapi

import (
	"slices"
	"strings"
	"testing"

	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

const (
	stylePage  = "\nИспользование:  стиль <известный вам стиль>\n                style <style name>\n \nОт стиля зависят многие аспекты боя: защита, обычный, агрессивный.\n\nСмотрите также: УКЛОНЕНИЕ, ЗАЩИТА\n                EVASIVE,   DEFENSIVE\n\n"
	guardPage  = "\nИспользование:  стиль защита\n                style defensive\n \nИспользующий этот стиль получает меньше повреждений.\n      Рыцарь: 23 ур.| 70% | 2 практики \n\n"
	hitPage    = "\nЧем больше у вас хитролл, тем больше шансов не промахнуться в бою и поразить \nпротивника. Это касается только атак оружием.\n\n"
	dodgePage  = "\nУмение       :  уклониться (dodge)\nИспользование:  действует автоматически\n\nЭто умение помогает избежать удара.\n\n"
	attackPage = "\nВторая, третья, четвертая и пятая атаки.\n\nИспользование:  действуют автоматически\n\nЭти умения дают больше атак.\n\n"
	expPage    = "\nИспользование:  уровни\n                level\n \nЧтобы улучшить персонажа, нужно повысить его опыт.\n\n"
	schoolPage = "\n                         Школа (School)\n\nШкола - место, в котором вас научат основным командам.\n\n"
	posePage   = "\nВозможные позиции вашего персонажа:\n   любая\n   во сне\n\nСм. также: СТИЛЬ, УМЕНИЯ\n           STYLE, SLIST\n\n"
)

func TestAnyHelpPageAnswersItsTopic(t *testing.T) {
	for _, tc := range []struct{ command, response, outcome string }{
		{"спра стиль", stylePage + restPrompt, "help_page"},
		{"справка защита", guardPage + restPrompt, "help_page"},
		{"спра хитролл", hitPage + compactPrompt, "help_page"},
		{"спра уклониться", dodgePage + restPrompt, "help_page"},
		{"спра третья атака", attackPage + restPrompt, "help_page"},
		{"спра 'третья атака'", attackPage + restPrompt, "help_page"},
		{"спра опыт", expPage + restPrompt, "help_page"},
		{"спра школа", schoolPage + restPrompt, "help_page"},
		{"спра позиция", posePage + restPrompt, "help_page"},
		{"спра стил", stylePage + restPrompt, "help_page"},
		{"спра типы оружия", noHint + "\n" + restPrompt, "help_missing"},
		// Somebody else's topic, however well formed.
		{"спра вес", stylePage + restPrompt, ""},
		{"спра уклонение", stylePage + restPrompt, ""}, // Only under "Смотрите также".
		{"скан", stylePage + restPrompt, ""},
		// Text and a calm prompt prove nothing.
		{"спра погода", "\nНачинается ночь.\nПогода портится.\n\n" + restPrompt, ""},
		{"спра туман", "\nТуман над рекой.\nТуман рассеивается.\n\n" + restPrompt, ""},
		{"спра лекарь", "\nЛекарь произносит 'лиминум банисаф'.\nВаши порезы затягиваются.\n\n" + restPrompt, ""},
		{"спра стиль", "Стиль боя изменен на обычный.\n" + restPrompt, ""},
		{"спра стиль", "\n" + restPrompt, ""},
		// Quotes, extra lines and pages without an end.
		{"спра стиль", "\nГость говорит 'Использование:  стиль <известный вам стиль>'\nСтиль важен.\n\n" + restPrompt, ""},
		{"спра стиль", strings.TrimSuffix(stylePage, "\n") + "Гость пришел с юга.\n\n" + restPrompt, ""},
		{"спра стиль", strings.TrimSuffix(stylePage, "\n") + "Гость говорит 'привет'\n\n" + restPrompt, ""},
		{"спра стиль", "\nНачинается дождь." + stylePage + restPrompt, ""},
		{"спра стиль", stylePage[:len("\nИспользование:  стиль")] + "\n" + restPrompt, ""},
		{"спра стиль", strings.TrimSuffix(stylePage, "\n") + restPrompt, ""},
		{"спра стиль", stylePage, ""},
	} {
		t.Run(tc.command, func(t *testing.T) {
			a := newAgent(t)
			a.settle(restPrompt)
			a.upstream.SetResponse(tc.command, tc.response)
			a.upstream.SetResponse("встать", standReply)
			steps, sent, wait := []string{tc.command, "встать"}, 2, 1500
			if tc.outcome == "" {
				sent, wait = 1, 260
			}
			b := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"fight_starts": true}, "wait_ms": wait}).Batch
			if b.Completed != (tc.outcome != "") || b.ReplyPending == b.Completed || !slices.Equal(a.sent(), steps[:sent]) {
				t.Fatalf("%+v %+v", b, b.Timing)
			}
			if tc.outcome != "" {
				b = a.call("send", args{"session_id": a.id, "command": tc.command, "stop_on": args{"fight_starts": true}, "wait_ms": wait}).Batch
				if b.ReplyOutcome != tc.outcome {
					t.Fatal(b.ReplyOutcome)
				}
			}
		})
	}
}

func TestHelpPageKeepsBoundaries(t *testing.T) {
	a := newAgent(t)
	a.settle(restPrompt + stylePage[:30])
	in := args{"session_id": a.id, "command": "спра стиль", "stop_on": args{"fight_starts": true}, "wait_ms": 250}
	// The page began before the request.
	a.upstream.SetResponse("спра стиль", stylePage[30:]+restPrompt)
	if b := a.call("send", in).Batch; !b.ReplyPending {
		t.Fatalf("%+v", b)
	}
	// The unanswered request keeps the next page. The new one says why.
	a.upstream.SetResponse("спра вес", stylePage+restPrompt)
	in["command"] = "спра вес"
	if b := a.call("send", in).Batch; !b.ReplyPending || b.Timing.Unmatched != "earlier_step" {
		t.Fatalf("%+v %+v", b, b.Timing)
	}
	a.upstream.SetResponse("спра хитролл", "")
	in["command"] = "спра хитролл"
	b := a.call("send", in).Batch
	// "спра вес" is still open, so close it first.
	a.settle("\nСуммарный вес оружия, которым вы можете вооружиться, а также вес брони.\nЗависит от силы.\n\n" + restPrompt)
	late := args{"reply_token": b.ReplyToken, "wait_ms": 100}
	if r := a.call("read", late); r.ReplyStatus != "pending" {
		t.Fatal(r.ReplyStatus)
	}
	a.settle(hitPage + restPrompt)
	if r := a.call("read", late); r.ReplyStatus != "matched" || r.ReplyOutcome != "help_page" {
		t.Fatal(r.ReplyStatus, r.ReplyOutcome)
	}
	a.settle("Password: ")
	if r := a.call("read", late); r.ReplyStatus != "unavailable" || r.Text != "" {
		t.Fatal(r.ReplyStatus)
	}
	if got := a.sent(); !slices.Equal(got, []string{"спра стиль", "спра вес", "спра хитролл"}) {
		t.Fatal(got)
	}
}

func TestFailedSpellsInARow(t *testing.T) {
	a := newAgent(t)
	a.settle(prompt(100, 100, cub))
	const cast, shield = "колд 'лечение слепоты' странник", "колд доспех"
	a.upstream.SetResponse(cast, "Вы не смогли сконцентрироваться.\n"+restPrompt+"\n"+restPrompt)
	a.upstream.SetResponse(shield, "Не удалось.\n"+restPrompt)
	steps := []string{cast, shield, cast, shield, cast}
	r := a.call("send", args{"session_id": a.id, "commands": steps, "stop_on": args{"blinded": true}, "wait_ms": 3000})
	if !r.Batch.Completed || !slices.Equal(a.sent(), steps) {
		t.Fatalf("%+v %+v", r.Batch, r.Batch.Timing)
	}
	// An attack without a reply of its own cannot swallow the failure.
	a.upstream.SetResponse("убить осина", "")
	a.call("send", args{"session_id": a.id, "command": "убить осина", "wait_ms": 100})
	if b := a.call("send", args{"session_id": a.id, "command": shield, "stop_on": args{"blinded": true}, "wait_ms": 1500}).Batch; !b.Completed {
		t.Fatalf("%+v %+v", b, b.Timing)
	}
}

func TestWeatherIsNotARoom(t *testing.T) {
	const thunder = "В небе сверкнуло, и раскат грома оглушил вас.\n"
	a := newAgent(t)
	for name, text := range map[string]string{
		"before a plain title": "\n" + thunder + "Колдобины.\nЗдесь все в ямах.\nВыходы: север юг.\n" + restPrompt,
		"before another block": "\n" + thunder + "\n" + restPrompt + room("Колдобины.") + restPrompt,
		"after the exits":      "Колдобины.\nЗдесь все в ямах.\nВыходы: север юг.\n" + thunder + restPrompt,
	} {
		a.settle(text)
		r := a.call("read", args{}).State.Room
		if r == nil || r.Title != "Колдобины." || slices.ContainsFunc(r.Contents, func(l state.RoomLine) bool { return strings.Contains(l.Text, "гром") }) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
