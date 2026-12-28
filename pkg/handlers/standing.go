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
