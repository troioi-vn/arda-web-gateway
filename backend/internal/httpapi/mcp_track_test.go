package httpapi

import (
	"reflect"
	"slices"
	"testing"
)

const (
	trackCalm  = "<253/290зд 337/395ма 181/263дв 3240594оп 4715мон 10ч> "
	trackWolf  = "<253/290зд 337/395ма 181/263дв 3240594оп Волк:абсолютно здоров> "
	trailEast  = "Следы уходЯт на восток.\n"
	oldField   = "Дальний край полЯ.\nСтарые борозды.\nВыходы: север восток юг запад.\nСераЯ ворона раздраженно каркает.\n"
	blindAlley = "ГрЯзный тупик.\nСыро.\nВыходы: запад.\nСтараЯ бочка лежит здесь.\n"
	newField   = "Дальний край полЯ.\nСтарые борозды.\nВыходы: север восток юг запад.\nЗеленый початок лежит здесь.\n"
)

func track(a *agent, wait int, commands ...string) readResult {
	return a.call("send", args{"session_id": a.id, "commands": commands, "stop_on": args{"fight_starts": true}, "wait_ms": wait})
}

func TestTrackReply(t *testing.T) {
	for name, tc := range map[string]struct {
		reply, outcome, reason string
	}{
		"trail":            {trailEast + trackCalm, "trail_found", ""},
		"diagonal":         {"Следы уходЯт на юго-восток.\n" + trackCalm, "trail_found", ""},
		"diagonal, late":   {"\nСледы уходЯт на северо-запад.\n" + trackCalm, "trail_found", ""},
		"down":             {"Следы уходЯт вниз.\n" + trackCalm, "trail_found", ""},
		"down, late":       {"\nСледы уходЯт вниз.\n" + trackCalm, "trail_found", ""},
		"down and attack":  {"Следы уходЯт вниз.\n" + trackWolf, "trail_found", "fight_starts"},
		"up":               {"Следы уходЯт вверх.\n" + trackCalm, "trail_found", ""},
		"up, late":         {"\nСледы уходЯт вверх.\n" + trackCalm, "trail_found", ""},
		"someone climbs":   {"\nГость уходит вверх.\n" + trackCalm, "", "wait_expired"},
		"quoted up":        {"\nГость говорит 'Следы уходЯт вверх.'\n" + trackCalm, "", "wait_expired"},
		"old tracks go up": {"\nСтарые следы уходЯт вверх.\n" + trackCalm, "", "wait_expired"},
		"someone descends": {"\nГость уходит вниз.\n" + trackCalm, "", "wait_expired"},
		"quoted down":      {"\nГость говорит 'Следы уходЯт вниз.'\n" + trackCalm, "", "wait_expired"},
		"wolves leave":     {"\nВолки уходЯт на юго-восток.\n" + trackCalm, "", "wait_expired"},
		"after a newline":  {"\n" + trailEast + trackCalm, "trail_found", ""},
		"nothing":          {"Вы не нашли ни одного похожего следа.\n" + trackCalm, "no_trail", ""},
		"unknown wording":  {"Следы обрываютсЯ.\n" + trackCalm, "", ""},
		"attack comes too": {trailEast + trackWolf, "trail_found", "fight_starts"},
		"attack instead":   {"\nУкус волка задевает вас.\n" + trackWolf, "", "fight_starts"},
		"quote":            {"\nГость говорит '" + trailEast[:len(trailEast)-1] + "'\n" + trackCalm, "", "wait_expired"},
		"tick":             {trackCalm, "", "wait_expired"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(trackCalm)
			a.upstream.SetResponse("выследить волк", tc.reply)
			b := track(a, 500, "выследить волк").Batch
			if b.ReplyOutcome != tc.outcome || b.Completed != (tc.reason == "") || !b.Completed && !slices.Equal(b.Reasons, []string{tc.reason}) {
				t.Fatalf("%+v", b)
			}
			a.sent()
		})
	}
}

