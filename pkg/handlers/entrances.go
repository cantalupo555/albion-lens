package handlers

import (
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// entranceModes are the kinds of Random Dungeon by the number of their entrance.
var entranceModes = map[int64]DungeonMode{
	1: DungeonModeSolo, 2: DungeonModeStandard, 3: DungeonModeAvalon,
}

type entrance struct {
	mode    DungeonMode
	tier    int // -1 unknown, as in the run
	level   int
	faction string
	seen    time.Time
}

// entrances follows the entrances of Random Dungeons only to know what the one that the
// player goes through leads to, since the game does not tell it there. Nothing of them is
// shown or saved. They are by their place, which the next map tells as the way back. The
// caller holds fameMu.
type entrances map[[2]float64]entrance

func place(params photon.Params, key byte) (at [2]float64, ok bool) {
	return at, copy(at[:], floats(params, key)) == len(at)
}

// handleEntrance keeps an entrance: [1] is its place, [3] its name, as in T5_UNDEAD or
// T5_PORTAL_SOLO, [9] the level and [18] the kind. In the recordings the level was also 0
// at a dungeon of level 1, so that one is left for the enemies to tell.
func (h *AlbionHandler) handleEntrance(params photon.Params) {
	at, ok := place(params, 1)
	if !ok {
		return
	}
	e := entrance{mode: entranceModes[number(params, 18)], tier: -1, level: -1, seen: h.nowFunc()}
	if name := getString(params, 3); len(name) > 2 && name[0] == 'T' && '1' <= name[1] && name[1] <= '8' && name[2] == '_' {
		e.tier = int(name[1] - '1')
		e.faction = ClassifyDungeonFaction(name)
		if level := number(params, 9); 0 < level && level <= 4 {
			e.level = int(level)
		}
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.entrances == nil {
		h.entrances = make(entrances)
	}
	h.entrances[at] = e
}

// handleEntered gives the active run what the entrance at [64] told, and forgets those
// of the map before. The ones of the new map can come just before its entry.
func (h *AlbionHandler) handleEntered(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	at, ok := place(params, 64)
	e, seen := h.entrances[at]
	if r := h.GetActiveDungeon(); ok && seen && r != nil && r.Mode.HasEntrance() { // other maps tell their own
		h.updateFromMob(e.mode, e.level) // its enemies may know the kind better
		h.UpdateActiveRunTier(e.tier)
		h.UpdateActiveRunFaction(e.faction)
	}
	now := h.nowFunc()
	for at, e := range h.entrances {
		if now.Sub(e.seen) >= noticedEntry {
			delete(h.entrances, at)
		}
	}
}
