package handlers

import (
	"reflect"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// Faction names a faction by its city in the history file.
type Faction string

const (
	FactionMartlock     Faction = "martlock"
	FactionBridgewatch  Faction = "bridgewatch"
	FactionLymhurst     Faction = "lymhurst"
	FactionFortSterling Faction = "fort_sterling"
	FactionThetford     Faction = "thetford"
	FactionCaerleon     Faction = "caerleon"
)

// Points returns the kind of points that this faction gives to be spent.
func (f Faction) Points() PointKind { return PointKind("faction_points_" + f) }

// Standing returns the kind of points that raise the rank in this faction.
func (f Faction) Standing() PointKind { return PointKind("faction_standing_" + f) }

// factions is in the order of the game's factionwarfare file. The game numbers
// them from 1.
var factions = [...]Faction{
	FactionMartlock, FactionBridgewatch, FactionLymhurst, FactionFortSterling, FactionThetford, FactionCaerleon,
}

// factionCurrencies has the factions by the number of their currency, which is
// its place in the game's currencies file and not the number of the faction.
var factionCurrencies = map[int64]Faction{
	1: FactionLymhurst,
	2: FactionMartlock,
	3: FactionFortSterling,
	4: FactionBridgewatch,
	5: FactionThetford,
	6: FactionCaerleon,
}

// factionLands has the names that the game's files give to the factions.
var factionLands = map[Faction]string{
	FactionMartlock:     "Highland",
	FactionBridgewatch:  "Steppe",
	FactionLymhurst:     "Forest",
	FactionFortSterling: "Mountain",
	FactionThetford:     "Swamp",
	FactionCaerleon:     "Caerleon",
}

// Rank is the rank that a standing gives. NextAt is 0 for the highest one. Next
// is also empty when the game has no title for the next one.
type Rank struct {
	Title  string
	Next   string
	NextAt int64 // standing, in whole points
}

// FactionRank returns the rank that a standing gives, which is in
// ten-thousandths as in the history. It reports false when the installed game
// did not tell the ranks, or has no title for this one: a lower title would be
// wrong.
func (h *AlbionHandler) FactionRank(faction Faction, standing int64) (Rank, bool) {
	if ranks := h.ranks.Load(); ranks != nil {
		return rankAt(*ranks, factionLands[faction], standing)
	}
	return Rank{}, false
}

// rankAt finds the rank of a standing by the title that the ranks have for name.
func rankAt(ranks []gamedata.Rank, name string, standing int64) (Rank, bool) {
	var current, next *gamedata.Rank
	for i := range ranks {
		rank := &ranks[i]
		if rank.Standing <= standing/10000 {
			if current == nil || rank.Standing > current.Standing {
				current = rank
			}
		} else if next == nil || rank.Standing < next.Standing {
			next = rank
		}
	}
	if current == nil || current.Titles[name] == "" {
		return Rank{}, false
	}
	rank := Rank{Title: current.Titles[name]}
	if next != nil {
		rank.Next, rank.NextAt = next.Titles[name], next.Standing
	}
	return rank, true
}

func factionByNumber(n int64) (Faction, bool) {
	if n < 1 || n > int64(len(factions)) {
		return "", false
	}
	return factions[n-1], true
}

// setFaction keeps the faction of a character, empty without one.
func (f *fameHistory) setFaction(name string, faction Faction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, known := f.characters[name]; known {
		c.Faction = faction
		f.characters[name] = c
	}
}

func (f *fameHistory) faction(name string) Faction {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.characters[name].Faction
}

// reported returns the total in a parameter, or nil when the game left it out.
func reported(params photon.Params, key byte) *int64 {
	if v, ok := params.GetAny(key); ok && v != nil {
		return new(toInt64(v))
	}
	return nil
}

// handleUpdateCurrency keeps the faction points of a gain, with the bonus in
// them. Favor comes here too, but handleMightAndFavor already counts it.
func (h *AlbionHandler) handleUpdateCurrency(params photon.Params) {
	faction, ok := factionCurrencies[number(params, 2)]
	if !ok {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	name, now := h.GetLocalPlayer(), h.nowFunc()
	gained := number(params, 3)
	h.fameHistory.recordPoints(name, faction.Points(), gained, reported(params, 9), now)
	if gained <= 0 {
		return
	}
	h.countRunPoints(faction.Points(), gained)
	h.fameHistory.updatePoints(name, faction.Points(), now, func(p *PointsHistory, _ *PointsDay) {
		daily := DailyPoints{Day: now.UTC().Format(time.DateOnly)}
		if p.Daily != nil && p.Daily.Day == daily.Day {
			daily = *p.Daily
		}
		daily.Points += gained
		p.Daily = &daily
	})
}

// handleFactionCampaign keeps the points of the day, which the game tells when
// the faction window opens. They come with those of the week, and which one is
// first is not known. The day is never more than the week that has it.
func (h *AlbionHandler) handleFactionCampaign(returnCode int16, params photon.Params) {
	if returnCode != 0 || params == nil {
		return
	}
	v, _ := params.GetAny(1)
	points := reflect.ValueOf(v) // bytes when both are small
	if points.Kind() != reflect.Slice || points.Len() != 2 {
		return
	}
	day := min(toInt64(points.Index(0).Interface()), toInt64(points.Index(1).Interface()))
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	name, now := h.GetLocalPlayer(), h.nowFunc()
	faction := h.fameHistory.faction(name)
	if faction == "" {
		return
	}
	h.fameHistory.updatePoints(name, faction.Points(), now, func(p *PointsHistory, _ *PointsDay) {
		p.Daily = &DailyPoints{Day: now.UTC().Format(time.DateOnly), Points: day, Checked: true}
	})
}

// FactionDaily returns the points of one day that give a reward each, from the
// lowest, or nothing when the installed game did not tell them.
func (h *AlbionHandler) FactionDaily() []int64 {
	if goals := h.factionDaily.Load(); goals != nil {
		return *goals
	}
	return nil
}

// handleUpdateFactionStanding keeps the standing of a gain.
func (h *AlbionHandler) handleUpdateFactionStanding(params photon.Params) {
	faction, ok := factionByNumber(number(params, 0))
	if !ok {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	h.fameHistory.recordPoints(h.GetLocalPlayer(), faction.Standing(), number(params, 1), reported(params, 3), h.nowFunc())
	h.countRunPoints(faction.Standing(), number(params, 1))
}

// recordJoinFaction keeps the faction of the character and its standing, which
// come when a map loads. A character has one faction at a time, and changing it
// moves only a part of the standing, so each faction has its own history. The
// caller holds fameMu.
func (h *AlbionHandler) recordJoinFaction(name string, params photon.Params) {
	n := number(params, 106)
	faction, ok := factionByNumber(n)
	h.fameHistory.setFaction(name, faction)
	if !ok {
		return
	}
	v, _ := params.GetAny(105)
	standings := reflect.ValueOf(v)
	if standings.Kind() != reflect.Slice || int64(standings.Len()) < n {
		return
	}
	if total := standings.Index(int(n - 1)).Interface(); total != nil {
		h.fameHistory.recordPoints(name, faction.Standing(), 0, new(toInt64(total)), h.nowFunc())
	}
}