// The game answers выследить at once and holds the next line instead.
func TestCommandAfterTrackIsLate(t *testing.T) {
	a := newAgent(t)
	a.settle(trackCalm)
	a.upstream.SetResponse("спра выследить", "")
	a.upstream.SetResponse("выследить волк", trailEast+trackCalm)
	if b := track(a, 1000, "выследить волк").Batch; !b.Completed || b.Timing != nil {
		t.Fatalf("%+v", b)
	}
	b := track(a, 200, "спра выследить").Batch
	if !b.ReplyPending || b.ReplyToken == "" || b.Timing.HeldBy != "выследить" || b.Timing.Phase != "no_output" {
		t.Fatalf("%+v %+v", b, b.Timing)
	}
	// The page mentions trails, but a page never answers a hunt. A wolf attacks
	// before the late page is read, and that takes priority.
	a.settle("\nИспользование:  выследить <персонаж>\n\nСледы уходЯт на восток.\n\n" + trackWolf)
	r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 500})
	if r.ReplyStatus != "interrupted" || r.Wake == nil || !slices.Contains(r.Wake.Reasons, "fight_starts") {
		t.Fatalf("%+v", r)
	}
	if got := a.sent(); !slices.Equal(got, []string{"выследить волк", "спра выследить"}) {
		t.Fatal(got)
	}
}

func TestLateTrailNeverMoves(t *testing.T) {
	a := newAgent(t)
	a.settle(oldField + trackCalm)
	a.upstream.SetResponse("выследить волк", "")
	a.upstream.SetResponse("восток", "")
	first := track(a, 200, "выследить волк").Batch
	if !first.ReplyPending || first.ReplyToken == "" || first.Timing.HeldBy != "" {
		t.Fatalf("%+v %+v", first, first.Timing)
	}
	a.settle(trailEast + trackCalm)
	if r := a.call("read", args{"reply_token": first.ReplyToken}); r.ReplyStatus != "matched" || r.ReplyOutcome != "trail_found" {
		t.Fatalf("%+v", r)
	}
	// The step stays pending, and a second trail cannot stand in for a room.
	r := track(a, 200, "восток", "скан")
	b := r.Batch
	if !b.ReplyPending || b.Timing.HeldBy != "выследить" || len(b.Dropped) != 1 || !r.State.Room.Stale || r.State.Room.StaleReason != "movement_command" {
		t.Fatalf("%+v %+v", b, r.State.Room)
	}
	a.settle(trailEast + trackCalm)
	if r = a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 100}); r.ReplyStatus != "pending" || r.State.Room.StaleReason != "movement_command" {
		t.Fatalf("%+v", r)
	}
	// Same title, different room. Only the new description is current.
	a.settle(newField + trackCalm)
	r = a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 500})
	if r.ReplyStatus != "matched" || r.ReplyOutcome != "room_shown" || r.State.Room.Stale || len(r.State.Room.Contents) != 1 || r.State.Room.Contents[0].Text != "Зеленый початок лежит здесь." {
		t.Fatalf("%+v %+v", r, r.State.Room)
	}
	if got := a.sent(); !slices.Equal(got, []string{"выследить волк", "восток"}) {
		t.Fatal(got)
	}
}

// A late answer to смотреть describes the room being left.
func TestLateLookLeavesMoveStale(t *testing.T) {
	a := newAgent(t)
	a.settle(oldField + trackCalm)
	a.upstream.SetResponse("смотреть", "")
	a.upstream.SetResponse("восток", "")
	track(a, 150, "смотреть")
	b := track(a, 150, "восток").Batch
	a.settle(oldField + trackCalm)
	if room := a.call("read", args{}).State.Room; !room.Stale || room.StaleReason != "movement_command" {
		t.Fatalf("%+v", room)
	}
	a.settle(newField + trackCalm)
	r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 500})
	if r.ReplyStatus != "matched" || r.State.Room.Stale {
		t.Fatalf("%+v %+v", r, r.State.Room)
	}
	a.sent()
}

// An unanswered hunt cannot take the room that answers the next move.
func TestRoomPassesUnansweredTrack(t *testing.T) {
	a := newAgent(t)
	a.settle(oldField + trackCalm)
	a.upstream.SetResponse("выследить волк", "")
	track(a, 150, "выследить волк")
	a.upstream.SetResponse("восток", newField+trackCalm)
	r := track(a, 1000, "восток")
	if !r.Batch.Completed || r.Batch.ReplyOutcome != "room_shown" || r.State.Room.Stale {
		t.Fatalf("%+v %+v", r.Batch, r.State.Room)
	}
	a.sent()
}

// A trail down or up answers выследить and nothing else. It opens no exit, moves
// nobody, and a move sent before it still waits for a room.
func TestVerticalTrailProvesNoWay(t *testing.T) {
	for to, command := range map[string]string{"вниз": "выследить волк", "вверх": "выследить 2.дочь"} {
		t.Run(to, func(t *testing.T) { testVerticalTrail(t, to, command) })
	}
}

