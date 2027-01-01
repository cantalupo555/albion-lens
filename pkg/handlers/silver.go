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
	// reported silver only waits to be taken out of its run, if it came from a bag.
	reported bool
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
	h.silverMu.Lock() // until it is reported, or another device could go first
	defer h.silverMu.Unlock()
	for i := range h.silver { // what came first is reported first, also without its source
		h.reportSilver(&h.silver[i])
	}
	if data.LootedFrom == "" && taker != 0 {
		h.silver = append(h.silver, waitingSilver{data: data, taker: taker, at: h.nowFunc(), run: run})
		return
	}
	h.notifyEvent("silver", "", data)
}

// reportSilver reports waiting silver once. The caller holds silverMu.
func (h *AlbionHandler) reportSilver(waiting *waitingSilver) {
	if !waiting.reported {
		waiting.reported = true
		h.notifyEvent("silver", "", waiting.data)
	}
}

// ReportLateSilver reports silver that waited too long for its source. Without
// it, the last silver before the game goes quiet would never be reported.
func (h *AlbionHandler) ReportLateSilver() {
	h.handleSilverSource(events.EventUnused, nil)
}

// handleSilverSource gives the waiting silver its source: [0] is who took it, [2] the
// object it came from, [3] the amount, and [4] and [5] the taxes on it. A bag is used by
// the player, so the first two are the same. Silver whose source does not come is reported
// without one.
func (h *AlbionHandler) handleSilverSource(code events.EventCode, params photon.Params) {
	h.silverMu.Lock() // until it is reported, as in notifySilver
	defer h.silverMu.Unlock()
	if len(h.silver) == 0 {
		return
	}
	found := -1
	if code == events.EventTakeSilver {
		found = h.findSilver(number(params, 0), (number(params, 3)-number(params, 4)-number(params, 5))/10000)
	}
	now, left := h.nowFunc(), h.silver[:0]
	for i, waiting := range h.silver {
		if i != found && now.Sub(waiting.at) < silverWait {
			left = append(left, waiting)
			continue
		}
		if i == found {
			from := ""
			switch source := number(params, 2); source {
			case 0:
			case waiting.taker:
				from = silverFromBag
				h.leaveBagOut(waiting.run, waiting.data.Amount)
			default:
				from = silverFromGround
			}
			if !waiting.reported { // or the frontends may be reading it
				waiting.data.LootedFrom = from
			}
		}
		h.reportSilver(&waiting)
	}
	clear(h.silver[len(left):])
	h.silver = left
}

// findSilver returns which waiting silver of taker has the amount, or its only one when none
// has. Of two with the same amount, it is the one not reported yet, which can still tell its
// source. It is -1 when there is none or it would be a guess. The caller holds silverMu.
func (h *AlbionHandler) findSilver(taker, amount int64) int {
	same, only, count := -1, -1, 0
	for i, waiting := range h.silver {
		if waiting.taker != taker {
			continue
		}
		if waiting.data.Amount == amount {
			if !waiting.reported {
				return i
			}
			if same < 0 {
				same = i
			}
		}
		only = i
		count++
	}
	if same < 0 && count == 1 {
		return only
	}
	return same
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
