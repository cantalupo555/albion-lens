package handlers

import (
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// PointKind names a kind of points in the history file.
type PointKind string

const (
	PointsMight PointKind = "might"
	PointsFavor PointKind = "favor"
	// PointsChallenge are those of the challenge of the month, whose total
	// starts again with the next one.
	PointsChallenge PointKind = "challenge"
)

// PointsHistory is one kind of points of a character over time. All values are
// in ten-thousandths, as the game sends them: a weak mob gives less than one.
type PointsHistory struct {
	// Since is when the app first saw these points.
	Since time.Time `json:"since"`
	// Total is what the character has, which falls when some are spent. It is
	// nil until the game reports it, and it never does for Might.
	Total *int64 `json:"total,omitempty"`
	// Days is keyed "2006-01-02" (local calendar date) and never pruned.
	Days map[string]PointsDay `json:"days"`
	// Daily is the progress of the daily bonus, for the challenge and the points
	// of a faction. It is nil until something is known about it.
	Daily *DailyPoints `json:"daily,omitempty"`
}

// DailyPoints is what was gained on one day of the game, which is in UTC.
type DailyPoints struct {
	Day    string `json:"day"`
	Points int64  `json:"points"`
	// Checked is whether the game told the points of this day. Otherwise those
	// of a faction are only the gains seen, and some may be missing.
	Checked bool `json:"checked,omitempty"`
}

// PointsDay is one day of a kind of points.
type PointsDay struct {
	// Total is the last total the game reported that day, or nil without one.
	Total *int64 `json:"total,omitempty"`
	// Gained is what was seen being gained.
	Gained int64 `json:"gained,omitempty"`
}

func cloneTotal(total *int64) *int64 {
	if total == nil {
		return nil
	}
	return new(*total)
}

func clonePoints(points map[PointKind]PointsHistory) map[PointKind]PointsHistory {
	points = maps.Clone(points)
	for kind, p := range points {
		p.Total = cloneTotal(p.Total)
		if p.Daily != nil {
			p.Daily = new(*p.Daily)
		}
		p.Days = maps.Clone(p.Days)
		for day, d := range p.Days {
			d.Total = cloneTotal(d.Total)
			p.Days[day] = d
		}
		points[kind] = p
	}
	return points
}

// recordPoints stores a gain, a total reported by the game, or both.
func (f *fameHistory) recordPoints(name string, kind PointKind, gained int64, total *int64, now time.Time) {
	gained = max(0, gained)
	if gained == 0 && total == nil {
		return
	}
	f.updatePoints(name, kind, now, func(p *PointsHistory, today *PointsDay) {
		today.Gained += gained
		if total != nil {
			today.Total, p.Total = total, total
		}
	})
}

// updatePoints lets change edit one kind of points and its current day. A
// character without fame history has none for points either. The points of a
// fight come just before its fame, so those of a character's very first fight
// are missed.
func (f *fameHistory) updatePoints(name string, kind PointKind, now time.Time, change func(p *PointsHistory, today *PointsDay)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, known := f.characters[name]
	if !known {
		return
	}
	p, known := c.Points[kind]
	if !known {
		p.Since = now
	}
	if p.Days == nil {
		p.Days = make(map[string]PointsDay)
	}
	day := now.Format("2006-01-02")
	d := p.Days[day]
	change(&p, &d)
	p.Days[day] = d
	if c.Points == nil {
		c.Points = make(map[PointKind]PointsHistory)
	}
	c.Points[kind] = p
	f.characters[name] = c
}

// handleMightAndFavor keeps the Might and Favor of a fight. With Premium the
// gains already have its bonus in them.
func (h *AlbionHandler) handleMightAndFavor(params photon.Params) {
	if params == nil {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	name, now := h.GetLocalPlayer(), h.nowFunc()
	h.fameHistory.recordPoints(name, PointsMight, number(params, 1), nil, now)
	h.fameHistory.recordPoints(name, PointsFavor, number(params, 4), reported(params, 7), now)
	h.countRunPoints(PointsMight, number(params, 1))
	h.countRunPoints(PointsFavor, number(params, 4))
}

// The names of the totals of a challenge. A third one, for the rewards on the
// way, was the same as that of the month whenever it was seen.
const (
	challengeOfMonth = "PSPTRACKER_MAIN_01"
	challengeOfDay   = "PSPTRACKER_DAILY_01"
)

// handleChallengePoints keeps the challenge points of a fight. The game sends
// the totals only when a map loads, so the gain is added to the last ones. The
// reward of the daily bonus comes as a gain too, but the game leaves it out of
// the daily progress, which is right again after the next map.
func (h *AlbionHandler) handleChallengePoints(params photon.Params) {
	gained := number(params, 0)
	if gained <= 0 {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	h.countRunPoints(PointsChallenge, gained)
	now := h.nowFunc()
	h.fameHistory.updatePoints(h.GetLocalPlayer(), PointsChallenge, now, func(p *PointsHistory, today *PointsDay) {
		today.Gained += gained
		if p.Total == nil || p.Daily == nil {
			return
		}
		total, daily, day := *p.Total, p.Daily.Points, now.UTC().Format(time.DateOnly)
		if p.Daily.Day != day {
			daily = 0
			if !strings.HasPrefix(p.Daily.Day, day[:len("2006-01")]) {
				total = 0
			}
		}
		total += gained
		today.Total, p.Total = &total, &total
		p.Daily = &DailyPoints{Day: day, Points: daily + gained}
	})
}

// handleChallengeTotals keeps the totals that come when a map loads. The lists
// are empty until the first points of the month.
func (h *AlbionHandler) handleChallengeTotals(returnCode int16, params photon.Params) {
	if returnCode != 0 || params == nil {
		return
	}
	v, _ := params.GetAny(2)
	names := reflect.ValueOf(v)
	v, _ = params.GetAny(3)
	values := reflect.ValueOf(v)
	if names.Kind() != reflect.Slice || values.Kind() != reflect.Slice || names.Len() != values.Len() {
		return
	}
	totals := make(map[string]int64)
	for i := range names.Len() {
		if name, ok := names.Index(i).Interface().(string); ok {
			totals[name] = toInt64(values.Index(i).Interface())
		}
	}
	total, known := totals[challengeOfMonth]
	if !known && names.Len() > 0 {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	now := h.nowFunc()
	h.fameHistory.updatePoints(h.GetLocalPlayer(), PointsChallenge, now, func(p *PointsHistory, today *PointsDay) {
		today.Total, p.Total = &total, &total
		p.Daily = &DailyPoints{Day: now.UTC().Format(time.DateOnly), Points: totals[challengeOfDay]}
	})
}

// favorCurrency is the place of Favor among the balances of a character.
const favorCurrency = 7

// handleJoinPoints keeps the balances and the faction that come when a map
// loads. A character still has the points of factions it left.
func (h *AlbionHandler) handleJoinPoints(name string, params photon.Params) {
	if params == nil {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	v, _ := params.GetAny(104)
	balances, _ := v.(map[any]any)
	for currency, balance := range balances {
		kind, n := PointsFavor, toInt64(currency)
		if faction, ok := factionCurrencies[n]; ok {
			kind = faction.Points()
		} else if n != favorCurrency {
			continue
		}
		if balance != nil {
			h.fameHistory.recordPoints(name, kind, 0, new(toInt64(balance)), h.nowFunc())
		}
	}
	h.recordJoinFaction(name, params)
	h.recordJoinStandings(name, params, h.nowFunc())
	h.recordJoinInfamy(name, params, h.nowFunc())
}