func testVerticalTrail(t *testing.T, to, command string) {
	t.Helper()
	trail := "Следы уходЯт " + to + ".\n"
	a := newAgent(t)
	a.settle(blindAlley + trackCalm)
	before := a.call("read", args{}).State.Room
	a.upstream.SetResponse(command, trail+trackCalm)
	if b := track(a, 800, command).Batch; !b.Completed || b.ReplyOutcome != "trail_found" {
		t.Fatalf("%+v", b)
	}
	if room := a.call("read", args{}).State.Room; !reflect.DeepEqual(room, before) || room.Stale || len(room.Exits) != 1 {
		t.Fatalf("%+v, want %+v", room, before)
	}
	a.upstream.SetResponse(to, "")
	b := track(a, 200, to, "скан").Batch
	a.settle(trail + trackCalm)
	r := a.call("read", args{"reply_token": b.ReplyToken, "wait_ms": 100})
	if room := a.call("read", args{}).State.Room; r.ReplyStatus != "pending" || len(b.Dropped) != 1 || room.StaleReason != "movement_command" {
		t.Fatalf("%+v %+v", r, room)
	}
	if got := a.sent(); !slices.Equal(got, []string{command, to}) {
		t.Fatal(got)
	}
}

// A system line in front of a scan hides whose answer it is. The scan then waits
// in line, but a trail cannot be its answer, so выследить still gets it.
func TestTrailPassesUnrecognisedScan(t *testing.T) {
	const (
		left = "\n*: Странник покинул Арду и затерялсЯ во тьме за пределами мира.\n"
		scan = "Вы смотрите в разных направлениЯх и видите:\n===( запад )===\nДальний край полЯ.\n\n" + trackCalm
		west = "Следы уходЯт на запад.\n\n" + trackCalm
	)
	for name, tc := range map[string]struct {
		before        []string
		answer        string
		reply, status string
		outcome       string
	}{
		"scan":             {[]string{"скан"}, left + scan, west, "", "trail_found"},
		"look and scan":    {[]string{"смотреть", "скан"}, left + scan, west, "", "trail_found"},
		"no trail":         {[]string{"скан"}, left + scan, "Вы не нашли ни одного похожего следа.\n" + trackCalm, "", "no_trail"},
		"scan not hidden":  {[]string{"скан"}, scan, west, "", "trail_found"},
		"silent scan":      {[]string{"скан"}, "", west, "", "trail_found"},
		"shortened word":   {[]string{"ска"}, left + scan, west, "pending", ""},
		"unknown command":  {[]string{"умениЯ"}, left + scan, west, "pending", ""},
		"unanswered step":  {[]string{"запад"}, "", west, "pending", ""},
		"step, then scan":  {[]string{"запад", "скан"}, "", west, "pending", ""},
		"older hunt":       {[]string{"выследить лису"}, "", west, "pending", ""},
		"hunt, then scan":  {[]string{"выследить лису", "скан"}, "", west, "pending", ""},
		"quoted trail":     {[]string{"скан"}, left + scan, "\nГость говорит 'Следы уходЯт на запад.'\n" + trackCalm, "pending", ""},
		"somebody leaving": {[]string{"скан"}, left + scan, "\nГость уходит на запад.\n" + trackCalm, "pending", ""},
		"other text":       {[]string{"скан"}, left + scan, "\nВетер стихает.\n" + trackCalm, "pending", ""},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAgent(t)
			a.settle(oldField + trackCalm)
			for _, command := range tc.before {
				a.upstream.SetResponse(command, "")
			}
			a.upstream.SetResponse(tc.before[len(tc.before)-1], tc.answer)
			a.call("send", args{"session_id": a.id, "commands": tc.before, "wait_ms": 100})
			a.upstream.SetResponse("выследить волк", tc.reply)
			b := track(a, 400, "выследить волк").Batch
			if tc.status == "" {
				if !b.Completed || b.ReplyOutcome != tc.outcome {
					t.Fatalf("%+v", b)
				}
			} else {
				if !b.ReplyPending || b.ReplyOutcome != "" || b.ReplyToken == "" {
					t.Fatalf("%+v", b)
				}
				for range 2 { // Reading again changes nothing.
					if r := a.call("read", args{"reply_token": b.ReplyToken}); r.ReplyStatus != tc.status || r.ReplyOutcome != "" {
						t.Fatalf("%+v", r)
					}
				}
			}
			a.sent()
		})
	}
}
