package gui

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// maxLootRecords bounds the records of each character that the page gets, since it
// asks for them every few seconds.
const maxLootRecords = 500

// LootDTO carries what every character took from bags and chests, and saw others take.
// Error tells which histories could not be read; the rest is still there.
type LootDTO struct {
	Characters []CharacterLootDTO `json:"characters"`
	Error      string             `json:"error"`
}

// CharacterLootDTO is what one character took.
type CharacterLootDTO struct {
	Name    string `json:"name"`
	Server  string `json:"server"`
	Current bool   `json:"current"`
	LootListDTO
	// Others is what the character saw others take, without a known value.
	Others LootListDTO `json:"others"`
}

// LootListDTO has records and their totals. Without records Since is not a time.
type LootListDTO struct {
	Since time.Time `json:"since"` // the first item kept
	// Periods has the totals of each period that the page offers.
	Periods LootPeriodsDTO `json:"periods"`
	// Records has the last taken ones first. Those of a period are at the start, and
	// may be cut by maxLootRecords.
	Records []LootRecordDTO `json:"records"`
}

// LootPeriodsDTO has each period up to now, as in GatheringPeriodsDTO.
type LootPeriodsDTO struct {
	Session LootTotalsDTO `json:"session"`
	Today   LootTotalsDTO `json:"today"`
	Week    LootTotalsDTO `json:"week"`
	Month   LootTotalsDTO `json:"month"`
	All     LootTotalsDTO `json:"all"`
}

// LootTotalsDTO adds up the records of a period.
type LootTotalsDTO struct {
	Records int   `json:"records"`
	Amount  int64 `json:"amount"`
	Value   int64 `json:"value"` // silver
	// Unvalued is the part of Amount without a known value.
	Unvalued int64 `json:"unvalued"`
	// ActiveMs is the time from the first to the last item, without the long pauses.
	ActiveMs int64 `json:"active_ms"`
	// Best is the item worth the most by itself, or null when no value is known.
	Best *LootBestDTO `json:"best"`
	// Takers has who took the items, the ones with the most first. It is empty in the
	// character's own loot.
	Takers []LootTakerDTO `json:"takers"`
}

// LootTakerDTO is what one person took.
type LootTakerDTO struct {
	Name     string    `json:"name"`
	Guild    string    `json:"guild"`    // the last known, empty without one
	Alliance string    `json:"alliance"` // like Guild
	Amount   int64     `json:"amount"`
	Last     time.Time `json:"last"`
}

// LootBestDTO is an item with the value of one.
type LootBestDTO struct {
	Name  string `json:"name"`
	Value int64  `json:"value"` // silver
}

// LootRecordDTO is one item taken from one kind of source on one map.
type LootRecordDTO struct {
	By         string    `json:"by"`          // who took it, empty in the character's own loot
	ByGuild    string    `json:"by_guild"`    // empty when there is none or it is not known
	ByAlliance string    `json:"by_alliance"` // like ByGuild
	Item       string    `json:"item"`        // unique name
	ItemName   string    `json:"item_name"`
	Quality    int64     `json:"quality"` // 1 to 5, or 0 for items without one
	From       string    `json:"from"`    // as the game sends it
	FromName   string    `json:"from_name"`
	Map        string    `json:"map"` // cluster index, empty when unknown
	MapName    string    `json:"map_name"`
	First      time.Time `json:"first"`
	Last       time.Time `json:"last"`
	Amount     int64     `json:"amount"`
	Value      int64     `json:"value"` // silver, for Amount
	Valued     bool      `json:"valued"`
}

// GetLoot returns what every character took. Like GetProgress, it reads files, so it
// is not part of the snapshot.
func (s *Service) GetLoot() (LootDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return LootDTO{}, errors.New("gui: session not started")
	}
	characters, err := sess.Loot()
	started, played := sess.LastPlaySession()
	return toLootDTO(characters, err, time.Now(), started, played, sess.ItemName, sess.SourceName), nil
}

