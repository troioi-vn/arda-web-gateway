package state

import (
	"strings"
	"testing"
	"time"
)

func TestMountAndPosture(t *testing.T) {
	const (
		calm   = "<363/363зд 445/445ма 335/335дв 3718079оп 8771мон 6ч> "
		fight  = "<363/363зд 445/445ма 335/335дв 3718079оп Волк:ранен> "
		up     = "Вы сели верхом на иссинЯ-черного конЯ.\nВы стали опытнее в умении 'оседлать' (+80 опыта).\n"
		score  = "Сложение : 15(15)  Вы сидите верхом              Спасбросок по воле     : 44\n"
		fell   = "СлезаЯ с иссинЯ-черного конЯ, вы не удержались на ногах и плюхнулись на землю.\n"
		seated = "Вы не можете сделать этого в сидЯчем положении.\n"
		rise   = "Вы быстро встаете на ноги.\n"
		yes    = "true"
		no     = "false"
		none   = ""
	)
	stands := "Вы уже стоите.\n" + calm
	for name, tc := range map[string]struct{ text, position, riding string }{
		"nothing":           {calm, "unknown", none},
		"horse":             {stands + up + calm, "standing", yes},
		"pony":              {stands + "Вы сели верхом на пони.\n" + calm, "standing", yes},
		"score":             {score + calm, "standing", yes},
		"score standing":    {"Сложение : 15(15)  Вы стоите               Вес вещей: 1 (не больше 9)\n" + calm, "standing", none},
		"already riding":    {"Вы уже едете верхом.\n" + calm, "unknown", yes},
		"tired mount":       {stands + "Тот, на ком вы едете верхом, сильно утомлен.\n" + calm, "standing", yes},
		"reported fall":     {stands + up + calm + fell + "<362/363зд 445/445ма 335/335дв 3718079оп 8771мон 6ч> ", "sitting", no},
		"pony fall":         {stands + "СлезаЯ с пони, вы не удержались на ногах и плюхнулись на землю.\n" + calm, "sitting", no},
		"old fall":          {stands + "СлезаЯ с лошади вы, не удержавшись на ногах, плюхнулись на землю.\n" + calm, "sitting", no},
		"slid off":          {stands + up + calm + "Вы слезли с пони.\n" + calm, "standing", no},
		"fall before end":   {stands + up + calm + fell, "sitting", no}, // No prompt yet.
		"refusal":           {stands + seated + calm, "sitting", none},
		"refusal on mount":  {stands + up + calm + seated + calm, "sitting", none},
		"fell and rose":     {stands + up + calm + fell + calm + seated + calm + rise + calm, "standing", no},
		"rose by sigh":      {stands + fell + calm + "ТЯжело вздохнув, вы встаете.\n" + calm, "standing", no},
		"mounted again":     {stands + fell + calm + up + calm, "standing", yes},
		"failed to mount":   {stands + fell + calm + "Вы безуспешно попытались вскочить на иссинЯ-черного конЯ.\n" + calm, "sitting", no},
		"into water":        {stands + up + calm + "Вы плюхнулись в воду и поплыли рЯдом со своим верховым животным.\n" + calm, "standing", no},
		"waves":             {stands + up + calm + "Вы терЯете силы в борьбе с волнами!\n" + calm, "standing", none},
		"fight":             {stands + up + calm + fight, "fighting", none},
		"after fight":       {stands + up + calm + fight + calm, "standing", none},
		"fight after fall":  {stands + up + calm + fell + fight, "fighting", no},
		"score after fight": {stands + up + calm + fight + calm + score + calm, "standing", yes},
		"flight":            {stands + up + calm + "Вы убегаете из битвы!\n" + calm, "standing", none},
		"asleep":            {stands + up + calm + "Вы легли на землю и погрузились в сон.\n" + calm, "sleeping", none},
		"death":             {stands + up + calm + "Чьи-то сильные руки волокут ваше безжизненное тело.\n" + calm, "unknown", none},
		"quotes": {stands + "Гость говорит '" + strings.TrimSpace(up[:strings.Index(up, "\n")]) + "'\nГость говорит вам '" + strings.TrimSpace(fell) + "'\nГость говорит '" +
			strings.TrimSpace(seated) + "'\nГость сел верхом на пони.\nСлезаЯ с пони, Гость не удержалсЯ на ногах и плюхнулсЯ на землю.\n" + calm, "standing", none},
		"quoted rise":  {stands + fell + calm + "Гость говорит '" + strings.TrimSpace(rise) + "'\nВы быстро встаете на ноги. Шутка.\n" + calm, "sitting", no},
		"trailing":     {stands + "Вы сели верхом на пони. Шутка.\nВы сидите верхом\nСлезаЯ с пони, вы не удержались на ногах\n" + calm, "standing", none},
		"others mount": {stands + "ТропЯ.\nВыходы: север.\n(СераЯ Аура)(Оседлан)ИссинЯ-черный конь раздувает ноздри и бьет копытом.\n" + calm, "standing", none},
	} {
		t.Run(name, func(t *testing.T) {
			for split := 0; split <= len(tc.text); split += 3 {
				s := &Service{store: newMemoryStore()}
				for _, part := range []string{tc.text[:split], tc.text[split:]} {
					if err := s.Ingest("a", part, &Inbox{}); err != nil {
						t.Fatal(err)
					}
				}
				var snap Snapshot
				s.parser.describe(&snap)
				got := none
				if snap.Riding != nil {
					got = map[bool]string{true: yes, false: no}[*snap.Riding]
				}
				if snap.Position != tc.position || got != tc.riding || (got == none) != (snap.RidingSeenAt == "") {
					t.Fatalf("split %d: %s riding %q at %q", split, snap.Position, got, snap.RidingSeenAt)
				}
			}
		})
	}
}

func TestMountBoundaries(t *testing.T) {
	const calm = "<100/125зд 20/20ма 20/40дв 20оп> "
	s := &Service{store: newMemoryStore()}
	feed := func(id, text string, q *Inbox) *bool {
		t.Helper()
		if err := s.Ingest(id, text, q); err != nil {
			t.Fatal(err)
		}
		snap, _, err := s.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return snap.Riding
	}
	q := &Inbox{}
	if r := feed("a", "Вы сели верхом на пони.\n"+calm, q); r == nil || !*r {
		t.Fatal(r)
	}
	if r := feed("a", "secret\n", nil); r != nil {
		t.Fatal("private input kept the ride")
	}
	// A line that began in private cannot complete in public.
	feed("a", "Вы сели верхом ", nil)
	if r := feed("a", "на пони.\n"+calm, q); r != nil {
		t.Fatal("private line leaked")
	}
	feed("a", "Вы сели верхом на пони.\n"+calm, q)
	if r := feed("b", calm, &Inbox{}); r != nil {
		t.Fatal("ride crossed a session")
	}
	if s.parser.mount.seenAt != (time.Time{}) {
		t.Fatal(s.parser.mount)
	}
}
