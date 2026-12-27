package state

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func hpPrompt(hp, most int, foe string) string {
	if foe != "" {
		return fmt.Sprintf("<%d/%dзд 200/200ма 100/100дв 5000оп %s:слегка поранен> ", hp, most, foe)
	}
	return fmt.Sprintf("<%d/%dзд 200/200ма 100/100дв 5000оп 10мон 5ч> ", hp, most)
}

func TestDanger(t *testing.T) {
	type step struct {
		text string
		wait time.Duration
	}
	const thief = "Вороватый человек"
	calm := func(hp int) step { return step{"\n" + hpPrompt(hp, 300, ""), 2 * time.Second} }
	fight := step{"\n" + hpPrompt(260, 300, thief), 2 * time.Second}
	for name, tc := range map[string]struct {
		steps []step
		want  string
	}{
		"nothing seen":          {nil, ""},
		"calm":                  {[]step{calm(300), calm(300)}, ""},
		"fight at a steady HP":  {[]step{fight, fight, fight}, "fight 260/300 stale=false"},
		"fight without updates": {[]step{fight, {"", 40 * time.Second}}, "fight 260/300 stale=true"},
		"fight resolved":        {[]step{calm(300), fight, calm(240), calm(240)}, ""},
		"shot after a flight":   {[]step{fight, calm(250), calm(235), calm(235), calm(220)}, "hp_loss 220/300 lost=30 drops=2"},
		"partly recovered":      {[]step{calm(250), calm(220), calm(230)}, "hp_loss 230/300 lost=30 drops=1"},
		"recovered":             {[]step{calm(250), calm(220), calm(250)}, ""},
		"old loss":              {[]step{calm(250), calm(220), {"", 2 * time.Minute}}, ""},
		"new loss after an old": {[]step{calm(250), calm(220), {"", 2 * time.Minute}, calm(210)}, "hp_loss 210/300 lost=10 drops=1"},
		"ring taken off":        {[]step{{hpPrompt(300, 300, ""), 0}, {"\n" + hpPrompt(290, 290, ""), 0}}, ""},
		"ring and a wound":      {[]step{{hpPrompt(300, 300, ""), 0}, {"\n" + hpPrompt(270, 290, ""), 0}}, "hp_loss 270/290 lost=20 drops=1"},
		"death": {[]step{calm(250), calm(5), {"Чьи-то сильные руки волокут ваше безжизненное тело\n", 0},
			{"\n" + hpPrompt(1, 260, ""), 0}}, ""},
		"compact prompt": {[]step{{">300/300з 200/200м 100/100д 10$ (день) 5000оп (.)>", 0}, {"\n>280/300з 200/200м 100/100д 10$ (день) 5000оп (.)>", 0}}, "hp_loss 280/300 lost=20 drops=1 hidden"},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, now := liveInbox()
			for _, s := range tc.steps {
				p.Feed(s.text)
				*now = now.Add(s.wait)
			}
			got := ""
			if d := q.Danger(); d != nil && d.Kind == "fight" {
				got = fmt.Sprintf("fight %d/%d stale=%v", d.HP, d.HPMax, d.Stale)
			} else if d != nil {
				got = fmt.Sprintf("%s %d/%d lost=%d drops=%d", d.Kind, d.HP, d.HPMax, d.Lost, d.Drops)
				if d.FightHidden {
					got += " hidden"
				}
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	// Input hidden by a password prompt says nothing about the present.
	q, p, _ := liveInbox()
	p.Feed(fight.text)
	q.ForgetHidden()
	if d := q.Danger(); d != nil {
		t.Fatalf("%+v", d)
	}
}

func TestRangedAttack(t *testing.T) {
	const (
		spike = "Острый шип прилетает с севера.\n"
		hit   = "Своим плевком вороватый человек ранит вас!\nИз-за множества ран вы истекаете кровью!\n"
	)
	calm := hpPrompt(250, 300, "")
	for name, tc := range map[string]struct {
		feed []string
		want int64
	}{
		"hit":                 {[]string{"\n" + spike + hit + calm}, 1},
		"miss":                {[]string{"\n" + spike + calm}, 1},
		"three shots":         {[]string{"\n" + spike + calm, "\n" + spike + hit + calm, "\n" + spike + spike[:0] + calm}, 3},
		"split packets":       {[]string{"\n" + spike[:20], spike[20:], hit, calm}, 1},
		"arrow":               {[]string{"\nСтрела прилетает с юга.\n" + calm}, 1},
		"somebody else":       {[]string{"\n" + spike + "Своим плевком вороватый человек ранит Гостя!\n" + calm}, 0},
		"quote":               {[]string{"\nГость говорит 'Острый шип прилетает с севера.'\n" + calm}, 0},
		"bird arrives":        {[]string{"\nВорона прилетела с севера.\n" + calm}, 0},
		"hit without missile": {[]string{"\nСвоим плевком маленькая змея задевает вас.\n" + calm}, 0},
		"health change alone": {[]string{"\n" + hpPrompt(200, 300, "") + "\n" + hpPrompt(180, 300, "")}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			q, p, _ := liveInbox()
			p.Feed("Двор.\nТихо.\nВыходы: север.\n" + calm)
			for _, text := range tc.feed {
				p.Feed(text)
			}
			var n int64
			for _, e := range q.Snapshot().Events {
				if e.Kind != "ranged_attack" {
					t.Fatalf("%+v", e)
				}
				n += e.Count
			}
			if n != tc.want || p.fight != nil || len(p.room.Contents) != 0 || q.RecallRisk() != nil {
				t.Fatalf("%d alerts, fight %v, room %+v, risk %+v", n, p.fight, p.room, q.RecallRisk())
			}
		})
	}
}

func TestSummons(t *testing.T) {
	const (
		cave = "Узкое место.\nТемно.\nВыходы: запад.\n"
		pull = "Кровожадный призрак призвал вас к себе!\nВолшебные невидимые руки схватили вас и потащили...\n"
		tomb = "Склеп.\nТесно.\nВыходы: запад север.\nКровожадный призрак жаждет вашей смерти.\n"
	)
	foe := hpPrompt(200, 300, "Кровожадный призрак")
	q, p, _ := liveInbox()
	p.Feed(cave + hpPrompt(300, 300, ""))
	delta := p.Feed("\n" + pull + tomb + foe)
	if r := p.room; r.Stale || r.Title != "Склеп." || len(r.Exits) != 2 || delta.Location != "Склеп." || q.LastRoomChange().To != "Склеп." {
		t.Fatalf("%+v %q", r, delta.Location)
	}
	// Two relocations in one block, with a flight in between.
	p.Feed("\nВы убегаете из битвы, потеряв 5 очков опыта.\n" + cave + pull + tomb + foe)
	if got := unreadKinds(q); !slices.Equal(got, []string{"forced_move", "fled", "forced_move"}) {
		t.Fatal(got)
	}
	// Without a description nothing about the old room survives.
	p.Feed("\n" + pull + foe)
	if r := p.room; r.StaleReason != "forced_move" || len(r.Exits) != 0 {
		t.Fatalf("%+v", r)
	}
	q, p, _ = liveInbox()
	p.Feed(cave + hpPrompt(300, 300, "") + "\nГость говорит 'призрак призвал вас к себе!'\nКровожадный призрак призвал Гостя к себе!\n" + hpPrompt(300, 300, ""))
	if len(unreadKinds(q)) != 0 || p.room.StaleReason == "forced_move" {
		t.Fatalf("%v %+v", unreadKinds(q), p.room)
	}
}

func TestDugPassage(t *testing.T) {
	const skill = "Вы стали опытнее в умении 'копать' (+160 опыта).\n"
	calm := hpPrompt(200, 300, "")
	dig := func(result string) (*Search, *Room) {
		q, p, _ := liveInbox()
		p.Feed("Узкое место.\nТемно.\nВыходы: запад.\n" + calm)
		q.NoteSearch(q.OutputCursor, "dig")
		p.Feed("Вы начали копать...\n" + calm)
		p.Feed("\n" + result + calm)
		return q.LastSearch(), p.room
	}
	if s, r := dig("Вы прокопали проход!\n" + skill); s.Status != "found" || s.Text != "Вы прокопали проход!" || r.StaleReason != "passage_dug" {
		t.Fatalf("%+v %+v", s, r)
	}
	if s, r := dig(skill); s.Status != "running" || r.Stale {
		t.Fatalf("experience alone proves nothing: %+v %+v", s, r)
	}
	if s, r := dig("Копая в этом направлении, вы лишь заработали несколько мозолей.\n"); s.Status != "not_found" || r.Stale {
		t.Fatalf("%+v %+v", s, r)
	}
	q, p, _ := liveInbox()
	q.NoteSearch(0, "dig")
	q.OutputCursor = 1
	p.Feed("Нет смысла копать в этом направлении.\n" + calm)
	if s := q.LastSearch(); s.Status != "refused" || !s.Done() {
		t.Fatalf("%+v", s)
	}
}

func TestStandingAfterLogin(t *testing.T) {
	_, p, _ := liveInbox()
	p.Feed("Добро пожаловать!\n" + hpPrompt(300, 300, ""))
	if p.position != "" {
		t.Fatalf("a prompt alone cannot show posture: %q", p.position)
	}
	p.Feed("ТЯжело вздохнув, вы встаете.\n" + hpPrompt(300, 300, ""))
	if p.position != PositionStanding {
		t.Fatal(p.position)
	}
}

func TestClimbLossContext(t *testing.T) {
	const fall = "Вы начали карабкаться, но поскользнулись и упали!\n"
	const shot = "Острый шип прилетает с севера.\nСвоим плевком вороватый человек ранит вас!\n"
	const compact = ">317/322з 200/200м 100/100д 10$ (день) 5000оп (.)>"
	hp := func(n int) string { return hpPrompt(n, 322, "") }
	for _, tc := range []struct {
		name, lines, after string
		context            bool
	}{
		{"fall", fall, hp(317), true},
		{"practice and pain", "Вы стали опытнее в умении 'лезть' (+160 опыта).\n" + fall + "БЛИН, КАК БОЛЬНО!\n", hp(317), true},
		{"chat", "Гость говорит '" + strings.TrimSpace(fall) + "'\n", hp(317), false},
		{"other damage", shot, hp(317), false},
		{"shot first", shot + fall, hp(317), false},
		{"shot after", fall + shot, hp(317), false},
		{"two falls", fall + fall, hp(312), false},
		{"no loss then drop", fall + hp(322), hp(317), false},
		{"location alone", "У водопада.\nВыходы: север.\n", hp(317), false},
		{"hidden fight", fall, compact, false},
		{"changed maximum", fall, hpPrompt(309, 320, ""), false},
		{"bad prompt", hp(322) + "<1/2зд 3/4ма 5/6xx 7оп> " + fall, hp(317), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, p, _ := liveInbox()
			p.Feed(hp(322) + tc.lines + tc.after)
			if d := q.Danger(); d == nil || d.Kind != "hp_loss" || (d.LastDropContext == "climb_fall") != tc.context {
				t.Fatalf("%+v", d)
			}
		})
	}
	q, p, now := liveInbox()
	p.Feed(hp(322) + fall + hp(322))
	if d := q.Danger(); d != nil {
		t.Fatal(d)
	}
	*now = now.Add(31 * time.Second)
	p.Feed(fall + hp(317))
	if d := q.Danger(); d == nil || d.LastDropContext != "" {
		t.Fatal(d)
	}
	*now = now.Add(17 * time.Second)
	p.Feed(fall + hp(312))
	if d := q.Danger(); d == nil || d.Lost != 10 || d.LastDrop != 5 || d.LastDropContext != "climb_fall" || d.LossPattern != "consecutive" {
		t.Fatal(d)
	}
	p.Feed(hp(312))
	if d := q.Danger(); d == nil || d.LossPattern != "steady" || d.LastDropContext != "climb_fall" {
		t.Fatal(d)
	}
	p.Feed(shot + hp(292))
	if d := q.Danger(); d == nil || d.LastDrop != 20 || d.Lost != 30 || d.LastDropContext != "" || d.LossPattern != "latest_drop" {
		t.Fatal(d)
	}
}

