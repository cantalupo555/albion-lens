package handlers

import (
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// mistsRarities are the names of the rarities of the Mists, from the lowest one.
var mistsRarities = []string{"Common", "Uncommon", "Rare", "Epic", "Legendary"}

// mistsKind is which Mists a wisp leads to.
type mistsKind struct {
	greater bool   // the ones for two players
	rarity  string // empty when it is not known
}

// mistsPortals follows the wisps only to know which Mists the player enters, since the
// game does not tell it there. Nothing of it is shown or saved. The caller holds fameMu.
type mistsPortals struct {
	wisps map[int64]mistsKind // by object, which is only good on one map
	// open has the opened portals by the time when they close, in ticks. The Mists tell
	// the time of the portal that the player came through.
	open map[int64]mistsKind
}

// changeMap forgets the wisps. The portal is only looked up on the next map.
func (m *mistsPortals) changeMap() { m.wisps = nil }

// handleWisp keeps a mob that is a wisp: [33] has the kind of the Mists and [34] the
// rarity.
func (h *AlbionHandler) handleWisp(params photon.Params) {
	name := getString(params, 33)
	if !strings.Contains(name, "MISTS_") {
		return
	}
	kind := mistsKind{greater: isGreaterMists(name)}
	if rarity := number(params, 34); rarity >= 0 && rarity < int64(len(mistsRarities)) {
		kind.rarity = mistsRarities[rarity]
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.mists.wisps == nil {
		h.mists.wisps = make(map[int64]mistsKind)
	}
	h.mists.wisps[number(params, 0)] = kind
}

// handleDungeonExit keeps a portal to the Mists that someone opened: [16] is the kind,
// [17] the object of its wisp and [19] when it closes. Entrances of dungeons come here too.
func (h *AlbionHandler) handleDungeonExit(params photon.Params) {
	name, closes := getString(params, 16), number(params, 19)
	if !strings.Contains(name, "MISTS_") || closes <= 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	kind, seen := h.mists.wisps[number(params, 17)]
	if !seen {
		// The game sends the portal again when it comes back in sight, maybe without its wisp.
		if _, known := h.mists.open[closes]; known {
			return
		}
		kind.greater = isGreaterMists(name)
	}
	for other := range h.mists.open {
		if ticksTime(other).Before(h.nowFunc()) {
			delete(h.mists.open, other)
		}
	}
	if h.mists.open == nil {
		h.mists.open = make(map[int64]mistsKind)
	}
	h.mists.open[closes] = kind
}

func isGreaterMists(name string) bool { return strings.Contains(name, "_DUO") }

// handleMistsJoined reads which Mists the player entered and when the map closes, which
// depends on when it was opened: [1] is when the portal closes and [5] when the map does.
func (h *AlbionHandler) handleMistsJoined(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	kind, known := h.mists.open[number(params, 1)]
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil || r.Mode != DungeonModeMists { // a late one must not stay on the next map, which may send none
		return
	}
	if ticks := number(params, 5); ticks > unixEpochTicks {
		r.CloseAt = ticksTime(ticks)
	}
	if known {
		r.Greater, r.Rarity = kind.greater, kind.rarity
	}
}

// unixEpochTicks is 1970 in the game's times, which count 100 ns since the year 1.
const unixEpochTicks = 621355968000000000

func ticksTime(ticks int64) time.Time {
	ticks -= unixEpochTicks
	return time.Unix(ticks/1e7, ticks%1e7*100)
}
