package state

import (
	"regexp"
	"time"
)

// Whole system lines only. The animal's name varies, the wording around it
// does not. The older logs move the comma in the fall.
const mountName = `[а-яё][а-яё-]*(?: [а-яё][а-яё-]*){0,5}`

var (
	mountedLine = regexp.MustCompile(`^вы сели верхом на ` + mountName + `\.$`)
	slidOffLine = regexp.MustCompile(`^вы слезли со? ` + mountName + `\.$`)
	fellOffLine = regexp.MustCompile(`^слезая со? ` + mountName + `(?:, вы не удержались на ногах и| вы, не удержавшись на ногах,) плюхнулись на землю\.$`)
	ridingScore = regexp.MustCompile(`^сложение\s*:.*\)\s+вы сидите верхом(?:\s|$)`)
)

const (
	fellInWater  = "вы плюхнулись в воду и поплыли рядом со своим верховым животным."
	seatedAnswer = "вы не можете сделать этого в сидячем положении."
)

type mountFact int

const (
	noMountFact mountFact = iota
	onMount
	offMount
)

// mountEvidence also gives the posture, when the line establishes one. The
// game lets only a standing character mount, and a rider moves freely.
func mountEvidence(lower string) (mountFact, string) {
	switch {
	case mountedLine.MatchString(lower), ridingScore.MatchString(lower):
		return onMount, PositionStanding
	case lower == "вы уже едете верхом.", lower == tiredMount:
		return onMount, ""
	case fellOffLine.MatchString(lower):
		return offMount, PositionSitting
	case slidOffLine.MatchString(lower), lower == fellInWater:
		return offMount, ""
	case lower == seatedAnswer:
		return noMountFact, PositionSitting
	case lower == "вы быстро встаете на ноги.", lower == "вы быстро встаёте на ноги.":
		return noMountFact, PositionStanding
	}
	return noMountFact, ""
}

// mount is the last explicit evidence, not a prediction. Its zero value
// means unknown, which is never the same as being on foot.
type mount struct {
	fact   mountFact
	seenAt time.Time
}

// forget drops a ride that an unseen dismount may have ended.
func (m *mount) forget() {
	if m.fact == onMount {
		*m = mount{}
	}
}

func (m mount) describe(snapshot *Snapshot) {
	if m.fact == noMountFact {
		return
	}
	riding := m.fact == onMount
	snapshot.Riding, snapshot.RidingSeenAt = &riding, m.seenAt.UTC().Format(time.RFC3339Nano)
}