func TestRecentLossAfterPartialRecovery(t *testing.T) {
	q, p, now := liveInbox()
	for _, hp := range []int{322, 290, 255, 223, 189} {
		*now = now.Add(time.Second)
		p.Feed(hpPrompt(hp, 322, ""))
	}
	*now = now.Add(59 * time.Second)
	p.Feed(hpPrompt(294, 322, ""))
	d := q.Danger()
	if d == nil || d.Lost != 133 || d.Drops != 4 || d.LastDrop != 34 || d.HP != 294 || d.LastDropContext != "" || d.SecondsAgo != 59 || d.LossPattern != "partial_recovery" {
		t.Fatal(d)
	}
	*now = now.Add(time.Second)
	if q.Danger() == nil {
		t.Fatal("shortened protection window")
	}
	*now = now.Add(time.Millisecond)
	if q.Danger() != nil {
		t.Fatal("recovery restarted the window")
	}
}

func TestClimbLossDisplayID(t *testing.T) {
	const fall = "Вы начали карабкаться, но поскользнулись и упали!\n"
	hp := func(n int) string { return hpPrompt(n, 322, "") }
	q, p, now := liveInbox()
	id := func() int64 {
		t.Helper()
		d := q.Danger()
		if d == nil || d.Kind != "hp_loss" {
			t.Fatalf("expected loss, got %+v", d)
		}
		return d.ClimbLossID
	}
	p.Feed(hp(322) + fall + hp(317))
	first := id()
	p.Feed(hp(317) + hp(319))
	if first == 0 || id() != first || q.Snapshot().Through != 0 {
		t.Fatal(q.Danger())
	}
	// No clock or cursor advance, even an identical loss after recovery is new.
	p.Feed(hp(322) + fall + hp(317) + fall + hp(312))
	if id() != first+2 || q.Danger().Lost != 10 {
		t.Fatal(q.Danger())
	}
	q.ForgetHidden()
	if q.Danger() != nil {
		t.Fatal("private boundary retained a warning")
	}
	p.Feed(hp(322) + fall + hp(317))
	if id() != first+3 {
		t.Fatal("reused a display ID")
	}
	p.Feed(hp(312) + fall + hp(307))
	if id() != 0 || q.Danger().LastDropContext != "climb_fall" {
		t.Fatal("latest fall obscures earlier unknown damage")
	}
	*now = now.Add(lossShown + time.Second)
	p.Feed(hp(307) + fall + hp(302))
	if id() == 0 || q.Danger().Drops != 1 {
		t.Fatal(q.Danger())
	}
	p.Feed("Вам хочется есть!\n" + hp(302))
	saved := id()
	if err := q.Ack(q.Snapshot().Through); err != nil || saved == 0 || id() != saved {
		t.Fatal("event acknowledgement changed display identity")
	}
}

