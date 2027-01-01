package handlers

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/items"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// GatheringGap is how long a character may stop gathering a resource on a map
// before the next harvest starts another record.
const GatheringGap = 10 * time.Minute

// Gathering is the harvests of one resource on one map, without a long pause.
type Gathering struct {
	Item  string    `json:"item"` // unique name, or "#979" when it is not known
	Map   string    `json:"map"`  // cluster index, empty when it is not known
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
	// Harvests is how many times the resource was hit.
	Harvests int64 `json:"harvests"`
	// Amount is what these gave in all, with both bonuses.
	Amount int64 `json:"amount"`
	// Bonus is the part of Amount from the yield of tools, food and so on.
	Bonus int64 `json:"bonus,omitempty"`
	// Premium is the part of Amount that Premium added.
	Premium int64 `json:"premium,omitempty"`
	// Value is the game's estimate for Amount at the time, in ten-thousandths of
	// silver, 0 when it is not known.
	Value int64 `json:"value,omitempty"`
}

// gatheringHistory has what each character of one server gathered, in the order
// it began.
type gatheringHistory struct {
	mu         sync.Mutex
	characters map[string][]Gathering
	// newFrom keeps older records as they are, so that each play session has its
	// own.
	newFrom time.Time
}

// gatheringFile is the on-disk form.
type gatheringFile struct {
	Characters map[string][]Gathering `json:"characters"`
}

// add books one harvest. g has its values, and First is when it ended.
func (f *gatheringHistory) add(name string, g Gathering) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := g.First
	g.Last, g.Harvests = now, 1
	records := f.characters[name]
	// Resources take turns on a map, so the record may not be the last one. Each
	// day has its own records, for the totals by day.
	for i := len(records) - 1; i >= 0 && sameDay(records[i].First, now); i-- {
		r := &records[i]
		if r.Item != g.Item || r.Map != g.Map {
			continue
		}
		if pause := now.Sub(r.Last); pause < 0 || pause >= GatheringGap || r.First.Before(f.newFrom) {
			break
		}
		r.Last = now
		r.Harvests++
		r.Amount += g.Amount
		r.Bonus += g.Bonus
		r.Premium += g.Premium
		r.Value += g.Value
		return
	}
	if f.characters == nil {
		f.characters = make(map[string][]Gathering)
	}
	f.characters[name] = append(records, g)
}

func sameDay(a, b time.Time) bool {
	return a.Local().Format(time.DateOnly) == b.Local().Format(time.DateOnly)
}

// snapshot returns a copy that shares nothing with the history.
func (f *gatheringHistory) snapshot() map[string][]Gathering {
	f.mu.Lock()
	defer f.mu.Unlock()
	characters := maps.Clone(f.characters)
	for name, records := range characters {
		characters[name] = slices.Clone(records)
	}
	return characters
}

func (f *gatheringHistory) replace(characters map[string][]Gathering, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.characters, f.newFrom = characters, now
}

// SplitGathering makes the next harvests start new records, for a new play
// session.
func (h *AlbionHandler) SplitGathering() {
	h.gathering.mu.Lock()
	defer h.gathering.mu.Unlock()
	h.gathering.newFrom = h.nowFunc()
}

