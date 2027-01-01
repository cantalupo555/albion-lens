package handlers

import "github.com/cantalupo555/albion-lens/pkg/photon"

// handleAbyssalDepthsJoined reads when a floor of the Abyssal Depths closes. It has three
// times, some minutes apart: [1], which its exits have too, then [2], and [0], the last one.
func (h *AlbionHandler) handleAbyssalDepthsJoined(params photon.Params) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil || r.Mode != DungeonModeAbyssalDepths { // as in the Mists, a late one must not stay
		return
	}
	if ticks := number(params, 0); ticks > unixEpochTicks {
		r.CloseAt = ticksTime(ticks)
	}
}

// setDepthsGroup keeps for which size of group the Abyssal Depths are.
func (h *AlbionHandler) setDepthsGroup(group string) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if r := h.activeRun; r != nil && r.Mode == DungeonModeAbyssalDepths {
		r.Difficulty = group
	}
}
