package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func sendEvent(h *AlbionHandler, code events.EventCode, params photon.MapParams) {
	params[events.ParamEventCode] = int16(code)
	h.OnEvent(byte(code&0xff), params)
}

// grabSilver sends what the game does, which leaves out where it came from.
func grabSilver(h *AlbionHandler, taker any, name string, amount int32) {
	sendEvent(h, events.EventOtherGrabbedLoot, photon.MapParams{0: taker, 2: name, 3: true, 5: amount})
}

// silverHandler returns a handler, its clock and the silver it reported.
func silverHandler() (h *AlbionHandler, now *time.Time, got *[]string) {
	h, now, got = NewAlbionHandler(), new(time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)), new([]string)
	h.nowFunc = func() time.Time { return *now }
	h.SetLocalPlayer("Hero")
	h.SetEventCallback(func(kind, _ string, data any) {
		if d, ok := data.(*SilverEventData); ok && kind == "silver" {
			*got = append(*got, fmt.Sprintf("%s %d%s", d.LootedBy, d.Amount, d.From()))
		}
	})
	return h, now, got
}

func checkSilver(t *testing.T, got *[]string, want ...string) {
	t.Helper()
	if len(*got)+len(want) > 0 && !reflect.DeepEqual(*got, want) {
		t.Errorf("reported %q, want %q", *got, want)
	}
	*got = nil
}

// The values are those of real recordings.
func TestSilverSource(t *testing.T) {
	h, _, got := silverHandler()
	grabSilver(h, int32(109), "Hero", 1383375)
	if total := h.GetTotalSilver(); total != 138 {
		t.Errorf("silver = %d before its source, want 138", total)
	}
	checkSilver(t, got)
	sendEvent(h, events.EventUpdateMoney, photon.MapParams{0: int32(109), 1: int64(39736212646)})
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(77), 2: int32(77)}) // of another player
	checkSilver(t, got)
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(128), 3: int32(1383375)})
	checkSilver(t, got, "Hero 138 from the ground")

	grabSilver(h, int32(340030), "Other", 340000000)
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(340030), 2: int32(340030), 3: int32(340000000)})
	checkSilver(t, got, "Other 34000 from a silver bag")

	// The game sends a small ID in a single byte.
	grabSilver(h, byte(109), "Hero", 920000)
	checkSilver(t, got)
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: byte(109), 2: byte(128)})
	checkSilver(t, got, "Hero 92 from the ground")

	// Only once, and without the silver there is nothing to report.
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(340030), 2: int32(340030)})
	checkSilver(t, got)
	if total := h.GetTotalSilver(); total != 230 {
		t.Errorf("silver = %d, want 230", total)
	}

	// A source told with the silver is right, and there is nothing to wait for.
	sendEvent(h, events.EventOtherGrabbedLoot, photon.MapParams{0: int32(109), 1: "Mob", 2: "Hero", 3: true, 5: int32(920000)})
	checkSilver(t, got, "Hero 92 from Mob")
}

// The values of a run in the game, where the bags of a chest were opened at once.
func TestRunSilverWithoutBags(t *testing.T) {
	h, now, _ := silverHandler()
	take := func(source int32) { sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: source}) }
	check := func(want, total int64) {
		t.Helper()
		if r := h.GetActiveDungeon(); r == nil || r.Silver != want || h.GetTotalSilver() != total {
			t.Errorf("run = %+v of a total of %d, want %d of %d", r, h.GetTotalSilver(), want, total)
		}
	}
	grabSilver(h, int32(109), "Hero", 250000000)
	take(109) // without a run
	enterFrom(h, "@HELLDUNGEON@a", "4000")
	grabSilver(h, int32(109), "Hero", 2060000)
	take(128)
	check(206, 25206)
	grabSilver(h, int32(109), "Hero", 250000000)
	take(109)
	check(206, 50206)
	grabSilver(h, int32(77), "Other", 250000000)
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(77), 2: int32(77)})
	check(206, 50206)

	// The bag was opened just before the next run.
	grabSilver(h, int32(109), "Hero", 250000000)
	*now = now.Add(time.Millisecond)
	enterFrom(h, "@MISTS@a", "4000")
	take(109)
	check(0, 75206)
	if got := h.GetDungeonRuns()[0]; got.Silver != 206 {
		t.Errorf("the run that ended has %d, want 206", got.Silver)
	}
}

