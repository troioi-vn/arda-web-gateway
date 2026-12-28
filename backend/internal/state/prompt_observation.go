package state

// promptFacts describe a completed block before any observer mutates it.
// A compact prompt has resources but cannot establish that combat ended.
type promptFacts struct {
	line                             string
	resources                        *PromptTuple
	fight                            *Fight
	localized, roomShown, brokenView bool
	isolatedFall                     bool
}

func (p *Parser) endBlock(prompt string, delta *Delta) {
	partial := p.room != nil && p.room.Partial
	facts := promptFacts{line: prompt, resources: delta.Prompt, fight: parseFight(prompt), localized: prompt[0] == '<',
		roomShown: partial && p.room.Title != "", brokenView: p.death.name != "" || partial}
	if p.inbox != nil && !p.skipAlert {
		facts.isolatedFall = p.block.fell != "" && !p.block.mixedFall && !facts.brokenView && !p.inbox.Unsupported
		p.inbox.finishNavigation(p.block, p.room)
		p.inbox.closeItems(&p.block, facts)
		p.inbox.observePrompt(facts)
	}
	if p.room != nil {
		p.room.closeDescription(facts, p.fight, p.death, p.block.attackTarget, p.now())
	}
	event := p.block.promptEvent(facts)
	if p.block.described && p.block.whose != ownPlace && !facts.roomShown {
		// Another description may still have followed as our own.
		doubtful := p.block.whose == doubtfulPlace
		event.remote(doubtful)
		p.remotes = append(p.remotes, RemotePrompt{FromEnd: prompted(delta.Events), Doubtful: doubtful})
	}
	delta.Events = append(delta.Events, event)
	if !p.skipAlert {
		p.settleAsks()
	}
	p.finishView(facts.roomShown)
	if after := facts.positionAfter(p.position); after != p.position {
		if after == PositionFighting || after == PositionUnconscious {
			p.mount.forget() // Being thrown can go unreported.
		}
		p.position = after
	}
	if facts.resources.HPCurrent <= 0 {
		p.stun = stun{} // Unconscious is another state, with its own signs.
	}
	p.fight, p.death = facts.fight, deathEvidence{}
	p.roomTitle, p.publicTitle = "", false
	p.skipAlert, p.block = false, blockStart{}
	if facts.roomShown || facts.fight != nil {
		p.searching = ""
	}
}

func prompted(events []Event) (n int) {
	for _, e := range events {
		if e.Kind == Prompted {
			n++
		}
	}
	return n
}

// Only the live public stream has an inbox. Transcript replay cannot create
// event IDs or advance estimates.
func (q *Inbox) observePrompt(facts promptFacts) {
	prompt := facts.line
	q.Unsupported = false
	q.LastKnown = q.OutputCursor
	q.Resources = facts.resources
	q.Details = promptDetails(prompt)
	q.HasPrompt = true
	q.Prompts++
	q.flushProjectile()
	q.finishRoom()
	q.noteHour(prompt)
	fight := facts.fight
	// A kill or a new room can also change who we are facing.
	q.noteHealth(facts)
	q.noteTarget(facts)
	q.finishVision(fight, facts.brokenView)
	q.finishEffects(fight)
	q.weapons.finishPage()
	q.finishCombat(fight, facts.localized, facts.roomShown)
	q.EndBlock()
	q.rememberOpponent(fight)
}

func (facts promptFacts) positionAfter(position string) string {
	switch {
	case facts.resources.HPCurrent <= 0:
		position = PositionUnconscious
	case facts.fight != nil:
		position = PositionFighting
	case position == PositionFighting && facts.line[0] == '>':
		position = ""
	case position == PositionFighting:
		position = PositionStanding
	case position == PositionUnconscious:
		position = "" // Awake again, but the text doesn't say how.
	}
	return position
}

// Work on a value copy so validation cannot change other observers' facts.
func (block blockStart) promptEvent(facts promptFacts) Event {
	roomShown := facts.roomShown
	if block.helpPage != NoConfirmation && block.confirmation != block.helpPage {
		// An unfinished page cannot fall back to a generic direct reply.
		block.confirmation = Conflicting
	}
	var page *HelpPage
	if block.confirmation != Conflicting {
		page = block.page()
	}

	style := block.styleAnswer(roomShown)
	climb, inconclusive := block.climbReply(roomShown)
	// искать was answered when it began. Its result is nobody's answer.
	inconclusive = inconclusive || block.searchEnded && block.confirmation == NoConfirmation && !roomShown
	return Event{Kind: Prompted, Line: facts.line, Prompt: *facts.resources, Fight: facts.fight,
		CatalogOnly: block.catalogOnly, Stood: block.stood, ZoneUnread: block.zoneHeader != "" && block.confirmation != ZoneList, RoomShown: roomShown, Effects: block.effects, NoEffects: block.noEffects, SpellFailure: block.spellFailure, LashHit: block.lashHit,
		Kick: block.kick, Style: style.style, StyleFailed: style.failed, Glued: block.glued && block.confirmation == NoConfirmation, Corpse: block.corpse,
		Refused: block.refused, Page: page, Climb: climb, Fall: block.fell, SearchBegan: block.searchBegan, Senseless: block.senseless, Untargeted: block.untargeted, Trail: block.trail, NoLots: block.auction.empty, Ate: block.ate, Kit: block.kit.complete(),
		Verdict: block.verdict, Reply: climb || block.reply(roomShown) && !inconclusive, Empty: !block.text,
		Confirmation: block.confirmation, RecallFailure: block.recallFailure, BlindOnly: block.blindOnly, Helpless: block.helpless, Dark: block.dark && !roomShown,
		Window: block.window.phase != noWindow}
}
