package handlers

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const gatherer = 113223 // the object of the character in the recording

// gatheringHandler has a character on a map, at the clock that now points to.
func gatheringHandler(now *time.Time) *AlbionHandler {
	h := fameHandler("Hero", *now)
	h.nowFunc = func() time.Time { return *now }
	h.LoadGameData(&gamedata.Data{Items: []gamedata.Item{{Index: 979, UniqueName: "T5_ROCK"}, {Index: 952, UniqueName: "T6_WOOD"}}})
	enterMap(h, gatherer, "3205")
	return h
}

func enterMap(h *AlbionHandler, object any, cluster string) {
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: object, 2: "Hero", 8: cluster})
}

// harvest sends the event in the form of the recording. The game leaves out or
// sends as bytes what is small.
func harvest(h *AlbionHandler, object, item, standard, bonus, premium any) {
	sendEvent(h, events.EventHarvestFinished, photon.MapParams{0: object, 3: int32(3205), 4: item, 5: standard, 6: bonus, 7: premium, 8: byte(4)})
}

func checkGathering(t *testing.T, h *AlbionHandler, want ...Gathering) {
	t.Helper()
	got := h.GatheringHistory()["Hero"]
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i, g := range got {
		if !g.First.Equal(want[i].First) || !g.Last.Equal(want[i].Last) {
			t.Errorf("record %d from %v to %v, want %v to %v", i, g.First, g.Last, want[i].First, want[i].Last)
		}
		g.First, g.Last = want[i].First, want[i].Last
		if g != want[i] {
			t.Errorf("record %d = %+v, want %+v", i, g, want[i])
		}
	}
}

// In the recording the stack in the bag grew by the sum of the normal amount and
// the bonus.
func TestGatheringIsJoined(t *testing.T) {
	start := fameDay1
	now := start
	h := gatheringHandler(&now)
	at := func(d time.Duration) time.Time { now = start.Add(d); return now }
	harvest(h, int32(gatherer), int16(979), byte(1), byte(1), byte(0))
	at(2 * time.Second)
	harvest(h, int32(gatherer), int16(952), byte(1), nil, nil)
	at(4 * time.Second)
	harvest(h, int32(gatherer), int16(979), byte(3), byte(2), byte(1))
	last := at(4*time.Second + gatheringGap - 1)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // just before the pause is too long
	pause := at(4*time.Second + 2*gatheringGap - 1)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	enterMap(h, int32(77), "9999")
	harvest(h, byte(77), int16(979), byte(1), nil, nil)
	harvest(h, byte(77), int16(5), byte(2), nil, nil) // not in the game's files
	checkGathering(t, h,
		Gathering{Item: "T5_ROCK", Map: "3205", First: start, Last: last, Harvests: 3, Amount: 9, Bonus: 3, Premium: 1},
		Gathering{Item: "T6_WOOD", Map: "3205", First: start.Add(2 * time.Second), Last: start.Add(2 * time.Second), Harvests: 1, Amount: 1},
		Gathering{Item: "T5_ROCK", Map: "3205", First: pause, Last: pause, Harvests: 1, Amount: 1},
		Gathering{Item: "T5_ROCK", Map: "9999", First: pause, Last: pause, Harvests: 1, Amount: 1},
		Gathering{Item: "#5", Map: "9999", First: pause, Last: pause, Harvests: 1, Amount: 2},
	)
}

func TestGatheringIgnoresNegativeAmounts(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	harvest(h, int32(gatherer), int16(979), int16(-1), byte(2), byte(3))
	harvest(h, int32(gatherer), int16(979), byte(4), int16(-1), byte(1))
	harvest(h, int32(gatherer), int16(979), byte(5), byte(1), int16(-1))
	checkGathering(t, h, Gathering{Item: "T5_ROCK", Map: "3205", First: now, Last: now, Harvests: 3, Amount: 16, Bonus: 3, Premium: 4})
}

