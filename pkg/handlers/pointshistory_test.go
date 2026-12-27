package handlers

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// sendPoints feeds the Might and Favor of a fight, as the game sends them.
func sendPoints(h *AlbionHandler, might, favor, favorTotal any) {
	p := photon.MapParams{0: byte(0), 1: might, 4: favor, 9: byte(0), events.ParamEventCode: int16(events.EventMightAndFavorReceivedEvent)}
	if favorTotal != nil {
		p[7] = favorTotal
	}
	h.OnEvent(byte(events.EventMightAndFavorReceivedEvent&0xff), p)
}

func joinWithBalances(h *AlbionHandler, balances any) {
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero", 104: balances})
}

func checkPoints(t *testing.T, h *AlbionHandler, want map[PointKind]PointsHistory) {
	t.Helper()
	got := h.FameHistory()["Hero"].Points
	for kind, p := range got {
		// Where the clock is in UTC, a date read from a file is the same time
		// but not deeply equal.
		if p.Since.Equal(want[kind].Since) {
			p.Since = want[kind].Since
			got[kind] = p
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("points = %+v, want %+v", got, want)
	}
}

// The values are those of four real fights, without Premium.
func TestPointsByDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	sendPoints(h, int32(8798), int32(2318), int64(453251359))
	joinWithBalances(h, map[any]any{byte(7): int64(453251359)})
	checkPoints(t, h, nil) // no fame history yet

	sendFame(h, 1000, 100)
	sendPoints(h, int32(8798), int32(2318), int64(453253677))
	sendPoints(h, int32(8798), int32(2318), int64(453255995))
	later := now.Add(time.Hour)
	now = later
	sendPoints(h, int32(182390), int32(48059), int64(453304054))
	sendPoints(h, int32(52531), int32(13841), int64(453317895))
	want := map[PointKind]PointsHistory{
		PointsMight: {Since: fameDay1, Days: map[string]PointsDay{"2026-12-27": {Gained: 252517}}},
		PointsFavor: {Since: fameDay1, Total: new(int64(453317895)), Days: map[string]PointsDay{
			"2026-12-27": {Total: new(int64(453317895)), Gained: 66536},
		}},
	}
	checkPoints(t, h, want)

	// The next day some Favor was spent, and the login tells what is left.
	now = fameDay1.AddDate(0, 0, 1)
	joinWithBalances(h, map[any]any{byte(1): int64(175010000), byte(3): int64(1628352399), byte(7): int64(20000)})
	favor := want[PointsFavor]
	favor.Total = new(int64(20000))
	favor.Days["2026-12-28"] = PointsDay{Total: new(int64(20000))}
	want[PointsFavor] = favor
	checkPoints(t, h, want)
	joinWithBalances(h, map[any]any{byte(7): int64(0)}) // all of it
	favor.Total = new(int64(0))
	favor.Days["2026-12-28"] = PointsDay{Total: new(int64(0))}
	want[PointsFavor] = favor
	checkPoints(t, h, want)
}

func TestPointsWithoutValues(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	h.handleMightAndFavor(nil)
	h.handleJoinPoints("Hero", nil)
	sendPoints(h, nil, nil, nil)
	h.handleMightAndFavor(photon.MapParams{7: nil})
	for _, balances := range []any{nil, "text", map[any]any{}, map[any]any{byte(3): int64(5)}, map[any]any{byte(7): nil}} {
		joinWithBalances(h, balances)
	}
	checkPoints(t, h, nil)

	// A gain without a total leaves the total unknown.
	sendPoints(h, int32(-5), int32(2318), nil)
	checkPoints(t, h, map[PointKind]PointsHistory{
		PointsFavor: {Since: fameDay1, Days: map[string]PointsDay{"2026-12-27": {Gained: 2318}}},
	})
}

func TestPointsAreSavedAndCopied(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	sendPoints(h, int32(100), int32(20), int64(0))
	want := map[PointKind]PointsHistory{
		PointsMight: {Since: fameDay1, Days: map[string]PointsDay{"2026-12-27": {Gained: 100}}},
		PointsFavor: {Since: fameDay1, Total: new(int64(0)), Days: map[string]PointsDay{"2026-12-27": {Total: new(int64(0)), Gained: 20}}},
	}
	copied := h.FameHistory()["Hero"].Points
	copied[PointsMight].Days["2026-12-27"] = PointsDay{}
	*copied[PointsFavor].Total = 5
	*copied[PointsFavor].Days["2026-12-27"].Total = 6
	delete(copied, PointsFavor)
	checkPoints(t, h, want)

	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	after := fameHandler("Hero", fameDay1)
	if err := after.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	checkPoints(t, after, want)
}

