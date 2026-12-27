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

// fishCaught is the state in parameter 3 of FishingStart when the fish is
// landed. Only then does it give fame.
const fishCaught = 9

// openGain is a gain whose type is not known yet.
type openGain struct {
	object int64 // the character on the map, as the events call it
	player string
	day    string
	total  int64
	amount int64
	at     time.Time
}

// fameSignal is an event that tells the type of a gain.
type fameSignal struct {
	object int64
	kind   fameType
	at     time.Time
}

// typeGainLocked finds the type of a gain that was just recorded. Of the gains
// recorded so far, only mob kills had a zone fame in [3]; player kills were not
// recorded. The other types are told by another event, which normally comes
// right after the gain. Caller must hold h.fameMu.
func (h *AlbionHandler) typeGainLocked(params photon.Params, total, gained int64, now time.Time) {
	g := openGain{
		object: number(params, 0),
		player: h.GetLocalPlayer(),
		day:    now.Format("2006-01-02"),
		total:  total,
		amount: gained,
		at:     now,
	}
	if number(params, 3) > 0 {
		h.openGain = openGain{}
		h.fameHistory.addType(g.player, g.day, famePvE, g.amount)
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
// Those of nearby players arrive too, with another object in [0].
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
	s := fameSignal{object: number(params, 0), kind: kind, at: h.nowFunc()}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.fameSignal = s
	h.matchGainLocked()
}

// matchGainLocked gives the open gain the type of the last signal when both
// belong together, and uses up both. Caller must hold h.fameMu.
func (h *AlbionHandler) matchGainLocked() {
	g, s := h.openGain, h.fameSignal
	if g.amount == 0 || s.kind == fameUntyped || g.object != s.object || g.at.Sub(s.at).Abs() >= fameSignalWindow {
		return
	}
	h.openGain, h.fameSignal = openGain{}, fameSignal{}
	h.fameHistory.addType(g.player, g.day, s.kind, g.amount)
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
