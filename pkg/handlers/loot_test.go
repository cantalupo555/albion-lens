package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

var (
	bagID = []byte("the bag of a mob")
	ownID = []byte("the player's bag")
)

const mobName = "@MOB_KEEPER"

// The messages below have the form and the numbers of a recording where the player
// took all from two bags.

func dropBag(h *AlbionHandler, object int32, from string) {
	sendEvent(h, events.EventNewLoot, photon.MapParams{0: object, 3: from})
}

func describeStack(h *AlbionHandler, object int32, item int16, amount byte, value any) {
	// [7] is not a quality here, as in the messages of furniture and journals.
	sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: object, 1: item, 2: amount, 4: value, 7: byte(4)})
}

func openContainer(h *AlbionHandler, object int32, slots ...int32) {
	sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: object, 1: bagID, 3: slots, 5: byte(len(slots))})
}

func takeAll(h *AlbionHandler, amounts []byte, stacks ...int32) {
	h.OnRequest(1, photon.MapParams{0: bagID, 1: byte(2), 2: ownID, 3: byte(2), 4: stacks, 5: amounts, 253: int16(events.OperationInventoryMoveItems)})
}

func containerState(h *AlbionHandler, id []byte, slots any) {
	sendEvent(h, events.EventInventoryState, photon.MapParams{0: slots, 2: id, 3: byte(2)})
}

func moveOne(h *AlbionHandler, slot any, from, to []byte) {
	h.OnRequest(1, photon.MapParams{0: slot, 1: from, 2: byte(2), 3: byte(38), 4: to, 5: byte(2), 253: int16(events.OperationInventoryMoveItem)})
}

func putStack(h *AlbionHandler, object int32, id []byte) {
	sendEvent(h, events.EventInventoryPutItem, photon.MapParams{0: object, 1: byte(38), 2: id, 3: byte(2)})
}

func checkLoot(t *testing.T, h *AlbionHandler, want ...Loot) {
	t.Helper()
	got := h.LootHistory()["Hero"]
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i, l := range got {
		if !l.First.Equal(want[i].First) || !l.Last.Equal(want[i].Last) {
			t.Errorf("record %d from %v to %v, want %v to %v", i, l.First, l.Last, want[i].First, want[i].Last)
		}
		l.First, l.Last = want[i].First, want[i].Last
		if l != want[i] {
			t.Errorf("record %d = %+v, want %+v", i, l, want[i])
		}
	}
}

// checkCountedLoot also expects the counter to have the same items. It is not for
// histories read from a file, which the counter does not come from.
func checkCountedLoot(t *testing.T, h *AlbionHandler, want ...Loot) {
	t.Helper()
	checkLoot(t, h, want...)
	var amount int64
	for _, l := range want {
		amount += l.Amount
	}
	if counted := int64(h.GetTotalLoot()); counted != amount {
		t.Errorf("counted %d items, want %d", counted, amount)
	}
}

func TestLootTakeAll(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	dropBag(h, 114221, mobName)
	describeStack(h, 114222, 190, 2, int32(8847709))
	describeStack(h, 114223, 202, 1, int32(8928592))
	describeStack(h, 114226, 255, 13, nil) // without a value
	openContainer(h, 114221, 114222, 114223, 114226)
	takeAll(h, []byte{2, 1, 13}, 114222, 114223, 114226)
	checkCountedLoot(t, h) // not until the server agrees
	containerState(h, bagID, []byte{0, 0, 0})
	describeStack(h, 114222, 190, 2, int32(8847709))
	containerState(h, ownID, []int32{114079, 114222, 114223, 114226, 0})
	sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
	snap := h.TotalSnapshot()
	for period, got := range map[string]int64{
		"session": h.CurrentStats(now).Session.Loot,
		"day":     snap.Daily[now.Format("2006-01-02")].Loot,
		"hour":    snap.Hourly[now.Format("2006-01-02T15")].Loot,
	} {
		if got != 16 {
			t.Errorf("counted %d items in the %s, want 16", got, period)
		}
	}
	want := []Loot{
		{Item: "#190", From: mobName, Map: "3205", First: now, Last: now, Amount: 2, Value: 2 * 8847709},
		{Item: "#202", From: mobName, Map: "3205", First: now, Last: now, Amount: 1, Value: 8928592},
		{Item: "#255", From: mobName, Map: "3205", First: now, Last: now, Amount: 13},
	}
	checkCountedLoot(t, h, want...)

	// The second bag has empty slots, and one stack joins another in the bag.
	now = now.Add(3 * time.Minute)
	dropBag(h, 111907, mobName)
	describeStack(h, 111919, 205, 1, int32(5217010))
	describeStack(h, 111920, 202, 1, int32(8928592))
	openContainer(h, 111907, 0, 0, 111919, 111920, 0)
	takeAll(h, []byte{1, 1}, 111919, 111920)
	containerState(h, bagID, []byte{0, 0, 0, 0, 0})
	describeStack(h, 114223, 202, 2, int32(8928592))
	sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: int32(111920), 1: byte(3)})
	want[1].Last, want[1].Amount, want[1].Value = now, 2, 2*8928592
	want = append(want, Loot{Item: "#205", From: mobName, Map: "3205", First: now, Last: now, Amount: 1, Value: 5217010})
	checkCountedLoot(t, h, want...)
}

