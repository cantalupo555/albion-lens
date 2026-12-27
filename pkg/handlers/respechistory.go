package handlers

import (
	"maps"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// ReSpecHistory is what one character has in ReSpec, the credits that a
// mastered item earns, over time.
type ReSpecHistory struct {
	// Since is when the app first saw the character's ReSpec.
	Since time.Time `json:"since"`
	// Total is what the character has. It falls when the player spends some.
	Total int64 `json:"total"`
	// Days is keyed "2006-01-02" (local calendar date) and never pruned.
	Days map[string]ReSpecDay `json:"days"`
}

// ReSpecDay is one day of a character's ReSpec.
type ReSpecDay struct {
	// Total is the last total the game reported that day.
	Total int64 `json:"total"`
	// Gained is what was seen being gained. It has no part of what was gained
	// with the app closed, nor of what was spent.
	Gained int64 `json:"gained,omitempty"`
	// Silver is what was paid for Gained.
	Silver int64 `json:"silver,omitempty"`
}

func (r *ReSpecHistory) clone() *ReSpecHistory {
	if r == nil {
		return nil
	}
	c := *r
	c.Days = maps.Clone(r.Days)
	return &c
}

// recordReSpec stores a total reported by the game and the gain that came with
// it, if any. A character without fame history has none for ReSpec either: the
// fame of the same fight comes first and starts it.
func (f *fameHistory) recordReSpec(name string, total, gained, silver int64, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, known := f.characters[name]
	if !known {
		return
	}
	if c.ReSpec == nil {
		c.ReSpec = &ReSpecHistory{Since: now}
		f.characters[name] = c
	}
	if c.ReSpec.Days == nil {
		c.ReSpec.Days = make(map[string]ReSpecDay)
	}
	day := now.Format("2006-01-02")
	d := c.ReSpec.Days[day]
	d.Total = total
	d.Gained += gained
	d.Silver += silver
	c.ReSpec.Days[day] = d
	c.ReSpec.Total = total
}

// reSpecTotal reads the character's ReSpec, in FixPoint, from the list of
// credits that the game sends on login, on a map change and with each gain.
func reSpecTotal(params photon.Params, key byte) (int64, bool) {
	if params == nil {
		return 0, false
	}
	const combat = 1 // its place in the list; the others were always 0
	v, _ := params.GetAny(key)
	switch v := v.(type) {
	case []int64:
		if len(v) > combat {
			return v[combat], true
		}
	case []int32:
		if len(v) > combat {
			return int64(v[combat]), true
		}
	}
	return 0, false
}

// handleJoinReSpec keeps the total that comes when a map loads.
func (h *AlbionHandler) handleJoinReSpec(name string, params photon.Params) {
	total, ok := reSpecTotal(params, 43)
	if !ok {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.fameHistory.recordReSpec(name, total/10000, 0, 0, h.nowFunc())
}
