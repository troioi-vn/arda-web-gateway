package state

import "regexp"

// A projectile announces itself to the whole room: "Острый шип прилетает с
// севера." Creatures arrive in the past tense, so they never match. A hit
// follows on the next line, a miss gets no line at all.
var (
	projectileLine = regexp.MustCompile(`^[\p{L}-]+(?: [\p{L}-]+){0,4} прилета[ею]т (?:с (?:севера|юга|востока|запада|(?:северо|юго)-(?:востока|запада))|сверху|снизу)\.$`)
	anyHit         = regexp.MustCompile(`^(?:удар|своим |своей |острыми |хлестким |укус|выстрел)[^'"«»:]+[.!]+$`)
	aboutUs        = regexp.MustCompile(`(?:^|[^\p{L}])(?:вы|вас|вам)(?:[^\p{L}]|$)`)
)

// aimedLine settles the projectile on the line before. Only a blow that names
// somebody else shows that it was not meant for us.
func (q *Inbox) aimedLine(lower string) {
	if q.projectile == "" {
		return
	}
	if anyHit.MatchString(lower) && !aboutUs.MatchString(lower) {
		q.projectile = ""
	}
	q.flushProjectile()
}

func (q *Inbox) flushProjectile() {
	if line := q.projectile; line != "" {
		q.projectile = ""
		q.recordHazard("ranged_attack", line, "")
	}
}