func TestLootValueOfADungeon(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	take := func() {
		dropBag(h, 114221, mobName)
		describeStack(h, 114222, 190, 2, int32(8847709))
		describeStack(h, 114226, 255, 13, nil) // without a value
		openContainer(h, 114221, 114222, 114226)
		takeAll(h, []byte{2, 13}, 114222, 114226)
		containerState(h, bagID, []byte{0, 0})
		describeStack(h, 114222, 190, 2, int32(8847709))
		containerState(h, ownID, []int32{114222, 114226})
		sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
	}
	take() // before it
	h.EnterDungeon(now)
	take()
	if r := h.GetActiveDungeon(); r.Loot != 15 || r.LootValue != 2*8847709 || r.LootUnvalued != 13 {
		t.Errorf("in the dungeon = %d items, %d value, %d without one", r.Loot, r.LootValue, r.LootUnvalued)
	}
	take()
	h.ExitDungeon(now)
	take() // after it
	if r := h.GetDungeonRuns()[0]; r.Loot != 30 || r.LootValue != 4*8847709 || r.LootUnvalued != 26 {
		t.Errorf("after the dungeon = %d items, %d value, %d without one", r.Loot, r.LootValue, r.LootUnvalued)
	}
}

// A run is read and closed by other goroutines while loot comes in.
func TestLootValueComesWithItsItems(t *testing.T) {
	h := NewAlbionHandler()
	now := fameDay1
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20000 {
			h.countLoot("", RunItem{Amount: 1, Value: 10000}, now)
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		h.EnterDungeon(now)
		for range 5 {
			if r := h.GetActiveDungeon(); int64(r.Loot)*10000 != r.LootValue {
				t.Fatalf("%d items are worth %d", r.Loot, r.LootValue)
			}
		}
		h.ExitDungeon(now)
		runs := h.GetDungeonRuns()
		if r := runs[len(runs)-1]; int64(r.Loot)*10000 != r.LootValue {
			t.Fatalf("closed with %d items worth %d", r.Loot, r.LootValue)
		}
	}
}

func TestSourceName(t *testing.T) {
	h := NewAlbionHandler()
	if got := h.SourceName(mobName); got != mobName {
		t.Errorf("without the game = %q", got)
	}
	h.LoadGameData(&gamedata.Data{Sources: map[string]string{mobName: "Keeper", "SOLO_CHEST": "Common Chest"}})
	for from, want := range map[string]string{
		mobName: "Keeper", "@mob_keeper": "Keeper", "SOLO_CHEST": "Common Chest",
		"Solo_Chest": "Solo_Chest", // could be a player
		"@MOB_NEW":   "@MOB_NEW", "Hero": "Hero", "": "",
	} {
		if got := h.SourceName(from); got != want {
			t.Errorf("name of %q = %q, want %q", from, got, want)
		}
	}
}

func TestMapDisplay(t *testing.T) {
	withZones(t)
	for index, want := range map[string]string{
		"@RANDOMDUNGEON@5a3fa": "Random Dungeon", "4000": "Fort Sterling",
		"3348": "Battlebrae Grassland · T7 · Black", "9999-X": "9999-X", "": "",
	} {
		if got := MapDisplay(index); got != want {
			t.Errorf("map %q = %q, want %q", index, got, want)
		}
	}
}

func TestLootOneByOne(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	sendEvent(h, events.EventNewLootChest, photon.MapParams{0: int32(500), 3: "CHEST"})
	sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: int32(1), 1: int16(3045), 2: byte(1), 4: int64(5114768188), 5: int64(6114768188), 7: byte(4)})
	sendEvent(h, events.EventNewFurnitureItem, photon.MapParams{0: int32(2), 1: int16(3272), 2: byte(1), 5: int32(77), 7: int32(24300000)}) // only equipment has [5]
	sendEvent(h, events.EventNewJournalItem, photon.MapParams{0: int32(3), 1: int16(12248), 2: byte(12), 4: int32(55976575), 7: int16(10000)})
	openContainer(h, 500, 1, 2, 3)

	moveOne(h, nil, bagID, ownID) // slot 0 is left out
	putStack(h, 1, ownID)
	moveOne(h, byte(1), bagID, ownID)
	sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: int32(2), 1: byte(3)}) // joined another
	want := []Loot{
		{Item: "#3045", Quality: 4, From: "CHEST", Map: "3205", First: now, Last: now, Amount: 1, Value: 5114768188, BlackMarket: 6114768188},
		{Item: "#3272", From: "CHEST", Map: "3205", First: now, Last: now, Amount: 1},
	}
	checkCountedLoot(t, h, want...)

	moveOne(h, byte(2), bagID, bagID) // to another slot of the chest
	putStack(h, 3, ownID)
	moveOne(h, byte(2), ownID, bagID) // something of the player into the chest
	putStack(h, 3, ownID)
	moveOne(h, byte(2), ownID, []byte("the bank")) // from the same slot of another
	putStack(h, 3, []byte("the bank"))
	moveOne(h, byte(9), bagID, ownID) // there is no such slot
	moveOne(h, int16(-1), bagID, ownID)
	moveOne(h, byte(2), bagID, ownID)
	putStack(h, 3, bagID) // it stayed
	putStack(h, 9, ownID) // another stack
	checkCountedLoot(t, h, want...)
	putStack(h, 3, ownID)
	moveOne(h, byte(2), bagID, ownID)
	putStack(h, 3, ownID) // only once
	checkCountedLoot(t, h, append(want, Loot{
		Item: "#12248", From: "CHEST", Map: "3205", First: now, Last: now, Amount: 12, Value: 12 * 55976575,
	})...)
}

