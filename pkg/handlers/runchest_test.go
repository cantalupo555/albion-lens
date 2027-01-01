package handlers

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The messages have the form of a recording of a solo dungeon.

func seeChest(h *AlbionHandler, object int32, name string) {
	sendEvent(h, events.EventNewLootChest, photon.MapParams{0: object, 3: name, 21: int16(-1)})
}

// chestState has no rarity for the lowest one.
func chestState(h *AlbionHandler, object int32, state byte, rarity any) {
	params := photon.MapParams{0: object, 1: state}
	if rarity != nil {
		params[13] = rarity
	}
	sendEvent(h, events.EventUpdateLootChest, params)
}

func takeFromOpen(h *AlbionHandler, object int32, stacks ...int32) {
	openContainer(h, object, stacks...)
	amounts := make([]byte, len(stacks))
	for i := range amounts {
		amounts[i] = 2
	}
	takeAll(h, amounts, stacks...)
	containerState(h, bagID, []byte{0})
	sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
}

func TestDungeonChests(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	h.LoadGameData(&gamedata.Data{})
	const solo, boss = "KEEPER_SOLO_CHEST_STANDARD", "KEEPER_SOLO_CHEST_BOSS_RARE"
	describeStack(h, 11, 190, 2, int32(8847709))
	describeStack(h, 12, 255, 2, nil) // without a value
	describeStack(h, 13, 190, 2, int32(8847709))

	seeChest(h, 5, solo)
	takeFromOpen(h, 5, 11) // before the dungeon
	enterFrom(h, "@RANDOMDUNGEON@a", "3205")
	describeStack(h, 11, 190, 2, int32(8847709))
	describeStack(h, 12, 255, 2, nil)
	describeStack(h, 13, 190, 2, int32(8847709))
	seeChest(h, 5, solo)
	seeChest(h, 6, boss)
	seeChest(h, 7, solo) // never opened
	chestState(h, 6, 6, byte(2))
	chestState(h, 7, 6, byte(3))
	if got := h.GetActiveDungeon().Chests; len(got) != 0 {
		t.Fatalf("chests in sight are kept: %+v", got)
	}
	chestState(h, 7, 7, byte(3)) // by someone else
	if got := h.GetActiveDungeon().Chests; len(got) != 0 {
		t.Fatalf("the chest of someone else is kept: %+v", got)
	}

	chestState(h, 5, 7, nil)
	takeFromOpen(h, 5, 11, 12)
	seeChest(h, 5, solo) // back in sight
	takeFromOpen(h, 5, 13)
	dropBag(h, 8, mobName)
	describeStack(h, 14, 190, 2, int32(8847709))
	takeFromOpen(h, 8, 14)
	chestState(h, 6, 7, byte(2))
	seeChest(h, 6, boss)
	openContainer(h, 6, 15)

	item, other := h.uniqueName(190), h.uniqueName(255)
	want := []RunChest{
		{Name: solo, Rarity: 0, OpenedAt: now, Items: []RunItem{{Item: item, Amount: 4, Value: 4 * 8847709}, {Item: other, Amount: 2}}},
		{Name: boss, Rarity: 2, OpenedAt: now},
	}
	check := func(when string, got []RunChest, want []RunChest) {
		t.Helper()
		got = append([]RunChest(nil), got...)
		for i := range got {
			got[i].key = ""
			if got[i].OpenedAt.Equal(now) {
				got[i].OpenedAt = now // a file has no name for the time zone
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v\nwant %+v", when, got, want)
		}
	}
	seen := h.GetActiveDungeon().Chests
	check("active", seen, want)
	check("by its time", h.RunChests(now), want)
	if want[0].Boss() || !want[1].Boss() {
		t.Error("the wrong chest is of a boss")
	}

	enterFrom(h, "@RANDOMDUNGEON@b", "@RANDOMDUNGEON@a") // where 5 is another chest
	describeStack(h, 11, 190, 2, int32(8847709))
	seeChest(h, 5, solo)
	chestState(h, 5, 6, byte(1))
	takeFromOpen(h, 5, 11) // it was not seen open
	want = append(want, RunChest{Name: solo, Rarity: -1, OpenedAt: now, Items: []RunItem{{Item: item, Amount: 2, Value: 2 * 8847709}}})
	dropBag(h, 9, mobName)
	chestState(h, 9, 7, byte(1))
	openContainer(h, 9, 17) // not a chest
	seeChest(h, 10, boss)
	chestState(h, 10, 8, byte(3))
	openContainer(h, 10, 18)
	want = append(want, RunChest{Name: boss, Rarity: 3, OpenedAt: now})
	check("on the next floor", h.GetActiveDungeon().Chests, want)
	check("the copy from before", seen, want[:2])

	enterFrom(h, "3205", "@RANDOMDUNGEON@b")
	seeChest(h, 5, solo)
	openContainer(h, 5, 16) // outside
	check("finished", h.RunChests(now), want)
	if got := h.RunChests(now.Add(1)); got != nil {
		t.Errorf("chests of no run = %+v", got)
	}

	path := filepath.Join(t.TempDir(), "runs.json")
	if err := h.SaveDungeonRuns(path); err != nil {
		t.Fatal(err)
	}
	h = NewAlbionHandler()
	if err := h.LoadDungeonRuns(path); err != nil {
		t.Fatal(err)
	}
	check("saved", h.RunChests(now), want)
}

func TestRunItems(t *testing.T) {
	var c RunChest
	for _, item := range []RunItem{
		{"A", 1, 2, 20, 0}, {"A", 1, 3, 30, 0}, {"A", 2, 1, 10, 0}, {"A", 1, 4, 0, 0}, {"B", 1, 1, 10, 0}, {"A", 1, 5, 0, 0},
		{"B", 1, 1, 10, 7}, {"B", 1, 2, 20, 14},
	} {
		c.add(item)
	}
	want := []RunItem{{"A", 1, 5, 50, 0}, {"A", 2, 1, 10, 0}, {"A", 1, 9, 0, 0}, {"B", 1, 1, 10, 0}, {"B", 1, 3, 30, 21}}
	if !reflect.DeepEqual(c.Items, want) {
		t.Errorf("items = %+v", c.Items)
	}
}

// The values are for all that was taken, and only what is worth more there is a gain.
func TestRunBlackMarket(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	enterFrom(h, "@RANDOMDUNGEON@a", "3205")
	seeChest(h, 5, "SOLO_CHEST")
	chestState(h, 5, 7, byte(0))
	for i, values := range [][2]int32{{50000, 70000}, {50000, 30000}, {0, 90000}, {50000, 0}} {
		sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: int32(11 + i), 1: int16(10 + i), 2: byte(3), 4: values[0], 5: values[1], 7: byte(1)})
	}
	takeFromOpen(h, 5, 11, 12, 13, 14)
	r := h.GetActiveDungeon()
	if r.BlackMarketGain != 40000 {
		t.Errorf("gain = %d, want 40000", r.BlackMarketGain)
	}
	if len(r.Chests) != 1 {
		t.Fatalf("chests = %+v", r.Chests)
	}
	want := []RunItem{{"#10", 1, 2, 100000, 140000}, {"#11", 1, 2, 100000, 60000}, {"#12", 1, 2, 0, 180000}, {"#13", 1, 2, 100000, 0}}
	if !reflect.DeepEqual(r.Chests[0].Items, want) {
		t.Errorf("items = %+v, want %+v", r.Chests[0].Items, want)
	}

	// Files that are already saved need the same names.
	h.ExitDungeon(now)
	path := filepath.Join(t.TempDir(), "runs.json")
	if err := h.SaveDungeonRuns(path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, count := range map[string]int{`"black_market_gain": 40000`: 1, `"black_market": 140000`: 1, `"black_market":`: 3} {
		if got := strings.Count(string(saved), key); got != count {
			t.Errorf("%s is there %d times, want %d, in %s", key, got, count, saved)
		}
	}
	loaded := NewAlbionHandler()
	if err := loaded.LoadDungeonRuns(path); err != nil {
		t.Fatal(err)
	}
	runs := loaded.GetDungeonRuns()
	if len(runs) != 1 || runs[0].BlackMarketGain != 40000 || len(runs[0].Chests) != 1 || !reflect.DeepEqual(runs[0].Chests[0].Items, want) {
		t.Errorf("loaded = %+v", runs)
	}
}

// The active run changes while its copies are read.
func TestDungeonChestsAreCopied(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	enterFrom(h, "@RANDOMDUNGEON@a", "3205")
	seeChest(h, 5, "SOLO_CHEST")
	describeStack(h, 11, 190, 2, int32(10))
	describeStack(h, 12, 190, 2, int32(10))
	takeFromOpen(h, 5, 11)
	before := h.GetActiveDungeon().Chests[0].Items[0].Amount
	seen, byTime := h.GetActiveDungeon().Chests, h.RunChests(now)
	takeFromOpen(h, 5, 12)
	if got := h.GetActiveDungeon().Chests[0].Items[0].Amount; before != 2 || got != 4 || seen[0].Items[0].Amount != 2 || byTime[0].Items[0].Amount != 2 {
		t.Errorf("before %d, copy %d, now %d", before, seen[0].Items[0].Amount, got)
	}
}
