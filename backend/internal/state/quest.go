package state

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Маслютик gives the target, room and area on separate lines, sometimes
// across reads. The deadline completes the offer. Publish it once so an ack
// can never cover details added later to an already visible event.
type questOffer struct {
	other bool
	parts []string
}

var (
	otherRequest = systemLine(`[\p{L}-]+ попросил[ао]? у маслютика дать (?:ему|ей) задание`)
	questTarget  = systemLine(`ищите .+ в месте под названием .+`, `кто-то украл у меня .+`)
	questPlace   = systemLine(`(?:это|эту вещь) где-то в районе .+`, `в месте под названием .+`,
		`с помощью магии мне удалось определить что воры (?:спрятали|закопали)`)
	questDeadline = systemLine(`у вас есть \d+ минут[аы]? на выполнение задания, потом будет поздно`)
)

func (q *Inbox) questLine(line, lower string) bool {
	// Other players can ask for a quest in the same tavern.
	if otherRequest.MatchString(lower) || lower == "вы попросили у маслютика дать вам задание." {
		q.finishOffer()
		q.offer.other = !strings.HasPrefix(lower, "вы ")
		return true
	}
	speech, ok := strings.CutPrefix(lower, "маслютик говорит '")
	if !ok || !strings.HasSuffix(speech, "'") {
		return false
	}
	speech = strings.TrimSpace(strings.TrimSuffix(speech, "'"))
	switch {
	case questDeadline.MatchString(speech):
		if !q.offer.other {
			q.offer.parts = append(q.offer.parts, line)
		}
		q.finishOffer()
		return true
	case questTarget.MatchString(speech):
		if len(q.offer.parts) != 0 {
			q.finishOffer()
		}
	case questPlace.MatchString(speech):
		// Item quests name the area first and the room last.
	default:
		return false
	}
	if !q.offer.other && len(q.offer.parts) < 4 {
		q.offer.parts = append(q.offer.parts, alertText(line))
	}
	return true
}

func (q *Inbox) finishOffer() {
	if len(q.offer.parts) != 0 {
		q.add("quest", strings.Join(q.offer.parts, " | "), "", "")
	}
	q.offer = questOffer{}
}

// Only a marker among the leading status tags of a room occupant counts.
// The same words in a quest offer, a lookup or a quoted line are not evidence.
var occupantTags = regexp.MustCompile(`^(?:(?:\[ЦЕЛЬ\]|\((?i:в пол[её]те|пьян[ао]?|прячется|невидим|прозрачно|плавает|в гневе|(?:розовая|красная|серая|белая) аура)\))\s*)+`)

// Action reports can interrupt the description before its closing prompt.
var targetAction = regexp.MustCompile(`(?:^| )(?:атакует|атаковал[аои]?|ударил[аои]?|бь[её]т|пнул[аои]?|убива[ею]т|произносит|говорит|кричит|шепчет|спрашивает|отвечает) `)

// questRefusal answers «задание отменить» when this character gave no quest.
var questRefusal = regexp.MustCompile(`^[\p{L}-]+(?: [\p{L}-]+){0,5} говорит 'не помню ни о каких заданиях\. может, вы ошиблись адресом\?'$`)

var questReplaced = systemLine(
	`вы отказались от задания`, `вы сообщили маслютику о выполненном задании`,
	`вы (?:почти )?выполнили задание`, `ваше задание (?:почти )?(?:выполнено|изменилось|отменено|провалено)`,
	`вы не успели выполнить задание в срок`, `вы получили (?:новое )?задание`,
)

func markedOccupant(text string) bool {
	tags := occupantTags.FindString(text)
	if !strings.Contains(tags, "[ЦЕЛЬ]") {
		return false
	}
	body := text[len(tags):]
	first, _ := utf8.DecodeRuneInString(body)
	lower := strings.ToLower(body)
	return unicode.IsUpper(first) && !strings.HasPrefix(body, "Вы ") &&
		!targetAction.MatchString(lower) && !tellPrefix.MatchString(lower) && !socialLine.MatchString(lower) && !remainsLine.MatchString(body) &&
		!deathLine.MatchString(body) && !haloLine.MatchString(body) && lineKind(lower) == "" &&
		!questTarget.MatchString(lower) && !questPlace.MatchString(lower) && !questDeadline.MatchString(lower)
}

func (r *Room) hasQuestTarget() bool {
	return !r.Stale && slices.ContainsFunc(r.Contents, func(row RoomLine) bool { return row.QuestTarget })
}

// ClearQuestTargets hides structured hints on an unreliable snapshot while
// retaining the original room lines for inspection.
func (r *Room) ClearQuestTargets() {
	if r != nil {
		for i := range r.Contents {
			r.Contents[i].QuestTarget = false
		}
	}
}