func TestLootBlackMarketOfAStack(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	sendEvent(h, events.EventNewLootChest, photon.MapParams{0: int32(500), 3: "CHEST"})
	sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: int32(1), 1: int16(10), 2: byte(3), 4: int32(50000), 5: int32(70000), 7: byte(1)})
	sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: int32(2), 1: int16(11), 2: byte(1), 4: int32(50000), 5: int32(-1), 7: byte(1)})
	openContainer(h, 500, 1, 2)
	moveOne(h, byte(0), bagID, ownID)
	putStack(h, 1, ownID)
	moveOne(h, byte(1), bagID, ownID)
	putStack(h, 2, ownID)
	checkLoot(t, h,
		Loot{Item: "#10", Quality: 1, From: "CHEST", Map: "3205", First: now, Last: now, Amount: 3, Value: 150000, BlackMarket: 210000},
		Loot{Item: "#11", Quality: 1, From: "CHEST", Map: "3205", First: now, Last: now, Amount: 1, Value: 50000},
	)
}

// Only what the player asked for and got is loot.
func TestLootOfNobody(t *testing.T) {
	for name, act := range map[string]func(h *AlbionHandler){
		"someone else took it": func(h *AlbionHandler) {
			containerState(h, bagID, []byte{0, 0})
			sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: int32(11)})
			takeAll(h, []byte{1, 1}, 11, 12) // too late
			containerState(h, bagID, []byte{0, 0})
		},
		"refused": func(h *AlbionHandler) {
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, bagID, []int32{11, 12})
			containerState(h, bagID, []byte{0, 0}) // later, by someone else
		},
		"another container": func(h *AlbionHandler) {
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, ownID, []byte{0, 0})
		},
		"other stacks": func(h *AlbionHandler) {
			describeStack(h, 13, 190, 1, nil)
			takeAll(h, []byte{1, 1}, 13, 14)
			putStack(h, 13, ownID)
			containerState(h, bagID, []byte{0, 0})
		},
		"closed": func(h *AlbionHandler) {
			sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
			takeAll(h, []byte{1, 1}, 11, 12)
			moveOne(h, nil, bagID, ownID)
			containerState(h, bagID, []byte{0, 0})
			putStack(h, 11, ownID)
			sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: int32(11)})
		},
		"another map": func(h *AlbionHandler) {
			h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "9999"})
			openContainer(h, 10, 11, 12)
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, bagID, []byte{0, 0})
		},
		"the bank": func(h *AlbionHandler) {
			sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
			openContainer(h, 501, 11, 12)
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, bagID, []byte{0, 0})
		},
		"dropped by the player": func(h *AlbionHandler) {
			sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
			dropBag(h, 20, "Hero")
			openContainer(h, 20, 11, 12)
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, bagID, []byte{0, 0})
		},
		"without an id": func(h *AlbionHandler) {
			sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
			sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: int32(10), 3: []int32{11}})
			h.OnRequest(events.OperationInventoryMoveItems, photon.MapParams{4: []int32{11}, 5: []byte{1}})
			sendEvent(h, events.EventInventoryState, photon.MapParams{0: []byte{0}})
		},
		"another server": func(h *AlbionHandler) {
			takeAll(h, []byte{1, 1}, 11, 12)
			h.ResetPersistedState()
			containerState(h, bagID, []byte{0, 0})
		},
		"a list that cannot be read": func(h *AlbionHandler) {
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, bagID, nil)
			takeAll(h, []byte{1, 1}, 11, 12)
			containerState(h, bagID, []byte(nil))
		},
		"stacks without their message": func(h *AlbionHandler) {
			openContainer(h, 10, 21, 22)
			takeAll(h, []byte{1, 1}, 21, 22)
			containerState(h, bagID, []byte{0, 0})
		},
		"bad messages": func(h *AlbionHandler) {
			takeAll(h, []byte{0}, 11, 12) // none of one, and no amount of the other
			containerState(h, bagID, []byte{0, 0})
			openContainer(h, 10, 11)
			h.OnRequest(events.OperationInventoryMoveItems, photon.MapParams{0: bagID, 4: []int32{11}, 5: []int16{-1}})
			containerState(h, bagID, []byte{0})
		},
	} {
		t.Run(name, func(t *testing.T) {
			now := fameDay1
			h := gatheringHandler(&now)
			dropBag(h, 10, mobName)
			describeStack(h, 11, 190, 1, nil)
			describeStack(h, 12, 202, 1, nil)
			openContainer(h, 10, 11, 12)
			act(h)
			checkCountedLoot(t, h)
		})
	}
}

