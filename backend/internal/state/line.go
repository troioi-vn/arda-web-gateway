package state

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
)

// Classified once, then shared between the live inbox, reply evidence and
// the state reducer. No observation, on its own, sends or acknowledges anything.
type lineFacts struct {
	text, lower                   string
	kind                          EventKind
	started, expired              string
	hazard, zone, trail, position string
	speech, weakness              bool
	item                          string // See items.go.
	mount                         mountFact
}

func coreFacts(line string) lineFacts {
	lower := strings.ToLower(line)
	mount, _ := mountEvidence(lower)
	return lineFacts{mount: mount, text: line, lower: lower, kind: lineKind(lower), hazard: hazardKind(lower),
		trail: trailReply(lower), position: linePosition(lower),
		weakness: appliedWeakness(lower), item: itemLine(lower),
		speech: tellPrefix.MatchString(lower) || socialLine.MatchString(lower) || chatLine.MatchString(line)}
}

func classifyLine(line string, rules *catalog.Set) lineFacts {
	f := coreFacts(line)
	// Keep built-in protections authoritative even for an unusual variant
	// of punctuation or casing that was not in the file.
	if r := rules.Lookup(f.lower); r.Kind != "" && reserved(f) == "" {
		switch r.Kind {
		case catalog.Zone:
			f.zone = r.Name
		case catalog.Start:
			f.started = r.Name
		case catalog.End, catalog.Notice:
			f.hazard, f.expired = "effect_expired", r.Name
		}
	}
	return f
}

func linePosition(lower string) string {
	var position string
	for _, known := range positionLines {
		if strings.HasPrefix(lower, known.prefix) {
			position = known.position
		}
	}
	if m := scorePosition.FindStringSubmatch(lower); m != nil {
		position = scorePositions[m[1]]
	}
	if _, posture := mountEvidence(lower); posture != "" {
		position = posture
	}
	return position
}

func (p *Parser) scanLine(raw styled, delta *Delta) {
	f := classifyLine(strings.TrimSpace(raw.text), p.rules)
	line, lower := f.text, f.lower
	allowTarget := !p.skipAlert
	public := p.inbox != nil && allowTarget
	if public {
		p.inbox.observeLine(f, p.room)
	}
	p.block.help.line(f, p.skipAlert)
	scanView := p.block.scan.view(lower, p.skipAlert)
	p.block.kit.line(lower, p.block.newlines == 0 && !p.skipAlert)
	p.block.auction.line(lower, p.skipAlert)
	p.skipAlert = false
	opening := p.block.window.phase == noWindow
	p.viewLine = p.block.window.line(lower)
	afterBlank := p.afterBlank
	p.afterBlank = line == ""
	if line == "" {
		p.block.gap = p.block.gap || p.block.seenLine
		if p.room != nil && p.room.Partial {
			p.room.ended = true
		}
		return
	}
	// A cast can start a timer. That line alone cannot prove travel.
	b := &p.block
	// Only one public system line can supply either short recall answer.
	// A recall out of a fight charges experience on the line before.
	b.blindOnly = (!b.seenLine || b.chargedOnly && !afterBlank) && !b.weakened && b.newlines == 0 && lower == "ваши глаза ничего не видят!"
	b.chargedOnly = !b.seenLine && !b.weakened && b.newlines == 0 && recallCharge.MatchString(lower)
	if strings.EqualFold(b.recallFailure, AlreadyHere) {
		b.confirmation = Conflicting
	}
	b.catalogOnly = (!b.seenLine || b.catalogOnly) && (f.zone != "" || f.started != "" || f.expired != "")
	if f.weakness {
		// Incoming magic cannot be a room occupant, a help page or an
		// answer. Keep parsing any real reply that follows in this block.
		p.block.weakened = true
		p.block.mixedFall = true
		p.block.help.dirty = true
		return
	}
	p.block.prelude(line, lower)
	p.observeSearch(lower)
	if untargetedLine.MatchString(lower) {
		p.block.untargeted = line
	}
	if p.block.observeReply(f) || f.speech {
		return
	}
	if f.item != "" {
		if public && p.block.window.phase != windowText {
			p.inbox.noteItem(line, f.item, p.roomTitle)
		}
		return // Neither an occupant nor a room title.
	}
	if opening && p.viewLine {
		p.roomTitle, p.publicTitle = "", false // The line above the view titles nothing.
		return
	}
	switch {
	case f.mount != noMountFact && allowTarget:
		p.mount = mount{f.mount, p.now()}
	case f.hazard == "fled", f.hazard == "forced_move", f.hazard == "swimming", f.hazard == "in_water",
		f.position != "" && f.position != PositionStanding:
		p.mount.forget()
	}
	if kind := f.kind; kind != "" {
		p.block.refusedMove = p.block.refusedMove || kind == MoveBlocked || kind == TooTired || kind == NotStanding || kind == SeatedRefusal
		delta.Events = append(delta.Events, Event{Kind: kind, Line: line})
		if kind == Dead {
			// The character wakes elsewhere, in a position the text doesn't give.
			p.position, p.mount, p.stun, p.room, p.death = "", mount{}, stun{}, nil, deathEvidence{}
			p.leaveWindow()
			if public {
				p.inbox.ResetRooms()
				p.inbox.vision = ""
				p.inbox.ForgetSpells()
				p.inbox.combat, p.inbox.health = combat{}, health{}
			}
		}
		if kind == TargetGone && p.room != nil && (p.block.attackTarget != "" || p.room.hasQuestTarget()) {
			p.room.invalidate("target_gone")
		}
		if p.stun.observe(kind, allowTarget, p.now()) {
			return // Neither an occupant nor a room title.
		}
		if kind == NoFight {
			// A delayed skill reply can precede the next plain room title.
			return
		}
	}
	if f.started != "" || weatherLines[lower] || f.trail != "" || scanView {
		return // Neither an occupant nor somebody leaving, nor a room title.
	}
	switch hazardPolicies[f.hazard].room {
	case ignoreOccupant:
		return // A warning between exits and the prompt is not an occupant.
	case invalidateExits:
		// We fell somewhere without a title or exits. The old exits are gone,
		// and so is the old location. Only the next description restores them.
		p.leaveWindow()
		p.roomTitle, p.publicTitle = "", false
		delta.Location, delta.clearLocation = "", true
		if p.room != nil {
			p.room.invalidate(forcedMove)
			p.room.Exits, p.room.Windows, p.room.Contents = []Exit{}, nil, []RoomLine{}
		}
		return
	case invalidateSwimming:
		p.leaveWindow()
		p.roomTitle, p.publicTitle = "", false
		if p.room != nil {
			p.room.invalidate("swimming")
		}
		return
	}
	if p.scanDeath(line) {
		return
	}

	if f.position != "" {
		p.position = f.position
	}
	p.block.observeConfirmation(f)
	p.applyRoom(f, raw, delta, public, allowTarget, afterBlank)
}

