package handlers

import (
	"slices"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gametest"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/items"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func loadGame(t *testing.T, h *AlbionHandler) {
	t.Helper()
	gametest.Isolate(t)
	folder := t.TempDir()
	gametest.Write(t, folder, nil)
	data, err := gamedata.Load(folder)
	if err != nil {
		t.Fatal(err)
	}
	h.LoadGameData(data)
	t.Cleanup(func() { gameZones.Store(nil) })
}

func TestLoadGameDataZones(t *testing.T) {
	loadGame(t, NewAlbionHandler())
	for index, want := range map[string]string{
		"3005":     "Caerleon", // our own name wins
		"9999":     "New Peak · T6 · Red",
		"9998":     "New Forest · T5 · Black",
		"9997":     "Calm Forest · T5 · Yellow", // the type wins over the tier
		"TNL-001":  "Renamed Road",
		"NEW-EXP":  "New Expedition",             // its tier tells nothing about risk
		"5100":     "Brecilien Weald · T6 · Red", // in the mists, but open world
		"NEW-MIST": "New Mist",
		"nowhere":  "nowhere",
	} {
		if got := ClusterDisplay(index); got != want {
			t.Errorf("ClusterDisplay(%q) = %q, want %q", index, got, want)
		}
	}
	if got := ClusterName("9999"); got != "New Peak" {
		t.Errorf("ClusterName = %q", got)
	}
}

func TestOurZoneNamesWinInTheGameToo(t *testing.T) {
	t.Cleanup(func() { gameZones.Store(nil) })
	var zones []gamedata.Zone
	for index := range clusterOverrides {
		zones = append(zones, gamedata.Zone{Index: index, Name: "From the game"})
	}
	useGameZones(zones)
	for index, want := range clusterOverrides {
		if got := ClusterName(index); got != want {
			t.Errorf("ClusterName(%q) = %q, want %q", index, got, want)
		}
	}
}

func TestLootTellsTheUniqueName(t *testing.T) {
	h := NewAlbionHandler()
	var loot []LootEventData
	h.SetEventCallback(func(_, _ string, data interface{}) {
		if event, ok := data.(*LootEventData); ok {
			loot = append(loot, *event)
		}
	})
	grab := func(item int32) {
		h.OnEvent(0, photon.MapParams{
			1: "Mob", 2: "Tester", 3: false, 4: item, 5: int32(1),
			events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
		})
	}
	h.itemDB.Store(nil)
	grab(3) // before the game is read
	loadGame(t, h)
	grab(3)
	grab(9999)
	want := []LootEventData{
		{ItemName: "Item#3", Quantity: 1, LootedBy: "Tester", LootedFrom: "Mob"},
		{ItemName: "T4.1 Adept's Bag", UniqueName: "T4_BAG@1", Quantity: 1, LootedBy: "Tester", LootedFrom: "Mob"},
		{ItemName: "Item#9999", Quantity: 1, LootedBy: "Tester", LootedFrom: "Mob"},
	}
	if !slices.Equal(loot, want) {
		t.Errorf("got  %+v\nwant %+v", loot, want)
	}
}

// Meant for the race detector.
func TestLoadGameDataWhileEventsArrive(t *testing.T) {
	h := enterDungeonHelper(t)
	loadGame(t, h)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			h.LoadGameData(&gamedata.Data{Items: []gamedata.Item{{Index: 1, UniqueName: "T4_BAG"}}})
		}
	}()
	for range 50 {
		h.OnEvent(0, photon.MapParams{
			byte(252): int16(events.EventNewMob),
			byte(1):   int32(inGameMobIndexOffset + 1),
		})
		h.OnEvent(0, photon.MapParams{
			1: "Mob", 2: "Tester", 3: false, 4: int32(1), 5: int32(1),
			events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
		})
		ClusterDisplay("4213")
		h.Challenge(time.Now())
	}
	<-done
}

func TestLoadGameDataMobsAndItems(t *testing.T) {
	h := enterDungeonHelper(t)
	loadGame(t, h)
	h.OnEvent(0, photon.MapParams{
		byte(252): int16(events.EventNewMob),
		byte(1):   int32(inGameMobIndexOffset + 1),
	})
	if active := h.GetActiveDungeon(); active == nil || active.Tier != 3 {
		t.Errorf("active run = %+v, want tier 3", active)
	}
	if got := h.itemDB.Load().GetItemName(3); got != "T4.1 Adept's Bag" {
		t.Errorf("item 3 = %q", got)
	}
	if got := items.GetDatabase(); got.ItemCount() != 11 || got.GetItemName(3) != "T4.1 Adept's Bag" {
		t.Errorf("the shared list has %d items, item 3 = %q", got.ItemCount(), got.GetItemName(3))
	}
}

func TestChallengeOfTheMonth(t *testing.T) {
	h := NewAlbionHandler()
	december := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	if _, ok := h.Challenge(december); ok {
		t.Error("goals without the game")
	}
	loadGame(t, h)
	west := time.FixedZone("", -5*60*60) // still December there
	for want, now := range map[gamedata.Challenge]time.Time{
		{Month: 12, Daily: 1000, Total: 500000}: december,
		{Month: 1, Daily: 1200, Total: 600000}:  december.Add(time.Minute).In(west),
	} {
		if got, ok := h.Challenge(now); !ok || got != want {
			t.Errorf("at %v: %+v, want %+v", now, got, want)
		}
	}
	if got, ok := h.Challenge(december.AddDate(0, -2, 0)); ok {
		t.Errorf("a month the game does not have: %+v", got)
	}
}
