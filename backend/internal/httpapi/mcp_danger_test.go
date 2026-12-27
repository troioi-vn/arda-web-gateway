package httpapi

import (
	"slices"
	"strings"
	"testing"
)

const (
	thiefNear = "<263/308зд 395/402ма 224/270дв 1781461оп Вороватый человек:абсолютно здоров> "
	shotOnce  = "Острый шип прилетает с севера.\nСвоим плевком вороватый человек ранит вас!\n"
	hurt      = "<200/308зд 395/402ма 224/270дв 1781461оп 60мон 5ч> "
	healthy   = "<263/308зд 395/402ма 224/270дв 1781461оп 60мон 5ч> "
	storeRoom = "Склад. (95/100 предметов)\nСтеллажи вдоль стен.\nВыходы: север запад.\n"
	corner    = "Угол тихой улицы.\nЗдесь тихо.\nВыходы: север юг.\n"
	chatter   = "\nГость помечтал ' о доме'\n"
)

func TestDangerOnEveryResult(t *testing.T) {
	a := newAgent(t)
	a.settle(thiefNear)
	a.upstream.SetResponse("смотреть", storeRoom+thiefNear)
	r := act(a, 1500, args{"disarmed": true}, "смотреть")
	if r.Danger == nil || r.Danger.Kind != "fight" || r.Danger.HP != 263 || r.Danger.Opponent != "Вороватый человек" {
		t.Fatalf("%+v", r.Danger)
	}
	// A flight ends the fight, but the shots go on.
	a.settle("Вы убегаете из битвы, потеряв 5 очков опыта.\n" + corner + healthy)
	if r = a.call("read", args{}); r.Danger != nil {
		t.Fatalf("%+v", r.Danger)
	}
	a.settle("\n" + shotOnce + hurt)
	if r = a.call("read", args{}); r.Danger == nil || r.Danger.Kind != "hp_loss" || r.Danger.Lost != 63 || r.State.Fight != nil {
		t.Fatalf("%+v", r.Danger)
	}
}

func TestRangedAttackStopsRoute(t *testing.T) {
	a := newAgent(t)
	a.settle(healthy)
	a.upstream.SetResponse("север", corner+hurt+"\n"+shotOnce+hurt)
	b := act(a, 2000, args{"ranged_attack": true}, "север", "юг").Batch
	if !slices.Equal(b.Reasons, []string{"ranged_attack"}) || !slices.Equal(b.Dropped, []string{"юг"}) {
		t.Fatalf("%+v", b)
	}
	// The unread alert must not trap the player where the shots land.
	a.upstream.SetResponse("юг", corner+hurt)
	if b = act(a, 2000, args{"ranged_attack": true}, "юг").Batch; !b.Completed {
		t.Fatalf("%+v", b)
	}
}

func TestSummonsStopsRoute(t *testing.T) {
	a := newAgent(t)
	a.settle(healthy)
	a.upstream.SetResponse("запад", corner+healthy+"\nКровожадный призрак призвал вас к себе!\nВолшебные невидимые руки схватили вас и потащили...\nСклеп.\nТесно.\nВыходы: запад.\n"+healthy)
	r := act(a, 2000, args{"forced_move": true}, "запад", "запад")
	if b := r.Batch; !slices.Equal(b.Reasons, []string{"forced_move"}) || len(b.Dropped) != 1 {
		t.Fatalf("%+v", b)
	}
	if room := r.State.Room; room.Stale || room.Title != "Склеп." || r.HazardRoomChange == nil {
		t.Fatalf("%+v %+v", room, r.HazardRoomChange)
	}
}

func TestRepliesFromPlay(t *testing.T) {
	const (
		refusal = "Дух ордена говорит 'Не помню ни о каких заданиях. Может, вы ошиблись адресом?'\n"
		zone    = "\nВ зоне Верхний перевал (High pass) сейчас находятся:\nГость                                За секретными вратами.\n\n"
		corpse  = "На трупе Гостя находится:\n     сумка (2)\n"
	)
	for name, tc := range map[string]struct {
		replies map[string]string
		lines   []string
		outcome string
	}{
		"counted room":        {map[string]string{"юг": storeRoom + healthy, "смотреть": storeRoom + healthy, "инвентарь": "Пусто.\n" + healthy}, []string{"юг", "смотреть", "инвентарь"}, ""},
		"long zone name":      {map[string]string{"где": zone + healthy, "север": corner + healthy}, []string{"где", "север"}, "room_shown"},
		"refused cancel":      {map[string]string{"задание отменить": refusal + healthy, "север": corner + healthy}, []string{"задание отменить", "север"}, "room_shown"},
		"refusal outcome":     {map[string]string{"задание отменить": refusal + healthy}, []string{"задание отменить"}, "quest_refused"},
		"refusal to a query":  {map[string]string{"задание время": refusal + healthy, "север": corner + healthy}, []string{"задание время", "север"}, "room_shown"},
		"chat before a room":  {map[string]string{"север": chatter + corner + healthy, "юг": corner + healthy}, []string{"север", "юг"}, "room_shown"},
		"chat before a body":  {map[string]string{"смотреть в труп": chatter + corpse + healthy, "север": corner + healthy}, []string{"смотреть в труп", "север"}, "room_shown"},
		"arrival before room": {map[string]string{"север": "\nСуслик пришел с запада.\n" + corner + healthy}, []string{"север"}, "room_shown"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(healthy)
			for command, text := range tc.replies {
				// The byte of я doubles as Telnet IAC, so a server escapes it.
				a.upstream.SetResponse(command, strings.ReplaceAll(text, "я", "яя"))
			}
			b := act(a, 4000, args{"fight_starts": true}, tc.lines...).Batch
			if !b.Completed || b.ReplyPending || b.ReplyOutcome != tc.outcome {
				t.Fatalf("%+v timing %+v\n%q", b, b.Timing, a.call("read", args{}).Text)
			}
		})
	}
	// Rooms that nobody asked for, and text that proves nothing.
	for name, reply := range map[string]string{
		"summoned":        chatter + "Кровожадный призрак призвал вас к себе!\n" + corner + healthy,
		"following":       "\nГость уходит на север.\n" + corner + healthy,
		"unknown prelude": "\nЗемля дрожит.\n" + corner + healthy,
		"chat alone":      chatter + healthy,
		"room alone":      "\n" + corner + healthy,
		"corpse":          chatter + corpse + healthy,
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(healthy)
			a.upstream.SetResponse("север", reply)
			if b := act(a, 1300, args{"fight_starts": true}, "север", "юг").Batch; b.Completed || !b.ReplyPending || len(b.Dropped) != 1 {
				t.Fatalf("%+v", b)
			}
		})
	}
}

func TestKickAfterBareAttack(t *testing.T) {
	a := newAgent(t)
	a.settle(healthy)
	a.upstream.SetResponse("убить человек", thiefNear)
	if b := act(a, 2000, args{"fled": true}, "убить человек").Batch; !slices.Equal(b.Reasons, []string{"attack_unconfirmed"}) {
		t.Fatalf("a bare prompt still names no initiator: %+v", b)
	}
	a.upstream.SetResponse("лягнуть", "\nПинок вороватого человека царапает вас.\n"+thiefNear+"Вы лягнули вороватого человека.\nУдар ноги задевает вороватого человека.\n"+thiefNear)
	if b := act(a, 4000, args{"fled": true}, "лягнуть", "лягнуть").Batch; !b.Completed {
		t.Fatalf("%+v %+v", b, b.Timing)
	}
}
