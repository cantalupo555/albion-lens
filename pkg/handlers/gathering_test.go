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
	last := at(4*time.Second + GatheringGap - 1)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // just before the pause is too long
	pause := at(4*time.Second + 2*GatheringGap - 1)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	end := at(5*time.Second + 2*GatheringGap)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // goes on with the newest one
	enterMap(h, int32(77), "9999")
	harvest(h, byte(77), int16(979), byte(1), nil, nil)
	harvest(h, byte(77), int16(5), byte(2), nil, nil) // not in the game's files
	checkGathering(t, h,
		Gathering{Item: "T5_ROCK", Map: "3205", First: start, Last: last, Harvests: 3, Amount: 9, Bonus: 3, Premium: 1},
		Gathering{Item: "T6_WOOD", Map: "3205", First: start.Add(2 * time.Second), Last: start.Add(2 * time.Second), Harvests: 1, Amount: 1},
		Gathering{Item: "T5_ROCK", Map: "3205", First: pause, Last: end, Harvests: 2, Amount: 2},
		Gathering{Item: "T5_ROCK", Map: "9999", First: end, Last: end, Harvests: 1, Amount: 1},
		Gathering{Item: "#5", Map: "9999", First: end, Last: end, Harvests: 1, Amount: 2},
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
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // may be anyone on the other server
	checkGathering(t, h)
	now = now.Add(time.Second)
	enterMap(h, gatherer, "3205")
	if err := h.LoadGathering(path); err != nil {
		t.Fatal(err)
	}
	checkGathering(t, h, want...)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // another run, so another record
	want = append(want, Gathering{Item: "T5_ROCK", Map: "3205", First: now, Last: now, Harvests: 1, Amount: 1})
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

// In the recording the stack arrives just before the harvest that it grew from.
func TestGatheringValue(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	stack := func(item, value any) {
		sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: int32(113271), 1: item, 2: byte(4), 4: value})
	}
	harvest(h, int32(gatherer), int16(979), byte(1), byte(1), nil) // no value yet
	stack(int16(979), int32(984244))
	stack(int16(952), int32(7872000))
	harvest(h, int32(gatherer), int16(979), byte(2), byte(1), nil)
	stack(int16(979), nil) // the game did not tell: keep the last one
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	stack(int16(979), int32(1000000))
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	rock := Gathering{Item: "T5_ROCK", Map: "3205", First: now, Last: now, Harvests: 4, Amount: 7, Bonus: 2, Value: 4*984244 + 1000000}
	checkGathering(t, h, rock)

	h.ResetPersistedState() // another server
	enterMap(h, gatherer, "3205")
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	checkGathering(t, h, Gathering{Item: "T5_ROCK", Map: "3205", First: now, Last: now, Harvests: 1, Amount: 1})
}

func TestGatheringOfANewSession(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	now = now.Add(time.Second)
	h.SplitGathering()
	split := now
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	now = now.Add(time.Second)
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	checkGathering(t, h,
		Gathering{Item: "T5_ROCK", Map: "3205", First: fameDay1, Last: fameDay1, Harvests: 1, Amount: 1},
		Gathering{Item: "T5_ROCK", Map: "3205", First: split, Last: now, Harvests: 2, Amount: 2})
}

func TestItemName(t *testing.T) {
	h := NewAlbionHandler()
	if got := h.ItemName("T5_ROCK"); got != "T5_ROCK" {
		t.Errorf("without the game's files = %q", got)
	}
	h.LoadGameData(&gamedata.Data{Items: []gamedata.Item{{Index: 961, UniqueName: "T5_WOOD_LEVEL2@2", Name: "Rare Cedar Logs"}}})
	if got := h.ItemName("T5_WOOD_LEVEL2@2"); got != "T5.2 Rare Cedar Logs" {
		t.Errorf("name = %q", got)
	}
	if got := h.ItemName("#5"); got != "#5" {
		t.Errorf("unknown item = %q", got)
	}
}

// The object is only known together with a player and its map.
func TestGatheringNeedsTheCurrentMap(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(77), 8: "9999"}) // without a name
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil)
	harvest(h, int32(77), int16(979), byte(1), nil, nil)
	checkGathering(t, h)
}

// The ChangeCluster response comes seconds before the Join response, and sometimes
// again after it.
func TestGatheringWhileTheMapLoads(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	change := func() { h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "9999"}) }
	change()
	harvest(h, int32(gatherer), int16(979), byte(1), nil, nil) // late, from the map before
	checkGathering(t, h)
	enterMap(h, int32(77), "9999")
	change()
	harvest(h, int32(77), int16(979), byte(1), nil, nil)
	checkGathering(t, h, Gathering{Item: "T5_ROCK", Map: "9999", First: now, Last: now, Harvests: 1, Amount: 1})
}

// Each capture device has its own goroutine. Needs the race detector.
func TestGatheringDuringMapChanges(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 2000 {
			enterMap(h, int32(1), "3205")
			enterMap(h, int32(2), "9999")
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		harvest(h, int32(1), int16(979), byte(1), nil, nil)
		harvest(h, int32(2), int16(952), byte(1), nil, nil)
	}
	maps := map[string]string{"T5_ROCK": "3205", "T6_WOOD": "9999"}
	for _, g := range h.GatheringHistory()["Hero"] {
		if g.Map != maps[g.Item] {
			t.Errorf("%s was kept with the map %s", g.Item, g.Map)
		}
	}
}

// Fame events of a recording came twice, 0.25 seconds apart.
func TestGatheringCountsARepeatedHarvestOnce(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	send := func(end int64) {
		sendEvent(h, events.EventHarvestFinished, photon.MapParams{0: int32(gatherer), 2: end, 4: int16(979), 5: byte(1)})
	}
	const first = 639340261049983906 // from the recording
	for i := range int64(10) {
		send(first + i)
		send(first + i)
		send(first + max(0, i-7)) // late, after others
	}
	send(first - 1) // lost at first, so it only arrives now
	checkGathering(t, h, Gathering{Item: "T5_ROCK", Map: "3205", First: now, Last: now, Harvests: 11, Amount: 11})
}
