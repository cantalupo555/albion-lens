package handlers

import "github.com/cantalupo555/albion-lens/pkg/photon"

// handleAncientLandsJoined reads when the Ancient Lands close: [4] is when everybody is
// out, and [5] when that begins, some minutes before.
func (h *AlbionHandler) handleAncientLandsJoined(params photon.Params) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil || r.Mode != DungeonModeAncientLands { // as in the Mists, a late one must not stay
		return
	}
	if ticks := number(params, 4); ticks > unixEpochTicks {
		r.CloseAt = ticksTime(ticks)
	}
}
