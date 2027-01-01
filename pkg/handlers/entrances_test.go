package handlers

import (
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The places and the numbers are those of a recording.
func TestKindFromTheEntrance(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	see := func(x, y float32, kind any) {
		sendEvent(h, events.EventNewRandomDungeonExit, photon.MapParams{0: int32(5528), 1: []float32{x, y}, 18: kind})
	}
	join := func(cluster, source string, back ...float32) DungeonMode {
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: cluster, 64: back, 65: source, 66: "4213"})
		now = now.Add(time.Minute)
		if r := h.GetActiveDungeon(); r != nil {
			return r.Mode
		}
		return -1
	}
	enter := func(x, y float32, want DungeonMode) {
		t.Helper()
		if got := join("@RANDOMDUNGEON@a", "4213", x, y); got != want {
			t.Errorf("entered a %v, want %v", got, want)
		}
		if got := join("4213", "@RANDOMDUNGEON@a", 0, 0); got != -1 {
			t.Errorf("still in a %v", got)
		}
	}
	all := func() {
		see(-22, 140, byte(1))
		see(-56, 96, byte(2))
		see(-326, 44, byte(3))
		see(9, 9, byte(4))
		see(8, 8, nil)
		now = now.Add(time.Minute)
	}
	for _, tt := range []struct {
		x, y float32
		want DungeonMode
	}{
		{-22, 140, DungeonModeSolo}, {-56, 96, DungeonModeStandard}, {-326, 44, DungeonModeAvalon},
		{9, 9, DungeonModeUnknown}, {8, 8, DungeonModeUnknown}, {-22, 96, DungeonModeUnknown},
	} {
		all()
		enter(tt.x, tt.y, tt.want)
		enter(tt.x, tt.y, DungeonModeUnknown) // not seen again on this map
	}

	// The entrances of a map can come just before its entry.
	join("@RANDOMDUNGEON@a", "4213", 1, 1)
	see(-56, 96, byte(2))
	join("4213", "@RANDOMDUNGEON@a", 0, 0)
	enter(-56, 96, DungeonModeStandard)

	// Another kind of map, a place that is missing, and another server.
	all()
	if got := join("@CORRUPTEDDUNGEON@a", "4213", -56, 96); got != DungeonModeCorrupted {
		t.Errorf("a Corrupted Dungeon became a %v", got)
	}
	join("4213", "", 0, 0)
	sendEvent(h, events.EventNewRandomDungeonExit, photon.MapParams{18: byte(2)})
	if got := join("@RANDOMDUNGEON@a", "4213", 0, 0); got != DungeonModeUnknown {
		t.Errorf("an entrance without a place made a %v", got)
	}
	join("4213", "", 0, 0)
	see(0, 0, byte(2))
	if got := join("@RANDOMDUNGEON@a", "4213"); got != DungeonModeUnknown {
		t.Errorf("without a place it is a %v", got)
	}

	// A map that is no dungeon, by the way of an entrance.
	join("4213", "", 0, 0)
	see(-56, 96, byte(2))
	if got := join("4214", "4213", -56, 96); got != -1 {
		t.Errorf("the open world is a %v", got)
	}

	join("4213", "", 0, 0)
	see(-56, 96, byte(2))
	h.ResetPersistedState() // another server
	if got := join("@RANDOMDUNGEON@b", "4213", -56, 96); got != DungeonModeUnknown {
		t.Errorf("the other server has a %v", got)
	}
	if r := h.GetActiveDungeon(); r.Tier != -1 || r.Level != -1 {
		t.Errorf("an entrance that was not seen leads to tier %d and level %d", r.Tier, r.Level)
	}
}

// The names are those of the files of the game, and the levels those of a recording.
func TestTierFromTheEntrance(t *testing.T) {
	now := fameDay1
	for _, tt := range []struct {
		name    string
		level   any
		cluster string
		want    DungeonRun
	}{
		{"T5_UNDEAD", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: 4, Level: 1, Faction: "Undead"}},
		{"T5_PORTAL", byte(4), "@RANDOMDUNGEON@a", DungeonRun{Tier: 4, Level: 4}}, // of a map that was bought
		{"T8_KEEPER_SOLO", byte(0), "@RANDOMDUNGEON@a", DungeonRun{Tier: 7, Level: -1, Faction: "Keeper"}},
		{"T1_MORGANA", byte(5), "@RANDOMDUNGEON@a", DungeonRun{Tier: 0, Level: -1, Faction: "Morgana"}},
		{"T4_HERETIC", nil, "@RANDOMDUNGEON@a", DungeonRun{Tier: 3, Level: -1, Faction: "Heretic"}},
		{"T9_UNDEAD", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
		{"T0_UNDEAD", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
		{"MISTS_SOLO_YELLOW", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
		{"T5", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
		{"T55UNDEAD", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
		{"X5_UNDEAD", byte(1), "@RANDOMDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
		{"T5_UNDEAD", byte(1), "@CORRUPTEDDUNGEON@a", DungeonRun{Tier: -1, Level: -1}},
	} {
		h := gatheringHandler(&now)
		sendEvent(h, events.EventNewRandomDungeonExit, photon.MapParams{1: []float32{-345, 135}, 3: tt.name, 9: tt.level, 18: byte(2)})
		now = now.Add(time.Minute)
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: tt.cluster, 64: []float32{-345, 135}, 65: "4213", 66: "4213"})
		r := h.GetActiveDungeon()
		if r == nil || r.Tier != tt.want.Tier || r.Level != tt.want.Level || r.Faction != tt.want.Faction {
			t.Errorf("%s of level %v to %s: %+v, want %+v", tt.name, tt.level, tt.cluster, r, tt.want)
		}
	}
}
