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
	// Others is what the character saw others take. The value of some is not known.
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
	// BlackMarketItems is the part of Amount that is worth more on the Black Market than
	// in Value, and BlackMarketGain how much more, in silver.
	BlackMarketItems int64 `json:"black_market_items"`
	BlackMarketGain  int64 `json:"black_market_gain"`
	// ActiveMs is the time from the first to the last item, without the long pauses.
	ActiveMs int64 `json:"active_ms"`
	// Best is the item worth the most by itself, or null when no value is known.
	Best *LootBestDTO `json:"best"`
	// Takers has who took the items, the ones with the most first. What the party took
	// without a known name is together, as one without a name. It is empty in the
	// character's own loot.
	Takers []LootTakerDTO `json:"takers"`
}

// LootTakerDTO is what one person took.
type LootTakerDTO struct {
	Name     string    `json:"name"`
	Guild    string    `json:"guild"`    // the last known, empty without one
	Alliance string    `json:"alliance"` // like Guild
	Amount   int64     `json:"amount"`
	Value    int64     `json:"value"`    // silver
	Unvalued int64     `json:"unvalued"` // the part of Amount without a known value
	Last     time.Time `json:"last"`
}

// LootBestDTO is an item with the value of one.
type LootBestDTO struct {
	Name  string `json:"name"`
	Value int64  `json:"value"` // silver
}

// LootRecordDTO is one item taken from one kind of source on one map.
type LootRecordDTO struct {
	// By is who took it. It is empty in the character's own loot, and in the loot of
	// others for someone of the party who is not known.
	By         string    `json:"by"`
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
	// BlackMarket is like Value, for a sale on the Black Market, 0 when it is not known.
	BlackMarket int64 `json:"black_market"`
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
	list := func(records []handlers.Loot) LootListDTO {
		records = sortedLoot(records)
		of := func(period string) LootTotalsDTO {
			return toLootTotalsDTO(lootOfPeriod(records, period, now, started, played), itemName)
		}
		dto := LootListDTO{
			Periods: LootPeriodsDTO{
				Session: of("session"),
				Today:   of("today"),
				Week:    of("week"),
				Month:   of("month"),
				All:     of("all"),
			},
			Records: make([]LootRecordDTO, 0, min(len(records), maxLootRecords)),
		}
		if len(records) > 0 {
			dto.Since = records[0].First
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
				BlackMarket: l.BlackMarket / 10000,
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

// sortedLoot returns a copy in the order of First, which the clock may have broken when
// it was set back.
func sortedLoot(records []handlers.Loot) []handlers.Loot {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b handlers.Loot) int { return a.First.Compare(b.First) })
	return records
}

// lootOfPeriod returns the part of records that began in period, which is named as in
// LootPeriodsDTO. records are in the order of First. An unknown period has none.
func lootOfPeriod(records []handlers.Loot, period string, now, started time.Time, played bool) []handlers.Loot {
	year, month, day := now.Local().Date()
	midnight := func(daysAgo int) time.Time { return time.Date(year, month, day-daysAgo, 0, 0, 0, 0, time.Local) }
	var start time.Time
	switch {
	case period == "session" && played:
		start = started
	case period == "today":
		start = midnight(0)
	case period == "week":
		start = midnight(6)
	case period == "month":
		start = midnight(29)
	case period == "all":
		return records
	default:
		return nil
	}
	i, _ := slices.BinarySearchFunc(records, start, func(l handlers.Loot, t time.Time) int {
		return l.First.Compare(t)
	})
	return records[i:]
}

// toLootTotalsDTO adds up records, which are in the order they began.
func toLootTotalsDTO(records []handlers.Loot, itemName func(string) string) LootTotalsDTO {
	t := LootTotalsDTO{Records: len(records), Takers: []LootTakerDTO{}}
	takers := make(map[string]int) // where each one is in t.Takers
	var value, best, gain int64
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
		if l.Value > 0 && l.BlackMarket > l.Value {
			t.BlackMarketItems += l.Amount
			gain += l.BlackMarket - l.Value
		}
		active.add(l.First, l.Last, handlers.LootGap)
		if l.By == "" && !l.Party {
			continue
		}
		i, ok := takers[l.By]
		if !ok {
			i = len(t.Takers)
			takers[l.By] = i
			t.Takers = append(t.Takers, LootTakerDTO{Name: l.By})
		}
		t.Takers[i].Amount += l.Amount
		t.Takers[i].Value += l.Value // in silver at the end, to round only once
		if l.Value == 0 {
			t.Takers[i].Unvalued += l.Amount
		}
		if l.ByGuild != "" {
			t.Takers[i].Guild, t.Takers[i].Alliance = l.ByGuild, l.ByAlliance
		}
		if l.Last.After(t.Takers[i].Last) {
			t.Takers[i].Last = l.Last
		}
	}
	for i := range t.Takers {
		t.Takers[i].Value /= 10000
	}
	slices.SortFunc(t.Takers, func(a, b LootTakerDTO) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.Name, b.Name))
	})
	t.Value, t.BlackMarketGain = value/10000, gain/10000
	t.ActiveMs = active.total().Milliseconds()
	if best > 0 {
		t.Best = &LootBestDTO{Name: itemName(bestItem), Value: best / 10000}
	}
	return t
}