// The app may start in the middle of a map, when the character has no name yet.
func TestLootWithoutACharacter(t *testing.T) {
	h := NewAlbionHandler()
	dropBag(h, 10, mobName)
	describeStack(h, 11, 190, 1, nil)
	openContainer(h, 10, 11)
	takeAll(h, []byte{1}, 11)
	containerState(h, bagID, []byte{0})
	if got := h.LootHistory(); len(got) != 0 {
		t.Errorf("loot = %+v, want none", got)
	}
	if got := h.GetTotalLoot(); got != 0 {
		t.Errorf("counted %d items, want none", got)
	}
}

func TestLootPartOfAStack(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	dropBag(h, 10, mobName)
	describeStack(h, 11, 190, 9, int32(100))
	openContainer(h, 10, 11)
	takeAll(h, []byte{4}, 11)
	containerState(h, bagID, []byte{0})
	checkCountedLoot(t, h, Loot{Item: "#190", From: mobName, Map: "3205", First: now, Last: now, Amount: 4, Value: 400})
}

func TestLootFromTwoOpenBags(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	dropBag(h, 10, mobName)
	describeStack(h, 11, 190, 1, int32(-5)) // no value
	openContainer(h, 10, 11)
	takeAll(h, []byte{1}, 11)
	dropBag(h, 20, "OTHER")
	describeStack(h, 21, 202, 1, nil)
	sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: int32(20), 1: []byte("another bag"), 3: []int32{21}})
	containerState(h, bagID, []byte{0})
	sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID})
	moveOne(h, nil, []byte("another bag"), ownID)
	putStack(h, 21, ownID)
	checkLoot(t, h,
		Loot{Item: "#190", From: mobName, Map: "3205", First: now, Last: now, Amount: 1},
		Loot{Item: "#202", From: "OTHER", Map: "3205", First: now, Last: now, Amount: 1})
}

// Each capture device has its own goroutine, and the server may change meanwhile.
// Needs the race detector.
func TestLootFromManyGoroutines(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	var wg sync.WaitGroup
	for _, act := range []func(){
		func() { dropBag(h, 10, mobName) },
		func() { sendEvent(h, events.EventNewLootChest, photon.MapParams{0: int32(20), 3: "CHEST"}) },
		func() { describeStack(h, 11, 190, 1, nil) },
		func() { openContainer(h, 10, 11) },
		func() { takeAll(h, []byte{1}, 11) },
		func() { moveOne(h, nil, bagID, ownID) },
		func() { containerState(h, bagID, []byte{0}) },
		func() { putStack(h, 11, ownID) },
		func() { sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: int32(11)}) },
		func() { sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: bagID}) },
		func() { enterMap(h, gatherer, "3205") },
		func() { h.LootHistory() },
		h.SplitLoot,
		h.ResetPersistedState,
	} {
		wg.Go(func() {
			for range 200 {
				act()
			}
		})
	}
	wg.Wait()
}

// Capture devices may read the request before the message that describes the stack.
func TestLootAskedForBeforeItIsDescribed(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	dropBag(h, 10, mobName)
	openContainer(h, 10, 11)
	moveOne(h, nil, bagID, ownID)
	describeStack(h, 11, 190, 3, int32(5))
	putStack(h, 11, ownID)
	checkLoot(t, h, Loot{Item: "#190", From: mobName, Map: "3205", First: now, Last: now, Amount: 3, Value: 15})
}

// Another container that closes or opens does not end the open bag.
func TestLootWithTheBagOpen(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	dropBag(h, 10, "") // the game may not tell from whom
	describeStack(h, 11, 190, 1, nil)
	openContainer(h, 10, 11)
	sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: ownID})
	sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: int32(501), 1: ownID, 3: []int32{7}})
	takeAll(h, []byte{1}, 11)
	containerState(h, bagID, []byte{0})
	checkLoot(t, h, Loot{Item: "#190", Map: "3205", First: now, Last: now, Amount: 1})
}