func toLootDTO(characters []session.CharacterLoot, err error, now, started time.Time, played bool,
	itemName, sourceName func(string) string,
) LootDTO {
	out := LootDTO{Characters: make([]CharacterLootDTO, 0, len(characters))}
	if err != nil {
		out.Error = err.Error()
	}
	year, month, day := now.Local().Date()
	midnight := func(daysAgo int) time.Time { return time.Date(year, month, day-daysAgo, 0, 0, 0, 0, time.Local) }
	list := func(records []handlers.Loot) LootListDTO {
		records = slices.Clone(records) // sorted, in case the clock was set back
		slices.SortStableFunc(records, func(a, b handlers.Loot) int { return a.First.Compare(b.First) })
		from := func(start time.Time) LootTotalsDTO {
			i, _ := slices.BinarySearchFunc(records, start, func(l handlers.Loot, t time.Time) int {
				return l.First.Compare(t)
			})
			return toLootTotalsDTO(records[i:], itemName)
		}
		dto := LootListDTO{
			Periods: LootPeriodsDTO{
				Session: toLootTotalsDTO(nil, itemName),
				Today:   from(midnight(0)),
				Week:    from(midnight(6)),
				Month:   from(midnight(29)),
				All:     toLootTotalsDTO(records, itemName),
			},
			Records: make([]LootRecordDTO, 0, min(len(records), maxLootRecords)),
		}
		if len(records) > 0 {
			dto.Since = records[0].First
		}
		if played {
			dto.Periods.Session = from(started)
		}
		// A record never goes from one day or play session to the next, so this order
		// keeps the ones of each period together.
		slices.SortStableFunc(records, func(a, b handlers.Loot) int { return b.Last.Compare(a.Last) })
		for _, l := range records[:min(len(records), maxLootRecords)] {
			dto.Records = append(dto.Records, LootRecordDTO{
				By: l.By, ByGuild: l.ByGuild, ByAlliance: l.ByAlliance,
				Item: l.Item, ItemName: itemName(l.Item), Quality: l.Quality,
				From: l.From, FromName: sourceName(l.From),
				Map: l.Map, MapName: handlers.MapDisplay(l.Map),
				First: l.First, Last: l.Last,
				Amount: l.Amount, Value: l.Value / 10000, Valued: l.Value > 0,
			})
		}
		return dto
	}
	for _, c := range characters {
		out.Characters = append(out.Characters, CharacterLootDTO{
			Name: c.Name, Server: c.Server.String(), Current: c.Current,
			LootListDTO: list(c.Records), Others: list(c.Others),
		})
	}
	return out
}

// toLootTotalsDTO adds up records, which are in the order they began.
func toLootTotalsDTO(records []handlers.Loot, itemName func(string) string) LootTotalsDTO {
	t := LootTotalsDTO{Records: len(records), Takers: []LootTakerDTO{}}
	takers := make(map[string]int) // where each one is in t.Takers
	var value, best int64
	var bestItem string
	var active activeTime
	for _, l := range records {
		t.Amount += l.Amount
		value += l.Value
		if l.Value == 0 {
			t.Unvalued += l.Amount
		} else if one := l.Value / max(1, l.Amount); one > best {
			best, bestItem = one, l.Item
		}
		active.add(l.First, l.Last, handlers.LootGap)
		if l.By == "" {
			continue
		}
		i, ok := takers[l.By]
		if !ok {
			i = len(t.Takers)
			takers[l.By] = i
			t.Takers = append(t.Takers, LootTakerDTO{Name: l.By})
		}
		t.Takers[i].Amount += l.Amount
		if l.ByGuild != "" {
			t.Takers[i].Guild, t.Takers[i].Alliance = l.ByGuild, l.ByAlliance
		}
		if l.Last.After(t.Takers[i].Last) {
			t.Takers[i].Last = l.Last
		}
	}
	slices.SortFunc(t.Takers, func(a, b LootTakerDTO) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Name, b.Name))
	})
	t.Value = value / 10000
	t.ActiveMs = active.total().Milliseconds()
	if best > 0 {
		t.Best = &LootBestDTO{Name: itemName(bestItem), Value: best / 10000}
	}
	return t
}
