package handlers

import (
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The standings outside the factions. They only grow.
const (
	StandingBrecilien   PointKind = "standing_brecilien"
	StandingSmugglers   PointKind = "standing_smugglers"
	StandingAntiquarian PointKind = "standing_antiquarian"
	StandingDragons     PointKind = "standing_dragons" // Draconic Insight
)

// Standings is in the order of the game's standings file. The game numbers them
// from 0.
var Standings = [...]PointKind{StandingBrecilien, StandingSmugglers, StandingAntiquarian, StandingDragons}

// standingNames has the names that the game's files give to the standings.
var standingNames = map[PointKind]string{
	StandingBrecilien:   "mistcity",
	StandingSmugglers:   "smugglers",
	StandingAntiquarian: "hell",
	StandingDragons:     "dragons",
}

// StandingRank is like FactionRank, for one of the Standings.
func (h *AlbionHandler) StandingRank(kind PointKind, standing int64) (Rank, bool) {
	if standings := h.standings.Load(); standings != nil {
		name := standingNames[kind]
		return rankAt((*standings)[name], name, standing)
	}
	return Rank{}, false
}

// recordJoinStandings keeps the standings that come when a map loads. What was
// gained is how much each one grew since the last map, so what was gained with
// the app closed counts for the day it is found. The caller holds fameMu.
func (h *AlbionHandler) recordJoinStandings(name string, params photon.Params, now time.Time) {
	v, _ := params.GetAny(107)
	totals, _ := v.(map[any]any)
	for number, value := range totals {
		n := toInt64(number)
		if n < 0 || n >= int64(len(Standings)) || value == nil {
			continue
		}
		total := toInt64(value)
		h.fameHistory.updatePoints(name, Standings[n], now, func(p *PointsHistory, today *PointsDay) {
			if p.Total != nil {
				today.Gained += max(0, total-*p.Total)
			}
			today.Total, p.Total = &total, &total
		})
	}
}

// handleUpdateStanding keeps the gain of one of the Standings, such as from an objective
// in the Mists.
func (h *AlbionHandler) handleUpdateStanding(params photon.Params) {
	n, gained := number(params, 0), number(params, 1)
	if n < 0 || n >= int64(len(Standings)) || gained <= 0 {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	now := h.nowFunc()
	h.lastStanding = now
	h.fameHistory.recordPoints(h.GetLocalPlayer(), Standings[n], gained, reported(params, 3), now)
	h.countRunPoints(Standings[n], gained)
}

// objectiveFameLocked counts the fame of an objective in the Mists for the run. The game
// shows it with the others, but does not add it to the total of the character, so the
// fame of the character and of the day leave it out too. It comes right after the
// standing. Caller must hold h.fameMu.
func (h *AlbionHandler) objectiveFameLocked(total, reported int64, now time.Time) {
	if total != h.totalFame.Load() || now.Sub(h.lastStanding) >= fameSignalWindow {
		return
	}
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if h.activeRun != nil {
		h.activeRun.snapFame -= reported / 10000
	}
}