func TestLootRecords(t *testing.T) {
	base := Loot{Item: "A", Quality: 1, From: "M", Map: "1", Amount: 2, Value: 10, BlackMarket: 30}
	other := func(change func(*Loot)) Loot { l := base; change(&l); return l }
	start := time.Date(2026, 12, 28, 23, 55, 0, 0, time.Local)
	for name, tc := range map[string]struct {
		second  Loot
		after   time.Duration
		newFrom time.Duration
		records int
	}{
		"same":          {base, time.Minute, -time.Hour, 1},
		"item":          {other(func(l *Loot) { l.Item = "B" }), time.Minute, -time.Hour, 2},
		"quality":       {other(func(l *Loot) { l.Quality = 2 }), time.Minute, -time.Hour, 2},
		"source":        {other(func(l *Loot) { l.From = "N" }), time.Minute, -time.Hour, 2},
		"map":           {other(func(l *Loot) { l.Map = "2" }), time.Minute, -time.Hour, 2},
		"black market":  {other(func(l *Loot) { l.BlackMarket = 0 }), time.Minute, -time.Hour, 2},
		"next day":      {base, 6 * time.Minute, -time.Hour, 2},
		"clock back":    {base, -time.Minute, -time.Hour, 2},
		"just in time":  {base, LootGap - 1 - 10*time.Hour, -24 * time.Hour, 1},
		"long pause":    {base, LootGap - 10*time.Hour, -24 * time.Hour, 2},
		"other session": {base, time.Minute, time.Second, 2},
	} {
		t.Run(name, func(t *testing.T) {
			first, second := base, tc.second
			first.First, second.First = start, start.Add(tc.after)
			if tc.after < -time.Hour { // away from midnight
				first.First, second.First = start.Add(-10*time.Hour), start.Add(tc.after)
			}
			f := lootHistory{newFrom: start.Add(tc.newFrom)}
			f.add("Hero", first)
			f.add("Hero", second)
			f.add("Alt", first)
			got := f.snapshot()["Hero"]
			if len(got) != tc.records {
				t.Fatalf("records = %+v, want %d", got, tc.records)
			}
			if last := got[len(got)-1]; !last.Last.Equal(second.First) {
				t.Errorf("last = %v, want %v", last.Last, second.First)
			}
			if tc.records == 1 && (got[0].Amount != 4 || got[0].Value != 20 || got[0].BlackMarket != 60 || !got[0].First.Equal(first.First)) {
				t.Errorf("joined = %+v", got[0])
			}
		})
	}
}

// Only the last record of an item can go on.
func TestLootRecordsInTurns(t *testing.T) {
	var f lootHistory
	start := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	add := func(item string, after time.Duration) {
		f.add("Hero", Loot{Item: item, First: start.Add(after), Amount: 1})
	}
	add("A", 0)
	add("A", LootGap)
	add("B", LootGap+time.Minute)
	add("A", LootGap+2*time.Minute) // joins the second
	add("A", 5*time.Minute)         // the clock went back
	var got []int64
	for _, l := range f.snapshot()["Hero"] {
		got = append(got, l.Amount)
	}
	if want := []int64{1, 2, 1, 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("amounts = %v, want %v", got, want)
	}
}

func TestLootRecordGoesOn(t *testing.T) {
	var f lootHistory
	start := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	for i := range 3 { // longer than the gap in all, but never without an item for so long
		f.add("Hero", Loot{Item: "A", First: start.Add(time.Duration(i) * (LootGap - time.Minute)), Amount: 1})
	}
	if got := f.snapshot()["Hero"]; len(got) != 1 || got[0].Amount != 3 {
		t.Fatalf("records = %+v, want one with 3", got)
	}
	f.newFrom = start.Add(time.Minute) // the record began in the session before
	f.add("Hero", Loot{Item: "A", First: start.Add(2 * LootGap), Amount: 1})
	if got := f.snapshot()["Hero"]; len(got) != 2 {
		t.Errorf("records = %+v, want another for the new session", got)
	}
}

// Files that players already have must stay readable.
func TestLootFileFormat(t *testing.T) {
	const file = `{
  "characters": {
    "Hero": [
      {
        "item": "T5_2H_SPEAR",
        "quality": 1,
        "from": "KEEPER_SOLO_CHEST_STANDARD",
        "map": "3312",
        "first": "2026-12-28T05:23:42Z",
        "last": "2026-12-28T05:24:42Z",
        "amount": 2,
        "value": 238986738
      },
      {
        "item": "T4_BAG",
        "quality": 2,
        "map": "3312",
        "first": "2026-12-28T05:23:42Z",
        "last": "2026-12-28T05:23:42Z",
        "amount": 1,
        "value": 5,
        "black_market": 7
      }
    ]
  }
}`
	path := filepath.Join(t.TempDir(), "loot.json")
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewAlbionHandler()
	if err := h.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 12, 28, 5, 23, 42, 0, time.UTC)
	checkLoot(t, h, Loot{
		Item: "T5_2H_SPEAR", Quality: 1, From: "KEEPER_SOLO_CHEST_STANDARD", Map: "3312",
		First: first, Last: first.Add(time.Minute), Amount: 2, Value: 238986738,
	}, Loot{Item: "T4_BAG", Quality: 2, Map: "3312", First: first, Last: first, Amount: 1, Value: 5, BlackMarket: 7})
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || strings.TrimSpace(string(got)) != file {
		t.Errorf("saved %s, %v; want %s", got, err, file)
	}
}

