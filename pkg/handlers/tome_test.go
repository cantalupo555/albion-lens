package handlers

import (
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The messages are those of a recording of a tome that gives 1,000 fame.
func TestTomeFame(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	var shown []*FameEventData
	h.SetEventCallback(func(_, _ string, data interface{}) {
		if d, ok := data.(*FameEventData); ok {
			shown = append(shown, d)
		}
	})
	fame := func(params photon.MapParams) {
		now = now.Add(time.Second)
		sendEvent(h, events.EventUpdateFame, params)
	}
	tome := func(total int64) {
		fame(photon.MapParams{0: int32(1391150), 1: total, 2: int32(10000000), 7: int32(504)})
	}
	const total = 14285830200608
	fame(photon.MapParams{0: int32(1391150), 1: int64(total - 23573088)})
	fame(photon.MapParams{0: int32(1391150), 1: int64(total), 2: int64(23573088), 3: int64(15660000)})
	h.fameHistory.mu.Lock()
	before := h.fameHistory.characters["Hero"].Days[now.Format("2006-01-02")]
	h.fameHistory.mu.Unlock()
	enterFrom(h, "@RANDOMDUNGEON@a", "4000")
	start, open := h.GetTotalFame(), h.openGain

	tome(total)
	tome(total) // the next one, with "use all"
	if got := h.GetTotalFame() - start; got != 2000 {
		t.Errorf("two tomes gave %d fame", got)
	}
	if got := h.GetActiveDungeon().Fame; got != 2000 {
		t.Errorf("the run has %d fame", got)
	}
	if h.openGain != open {
		t.Errorf("a tome waits for a type: %+v", h.openGain)
	}
	if len(shown) != 3 || shown[2].Gained != 1000 || shown[2].Total != total/10000 {
		t.Errorf("shown = %+v", shown)
	}
	tome(total - 10000000)                                                         // of someone else
	fame(photon.MapParams{0: int32(1391150), 1: int64(total), 2: int32(10000000)}) // a repeat, without a tome
	if got := h.GetTotalFame() - start; got != 2000 {
		t.Errorf("other events moved the fame to %d", got)
	}
	h.fameHistory.mu.Lock()
	if c := h.fameHistory.characters["Hero"]; c.Total != total/10000 || c.Days[now.Format("2006-01-02")] != before {
		t.Errorf("the history moved from %+v to %+v", before, c)
	}
	h.fameHistory.mu.Unlock()

	// The bonuses of the message count, as for any other gain.
	start = h.stats.fameNow()
	fame(photon.MapParams{0: int32(1391150), 1: int64(total), 2: int32(10000000), 5: true, 7: int32(504), 10: int32(2000000)})
	if got := h.stats.fameNow() - start; got != 1700 {
		t.Errorf("a tome with bonuses gave %d fame", got)
	}

	// What grows the total counts once, whatever item it tells.
	start = h.stats.fameNow()
	fame(photon.MapParams{0: int32(1391150), 1: int64(total + 30000000), 2: int32(20000000), 7: int32(504)})
	if got := h.stats.fameNow() - start; got != 3000 {
		t.Errorf("a gain with an item gave %d fame", got)
	}
}

// Two tomes used at once right after the app opens: the total has a fraction that the
// saved one does not have.
func TestTomeFameRightAfterLaunch(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	const total = 14285830200608
	h.fameHistory.record("Hero", 0, total/10000, now)
	for range 2 {
		sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(1391150), 1: int64(total), 2: int32(10000000), 7: int32(504)})
	}
	if got := h.GetTotalFame(); got != 2000 {
		t.Errorf("two tomes gave %d fame", got)
	}
	h.fameHistory.mu.Lock()
	defer h.fameHistory.mu.Unlock()
	if c := h.fameHistory.characters["Hero"]; c.Total != total/10000 {
		t.Errorf("the history moved to %+v", c)
	}
}

func TestTomeOfANewCharacter(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	const total = 14285830200608
	for range 2 {
		sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(1391150), 1: int64(total), 2: int32(10000000), 7: int32(504)})
	}
	if got := h.GetTotalFame(); got != 2000 {
		t.Errorf("two tomes gave %d fame", got)
	}
	h.fameHistory.mu.Lock()
	defer h.fameHistory.mu.Unlock()
	c := h.fameHistory.characters["Hero"]
	if d := c.Days[now.Format("2006-01-02")]; c.StartTotal != total/10000 || d.Gained != 0 || d.Away != 0 {
		t.Errorf("the history has the fame of the tomes: %+v", c)
	}
}

// The character is found by the total, which a tome does not change.
func TestTomeIdentifiesTheCharacter(t *testing.T) {
	h := NewAlbionHandler()
	h.nowFunc = func() time.Time { return fameDay1 }
	const total = 14285830200608
	h.fameHistory.record("Hero", 0, total/10000, fameDay1)
	sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(1391150), 1: int64(total), 2: int32(10000000), 7: int32(504)})
	if got := h.GetLocalPlayer(); got != "Hero" {
		t.Errorf("the character is %q", got)
	}
}

func TestTomeNextToAFish(t *testing.T) {
	h := fishHandler()
	const total = 50000000000
	h.fameHistory.record("Hero", 0, total/10000, fameDay1)
	sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: int32(5), 1: int32(rudd), 2: int32(1)})
	sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: int32(5)})
	sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(10), 1: int64(total), 2: int32(10000000), 7: int32(504)})
	h.fameHistory.mu.Lock()
	defer h.fameHistory.mu.Unlock()
	for day, d := range h.fameHistory.characters["Hero"].Days {
		if d.FishEaten != 0 {
			t.Errorf("%s has %d fame of fish from a tome", day, d.FishEaten)
		}
	}
}
