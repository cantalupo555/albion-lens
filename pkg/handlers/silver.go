package handlers

import (
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// Where silver came from, as the frontends show it after "from".
const (
	silverFromBag    = "a silver bag"
	silverFromGround = "the ground"
)

// silverWait is how long silver may wait for its source. Both events come from
// the game at the same moment.
const silverWait = 100 * time.Millisecond

// waitingSilver is silver already counted, whose event waits for the source.
type waitingSilver struct {
	data  *SilverEventData
	taker int64 // object ID of who took it
	at    time.Time
	run   *DungeonRun // that counted it, if any
}

// From is the end of a sentence about the silver, empty without a source.
func (d *SilverEventData) From() string {
	if d.LootedFrom == "" {
		return ""
	}
	return " from " + d.LootedFrom
}

// notifySilver reports silver to the frontends. The game leaves its source out
// and tells it in the TakeSilver event that follows, so the report waits for it. run is
// the one that countSilver returned.
func (h *AlbionHandler) notifySilver(data *SilverEventData, taker int64, run *DungeonRun) {
	var next *waitingSilver
	if data.LootedFrom == "" && taker != 0 {
		next = &waitingSilver{data: data, taker: taker, at: h.nowFunc(), run: run}
	}
	h.silverMu.Lock() // until all is reported, or another device could go first
	defer h.silverMu.Unlock()
	before := h.silver
	h.silver = next
	if before != nil { // it came first, and its source did not
		h.notifyEvent("silver", "", before.data)
	}
	if next == nil {
		h.notifyEvent("silver", "", data)
	}
}

// ReportLateSilver reports silver that waited too long for its source. Without
// it, the last silver before the game goes quiet would never be reported.
func (h *AlbionHandler) ReportLateSilver() {
	h.handleSilverSource(events.EventUnused, nil)
}

// handleSilverSource gives the waiting silver its source: [0] is who took it
// and [2] the object it came from. A bag is used by the player, so both are the
// same. Silver whose source does not come is reported without one.
func (h *AlbionHandler) handleSilverSource(code events.EventCode, params photon.Params) {
	h.silverMu.Lock() // until it is reported, as in notifySilver
	defer h.silverMu.Unlock()
	waiting := h.silver
	if waiting == nil {
		return
	}
	taker, source := int64(0), int64(0)
	if code == events.EventTakeSilver {
		taker, source = number(params, 0), number(params, 2)
	}
	found := taker == waiting.taker
	if !found && h.nowFunc().Sub(waiting.at) < silverWait {
		return
	}
	h.silver = nil
	switch {
	case !found || source == 0:
	case source == taker:
		waiting.data.LootedFrom = silverFromBag
		h.leaveBagOut(waiting.run, waiting.data.Amount)
	default:
		waiting.data.LootedFrom = silverFromGround
	}
	h.notifyEvent("silver", "", waiting.data)
}

// countSilver counts what the player took, and returns the run that it counts in, if any.
// Both go under the lock that a run begins and ends with, so no other run has the silver.
func (h *AlbionHandler) countSilver(amount int64, now time.Time) *DungeonRun {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	h.stats.addSilver(amount, now)
	return h.activeRun
}

// leaveBagOut takes the silver of an opened bag out of the run that counted it, which may
// have ended since. A bag found there is already in the value of its loot, and another one
// is not a gain of the run.
func (h *AlbionHandler) leaveBagOut(run *DungeonRun, amount int64) {
	if run == nil {
		return
	}
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	run.snapSilver += amount // what an active run gained is told from here
	if run != h.activeRun {
		run.Silver -= amount
	}
}