// A bag and silver from the ground may both come before their sources, in any order.
func TestSilverSourcesAfterAll(t *testing.T) {
	take := func(h *AlbionHandler, source, amount, tax int32) {
		sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: source, 3: amount, 5: tax})
	}
	for name, bagFirst := range map[string]bool{"bag first": true, "ground first": false} {
		t.Run(name, func(t *testing.T) {
			h, _, got := silverHandler()
			enterFrom(h, "@MISTS@a", "4000")
			grabSilver(h, int32(109), "Hero", 250000000)
			grabSilver(h, int32(109), "Hero", 11303955)
			checkSilver(t, got, "Hero 25000")
			if bagFirst {
				take(h, 109, 250000000, 0)
			}
			take(h, 128, 11898900, 594945)
			if !bagFirst {
				take(h, 109, 250000000, 0)
			}
			checkSilver(t, got, "Hero 1130 from the ground")
			if r := h.GetActiveDungeon(); r.Silver != 1130 {
				t.Errorf("run has %d of silver, want 1130", r.Silver)
			}

			// The bag is the last one, and the taxed silver is told apart by its amount.
			grabSilver(h, int32(109), "Hero", 11303955)
			grabSilver(h, int32(109), "Hero", 250000000)
			take(h, 128, 11898900, 594945)
			take(h, 109, 250000000, 0)
			checkSilver(t, got, "Hero 1130", "Hero 25000 from a silver bag")

			// The other tax, with the values of a recording.
			grabSilver(h, int32(109), "Hero", 289326870)
			grabSilver(h, int32(109), "Hero", 250000000)
			sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(128), 3: int32(304554600), 4: int32(15227730)})
			take(h, 109, 250000000, 0)
			checkSilver(t, got, "Hero 28932", "Hero 25000 from a silver bag")
		})
	}
}

// Without the amount, silver is only matched when there is nothing to choose from.
func TestSilverSourceIsNotGuessed(t *testing.T) {
	h, now, got := silverHandler()
	enterFrom(h, "@MISTS@a", "4000")
	take := func(source int32) { sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: source}) }
	grabSilver(h, int32(77), "Other", 10000)
	grabSilver(h, int32(109), "Hero", 11303955)
	grabSilver(h, int32(109), "Hero", 250000000)
	checkSilver(t, got, "Other 1", "Hero 1130")
	take(109)
	take(128)
	checkSilver(t, got)
	*now = now.Add(silverWait)
	h.ReportLateSilver()
	checkSilver(t, got, "Hero 25000")
	if r := h.GetActiveDungeon(); r.Silver != 26130 {
		t.Errorf("run has %d of silver, want 26130", r.Silver)
	}

	grabSilver(h, int32(109), "Hero", 250000000)
	grabSilver(h, int32(77), "Other", 10000)
	take(109)
	if r := h.GetActiveDungeon(); r.Silver != 26130 {
		t.Errorf("run has %d of silver after the only bag, want 26130", r.Silver)
	}
}

// The second of two equal bags is the one that can still tell its source, and each one is
// taken out of its own run.
func TestEqualBagsInTwoRuns(t *testing.T) {
	h, _, got := silverHandler()
	take := func() {
		sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(109), 3: int32(250000000)})
	}
	enterFrom(h, "@MISTS@a", "4000")
	grabSilver(h, int32(109), "Hero", 250000000)
	enterFrom(h, "@MISTS@b", "4000")
	grabSilver(h, int32(109), "Hero", 250000000)
	checkSilver(t, got, "Hero 25000")
	take()
	checkSilver(t, got, "Hero 25000 from a silver bag")
	if r := h.GetActiveDungeon(); r.Silver != 0 {
		t.Errorf("the run that goes on has %d of silver, want 0", r.Silver)
	}
	take()
	checkSilver(t, got)
	for _, r := range h.GetDungeonRuns() {
		if r.Silver != 0 {
			t.Errorf("a run has %d of silver, want 0", r.Silver)
		}
	}
}