func (p *Parser) observeSearch(lower string) {
	b := &p.block
	if action := searchStarts[lower]; action != "" {
		p.searching, b.searchBegan = action, true
	} else if result := searchResult(p.searching, lower); result != "" {
		// An interruption opens the answer to the command that caused it.
		p.searching, b.searchEnded = "", !b.searchBegan && result != "interrupted"
		if p.room != nil && strings.HasPrefix(lower, "вы прокопали ") {
			p.room.invalidate("passage_dug") // The listed exits predate it.
		}
	}
}

const quotedName = `'[А-ЯЁа-яё](?:[А-ЯЁа-яё -]*[А-ЯЁа-яё])?'|"[А-ЯЁа-яё](?:[А-ЯЁа-яё -]*[А-ЯЁа-яё])?"`

// The unqualified где reply can start on a new line. Keep only a
// zone name, never player names, room names or the list itself.
var (
	zoneHeading = regexp.MustCompile(`^В зоне ([А-ЯЁ][А-ЯЁа-яё -]{0,79})(?: \(([A-Za-z][A-Za-z '-]{0,79})\))? сейчас находятся:$`)
	// The translation is bounded above. An apostrophe must join letters.
	badZoneQuote = regexp.MustCompile(`[^A-Za-z]'|'(?:[^A-Za-z]|$)`)
	// A room title can end in "!" or hold a quoted name. Quotes must pair up
	// around letters, so a stray one still spoils the row.
	zoneEntry = regexp.MustCompile(`^([А-ЯЁ][а-яё-]{1,35} +)((?:[А-ЯЁ]|` + quotedName + `)(?:[А-ЯЁа-яё .,()-]|` + quotedName + `)*!?)$`)
)

// The rooms of an order print a heading without a zone name. Only headings seen
// in play count, whole. Their names are our own labels, absent from the game's
// list of zones, and they say nothing about a neighbouring room.
var orderRooms = map[string]string{
	"В комнатах ордена Семилистника сейчас находятся:": "Комнаты ордена Семилистника",
}

// zoneName reads the heading of a bare где list, or returns nothing.
func zoneName(line string) string {
	if name := orderRooms[line]; name != "" {
		return name
	}
	m := zoneHeading.FindStringSubmatch(line)
	if m == nil || badZoneQuote.MatchString(m[2]) {
		return ""
	}
	return strings.Clone(m[1]) // A substring would retain the whole roster.
}

// A label such as [Головорез] starts at the sixteenth character of the name field.
var zoneLabel = regexp.MustCompile(`^([А-ЯЁ][а-яё-]{1,13} +)(\[[А-ЯЁа-яё]+(?:[ -][А-ЯЁа-яё]+)*\]) `)

