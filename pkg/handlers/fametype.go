package handlers

import (
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// fameType is the activity that gave the fame.
type fameType int

const (
	fameUntyped fameType = iota
	famePvE
	fameGathering
	fameCrafting
	fameFishing
)

// fameSignalWindow is how far apart a gain and the event that tells its type
// may be. In the game they came at most a millisecond apart.
const fameSignalWindow = 100 * time.Millisecond

// zoneSignalWindow is the same for a gain with zone fame, which is nearly always
// from a mob. It is short so that a mob killed around a harvest stays one.
const zoneSignalWindow = 5 * time.Millisecond

// fishCaught is the state in parameter 3 of FishingStart when the fish is
// landed. Only then does it give fame.
const fishCaught = 9

// openGain is a gain whose type is not known yet.
type openGain struct {
	object int64 // the character on the map, as the events call it
	player string
	total  int64
	amount int64
	at     time.Time
	zone   bool // it had zone fame, so it is already booked as PvE
}

// fameSignal is an event that tells the type of a gain.
type fameSignal struct {
	kind fameType
	at   time.Time
}

// typeGainLocked finds the type of a gain that was just recorded. A mob kill has
// a zone fame in [3] and nothing else that tells it. In the black zone a harvest
// has one too, so a gain with it is from a mob unless another event tells its
// type. That event normally comes right after the gain. Player kills were not
// recorded. Caller must hold h.fameMu.
func (h *AlbionHandler) typeGainLocked(params photon.Params, total, gained int64, now time.Time) {
	g := openGain{
		object: number(params, 0),
		player: h.GetLocalPlayer(),
		total:  total,
		amount: gained,
		at:     now,
	}
	if number(params, 3) > 0 {
		g.zone = true
		g.amount = h.fameHistory.addType(g.player, g.at, famePvE, g.amount)
		h.openGain = g
		h.matchGainLocked()
		delete(h.fameSignals, g.object)
		return
	}
	// One craft may give several gains, all with the same total.
	if o := h.openGain; o.total == total && now.Sub(o.at) < fameSignalWindow {
		g.amount += o.amount
	}
	h.openGain = g
	h.matchGainLocked()
}

// handleFameSignal uses the events that end a harvest, a craft or a catch.
// Those of nearby players arrive too, with another object in [0]. They are kept
// apart, because the event may come before the gain that tells who we are.
func (h *AlbionHandler) handleFameSignal(code events.EventCode, params photon.Params) {
	kind := fameUntyped
	switch code {
	case events.EventHarvestFinished:
		kind = fameGathering
	case events.EventCraftItemFinished:
		kind = fameCrafting
	case events.EventFishingStart:
		if number(params, 3) == fishCaught {
			kind = fameFishing
		}
	}
	if kind == fameUntyped {
		return
	}
	now := h.nowFunc()
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	for object, s := range h.fameSignals {
		if now.Sub(s.at) >= fameSignalWindow {
			delete(h.fameSignals, object)
		}
	}
	if h.fameSignals == nil {
		h.fameSignals = make(map[int64]fameSignal)
	}
	h.fameSignals[number(params, 0)] = fameSignal{kind: kind, at: now}
	h.matchGainLocked()
}

// matchGainLocked gives the open gain the type told by the last signal of the
// same character, and uses up both. Caller must hold h.fameMu.
func (h *AlbionHandler) matchGainLocked() {
	g := h.openGain
	s, ok := h.fameSignals[g.object]
	window := fameSignalWindow
	if g.zone {
		window = zoneSignalWindow
	}
	if !ok || g.amount == 0 || g.at.Sub(s.at).Abs() >= window {
		return
	}
	h.openGain = openGain{}
	delete(h.fameSignals, g.object)
	if g.zone {
		h.fameHistory.removePvE(g.player, g.at, g.amount)
	}
	h.fameHistory.addType(g.player, g.at, s.kind, g.amount)
}

// number reads an integer of any size. The parser may deliver small ones as
// bytes, which getInt64 ignores.
func number(params photon.Params, key byte) int64 {
	if params == nil {
		return 0
	}
	v, _ := params.GetAny(key)
	return toInt64(v)
}