// Once both are reported, their sources belong to them in the order they came.
func TestEqualSilverAlreadyReported(t *testing.T) {
	h, _, got := silverHandler()
	take := func(source int32) {
		sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: source, 3: int32(250000000)})
	}
	enterFrom(h, "@MISTS@a", "4000")
	grabSilver(h, int32(109), "Hero", 250000000) // a bag
	enterFrom(h, "@MISTS@b", "4000")
	grabSilver(h, int32(109), "Hero", 250000000) // from the ground
	grabSilver(h, int32(109), "Hero", 920000)
	checkSilver(t, got, "Hero 25000", "Hero 25000")
	take(109)
	take(128)
	checkSilver(t, got)
	if r := h.GetDungeonRuns()[0]; r.Silver != 0 {
		t.Errorf("the run with the bag has %d of silver, want 0", r.Silver)
	}
	if r := h.GetActiveDungeon(); r.Silver != 25092 {
		t.Errorf("the other run has %d of silver, want 25092", r.Silver)
	}
}

// The frontends keep what was reported, so it must not change when the source comes late.
func TestReportedSilverStaysAsItWas(t *testing.T) {
	h, _, _ := silverHandler()
	var reported []*SilverEventData
	h.SetEventCallback(func(kind, _ string, data any) {
		if d, ok := data.(*SilverEventData); ok && kind == "silver" {
			reported = append(reported, d)
		}
	})
	grabSilver(h, int32(109), "Hero", 250000000)
	grabSilver(h, int32(109), "Hero", 2060000)
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(109), 3: int32(250000000)})
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(128), 3: int32(2060000)})
	if len(reported) != 2 || reported[0].From() != "" || reported[1].From() != " from the ground" {
		t.Errorf("reported %+v", reported)
	}
}

// Another device can tell a new map at any moment between the messages of a bag.
func TestRunSilverWhileRunsChange(t *testing.T) {
	h, now, _ := silverHandler()
	h.SetEventCallback(nil)
	done := make(chan struct{})
	var group sync.WaitGroup
	group.Go(func() {
		defer close(done)
		for range 20000 {
			grabSilver(h, int32(109), "Hero", 10000)
			sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(109)})
		}
	})
	check := func(r DungeonRun) {
		if r.Silver < 0 || r.Silver > 1 { // one bag at most is between its messages
			t.Errorf("a run has %d of silver from bags", r.Silver)
		}
	}
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		h.EnterDungeon(*now)
		check(*h.GetActiveDungeon())
	}
	group.Wait()
	for _, r := range h.GetDungeonRuns() {
		if r.Silver != 0 {
			t.Fatalf("a run has %d of silver from bags", r.Silver)
		}
	}
}

func TestSilverWithoutSource(t *testing.T) {
	h, now, got := silverHandler()
	// The source did not come, and any later event shows that.
	grabSilver(h, int32(109), "Hero", 1383375)
	*now = now.Add(99 * time.Millisecond)
	sendEvent(h, events.EventLeave, photon.MapParams{0: int32(5)})
	h.ReportLateSilver()
	checkSilver(t, got)
	*now = now.Add(time.Millisecond)
	sendEvent(h, events.EventLeave, photon.MapParams{0: int32(5)})
	checkSilver(t, got, "Hero 138")

	// The game went quiet.
	grabSilver(h, int32(109), "Hero", 1383375)
	*now = now.Add(100 * time.Millisecond)
	h.ReportLateSilver()
	checkSilver(t, got, "Hero 138")
	h.ReportLateSilver()
	checkSilver(t, got)

	// The source of another player's silver came instead.
	grabSilver(h, int32(109), "Hero", 1383375)
	*now = now.Add(100 * time.Millisecond)
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(77), 2: int32(128)})
	checkSilver(t, got, "Hero 138")

	// The next silver came first.
	grabSilver(h, int32(109), "Hero", 1383375)
	grabSilver(h, int32(109), "Hero", 920000)
	checkSilver(t, got, "Hero 138")
	sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 3: int32(920000)})
	checkSilver(t, got, "Hero 92")

	// Nothing says who took it, so nothing could match it.
	grabSilver(h, int32(0), "Hero", 1383375)
	checkSilver(t, got, "Hero 138")
}

