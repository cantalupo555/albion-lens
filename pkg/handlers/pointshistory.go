package handlers

import (
	"maps"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// PointKind names a kind of points in the history file.
type PointKind string

const (
	PointsMight PointKind = "might"
	PointsFavor PointKind = "favor"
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
		p.Days = maps.Clone(p.Days)
		for day, d := range p.Days {
			d.Total = cloneTotal(d.Total)
			p.Days[day] = d
		}
		points[kind] = p
	}
	return points
}

// recordPoints stores a gain, a total reported by the game, or both. A character
// without fame history has none for points either. The points of a fight come
// just before its fame, so those of a character's very first fight are missed.
func (f *fameHistory) recordPoints(name string, kind PointKind, gained int64, total *int64, now time.Time) {
	gained = max(0, gained)
	if gained == 0 && total == nil {
		return
	}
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
	d.Gained += gained
	if total != nil {
		d.Total, p.Total = total, total
	}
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
	var favor *int64
	if v, ok := params.GetAny(7); ok && v != nil {
		favor = new(toInt64(v))
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	name, now := h.GetLocalPlayer(), h.nowFunc()
	h.fameHistory.recordPoints(name, PointsMight, number(params, 1), nil, now)
	h.fameHistory.recordPoints(name, PointsFavor, number(params, 4), favor, now)
}

// favorCurrency is the place of Favor among the balances of a character.
const favorCurrency = 7

// handleJoinPoints keeps the balances that come when a map loads.
func (h *AlbionHandler) handleJoinPoints(name string, params photon.Params) {
	if params == nil {
		return
	}
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	v, _ := params.GetAny(104)
	balances, _ := v.(map[any]any)
	for currency, balance := range balances {
		if toInt64(currency) != favorCurrency || balance == nil {
			continue
		}
		h.fameHistory.recordPoints(name, PointsFavor, 0, new(toInt64(balance)), h.nowFunc())
	}
}
