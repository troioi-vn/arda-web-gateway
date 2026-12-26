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
	if r := a.call("read", args{"until": cond}); r.Wake != nil {
		t.Fatal(r.Wake)
	}
	if sent := a.sent(); !slices.Equal(sent, []string{"пнуть"}) {
		t.Fatal(sent)
	}
	a.upstream.AssertNoCommand(t, 60*time.Millisecond)
}
