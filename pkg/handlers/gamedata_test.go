package handlers

import (
	"testing"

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
	const road = "TNL-001"
	if before := ClusterDisplay(road); before == road || before == "Renamed Road" {
		t.Fatalf("the embedded road is %q", before)
	}
	loadGame(t, NewAlbionHandler())
	for index, want := range map[string]string{
		"3005":    "Caerleon", // our own name wins
		"9999":    "New Peak · T6 · Red",
		"9998":    "New Forest · T5 · Black",
		"9997":    "Calm Forest · T5 · Yellow", // the type wins over the tier
		road:      "Renamed Road",
		"NEW-EXP": "New Expedition",             // its tier tells nothing about risk
		"4213":    "Cairn Camain · T5 · Yellow", // not in the game's list
		"nowhere": "nowhere",
	} {
		if got := ClusterDisplay(index); got != want {
			t.Errorf("ClusterDisplay(%q) = %q, want %q", index, got, want)
		}
	}
	if got := ClusterName("9999"); got != "New Peak" {
		t.Errorf("ClusterName = %q", got)
	}
}

func TestGameZoneKeepsTheEmbeddedAreaAndTier(t *testing.T) {
	t.Cleanup(func() { gameZones.Store(nil) })
	useGameZones([]gamedata.Zone{{Index: "4213", Name: "Renamed"}})
	if got := ClusterDisplay("4213"); got != "Renamed · T5 · Yellow" {
		t.Errorf("got %q", got)
	}
	useGameZones([]gamedata.Zone{{Index: "4213"}}) // the game's file tells nothing
	if got, _ := findCluster("4213"); got != clusterData["4213"] {
		t.Errorf("got %+v, want %+v", got, clusterData["4213"])
	}
}

func TestGameZoneReplacesTheEmbeddedAreaAndTier(t *testing.T) {
	t.Cleanup(func() { gameZones.Store(nil) })
	useGameZones([]gamedata.Zone{{Index: "4213", Area: "OUT", Tier: "7"}})
	if got, _ := findCluster("4213"); got.Area != "OUT" || got.Tier != "7" || got.Name != "Cairn Camain" {
		t.Errorf("got %+v", got)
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
