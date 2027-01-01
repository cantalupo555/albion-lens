package gui

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// GatheringDTO carries what every character gathered. Error tells which
// histories could not be read; the others are still there.
type GatheringDTO struct {
	Characters []CharacterGatheringDTO `json:"characters"`
	Error      string                  `json:"error"`
}

// CharacterGatheringDTO is what one character gathered.
type CharacterGatheringDTO struct {
	Name    string    `json:"name"`
	Server  string    `json:"server"`
	Current bool      `json:"current"`
	Since   time.Time `json:"since"` // the first harvest kept
	// Periods has the totals of each period that the page offers.
	Periods GatheringPeriodsDTO `json:"periods"`
}

// GatheringPeriodsDTO has each period up to now. Days are local, and today is one
// of them.
type GatheringPeriodsDTO struct {
	Session GatheringPeriodDTO `json:"session"` // the last play session
	Today   GatheringPeriodDTO `json:"today"`
	Week    GatheringPeriodDTO `json:"week"`  // 7 days
	Month   GatheringPeriodDTO `json:"month"` // 30 days
	All     GatheringPeriodDTO `json:"all"`
}

// GatheringPeriodDTO has the totals of a period, and the same by resource and by
// map, both with the most valuable first.
type GatheringPeriodDTO struct {
	GatheringTotalsDTO
	Resources []GatheringGroupDTO `json:"resources"`
	Maps      []GatheringGroupDTO `json:"maps"`
}

// GatheringGroupDTO is one resource or one map.
type GatheringGroupDTO struct {
	ID   string `json:"id"` // unique name, cluster index or kind of map; empty when unknown
	Name string `json:"name"`
	GatheringTotalsDTO
}

// GatheringTotalsDTO adds up harvests. Bonus and Premium are parts of Amount.
type GatheringTotalsDTO struct {
	Harvests int64 `json:"harvests"`
	Amount   int64 `json:"amount"`
	Bonus    int64 `json:"bonus"`
	Premium  int64 `json:"premium"`
	Value    int64 `json:"value"` // silver
	// Unvalued is the part of Amount without a known value.
	Unvalued int64 `json:"unvalued"`
	// ActiveMs is the time from the first to the last harvest, without the long
	// pauses.
	ActiveMs int64 `json:"active_ms"`
}

// GetGathering returns what every character gathered. Like GetProgress, it reads
// files, so it is not part of the snapshot.
func (s *Service) GetGathering() (GatheringDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return GatheringDTO{}, errors.New("gui: session not started")
	}
	characters, err := sess.Gathering()
	started, played := sess.LastPlaySession()
	return toGatheringDTO(characters, err, time.Now(), started, played, sess.ItemName), nil
}

func toGatheringDTO(characters []session.CharacterGathering, err error, now, started time.Time, played bool,
	itemName func(string) string,
) GatheringDTO {
	out := GatheringDTO{Characters: make([]CharacterGatheringDTO, 0, len(characters))}
	if err != nil {
		out.Error = err.Error()
	}
	year, month, day := now.Local().Date()
	midnight := func(daysAgo int) time.Time { return time.Date(year, month, day-daysAgo, 0, 0, 0, 0, time.Local) }
	for _, c := range characters {
		records := slices.Clone(c.Records) // sorted, in case the clock was set back
		slices.SortStableFunc(records, func(a, b handlers.Gathering) int { return a.First.Compare(b.First) })
		from := func(start time.Time) GatheringPeriodDTO {
			i, _ := slices.BinarySearchFunc(records, start, func(g handlers.Gathering, t time.Time) int {
				return g.First.Compare(t)
			})
			return toPeriodDTO(records[i:], itemName)
		}
		dto := CharacterGatheringDTO{
			Name: c.Name, Server: c.Server.String(), Current: c.Current,
			Periods: GatheringPeriodsDTO{
				Session: toPeriodDTO(nil, itemName),
				Today:   from(midnight(0)),
				Week:    from(midnight(6)),
				Month:   from(midnight(29)),
				All:     toPeriodDTO(records, itemName),
			},
		}
		if len(records) > 0 {
			dto.Since = records[0].First
		}
		if played {
			dto.Periods.Session = from(started)
		}
		out.Characters = append(out.Characters, dto)
	}
	return out
}

func toPeriodDTO(records []handlers.Gathering, itemName func(string) string) GatheringPeriodDTO {
	return GatheringPeriodDTO{
		GatheringTotalsDTO: toTotalsDTO(records),
		Resources:          toGroupDTOs(records, func(g handlers.Gathering) string { return g.Item }, itemName),
		Maps:               toGroupDTOs(records, func(g handlers.Gathering) string { return mapGroup(g.Map) }, handlers.ClusterDisplay),
	}
}

// mapGroup puts all visits to one kind of map together, when the game makes a new
// map for each visit, such as a dungeon. Other maps are a group of their own.
func mapGroup(index string) string {
	if kind := handlers.ParseMapType(index); kind != handlers.MapTypeUnknown && kind != handlers.MapTypeStaticDungeon {
		return kind.String()
	}
	return index
}

func toGroupDTOs(records []handlers.Gathering, id func(handlers.Gathering) string, name func(string) string) []GatheringGroupDTO {
	groups := make(map[string][]handlers.Gathering)
	for _, g := range records {
		groups[id(g)] = append(groups[id(g)], g)
	}
	out := make([]GatheringGroupDTO, 0, len(groups))
	for key, group := range groups {
		out = append(out, GatheringGroupDTO{ID: key, Name: name(key), GatheringTotalsDTO: toTotalsDTO(group)})
	}
	slices.SortFunc(out, func(a, b GatheringGroupDTO) int {
		return cmp.Or(cmp.Compare(b.Value, a.Value), cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// toTotalsDTO adds up records, which are in the order they began.
func toTotalsDTO(records []handlers.Gathering) GatheringTotalsDTO {
	var t GatheringTotalsDTO
	var value int64
	var active activeTime
	for _, g := range records {
		t.Harvests += g.Harvests
		t.Amount += g.Amount
		t.Bonus += g.Bonus
		t.Premium += g.Premium
		value += g.Value
		if g.Value == 0 {
			t.Unvalued += g.Amount
		}
		active.add(g.First, g.Last, handlers.GatheringGap)
	}
	t.Value = value / 10000
	t.ActiveMs = active.total().Milliseconds()
	return t
}

// activeTime adds up the time of records, in the order they began. Records of
// several items overlap, and their time counts once.
type activeTime struct {
	sum        time.Duration
	start, end time.Time
}

// add counts a record, and the time since the one before when it is less than gap.
func (a *activeTime) add(first, last time.Time, gap time.Duration) {
	if a.start.IsZero() || first.Sub(a.end) >= gap {
		a.sum += a.end.Sub(a.start)
		a.start, a.end = first, last
	} else if last.After(a.end) {
		a.end = last
	}
}

func (a *activeTime) total() time.Duration { return a.sum + a.end.Sub(a.start) }