// handleItemValue keeps the estimated market value that comes with each stack of
// items: [1] is the item and [4] the value of one. The stack that a harvest goes
// to is sent just before the harvest ends.
func (h *AlbionHandler) handleItemValue(params photon.Params) {
	item, value := number(params, 1), number(params, 4)
	if value <= 0 {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.itemValues == nil {
		h.itemValues = make(map[int64]int64)
	}
	h.itemValues[item] = value
}

// uniqueName returns the unique name of an item, or its number when the item is not
// known.
func (h *AlbionHandler) uniqueName(id int64) string {
	if db := h.itemDB.Load(); db != nil {
		if info, ok := db.GetByID(int(id)); ok {
			return info.UniqueName
		}
	}
	return fmt.Sprintf("#%d", id)
}

// ItemName returns the name that players know for the unique name of an item.
func (h *AlbionHandler) ItemName(unique string) string {
	if db := h.itemDB.Load(); db != nil {
		if info, ok := db.GetByUniqueName(unique); ok {
			return db.GetItemName(info.Index)
		}
	}
	return unique
}

// MarketCategories returns the menu of the market, which the caller must not change.
func (h *AlbionHandler) MarketCategories() []gamedata.Category {
	if categories := h.categories.Load(); categories != nil {
		return *categories
	}
	return nil
}

// SearchItems returns up to limit items of the game, as in items.ItemDatabase.Search.
func (h *AlbionHandler) SearchItems(q items.Query, limit int) []items.ItemInfo {
	if db := h.itemDB.Load(); db != nil {
		return db.Search(q, limit)
	}
	return nil
}

// setLocalObject keeps the number of the local player on the current map. The
// caller holds fameMu.
func (h *AlbionHandler) setLocalObject(params photon.Params) {
	if object := number(params, 0); object != 0 {
		h.localObject = object
	}
}

// forgetLocalObject comes before a map change, since objects have other numbers on
// the new map. It also forgets the bags and items of the old one, and rotates the
// remembered character names into the previous-map cache. Without our object, no
// harvest is kept until the player and the map have both changed.
func (h *AlbionHandler) forgetLocalObject() {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.localObject = 0
	h.decideOldLocked(true)
	h.looting = lootTracker{}
	h.mists.changeMap()
	h.players.changeMap()
	h.party.changeMap()
	h.damage.changeMap(h.nowFunc())
	if h.damageResetOnMap.Load() {
		h.damage.reset(h.nowFunc())
	}
}

// handleHarvest keeps a harvest of the local player. Those of nearby players
// arrive too, with another object in [0]. After a start in the middle of a map,
// the first fame or the next map tells which object is ours.
func (h *AlbionHandler) handleHarvest(params photon.Params) {
	h.fameMu.Lock() // a server switch must not happen halfway
	defer h.fameMu.Unlock()
	name, object := h.GetLocalPlayer(), number(params, 0)
	if name == "" || object == 0 || object != h.localObject {
		return
	}
	bonus, premium := max(0, number(params, 6)), max(0, number(params, 7))
	amount := max(0, number(params, 5)) + bonus + premium
	if amount == 0 {
		return
	}
	// The server sends a packet again when it does not know that it arrived. Each
	// harvest has its own end, to a ten-millionth of a second, in [2].
	if end := number(params, 2); end != 0 {
		if slices.Contains(h.harvestEnds[:], end) {
			return
		}
		copy(h.harvestEnds[1:], h.harvestEnds[:])
		h.harvestEnds[0] = end
	}
	id := number(params, 4)
	h.gathering.add(name, Gathering{
		Item: h.uniqueName(id), Map: h.GetCurrentZone().ClusterIndex, First: h.nowFunc(),
		Amount: amount, Bonus: bonus, Premium: premium, Value: amount * h.itemValues[id],
	})
}

// GatheringHistory returns a copy of what each character of the active server
// gathered, by name and in the order it began.
func (h *AlbionHandler) GatheringHistory() map[string][]Gathering {
	return h.gathering.snapshot()
}

// SaveGathering writes what was gathered to path.
func (h *AlbionHandler) SaveGathering(path string) error {
	return storage.Save(path, gatheringFile{Characters: h.gathering.snapshot()})
}

// ReadGathering returns what is stored in path, and nothing when there is no such
// file. Unlike LoadGathering it changes nothing.
func ReadGathering(path string) (map[string][]Gathering, error) {
	f, err := storage.Load[gatheringFile](path)
	return f.Characters, err
}

// LoadGathering restores what was gathered from path. A missing file is an empty
// history. A file that cannot be read is kept aside, as in LoadFameHistory.
func (h *AlbionHandler) LoadGathering(path string) error {
	characters, err := ReadGathering(path)
	if err != nil {
		return h.keepAside(path, err)
	}
	h.gathering.replace(characters, h.nowFunc())
	return nil
}