func TestLootIsSaved(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	loot := func() {
		dropBag(h, 10, mobName)
		describeStack(h, 11, 979, 3, int32(5))
		openContainer(h, 10, 11)
		takeAll(h, []byte{3}, 11)
		containerState(h, bagID, []byte{0})
	}
	loot()
	want := []Loot{{Item: "T5_ROCK", From: mobName, Map: "3205", First: now, Last: now, Amount: 3, Value: 15}}
	checkLoot(t, h, want...)
	path := filepath.Join(t.TempDir(), "loot.json")
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	if err := h.SaveLoot(filepath.Join(path, "loot.json")); err == nil {
		t.Error("saving under a file must fail")
	}
	h.ResetPersistedState()
	checkLoot(t, h)
	now = now.Add(time.Second)
	if err := h.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	checkLoot(t, h, want...)
	next := want[0]
	next.First, next.Last = now, now
	loot() // another run, so another record
	want = append(want, next)
	checkLoot(t, h, want...)
	now = now.Add(time.Second)
	h.SplitLoot()
	next.First, next.Last = now, now
	loot()
	want = append(want, next)
	checkLoot(t, h, want...)

	got := h.LootHistory()
	got["Hero"][0].Amount = 100 // a copy
	got["Alt"] = nil
	checkLoot(t, h, want...)
	if got := h.LootHistory(); len(got) != 1 {
		t.Errorf("characters = %+v", got)
	}

	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if own, others, err := ReadLoot(path); err == nil {
		t.Errorf("read %+v and %+v from a corrupt file", own, others)
	}
	if kept, err := os.ReadFile(path); err != nil || string(kept) != "{bad" {
		t.Errorf("reading changed the file to %q, %v", kept, err)
	}
	before := h.LootHistory()
	if err := h.LoadLoot(path); err == nil || !strings.Contains(err.Error(), ".corrupt-") {
		t.Errorf("corrupt file: %v, want an error that names the copy", err)
	}
	if got := h.LootHistory(); !reflect.DeepEqual(got, before) {
		t.Errorf("a corrupt file changed the history to %+v", got)
	}
	if err := h.LoadLoot(filepath.Join(t.TempDir(), "none.json")); err != nil {
		t.Errorf("without a file: %v", err)
	}
	checkLoot(t, h)
}

func TestNumbers(t *testing.T) {
	for _, list := range []any{[]byte{1, 200}, []int16{1, 200}, []int32{1, 200}, []int64{1, 200}} {
		if got := numbers(photon.MapParams{3: list}, 3); !reflect.DeepEqual(got, []int64{1, 200}) {
			t.Errorf("%T = %v", list, got)
		}
	}
	list := []int64{1, 200}
	numbers(photon.MapParams{3: list}, 3)[0] = 9
	if list[0] != 1 {
		t.Error("the parameter must not change with the result")
	}
	for _, list := range []any{[]byte(nil), []int16(nil), []int32(nil), []int64(nil)} {
		if got := numbers(photon.MapParams{3: list}, 3); got != nil {
			t.Errorf("unreadable %T = %v, want nil", list, got)
		}
	}
	if got := numbers(photon.MapParams{3: []byte{}}, 3); got == nil {
		t.Error("an empty list is not an unreadable one")
	}
	if got := numbers(photon.MapParams{3: "text"}, 3); got != nil {
		t.Errorf("text = %v", got)
	}
	if numbers(nil, 3) != nil || getID(nil, 3) != "" {
		t.Error("no parameters must give nothing")
	}
}

// othersTake sends the message in the form of the recording.
func othersTake(h *AlbionHandler, item any, amount any, from, by string) {
	sendEvent(h, events.EventOtherGrabbedLoot, photon.MapParams{0: int32(21485), 1: from, 2: by, 4: item, 5: amount})
}

func checkOthersLoot(t *testing.T, h *AlbionHandler, want ...Loot) {
	t.Helper()
	got := h.OthersLootHistory()["Hero"]
	if !slices.EqualFunc(got, want, func(a, b Loot) bool {
		same := a.First.Equal(b.First) && a.Last.Equal(b.Last)
		a.First, a.Last = b.First, b.Last
		return same && a == b
	}) {
		t.Fatalf("others took %+v, want %+v", got, want)
	}
}

func TestLootOfOthers(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	var told []int32
	h.SetEventCallback(func(_, _ string, event any) {
		if data, ok := event.(*LootEventData); ok {
			told = append(told, data.Quantity)
		}
	})
	first := now
	othersTake(h, int16(979), byte(1), mobName, "Ally")
	now = now.Add(time.Minute)
	othersTake(h, int16(979), int16(300), mobName, "Ally")
	othersTake(h, int16(979), byte(2), mobName, "Rival") // someone else
	othersTake(h, int16(979), byte(1), "Hero", "Rival")  // from the player's body
	othersTake(h, byte(5), byte(1), "Ally", "Rival")     // not a known item

	othersTake(h, int16(979), byte(1), "Rival", "Rival") // dropped and picked up again
	othersTake(h, int16(979), byte(1), mobName, "Hero")
	othersTake(h, int16(979), byte(1), mobName, "")
	othersTake(h, int16(979), byte(0), mobName, "Nobody")
	sendEvent(h, events.EventOtherGrabbedLoot, photon.MapParams{0: int32(1), 2: "Ally", 3: true, 5: int32(877500)}) // silver

	checkOthersLoot(t, h,
		Loot{By: "Ally", Item: "T5_ROCK", From: mobName, Map: "3205", First: first, Last: now, Amount: 301},
		Loot{By: "Rival", Item: "T5_ROCK", From: mobName, Map: "3205", First: now, Last: now, Amount: 2},
		Loot{By: "Rival", Item: "T5_ROCK", From: "Hero", Map: "3205", First: now, Last: now, Amount: 1},
		Loot{By: "Rival", Item: "#5", From: "Ally", Map: "3205", First: now, Last: now, Amount: 1},
	)
	checkCountedLoot(t, h) // none of it is the player's
	if want := []int32{1, 300, 2, 1, 1, 1, 1, 1, 0}; !slices.Equal(told, want) {
		t.Errorf("told of %v items, want %v", told, want)
	}
	h.OthersLootHistory()["Hero"][0].Amount = 0
	if got := h.OthersLootHistory()["Hero"][0].Amount; got != 301 {
		t.Errorf("amount = %d after a change in a copy", got)
	}
}