// A file with points but no days must not break the next gain.
func TestPointsFileWithoutDays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fame-history.json")
	data := `{"characters":{"Hero":{"start_total":1000,"total":1000,"points":{"might":{"since":"2026-12-27T00:00:00Z"}}}}}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	h := fameHandler("Hero", fameDay1)
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	sendPoints(h, int32(100), nil, nil)
	if got := h.FameHistory()["Hero"].Points[PointsMight].Days["2026-12-27"].Gained; got != 100 {
		t.Errorf("gained %d, want 100", got)
	}
}

// Capture and saving run side by side. The race detector fails this test when
// they share data without the lock.
func TestPointsSaveDuringCapture(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	var capture sync.WaitGroup
	for range 2 { // one goroutine for each network device
		capture.Go(func() {
			for range 250 {
				sendPoints(h, int32(100), int32(20), int64(5000))
				joinWithBalances(h, map[any]any{byte(7): int64(5000)})
			}
		})
	}
	for range 20 {
		if favor := h.FameHistory()["Hero"].Points[PointsFavor]; favor.Total != nil {
			*favor.Total++
		}
		if err := h.SaveFameHistory(path); err != nil {
			t.Error(err)
		}
	}
	capture.Wait()
	checkPoints(t, h, map[PointKind]PointsHistory{
		PointsMight: {Since: fameDay1, Days: map[string]PointsDay{"2026-12-27": {Gained: 50_000}}},
		PointsFavor: {Since: fameDay1, Total: new(int64(5000)), Days: map[string]PointsDay{"2026-12-27": {Total: new(int64(5000)), Gained: 10_000}}},
	})
}

// A server switch holds fameMu while it changes the history.
func TestPointsWaitForAServerSwitch(t *testing.T) {
	for name, send := range map[string]func(*AlbionHandler){
		"fight": func(h *AlbionHandler) { sendPoints(h, int32(100), int32(20), int64(5000)) },
		"login": func(h *AlbionHandler) {
			h.handleJoinPoints("Hero", photon.MapParams{104: map[any]any{byte(7): int64(5000)}})
		},
	} {
		h := fameHandler("Hero", fameDay1)
		sendFame(h, 1000, 100)
		done := make(chan struct{})
		h.fameMu.Lock()
		go func() {
			defer close(done)
			send(h)
		}()
		select {
		case <-done:
			t.Errorf("%s: points were recorded during the switch", name)
		case <-time.After(30 * time.Millisecond):
		}
		h.fameMu.Unlock()
		<-done
		if h.FameHistory()["Hero"].Points[PointsFavor].Total == nil {
			t.Errorf("%s: points were lost", name)
		}
	}
}

// The protocol picks the width of each number by its size.
func TestPointsInAnyIntegerWidth(t *testing.T) {
	for _, balances := range []any{
		map[any]any{byte(7): byte(200)},
		map[any]any{byte(7): int16(200)},
		map[any]any{int16(7): int32(200)},
		map[any]any{int32(7): int64(200)},
	} {
		h := fameHandler("Hero", fameDay1)
		sendFame(h, 1000, 100)
		joinWithBalances(h, balances)
		if got := h.FameHistory()["Hero"].Points[PointsFavor].Total; got == nil || *got != 200 {
			t.Errorf("Favor from %#v = %v, want 200", balances, got)
		}
	}
	for _, total := range []any{byte(200), int16(200), int32(200), int64(200)} {
		h := fameHandler("Hero", fameDay1)
		sendFame(h, 1000, 100)
		sendPoints(h, total, total, total)
		points := h.FameHistory()["Hero"].Points
		if got := points[PointsFavor].Total; got == nil || *got != 200 {
			t.Errorf("Favor from %T = %v, want 200", total, got)
		}
		for _, kind := range []PointKind{PointsMight, PointsFavor} {
			if got := points[kind].Days["2026-12-27"].Gained; got != 200 {
				t.Errorf("%s gained from %T = %d, want 200", kind, total, got)
			}
		}
	}
}