func isZoneEntry(line string) bool {
	if m := zoneLabel.FindStringSubmatch(line); m != nil && utf8.RuneCountInString(m[1]) == 15 {
		// The label takes its own width, so blanks keep the field intact.
		line = m[1] + strings.Repeat(" ", utf8.RuneCountInString(m[2])) + line[len(m[1])+len(m[2]):]
	}
	// The server pads the name to 37 characters before CP1251 decoding.
	m := zoneEntry.FindStringSubmatch(line)
	return m != nil && utf8.RuneCountInString(m[1]) == 37 && utf8.RuneCountInString(m[2]) <= 100
}

// observeReply returns true for lines consumed by a multi-line reply.
func (b *blockStart) observeReply(f lineFacts) bool {
	line, lower := f.text, f.lower
	b.thornsOnly = (!b.seenLine || b.thornsOnly) && lower == "вы никак не можете освободиться от цепких веток..."
	if climbPractice.MatchString(lower) {
		b.practised = true
	} else if climbFall.MatchString(lower) {
		b.mixedFall = b.mixedFall || b.fell != ""
		b.fell = line
	} else if b.fell == "" || lower != "блин, как больно!" {
		// Other lines may describe another source of damage. Keep the
		// movement reply even when its HP context is ambiguous.
		b.mixedFall = true
	}
	if b.helpLine(lower) {
		b.seenLine = true
		return true
	}
	if !b.seenLine {
		if name := zoneName(line); name != "" {
			b.seenLine, b.zoneHeader = true, name
			return true
		}
	}
	if b.zoneHeader != "" && isZoneEntry(line) {
		if b.confirmation != ZoneList {
			b.confirm(ZoneList)
		}
		return true
	}
	if b.zoneHeader != "" {
		b.confirmation = Conflicting // A partial list cannot borrow a later row.
	}
	// These short replies must stand alone. A quoted or conflicting
	// second line cannot vouch for a pending spell or effects request.
	// A spell running out is on a timer of its own and answers nobody. Its
	// complete catalog line can share the pulse with a failure, right after it.
	if b.noEffects || b.spellFailure != "" && f.expired == "" {
		b.confirmation = Conflicting
	}
	b.observeStyle(lower)
	b.observeMeal(lower)
	if !b.seenLine {
		b.dark = b.dark || b.newlines == 0 && !b.weakened && isDark(lower)
		b.seenLine, b.trail = true, f.trail
		switch lower {
		case AlreadyHere:
			if !b.weakened {
				b.recallFailure = line
				return true
			}
		case "вы несете с собой:", "вы несёте с собой:":
			b.carried = b.newlines == 0
		case effectsHeading:
			b.effects = true
		case noEffectsLine:
			b.effects, b.noEffects = true, true
		case "на середине фразы волшебная сила покинула вас.", "вы не смогли сконцентрироваться.",
			"что-то отвлекло вас, и заклинание не удалось.",
			"что-то отвлекло вас и заклинание не удалось.", // Older logs.
			"камешек закатился в вашу обувь и помешал сосредоточиться.",
			"вы закашлялись на середине фразы, заклинание сорвано...",
			// Dizziness and the heat of battle refuse the spell alone. Neither
			// is a stun, and other commands still work.
			"голова кружится, вы не можете вспомнить нужных слов.",
			"в этой безумной битве вы не смогли вспомнить нужных слов.",
			NoMagic,
			// The game can end this line at ды. Wait for both the newline
			// and the prompt before assigning it, never match a prefix.
			"у вас кончился воздух в легких, и вы с шумом перевели ды",
			"у вас кончился воздух в легких, и вы с шумом перевели дыхание",
			"у вас кончился воздух в легких, и вы с шумом перевели дыхание.",
			"у вас кончился воздух в легких, и вы с шумом перевели дыхание. попробуйте еще раз.",
			"у вас кончился в легких воздух, и вы с шумом перевели дыхание. попробуйте еще раз.": // Older logs.
			if b.newlines == 0 {
				b.spellFailure = line
			}
		case helplessAnswer:
			b.helpless = b.newlines == 0 && !b.weakened
		case senseless:
			b.senseless = b.newlines == 0 && !b.weakened
		case "не удалось.":
			b.refused = b.newlines == 0
		default:
			b.lashHit = b.newlines == 0 && ownLash(lower)
			b.kick = b.newlines == 0 && ownKick.MatchString(lower)
			if b.newlines == 0 && questRefusal.MatchString(lower) {
				b.confirm(QuestRefused)
			}
		}
	}

	return false
}

func (b *blockStart) observeConfirmation(f lineFacts) {
	line, lower := f.text, f.lower
	if scoreLine.MatchString(lower) {
		b.score = true
	}
	switch lower {
	case "тяжело вздохнув, вы встаете.", "тяжело вздохнув, вы встаёте.":
		b.stood = true
	case "вы отказались от задания!":
		b.confirm(QuestCancelled)
	case "успешно сохранен.", "успешно сохранён.":
		b.confirm(Saved)
	case "ничего не произошло. видимо, в этом странном месте подобная магия не действует.":
		if b.confirmation != NoConfirmation {
			b.confirmation = Conflicting
		}
		b.recallFailure = line
	}
}