// Silver that does not wait must not be reported before the one that does, nor
// leave it to take a later source.
func TestSilverKeepsItsOrder(t *testing.T) {
	h, _, got := silverHandler()
	for want, next := range map[string]photon.MapParams{
		"Hero 92 from Mob": {0: int32(109), 1: "Mob", 2: "Hero", 3: true, 5: int32(920000)},
		"Hero 92":          {2: "Hero", 3: true, 5: int32(920000)}, // nor who took it
	} {
		grabSilver(h, int32(109), "Hero", 1383375)
		sendEvent(h, events.EventOtherGrabbedLoot, next)
		checkSilver(t, got, "Hero 138", want)
		sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(109), 2: int32(128)})
		checkSilver(t, got)
	}
}

// The clock of the service and each capture device have their own goroutine.
func TestSilverIsReportedOnce(t *testing.T) {
	h := NewAlbionHandler()
	var reported atomic.Int64
	h.SetEventCallback(func(kind, _ string, data any) {
		if kind == "silver" && data.(*SilverEventData).Amount == 92 {
			reported.Add(1)
		}
		if h.silverMu.TryLock() {
			h.silverMu.Unlock()
			t.Error("another device could report its silver first")
		}
	})
	for range 2 { // reported by the next silver, and by its source
		grabSilver(h, int32(1), "Hero", 920000)
	}
	for range 2 {
		sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(1), 2: int32(9), 3: int32(920000)})
	}
	reported.Store(0)

	const devices, each = 4, 200
	var group sync.WaitGroup
	for device := range devices {
		group.Go(func() {
			for range each {
				grabSilver(h, int32(device+1), "Hero", 920000)
				sendEvent(h, events.EventTakeSilver, photon.MapParams{0: int32(device + 1), 2: int32(9)})
				h.ReportLateSilver()
			}
		})
	}
	group.Wait()
	h.nowFunc = func() time.Time { return time.Now().Add(time.Hour) }
	h.ReportLateSilver()
	if got := reported.Load(); got != devices*each {
		t.Errorf("reported %d times, want %d", got, devices*each)
	}
}

func TestTotalsSince(t *testing.T) {
	h, now, _ := silverHandler()
	since := func(want string) {
		t.Helper()
		if got := h.CurrentStats(*now).Since; got != want {
			t.Errorf("since = %q, want %q", got, want)
		}
	}
	path := filepath.Join(t.TempDir(), "stats.json")
	since("")
	grabSilver(h, int32(109), "Hero", 1383375)
	since("2026-12-27")
	*now = now.AddDate(1, 0, 0) // the first day is pruned
	h.stats.addKill(*now)
	since("2026-12-27")
	if err := h.SaveTotalStats(path); err != nil {
		t.Fatal(err)
	}
	h.ResetPersistedState()
	since("")
	h.stats.addKill(*now)
	since("2027-12-27")
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatal(err)
	}
	since("2026-12-27")

	files := map[string]struct{ file, before, after string }{
		"empty": {`{}`, "", "2027-12-27"},
		"all days": {`{"fame": 3, "silver": 2, "respec": 5, "respec_silver": 7, "kills": 4, "deaths": 6, "loot": 8, "daily": {
			"2026-12-26": {"fame": 1, "silver": 2, "kills": 4, "deaths": 6}, "2026-12-25": {"fame": 2, "respec": 5, "respec_silver": 7, "loot": 8}}}`, "2026-12-25", "2026-12-25"},
		"lost days": {`{"fame": 9, "daily": {"2026-12-26": {"fame": 1}}}`, "", ""},
		"no days":   {`{"loot": 9}`, "", ""},
	}
	for _, field := range []string{"fame", "silver", "respec", "respec_silver", "kills", "deaths", "loot"} {
		files["lost "+field] = struct{ file, before, after string }{
			fmt.Sprintf(`{%q: 9, "daily": {"2026-12-26": {%q: 1}}}`, field, field), "", "",
		}
	}
	for name, c := range files {
		if err := os.WriteFile(path, []byte(c.file), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := h.LoadTotalStats(path); err != nil {
			t.Fatal(err)
		}
		t.Log(name)
		since(c.before)
		h.stats.addFame(1, *now)
		since(c.after)
	}
}
