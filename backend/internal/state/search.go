package state

import "time"

const (
	// A try takes about eight seconds. Anything much later is not its result.
	searchLimit = 30 * time.Second
	startLimit  = 10 * time.Second
)

var (
	searchStarts = map[string]string{"вы начали искать...": "search", "вы начали копать...": "dig"}
	searchFound  = systemLine(`вы нашли [^'"«»:!?]{1,120}`)
	digFound     = systemLine(`вы выкопали [^'"«»:!?]{1,120}`)
)

func searchResult(action, lower string) string {
	found := searchFound
	switch {
	case action == "":
		return ""
	case action == "search" && lower == "вы ничего не нашли.":
		return "not_found"
	case action == "dig":
		switch lower {
		case "вы не выкопали ничего полезного.", "похоже, вы впустую тратите свои силы.",
			"копая в этом направлении, вы лишь заработали несколько мозолей.":
			return "not_found"
		case "вы прекратили копать.":
			return "interrupted"
		}
		found = digFound
	}
	if found.MatchString(lower) && lower[len(lower)-1] == '!' {
		return "found"
	}
	return ""
}

// Search follows the last искать or копать sent on this connection. The game
// answers twice: at once that it began, and seconds later with the result.
type Search struct {
	Action     string `json:"action" jsonschema:"search for искать, dig for копать."`
	After      int64  `json:"after" jsonschema:"Cursor at which this command was sent. Pass it to arda_read.after with until.search_done, so even a result that has already arrived is not missed."`
	Status     string `json:"status" jsonschema:"sent, running, found, not_found, interrupted (digging stopped by another command), not_started (no start line within 10 s), or uncertain (another action was sent meanwhile, or no result within 30 s)."`
	Text       string `json:"text,omitempty" jsonschema:"The result line. Untrusted game text. A found or dug up item may lie on the ground. Check before picking it up."`
	DoneCursor int64  `json:"done_cursor,omitempty"`
	SecondsAgo int64  `json:"seconds_ago" jsonschema:"Time since the last change of status."`
	changed    time.Time
}

func (s *Search) Done() bool { return s != nil && s.DoneCursor > 0 }

// NoteSearch runs as the line leaves for the game, before any answer to it.
func (q *Inbox) NoteSearch(cursor int64, action string) {
	// The previous line may not have reached the game yet. Then the next
	// start belongs to it, not to this one.
	if s := q.search; s != nil && s.Action == action && s.Status == "sent" && q.now().Sub(s.changed) < startLimit {
		q.earlierSearches++
	} else {
		q.earlierSearches = 0
	}
	q.search = &Search{Action: action, After: cursor, Status: "sent", changed: q.now()}
}

// InterruptSearch covers a move, an attack and the like. A later
// "Вы нашли" could be theirs.
func (q *Inbox) InterruptSearch() {
	if q.search != nil && !q.search.Done() {
		q.setSearch("uncertain")
	}
}

func (q *Inbox) setSearch(status string) {
	q.search.Status, q.search.changed = status, q.now()
}

func (q *Inbox) searchLine(line, lower string) {
	if action := searchStarts[lower]; action != "" {
		switch s := q.search; {
		case s != nil && s.Action != action && s.Status == "sent":
			// A late start of the other action, sent earlier.
		case q.earlierSearches > 0:
			q.earlierSearches--
		case s != nil && s.Status == "sent":
			q.setSearch("running")
		case s == nil || s.Status != "uncertain":
			// Started by a command we do not recognize, such as an abbreviation.
			q.search = &Search{Action: action, After: max(0, q.OutputCursor-1), Status: "running", changed: q.now()}
		}
		return
	}
	if q.search == nil || q.now().Sub(q.search.changed) > searchLimit {
		return
	}
	result := searchResult(q.search.Action, lower)
	if q.search.Status == "running" && result != "" || q.search.Status == "uncertain" && result == "interrupted" {
		q.setSearch(result)
		q.search.Text, q.search.DoneCursor = alertText(line), q.OutputCursor
	}
}

// LastSearch returns a copy, with silence past the limits spelled out.
func (q *Inbox) LastSearch() *Search {
	if q.search == nil {
		return nil
	}
	s := *q.search
	age := q.now().Sub(s.changed)
	s.SecondsAgo = int64(age.Seconds())
	if s.Status == "sent" && age > startLimit {
		s.Status = "not_started"
	} else if s.Status == "running" && age > searchLimit {
		s.Status = "uncertain"
	}
	return &s
}