func TestGatheringByDay(t *testing.T) {
	now := time.Date(2026, 12, 27, 23, 59, 0, 0, time.Local)
	h := gatheringHandler(&now)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	before := now
	now = now.Add(2 * time.Minute)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	after := now
	now = before // the clock was set back
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	one := func(at time.Time) Gathering {
		return Gathering{Item: "T5_ROCK", Map: "3205", First: at, Last: at, Harvests: 1, Amount: 1}
	}
	checkGathering(t, h, one(before), one(after), one(before))

	now = fameDay1
	h = gatheringHandler(&now)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	now = now.Add(-time.Minute) // on the same day
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	checkGathering(t, h, one(fameDay1), one(now))
}

func TestGatheringOfOthers(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	harvest(h, int32(gatherer+1), int16(979), byte(1), nil, nil)
	harvest(h, nil, int16(979), byte(1), nil, nil)
	harvest(h, int32(gatherer), int16(979), byte(0), nil, nil)
	harvest(h, int32(gatherer), int16(979), int16(-1), int16(-1), int16(-1))
	h.OnEvent(byte(events.EventHarvestFinished), nil)
	enterMap(h, int32(77), "9999")
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // the number of the last map
	checkGathering(t, h)
}

// After a start in the middle of a map, the first fame tells who we are.
func TestGatheringAfterALateStart(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	harvest(h, nil, int16(979), byte(1), nil, nil)
	checkGathering(t, h)
	sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(gatherer), 1: int64(14028473127181), 2: int32(652500), 3: int32(202500)})
	sendEvent(h, events.EventUpdateFame, photon.MapParams{1: int64(14028474000000), 2: int32(870000)}) // names no one
	// The total is lower than ours, so it is about someone else.
	sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(gatherer + 1), 1: int64(9000000000000), 2: int32(652500)})
	harvest(h, int32(gatherer+1), int16(979), byte(2), nil, nil)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	checkGathering(t, h, Gathering{Item: "#979", First: now, Last: now, Harvests: 1, Amount: 1}) // without the game's files

	unknown := NewAlbionHandler()
	sendEvent(unknown, events.EventUpdateFame, photon.MapParams{0: int32(gatherer), 1: int64(14028473127181), 2: int32(652500)})
	harvest(unknown, int32(gatherer), int16(979), byte(1), nil, nil)
	if got := unknown.GatheringHistory(); len(got) != 0 {
		t.Errorf("history without a character = %+v", got)
	}
}

func TestGatheringIsSaved(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	harvest(h, int32(gatherer), int16(979), byte(1), byte(1), byte(1))
	path := filepath.Join(t.TempDir(), "gathering.json")
	if err := h.SaveGathering(path); err != nil {
		t.Fatal(err)
	}
	want := h.GatheringHistory()["Hero"]
	h.ResetPersistedState()
	checkGathering(t, h)
	if err := h.LoadGathering(path); err != nil {
		t.Fatal(err)
	}
	checkGathering(t, h, want...)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // goes on with the record
	want[0].Harvests, want[0].Amount = 2, 4
	checkGathering(t, h, want...)

	got := h.GatheringHistory()
	got["Hero"][0].Amount = 100 // a copy
	got["Alt"] = nil
	checkGathering(t, h, want...)
	if got := h.GatheringHistory(); len(got) != 1 {
		t.Errorf("characters = %+v", got)
	}

	if err := h.LoadGathering(filepath.Join(t.TempDir(), "none.json")); err != nil {
		t.Errorf("without a file: %v", err)
	}
	checkGathering(t, h)
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	before := h.GatheringHistory()
	if err := h.LoadGathering(path); err == nil || !strings.Contains(err.Error(), ".corrupt-") {
		t.Errorf("corrupt file: %v, want an error that names the copy", err)
	}
	if got := h.GatheringHistory(); !reflect.DeepEqual(got, before) {
		t.Errorf("a corrupt file changed the history to %+v", got)
	}
}
