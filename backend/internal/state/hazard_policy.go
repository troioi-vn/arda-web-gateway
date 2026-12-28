package state

// HazardSet is copied by value from a request to each queued step. These
// bits never go on the wire. A suspected injury shares the blinded option.
type HazardSet uint16

const (
	WatchBlinded HazardSet = 1 << iota
	WatchDisarmed
	WatchSightRestored
	WatchEffectExpired
	WatchInWater
	WatchSwimming
	WatchXPLoss
	WatchForcedMove
	WatchFleeImpossible
	WatchRangedAttack
	WatchStorageFull
	WatchFled
	WatchLootFull
	WatchItemBroken
)

type overflowGroup uint8

const (
	dropOnOverflow overflowGroup = iota
	keepAlert
	keepWater
	keepSpell // Armour has a legacy field of its own.
)

type roomImpact uint8

const (
	ordinaryLine roomImpact = iota
	ignoreOccupant
	invalidateExits
	invalidateSwimming
)

type hazardPolicy struct {
	watch      HazardSet
	overflow   overflowGroup
	room       roomImpact
	stopUnread bool // Admission, including the caller's preflight watermark.
	wakeUnread bool // Cursorless reads. Old water must not wake an escape wait.
	reportMove bool
}

var hazardPolicies = map[string]hazardPolicy{
	// A new refusal stops dependent steps. Earlier attempts do not block
	// a separate paced request, even when their alerts are still unread.
	"loot_full":       {watch: WatchLootFull, room: ignoreOccupant},
	"blinded":         {watch: WatchBlinded, overflow: keepAlert, room: ignoreOccupant, stopUnread: true, wakeUnread: true},
	"maybe_blinded":   {watch: WatchBlinded, overflow: keepAlert, stopUnread: true, wakeUnread: true},
	"disarmed":        {watch: WatchDisarmed, overflow: keepAlert, room: ignoreOccupant, stopUnread: true, wakeUnread: true},
	"effect_expired":  {watch: WatchEffectExpired, overflow: keepSpell, room: ignoreOccupant, stopUnread: true, wakeUnread: true},
	"in_water":        {watch: WatchInWater, overflow: keepWater, room: ignoreOccupant, stopUnread: true, reportMove: true},
	"swimming":        {watch: WatchSwimming, overflow: keepWater, room: invalidateSwimming, stopUnread: true, reportMove: true},
	"forced_move":     {watch: WatchForcedMove, overflow: keepAlert, room: invalidateExits, reportMove: true},
	"fled":            {watch: WatchFled, overflow: dropOnOverflow, reportMove: true},
	"sight_restored":  {watch: WatchSightRestored, overflow: keepAlert, room: ignoreOccupant},
	"xp_loss":         {watch: WatchXPLoss, overflow: keepAlert},
	"storage_full":    {watch: WatchStorageFull, overflow: keepAlert, room: ignoreOccupant},
	"flee_impossible": {watch: WatchFleeImpossible, overflow: keepAlert, room: ignoreOccupant},
	"item_broken":     {watch: WatchItemBroken, overflow: keepAlert, wakeUnread: true},
	"ranged_attack":   {watch: WatchRangedAttack, overflow: keepAlert, room: ignoreOccupant},
}

func (s HazardSet) Watches(h Hazard) bool { return s&hazardPolicies[h.Kind].watch != 0 }
func (h Hazard) WakesUnread() bool        { return hazardPolicies[h.Kind].wakeUnread }
func (h Hazard) ReportsMove() bool        { return hazardPolicies[h.Kind].reportMove }
func (h Hazard) IsWater() bool            { return hazardPolicies[h.Kind].overflow == keepWater }

// BlocksSince runs under the writer lock, independently of ack and eviction.
func (q *Inbox) BlocksSince(after int64, set HazardSet) bool {
	for _, h := range q.hazards {
		if h.Cursor > after && set.Watches(h) {
			return true
		}
	}
	return false
}