func TestClimbLossUncertain(t *testing.T) {
	const fall = "Вы начали карабкаться, но поскользнулись и упали!\n"
	hp := func(n int) string { return hpPrompt(n, 322, "") }
	for name, tail := range map[string]string{
		"unconscious": fall + hp(0),
		"unsupported": "<1/2зд 3/4ма 5/6xx 7оп> " + hp(317),
		"flight":      "Вы убегаете из битвы, потеряв 5 очков опыта.\n" + hp(317) + fall + hp(312),
		"shot":        "Острый шип прилетает с севера.\n" + hp(317),
		"hidden":      ">317/322з 200/200м 100/100д 10$ (день) 5000оп (.)>" + hp(317) + fall + hp(312),
		"unknown":     hp(312),
		"fight":       hpPrompt(317, 322, "Волк"),
		"unclear":     hpPrompt(317, 322, "Волк") + hp(317) + fall + hp(312),
	} {
		t.Run(name, func(t *testing.T) {
			q, p, _ := liveInbox()
			p.Feed(hp(322) + fall + hp(317) + tail)
			if d := q.Danger(); d == nil || d.ClimbLossID != 0 {
				t.Fatal(d)
			}
		})
	}
}

func TestThirstAlongsideSeparateSmallLosses(t *testing.T) {
	q, p, now := liveInbox()
	const thirst = "Вы хотите пить!\n"
	feed := func(seconds int, line string, hp int) {
		*now = now.Add(time.Duration(seconds) * time.Second)
		p.Feed("\n" + line + hpPrompt(hp, 331, ""))
	}
	feed(0, "", 331)
	feed(1, "Вам хочется есть!\n"+thirst, 328)
	if d := q.Danger(); d == nil || d.Lost != 3 || d.Drops != 1 {
		t.Fatal(d)
	}
	feed(80, thirst, 327)
	if d := q.Danger(); d == nil || d.Lost != 1 || d.Drops != 1 {
		t.Fatal(d)
	}
	feed(58, thirst, 326)
	feed(32, "", 326)
	for range 2 {
		d := q.Danger()
		if d == nil || d.Lost != 2 || d.Drops != 2 || d.LastDrop != 1 || d.HP != 326 || d.SecondsAgo != 32 || d.LossPattern != "steady" || d.ClimbLossID != 0 {
			t.Fatal(d)
		}
	}
	feed(29, thirst, 326)
	if d := q.Danger(); d != nil {
		t.Fatal("thirst alone extended warning", d)
	}
}
