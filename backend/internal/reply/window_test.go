package reply

import (
	"testing"
	"time"
)

// A view may close only a look at something. It never confirms a step or a look around.
func TestWindowViewOwner(t *testing.T) {
	view, room := Answer{Start: 9, Window: true}, Answer{Start: 10, RoomShown: true}
	for name, tc := range map[string]struct {
		commands []string
		answers  []Answer
		want     int
		outcome  string
	}{
		"own":                {[]string{"смотреть window"}, []Answer{view}, 0, "window_view"},
		"other word":         {[]string{"осмотреть window"}, []Answer{view}, 0, ""},
		"into":               {[]string{"смотреть в окно"}, []Answer{view}, 0, "window_view"},
		"after an attack":    {[]string{"убить волк", "спра еда", "смотреть", "скан", "смотреть window"}, []Answer{view}, 0, "window_view"},
		"never past a step":  {[]string{"север", "смотреть window"}, []Answer{view}, -1, ""},
		"never past unknown": {[]string{"смеяться", "убить волк", "смотреть window"}, []Answer{view}, -1, ""},
		"step waits":         {[]string{"север"}, []Answer{view, room}, 1, "room_shown"},
		"look waits":         {[]string{"смотреть"}, []Answer{view, room}, 1, "room_shown"},
		"step alone":         {[]string{"север"}, []Answer{view}, -1, ""},
		"scan alone":         {[]string{"скан"}, []Answer{view}, -1, ""},
		"spell alone":        {[]string{"колд исцеление"}, []Answer{view}, -1, ""},
		"recall alone":       {[]string{"колд возврат"}, []Answer{view}, -1, ""},
		"enter alone":        {[]string{""}, []Answer{view}, -1, ""},
		"next command":       {[]string{"смотреть window", "север"}, []Answer{view, room}, 1, "room_shown"},
	} {
		for _, paced := range []bool{false, true} {
			var h History
			for i, c := range tc.commands {
				in := Classify(c, paced)
				in.Cursor, in.SentAt = int64(i), time.Unix(int64(i), 0)
				h.Sends = append(h.Sends, &in)
			}
			last := h.Sends[len(h.Sends)-1]
			got := h.AnswerIndex(last, 10*time.Second, tc.answers)
			if got != tc.want || got >= 0 && last.Outcome(tc.answers[got]) != tc.outcome {
				t.Errorf("%s, paced %v: %d", name, paced, got)
			}
		}
	}
}
