package state

import (
	"reflect"
	"testing"
	"time"
)

func TestRoomCorrectionsUseObservationClock(t *testing.T) {
	for _, age := range []time.Duration{time.Minute - time.Nanosecond, time.Minute, time.Minute + time.Nanosecond} {
		t.Run(age.String(), func(t *testing.T) {
			now := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
			p := NewParser()
			p.inbox = &Inbox{clock: func() time.Time { return now }}
			p.Feed(moat + spider + "\n" + spiderFight)
			now = now.Add(age)
			p.Feed(spiderDeath + calmAfter)
			r := describe(p).Room
			if r.SeenAt != "2000-01-01T00:00:00Z" || r.StaleReason != "death" || (len(r.Contents) == 0) != (age < time.Minute) {
				t.Fatal(r)
			}
		})
	}
}

func TestReplayAndLiveAgreeWithoutReissuingAlerts(t *testing.T) {
	const rustle = "Вы услышали шорох в древесных кронах, будто злобные голоса смеются над вами."
	const fight = "<90/100зд 10/20ма 20/30дв 55оп Снага:ранен>"
	const hidden = "<90/100зд 10/20ма 20/30дв 55оп Кто-то>"
	live, replay := NewParser(), NewParser()
	q := &Inbox{}
	live.inbox = q
	for _, s := range []string{moat + calmAfter, rustle + "\n" + fight, "Удар в глаз снаги ранит вас!\n" + hidden, calmAfter} {
		q.OutputCursor++
		got := live.Feed(s)
		before := q.Snapshot()
		want := replay.Feed(s)
		if !reflect.DeepEqual(got.Events, want.Events) || !reflect.DeepEqual(before, q.Snapshot()) {
			t.Fatal("observer changed replay")
		}
	}
	u := q.Snapshot()
	if len(u.Events) != 2 || u.Events[0].Kind != "zone_reset" || u.Events[1].Kind != "maybe_blinded" || live.room.StaleReason != "zone_reset_warning" {
		t.Fatal(u, live.room)
	}
}

// The simulator must start independent fights in separate sessions.
// A calm prompt does not prove that a previous opponent was killed.
func TestUnresolvedOpponentSurvivesNextVictory(t *testing.T) {
	now := time.Unix(100, 0)
	p := NewParser()
	p.inbox = &Inbox{clock: func() time.Time { return now }}
	p.Feed(spiderFight + calmAfter)
	now = now.Add(40 * time.Second)
	p.Feed("<90/100зд 10/20ма 20/30дв 55оп Снага:ранен> Снага убит!\n" + calmAfter)
	if risk := p.inbox.RecallRisk(); risk == nil || risk.Phase != phaseUnclear {
		t.Fatal(risk)
	}
}
