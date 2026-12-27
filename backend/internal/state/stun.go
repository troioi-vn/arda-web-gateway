package state

import (
	"regexp"
	"strings"
	"time"
)

const helplessAnswer = "вы беспомощны!"

// Thunder also "оглушил вас", and players stun each other "по голове". Only
// the whole combat line counts, and speech has quotes or a colon.
var stunnedLine = regexp.MustCompile(`^[^'"«»:,.!?]{1,80} оглушил[ао]? вас своим мощным ударом!$`)

func stunKind(lower string) EventKind {
	switch {
	case lower == helplessAnswer:
		return Helpless
	case lower == "вы пришли в сознание.":
		return Awake
	case stunnedLine.MatchString(lower) && !strings.Contains(lower, " не оглушил") && !strings.Contains(lower, " почти оглушил"):
		return Stunned
	}
	return ""
}

// stun is the last explicit evidence of a temporary stun with health left.
// Its zero value means unknown. Unconsciousness at zero HP is Incapacitated.
type stun struct {
	on     bool
	seenAt time.Time
}

// observe reports whether the line was about a stun at all.
func (s *stun) observe(kind EventKind, public bool, now time.Time) bool {
	if kind != Stunned && kind != Helpless && kind != Awake {
		return false
	}
	if public {
		*s = stun{on: kind != Awake, seenAt: now}
	}
	return true
}

func (s stun) describe(snapshot *Snapshot) {
	if s.seenAt.IsZero() {
		return
	}
	snapshot.Stunned, snapshot.StunnedSeenAt = &s.on, s.seenAt.UTC().Format(time.RFC3339Nano)
}
