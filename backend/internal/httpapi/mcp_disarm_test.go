package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	disarmLine  = "Липа выбила оружие у вас из рук!"
	disarmFight = "<240/271зд 300/380ма 180/259дв 1799613оп Липа:слегка поцарапанa> "
)

func TestDisarmStopsAndWakes(t *testing.T) {
	a := newAgent(t)
	start := a.settle(disarmFight)
	cond := args{"disarmed": true}
	in := args{"session_id": a.id, "commands": []string{"пнуть", "пнуть"}, "stop_on": cond, "wait_ms": 1500}
	a.upstream.SetResponse("пнуть", "\nУдаром лезвия вы травмируете липу!\n"+disarmLine+"\n"+disarmFight+"\nУдаром кулака вы слегка повреждаете липу!\n"+disarmFight)
	b := a.call("send", in).Batch
	if !slices.Equal(b.Sent, []string{"пнуть"}) || !slices.Equal(b.Dropped, []string{"пнуть"}) || !slices.Equal(b.Reasons, []string{"disarmed"}) || b.Detail != disarmLine {
		t.Fatal(b)
	}
	a.wantWake(a.call("read", args{"after": start, "until": cond}), false, "disarmed")
	r := a.call("read", args{"until": cond})
	a.wantWake(r, true, "disarmed")
	if len(r.Unread.Events) != 1 || r.Unread.Events[0].Text != disarmLine {
		t.Fatal(r.Unread)
	}
	// An unread warning blocks the first step. The gateway never reacts by itself.
	if b := a.call("send", in).Batch; len(b.Sent) != 0 || len(b.Dropped) != 2 || !slices.Equal(b.Reasons, []string{"disarmed"}) {
		t.Fatal(b)
	}
	a.settle("\n" + strings.Repeat("Вам хочется есть!\nВам хочется пить!\n", 18) + disarmFight)
	u := a.call("read", args{}).Unread
	if len(u.EvictedAlerts) != 1 || u.EvictedAlerts[0].Kind != "disarmed" {
		t.Fatal(u)
	}
	a.call("ack", args{"session_id": a.id, "through": u.Through})
	if r := a.call("read", args{"until": cond}); r.Wake != nil || r.State.WeaponCheck == nil {
		t.Fatal(r.Wake)
	}
	if sent := a.sent(); !slices.Equal(sent, []string{"пнуть"}) {
		t.Fatal(sent)
	}
	a.upstream.AssertNoCommand(t, 60*time.Millisecond)
}

func TestDisarmAndVictoryInOneReply(t *testing.T) {
	a := newAgent(t)
	a.settle("Роща.\nВыходы: север.\n" + disarmFight)
	calm := prompt(240, 180, "")
	a.upstream.SetResponse("пнуть", "\n"+disarmLine+"\nЛипа убита!\nВы получаете 213 очков опыта (1238 за весь бой).\n"+calm)
	r := act(a, 2000, args{"disarmed": true, "fight_ends": true}, "пнуть", "пнуть")
	if r.State == nil || r.State.WeaponCheck == nil || len(r.Unread.Events) != 1 || !slices.Equal(r.Batch.Sent, []string{"пнуть"}) {
		t.Fatal(r.State, r.Unread, r.Batch)
	}
	w := *r.State.WeaponCheck
	if w.LastRoom != "Роща." || w.ReceivedAt != r.Unread.Events[0].ReceivedAt {
		t.Fatal(w)
	}
	a.call("ack", args{"session_id": a.id, "through": r.Unread.Through})
	a.upstream.SetResponse("север", "\nДвор.\nВыходы: юг.\n"+calm)
	moved := act(a, 2000, args{"disarmed": true}, "север")
	if moved.State == nil || moved.State.WeaponCheck == nil || *moved.State.WeaponCheck != w || moved.State.Location != "Двор." || moved.State.Fight != nil {
		t.Fatal(moved.State)
	}
	after := a.call("read", args{"after": moved.Cursor, "until": args{"disarmed": true}})
	if after.Wake != nil || after.Unread.Through != 0 || after.State.WeaponCheck == nil || *after.State.WeaponCheck != w {
		t.Fatal(after)
	}
	a.settle("\nНа вас надето:\n<   оружие      >   палаш\n< второе оружие >   кинжал\n" + calm)
	if a.call("read", args{}).State.WeaponCheck != nil || !slices.Equal(a.sent(), []string{"пнуть", "север"}) {
		t.Fatal("unexpected check or command")
	}
}

func TestWeaponCheckSessionBoundary(t *testing.T) {
	a := newAgent(t)
	a.settle(disarmFight + "\n" + disarmLine + "\n" + disarmFight)
	if check := a.call("read", args{}).State.WeaponCheck; check == nil || check.LastRoom != "" {
		t.Fatal(check)
	}
	a.call("disconnect", args{"session_id": a.id})
	a.id = a.call("connect", args{}).SessionID
	a.settle(disarmFight)
	if r := a.call("read", args{}); r.State == nil || r.State.WeaponCheck != nil || r.Unread.Through != 0 {
		t.Fatal(r.State, r.Unread)
	}
}

func TestWeaponCheckBeforeFirstSnapshot(t *testing.T) {
	a := newAgent(t)
	a.settle(disarmLine + "\n")
	r := a.call("read", args{})
	if len(r.Unread.Events) != 1 || r.State == nil || r.State.WeaponCheck == nil || r.State.WeaponCheck.LastRoom != "" || r.State.WeaponCheck.ReceivedAt != r.Unread.Events[0].ReceivedAt {
		t.Fatal(r.State, r.Unread)
	}
}
