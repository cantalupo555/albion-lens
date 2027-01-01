package handlers

import (
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// PointsInfamy is the infamy of the Corrupted Dungeons. Unlike the others, it falls when
// the player is defeated, so what was gained on a day can be less than nothing.
const PointsInfamy PointKind = "infamy"

// corruptedInfamy is its number among the kinds of infamy. What the others are for is not
// known yet.
const corruptedInfamy = 1

// recordInfamy keeps the total, which the game sends whole and not in ten-thousandths. The
// change since the last one counts for the day on which it is found. Without one, gained
// is what is known of it.
func (f *fameHistory) recordInfamy(name string, total, gained int64, now time.Time) {
	total *= 10000
	f.updatePoints(name, PointsInfamy, now, func(p *PointsHistory, today *PointsDay) {
		if p.Total != nil {
			gained = total - *p.Total
		}
		today.Gained += gained
		today.Total, p.Total = &total, &total
	})
}

// recordJoinInfamy keeps the total that comes when a map loads, which also tells what was
// lost in a way that the game did not announce. The caller holds fameMu.
func (h *AlbionHandler) recordJoinInfamy(name string, params photon.Params, now time.Time) {
	v, _ := params.GetAny(36)
	totals, _ := v.(map[any]any)
	for kind, total := range totals {
		if toInt64(kind) == corruptedInfamy && total != nil {
			h.fameHistory.recordInfamy(name, toInt64(total), 0, now)
		}
	}
}

// handleUpdateInfamy keeps a change of the infamy: [1] is its kind, [2] the new total and
// [3] the change.
func (h *AlbionHandler) handleUpdateInfamy(params photon.Params) {
	total := reported(params, 2)
	if number(params, 1) != corruptedInfamy || total == nil {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	if h.localObject != 0 && number(params, 0) != h.localObject {
		return
	}
	changed := number(params, 3) * 10000
	h.fameHistory.recordInfamy(h.GetLocalPlayer(), *total, changed, h.nowFunc())
	h.changeRunPoints(PointsInfamy, changed)
}
