package handlers

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// gatheringGap is how long a character may stop gathering a resource on a map
// before the next harvest starts another record.
const gatheringGap = 10 * time.Minute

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
}

// gatheringHistory has what each character of one server gathered, in the order
// it began.
type gatheringHistory struct {
	mu         sync.Mutex
	characters map[string][]Gathering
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
		if pause := now.Sub(r.Last); pause < 0 || pause >= gatheringGap {
			break
		}
		r.Last = now
		r.Harvests++
		r.Amount += g.Amount
		r.Bonus += g.Bonus
		r.Premium += g.Premium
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

func (f *gatheringHistory) replace(characters map[string][]Gathering) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.characters = characters
}

// setLocalObject keeps the number of the local player on the current map. The
// caller holds fameMu.
func (h *AlbionHandler) setLocalObject(params photon.Params) {
	if object := number(params, 0); object != 0 {
		h.localObject = object
	}
}

// forgetLocalObject comes before a map change, since objects have other numbers on
// the new map. Without ours, no harvest is kept until the player and the map have
// both changed.
func (h *AlbionHandler) forgetLocalObject() {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.localObject = 0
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
	id := int(number(params, 4))
	item := fmt.Sprintf("#%d", id)
	if db := h.itemDB.Load(); db != nil {
		if info, ok := db.GetByID(id); ok {
			item = info.UniqueName
		}
	}
	h.gathering.add(name, Gathering{
		Item: item, Map: h.GetCurrentZone().ClusterIndex, First: h.nowFunc(),
		Amount: amount, Bonus: bonus, Premium: premium,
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

// LoadGathering restores what was gathered from path. A missing file is an empty
// history. A file that cannot be read is kept aside, as in LoadFameHistory.
func (h *AlbionHandler) LoadGathering(path string) error {
	f, err := storage.Load[gatheringFile](path)
	if err != nil {
		return h.keepAside(path, err)
	}
	h.gathering.replace(f.Characters)
	return nil
}
