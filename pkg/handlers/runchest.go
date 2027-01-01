package handlers

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// RunChest is a chest that the player opened in a dungeon run. The ones that they did
// not open are never kept.
type RunChest struct {
	Name string `json:"name"` // as the game sends it
	// Rarity goes from 0, common, to 3, legendary. It is -1 when it is not known.
	Rarity   int       `json:"rarity"`
	OpenedAt time.Time `json:"opened_at"`
	Items    []RunItem `json:"items,omitempty"` // that the player took

	key string
}

// RunItem is what the player took of one item.
type RunItem struct {
	Item    string `json:"item"` // as in Loot
	Quality int64  `json:"quality,omitempty"`
	Amount  int64  `json:"amount"`
	Value   int64  `json:"value,omitempty"` // of all, in ten-thousandths of silver, 0 when it is not known
	// BlackMarket is like Value, for a sale on the Black Market.
	BlackMarket int64 `json:"black_market,omitempty"`
}

// Boss tells whether the chest is the one of a boss.
func (c RunChest) Boss() bool { return strings.Contains(c.Name, "_BOSS") }

func (c *RunChest) add(item RunItem) {
	for i := range c.Items {
		r := &c.Items[i]
		if r.Item == item.Item && r.Quality == item.Quality && (r.Value == 0) == (item.Value == 0) &&
			(r.BlackMarket == 0) == (item.BlackMarket == 0) {
			r.Amount += item.Amount
			r.Value += item.Value
			r.BlackMarket += item.BlackMarket
			return
		}
	}
	c.Items = append(c.Items, item)
}

func (r *DungeonRun) findChest(key string) int {
	return slices.IndexFunc(r.Chests, func(c RunChest) bool { return c.key == key })
}

// The states of a chest. It is empty when the last item left it, also while it still
// belongs to the party. In the recordings, the end of that time did not change the state.
const (
	chestOpen  = 7
	chestEmpty = 8
)

// updateRarity keeps the rarity of the chest [0] once it is open, from [13]. The game
// leaves out the lowest one.
func (t *lootTracker) updateRarity(params photon.Params) {
	object := number(params, 0)
	if _, chest := t.rarities[object]; chest && number(params, 1) >= chestOpen {
		t.rarities[object] = int(number(params, 13))
	}
}

// openChestLocked counts the chest that the player looks into for the active run, once,
// and returns its key. The caller holds fameMu.
func (h *AlbionHandler) openChestLocked(object int64, name string) string {
	rarity, chest := h.looting.rarities[object]
	if !chest {
		return ""
	}
	// The numbers of objects are only good on one map.
	key := h.GetCurrentZone().ClusterIndex + "/" + strconv.FormatInt(object, 10)
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if r := h.activeRun; r != nil && r.findChest(key) < 0 {
		r.Chests = append(r.Chests, RunChest{Name: name, Rarity: rarity, OpenedAt: h.nowFunc(), key: key})
	}
	return key
}

// RunChests returns the chests of the run that began at that time.
func (h *AlbionHandler) RunChests(entered time.Time) []RunChest {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	for _, r := range slices.Backward(h.dungeonRuns) {
		if !r.EnteredAt.Equal(entered) {
			continue
		}
		if r == h.activeRun {
			return h.activeWithGainsLocked().Chests
		}
		return r.Chests
	}
	return nil
}
