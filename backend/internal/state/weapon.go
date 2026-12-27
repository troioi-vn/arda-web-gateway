package state

import (
	"regexp"
	"strings"
)

// WeaponCheck is a reminder, not an inventory or a claim about a dropped item.
// Each disarm publishes a new immutable value, even for grouped alerts.
type WeaponCheck struct {
	ReceivedAt string `json:"received_at" jsonschema:"UTC time of the latest disarm still requiring a check of both hands. Independent of unread and acknowledgement."`
	LastRoom   string `json:"last_room,omitempty" jsonschema:"Last publicly observed room at that time, not a confirmed drop location."`
}

type weaponState struct {
	check    *WeaponCheck
	single   bool // A complete earlier page established a single weapon.
	repeated bool
	page     handPage
}

type handPage struct {
	open, main, second, shield bool
}

func (q *Inbox) WeaponCheck() *WeaponCheck { return q.weapons.check }

func (w *weaponState) disarm(at, room string) {
	w.repeated = w.check != nil
	w.check = &WeaponCheck{ReceivedAt: at, LastRoom: room}
	w.page = handPage{}
}

var wielded = regexp.MustCompile(`^вы взяли в руки [а-яё][а-яё -]{0,119}[.!]$`)
var equippedLeft = regexp.MustCompile(`^вы взяли [а-яё][а-яё -]{0,119} в левую руку[.!]$`)
var itemName = regexp.MustCompile(`^[а-яё]`)

// Only a single uninterrupted self-equipment reply counts. The persisted
// Equipment map merges updates from different times and cannot establish this.
func (w *weaponState) line(lower string) {
	switch lower {
	case "на вас надето:", "на вас надето":
		if w.check == nil {
			w.single = false // An interrupted update makes the old baseline uncertain.
		}
		w.page = handPage{open: true}
		return
	case "":
		return
	}
	if strings.HasPrefix(lower, "вы взяли ") && equippedLeft.MatchString(lower) {
		// The old single-weapon list may now be stale. This line says
		// nothing about the other hand, even if we see it twice.
		w.single = false
	} else if strings.HasPrefix(lower, "вы взяли в руки ") && wielded.MatchString(lower) {
		// One explicit equip cannot settle several outstanding disarms.
		if !w.repeated {
			w.check, w.single = nil, false
		}
	}
	if w.page.open && !w.page.row(lower) {
		w.page = handPage{}
	}
}

func (p *handPage) row(line string) bool {
	label, item, ok := strings.Cut(line, ">")
	if !ok || !strings.HasPrefix(label, "<") || strings.ContainsAny(item, "<>") {
		return false
	}
	item = strings.TrimSpace(item)
	for strings.HasPrefix(item, "(") {
		_, rest, found := strings.Cut(item, ")")
		if !found {
			return false
		}
		item = strings.TrimSpace(rest)
	}
	if !itemName.MatchString(item) || item == "ничего" || item == "пусто" {
		return false
	}
	var slot *bool
	switch strings.TrimSpace(label[1:]) {
	case "оружие":
		slot = &p.main
	case "второе оружие":
		slot = &p.second
	case "щит":
		slot = &p.shield
	default:
		return true
	}
	if *slot {
		return false
	}
	*slot = true
	return true
}

func (w *weaponState) finishPage() {
	p := w.page
	if !p.open || p.second && p.shield {
		return
	}
	// An unknown kit might have had two blades. Never learn a new, smaller
	// baseline from the surviving dagger while a check is outstanding.
	if p.second || p.shield {
		w.single = false
	}
	if w.check != nil && (!p.main || !(p.second || p.shield || w.single)) {
		return
	}
	w.single = p.main && !p.second && !p.shield
	w.check, w.repeated = nil, false
}
