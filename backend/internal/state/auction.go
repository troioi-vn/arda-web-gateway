package state

// noLotsLine answers a bare аукцион when nothing is for sale. The game puts a
// line break in front, as it does before unsolicited news.
const noLotsLine = "пока никто ничего не выставлял на аукцион."

type auctionBlock struct{ seen, empty bool }

// line keeps the answer only while it is the whole block. A list, news of a bid
// or anything else beside it is left alone.
func (a *auctionBlock) line(lower string, hidden bool) {
	if lower == "" {
		return
	}
	a.empty = !a.seen && !hidden && lower == noLotsLine
	a.seen = true
}