func TestLootOfOthersWithoutACharacter(t *testing.T) {
	h := NewAlbionHandler()
	othersTake(h, int16(979), byte(1), mobName, "Ally")
	if got := h.OthersLootHistory(); len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
}

func TestLootOfOthersIsSaved(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	othersTake(h, int16(979), byte(3), mobName, "Ally")
	want := []Loot{{By: "Ally", Item: "T5_ROCK", From: mobName, Map: "3205", First: now, Last: now, Amount: 3}}
	path := filepath.Join(t.TempDir(), "loot.json")
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	if own, others, err := ReadLoot(path); err != nil || len(own) != 0 || len(others["Hero"]) != 1 {
		t.Errorf("own loot = %+v and others = %+v, %v", own, others, err)
	}
	h.ResetPersistedState()
	checkOthersLoot(t, h)
	if err := h.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	checkOthersLoot(t, h, want...)
	checkLoot(t, h)

	for _, newRun := range []func(){
		func() {
			now = now.Add(time.Second)
			if err := h.LoadLoot(path); err != nil {
				t.Fatal(err)
			}
		},
		h.SplitLoot,
	} {
		now = now.Add(time.Second)
		newRun()
		othersTake(h, int16(979), byte(1), mobName, "Ally")
		want = append(want, Loot{By: "Ally", Item: "T5_ROCK", From: mobName, Map: "3205", First: now, Last: now, Amount: 1})
		checkOthersLoot(t, h, want...)
	}
}

func TestLootOfOthersHasALimit(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	if h.othersLoot.max != maxOthersLoot {
		t.Errorf("the limit is %d, want %d", h.othersLoot.max, maxOthersLoot)
	}
	h.othersLoot.max = 3 // that many would take long
	for i := range 5 {
		othersTake(h, int16(979), byte(1), mobName, fmt.Sprint("Player", i))
	}
	var got []string
	for _, l := range h.OthersLootHistory()["Hero"] {
		got = append(got, l.By)
	}
	if want := []string{"Player2", "Player3", "Player4"}; !slices.Equal(got, want) {
		t.Errorf("kept %q, want %q", got, want)
	}
}

// meet sends the message in the form of the recording, which leaves out the guild of
// a player without one, but not the alliance.
func meet(h *AlbionHandler, name, guild, alliance string) {
	params := photon.MapParams{0: int32(21486), 1: name, 51: alliance}
	if guild != "" {
		params[8] = guild
	}
	sendEvent(h, events.EventNewCharacter, params)
}

func TestLootOfOthersHasTheirGuild(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	take := func(by string) { othersTake(h, int16(979), byte(1), mobName, by) }
	take("Late")
	meet(h, "Late", "Wolves", "ABC")
	take("Late")
	meet(h, "Loner", "", "")
	take("Loner")
	meet(h, "Mover", "Wolves", "ABC")
	take("Mover")
	meet(h, "Mover", "Bears", "") // to a guild without an alliance
	take("Mover")
	meet(h, "Quitter", "Wolves", "ABC")
	meet(h, "Quitter", "", "")
	take("Quitter")
	meet(h, "", "Nobody", "")
	take("Stranger")

	loot := func(by, guild, alliance, cluster string, amount int64) Loot {
		return Loot{By: by, ByGuild: guild, ByAlliance: alliance, Item: "T5_ROCK", From: mobName, Map: cluster, First: now, Last: now, Amount: amount}
	}
	want := []Loot{
		loot("Late", "Wolves", "ABC", "3205", 2),
		loot("Loner", "", "", "3205", 1),
		loot("Mover", "Bears", "", "3205", 2),
		loot("Quitter", "", "", "3205", 1),
		loot("Stranger", "", "", "3205", 1),
	}
	checkOthersLoot(t, h, want...)

	// Those already on the new map come before the response that tells of it.
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3206"})
	meet(h, "Early", "Bears", "XYZ")
	enterMap(h, gatherer, "3206")
	enterMap(h, gatherer, "3206") // again, without anyone new
	take("Early")
	want = append(want, loot("Early", "Bears", "XYZ", "3206", 1))
	checkOthersLoot(t, h, want...)

	path := filepath.Join(t.TempDir(), "loot.json")
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	if err := h.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	checkOthersLoot(t, h, want...)

	meet(h, "Passerby", "", "")
	enterMap(h, gatherer, "3207")
	take("Early") // two maps ago
	want = append(want, loot("Early", "", "", "3207", 1))
	checkOthersLoot(t, h, want...)

	// Someone who is not known any more keeps the guild of the record.
	meet(h, "Early", "Bears", "XYZ")
	take("Early")
	enterMap(h, gatherer, "3207")
	meet(h, "Passerby", "", "")
	enterMap(h, gatherer, "3207")
	take("Early")
	want[len(want)-1] = loot("Early", "Bears", "XYZ", "3207", 3)
	checkOthersLoot(t, h, want...)

	// Someone who left the guild since the last map has none.
	meet(h, "Leaver", "Bears", "XYZ")
	enterMap(h, gatherer, "3208")
	meet(h, "Leaver", "", "")
	take("Leaver")
	checkOthersLoot(t, h, append(want, loot("Leaver", "", "", "3208", 1))...)
}

