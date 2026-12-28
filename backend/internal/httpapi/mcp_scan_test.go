package httpapi

import (
	"slices"
	"testing"
)

// Reported from play: the side described in these words made the room stale
// and stopped a careful step before it was sent.
func TestScanViewKeepsRoom(t *testing.T) {
	const (
		calm  = "<443/449зд 376/487ма 356/356дв 3174585оп 11152мон 14ч> "
		wolf  = "<443/449зд 376/487ма 356/356дв 3174585оп Волк:абсолютно здоров> "
		pass  = "Дорога у перевала.\nСветло.\nВыходы: восток юг запад.\n"
		ledge = "Вы смотрите в разных направлениЯх и видите:\n===( север )===\nЕдва заметнаЯ тропинка уходит на карниз.\nТам кто-то есть!\n===( восток )===\nУстье узкой долины.\nТам сверкают чьи-то злобные глаза!\n"
		scan  = "Вы смотрите в разных направлениЯх и видите:\n===( восток )===\nДорога уходит в горы.\n===( юг )===\nДорога.\n===( запад )===\nПредгорьЯ.\nТам кто-то есть!\n"
	)
	for name, tc := range map[string]struct {
		reply, stale, wake string
	}{
		"as seen":     {scan + "\n" + calm, "", ""},
		"ledge":       {ledge + "\n" + calm, "", ""},
		"ledge, left": {ledge + "Гоблин уходит на север.\n\n" + calm, "departure", ""},
		"ledge, bare": {"Едва заметнаЯ тропинка уходит на карниз.\n\n" + calm, "departure", ""},
		"left too":    {scan + "Гоблин уходит на юг.\n\n" + calm, "departure", ""},
		"attack too":  {scan + "\n" + wolf, "", "fight_starts"},
		"no headings": {"Дорога уходит в горы.\n\n" + calm, "departure", ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(calm)
			a.upstream.SetResponse("смотреть", pass+calm)
			a.upstream.SetResponse("скан", tc.reply)
			r := a.call("send", args{"session_id": a.id, "commands": []string{"смотреть", "скан"}, "stop_on": args{"fight_starts": true}, "wait_ms": 1500})
			if room := r.State.Room; room == nil || room.StaleReason != tc.stale || room.Stale != (tc.stale != "") || room.Title != "Дорога у перевала." || len(room.Exits) != 3 {
				t.Fatalf("%+v", room)
			}
			if b := r.Batch; len(b.Sent) != 2 || tc.wake != "" && !slices.Contains(b.Reasons, tc.wake) || b.Completed != (tc.wake == "") {
				t.Fatalf("%+v", b)
			}
			a.sent()
		})
	}
}
