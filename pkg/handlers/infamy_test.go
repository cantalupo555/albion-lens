package handlers

import (
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The gains are those of a recording. No loss was recorded, so both ways in which one
// could come are tried: with the next map, and as a change below zero.
func TestInfamy(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	sendFame(h, 1000, 0) // a character without fame has no history
	join := func(cluster string, infamy any) {
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: cluster,
			36: map[any]any{byte(1): infamy, byte(2): int16(857), byte(3): int16(2175)}})
	}
	change := func(object, kind any, total, change int32) {
		sendEvent(h, events.EventUpdateInfamy, photon.MapParams{0: object, 1: kind, 2: total, 3: change})
	}
	check := func(when string, total, gained, run int64) {
		t.Helper()
		p := h.FameHistory()["Hero"].Points[PointsInfamy]
		day := p.Days[now.Format("2006-01-02")]
		if p.Total == nil || day.Total == nil || *p.Total != total*10000 || *day.Total != total*10000 || day.Gained != gained*10000 {
			t.Errorf("%s: history = %+v, want the total %d and %d gained", when, p, total, gained)
		}
		runs := h.GetDungeonRuns()
		if got := runs[len(runs)-1].Points[PointsInfamy]; got != run*10000 {
			t.Errorf("%s: %d in the run, want %d", when, got/10000, run)
		}
	}
	join("@CORRUPTEDDUNGEON@a", 27563)
	check("entry", 27563, 0, 0)
	change(gatherer, byte(1), 27566, 3)
	change(gatherer, byte(1), 27569, 3)
	check("two enemies", 27569, 6, 6)
	change(gatherer, byte(2), 900, 43)
	change(int32(77), byte(1), 500, 5)
	check("another kind and another player", 27569, 6, 6)
	sendEvent(h, events.EventUpdateInfamy, photon.MapParams{0: gatherer, 1: byte(1)})
	sendEvent(h, events.EventUpdateInfamy, photon.MapParams{})
	check("without a total", 27569, 6, 6)
	change(gatherer, byte(1), 27469, -100)
	check("a loss", 27469, -94, -94)
	join("4000", 27400)
	check("a loss found on the next map", 27400, -163, -94)
	change(gatherer, byte(1), 27403, 3)
	check("outside", 27403, -160, -94)
	join("4000", nil)
	check("a map without the total", 27403, -160, -94)
	h.localObject = 0 // as in the middle of a map change
	change(int32(78), byte(1), 27406, 3)
	check("before the object is known", 27406, -157, -94)
}

func TestInfamyBeforeTheFirstMap(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	sendFame(h, 1000, 0)
	sendEvent(h, events.EventUpdateInfamy, photon.MapParams{0: gatherer, 1: byte(1), 2: int32(27566), 3: int32(3)})
	p := h.FameHistory()["Hero"].Points[PointsInfamy]
	if got := p.Days[now.Format("2006-01-02")].Gained; got != 30000 || p.Total == nil || *p.Total != 275660000 {
		t.Errorf("history = %+v", p)
	}
}