func TestGuildsAreOfOneServer(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	meet(h, "Rival", "Wolves", "ABC")
	h.ResetPersistedState()
	othersTake(h, int16(979), byte(1), mobName, "Rival")
	if got := h.OthersLootHistory()["Hero"]; len(got) != 1 || got[0].ByGuild != "" {
		t.Errorf("others took %+v, want one item without a guild", got)
	}
}

// Each capture device has its own goroutine. Needs the race detector.
func TestLootOfOthersDuringMapChanges(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	var wg sync.WaitGroup
	for _, do := range []func(){
		func() { meet(h, "Rival", "Wolves", "ABC") },
		func() { enterMap(h, gatherer, "3205") },
		func() { othersTake(h, int16(979), byte(1), mobName, "Rival") },
		h.ResetPersistedState,
	} {
		wg.Go(func() {
			for range 500 {
				do()
			}
		})
	}
	wg.Wait()
}

func TestLootOfOthersHasTheGuildOfTheBody(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	othersTake(h, int16(979), byte(1), "Victim", "Rival")
	meet(h, "Victim", "Bears", "XYZ")
	meet(h, "Rival", "Wolves", "ABC")
	othersTake(h, int16(979), byte(1), "Victim", "Rival")
	want := Loot{
		By: "Rival", ByGuild: "Wolves", ByAlliance: "ABC", Item: "T5_ROCK",
		From: "Victim", FromGuild: "Bears", FromAlliance: "XYZ", Map: "3205", First: now, Last: now, Amount: 2,
	}
	checkOthersLoot(t, h, want)
	h.players = knownPlayers{}
	othersTake(h, int16(979), byte(1), "Victim", "Rival")
	want.Amount = 3
	checkOthersLoot(t, h, want)

	path := filepath.Join(t.TempDir(), "loot.json")
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	if err := h.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	checkOthersLoot(t, h, want)
}

// The guild of the body fills an older record also without an alliance, and when that
// of who took it is not known.
func TestLootOfOthersGetsOnlyTheGuildOfTheBody(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	othersTake(h, int16(979), byte(1), "Victim", "Rival")
	meet(h, "Victim", "Bears", "")
	othersTake(h, int16(979), byte(1), "Victim", "Rival")
	checkOthersLoot(t, h, Loot{
		By: "Rival", Item: "T5_ROCK", From: "Victim", FromGuild: "Bears", Map: "3205", First: now, Last: now, Amount: 2,
	})
}

// The game does not tell the value of what others take, but it came with the same item
// before.
func TestLootOfOthersHasTheLastValue(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: int32(1), 1: int16(5), 2: byte(1), 4: int32(9000), 7: byte(4)})
	othersTake(h, int16(5), byte(1), mobName, "Ally") // equipment, of an unknown quality
	othersTake(h, int16(979), byte(3), mobName, "Ally")
	for _, value := range []int32{5000, 7000} {
		sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: int32(2), 1: int16(979), 2: byte(1), 4: value})
		othersTake(h, int16(979), byte(2), mobName, "Ally")
	}
	loot := func(item string, amount, value int64) Loot {
		return Loot{By: "Ally", Item: item, From: mobName, Map: "3205", First: now, Last: now, Amount: amount, Value: value}
	}
	// What has no value stays apart, or the others would look worth less.
	checkOthersLoot(t, h, loot("#5", 1, 0), loot("T5_ROCK", 3, 0), loot("T5_ROCK", 4, 2*5000+2*7000))
}

// In any order, a stack only joins one that also has a value, or that also has none.
func TestLootHistoryKeepsUnknownValuesApart(t *testing.T) {
	loot := func(amount, value int64) Loot {
		return Loot{Item: "T5_ROCK", First: fameDay1, Last: fameDay1, Amount: amount, Value: value}
	}
	var f lootHistory
	for _, l := range []Loot{loot(1, 5000), loot(2, 0), loot(3, 15000), loot(4, 0)} {
		f.add("Me", l)
	}
	want := []Loot{loot(4, 20000), loot(6, 0)}
	if got := f.characters["Me"]; !slices.Equal(got, want) {
		t.Errorf("history = %+v, want %+v", got, want)
	}
}
