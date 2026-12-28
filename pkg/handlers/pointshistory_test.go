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

func sendChallenge(h *AlbionHandler, gained any) {
	code := events.EventPersonalSeasonPointsGained
	h.OnEvent(byte(code&0xff), photon.MapParams{0: gained, 1: int64(639339516252540082), events.ParamEventCode: int16(code)})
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
	joinWithBalances(h, map[any]any{byte(0): int64(175010000), byte(8): int64(1628352399), byte(7): int64(20000)})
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

// The values are those of four real fights; the chat said 85 for the last one.
func TestChallengePointsByDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	sendChallenge(h, int32(612339))
	checkPoints(t, h, nil) // no fame history yet

	sendFame(h, 1000, 100)
	sendChallenge(h, int32(0))
	checkPoints(t, h, nil)
	for _, gained := range []any{int32(612339), int32(612339), int64(1601520), int32(859488), nil, int32(-5)} {
		sendChallenge(h, gained)
	}
	h.handleChallengePoints(nil)
	now = now.AddDate(0, 0, 1)
	sendChallenge(h, int16(9000))
	checkPoints(t, h, map[PointKind]PointsHistory{
		PointsChallenge: {Since: fameDay1, Days: map[string]PointsDay{
			"2026-12-27": {Gained: 3685686}, "2026-12-28": {Gained: 9000},
		}},
	})
}

func sendChallengeTotals(h *AlbionHandler, names, totals any) {
	h.OnResponse(116, 0, "", photon.MapParams{2: names, 3: totals, events.ParamOperationCode: int16(372)})
}

// The game sends the totals only when a map loads, and starts the bonus of the
// day and the month again at midnight UTC.
func TestChallengePointsMoveTheTotals(t *testing.T) {
	now := time.Date(2026, 12, 30, 23, 30, 0, 0, time.UTC).In(time.FixedZone("", 2*60*60)) // the 31st here
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	sendFame(h, 1000, 100)
	names := []string{challengeOfDay, challengeOfMonth}
	check := func(step string, total, daily int64, day string) {
		t.Helper()
		p := h.FameHistory()["Hero"].Points[PointsChallenge]
		if p.Total == nil || *p.Total != total || p.Daily == nil || *p.Daily != (DailyPoints{Day: day, Points: daily}) {
			t.Fatalf("%s: total %v, daily %+v; want %d and %d on %s", step, p.Total, p.Daily, total, daily, day)
		}
		if today := p.Days[now.Format("2006-01-02")].Total; today == nil || *today != total {
			t.Errorf("%s: total of the day = %v, want %d", step, today, total)
		}
	}
	sendChallenge(h, int32(5))
	if p := h.FameHistory()["Hero"].Points[PointsChallenge]; p.Total != nil || p.Daily != nil {
		t.Errorf("totals before the game told them: %+v", p)
	}
	sendChallengeTotals(h, names, []int32{300, 9000})
	check("map", 9000, 300, "2026-12-30")
	sendChallenge(h, int32(50))
	check("fight", 9050, 350, "2026-12-30")
	copied := h.FameHistory()["Hero"].Points[PointsChallenge]
	copied.Daily.Points = 1
	check("copy", 9050, 350, "2026-12-30")
	now = now.Add(time.Hour)
	sendChallenge(h, int32(20))
	check("next day", 9070, 20, "2026-12-31")
	now = now.Add(24 * time.Hour)
	sendChallenge(h, int32(7))
	check("next month", 7, 7, "2027-01-01")
	sendChallengeTotals(h, names, []int32{8, 9})
	check("map again", 9, 8, "2027-01-01")
}

func TestChallengeTotal(t *testing.T) {
	names := []string{"PSPTRACKER_DAILY_01", "PSPTRACKER_MAIN_01", "PSPTRACKER_SECONDARY_01"}
	total := func(h *AlbionHandler) *int64 { return h.FameHistory()["Hero"].Points[PointsChallenge].Total }
	for _, totals := range []any{
		[]int32{1, 6964651, 3}, []int64{1, 6964651, 3}, []any{byte(1), int32(6964651), nil},
	} {
		h := fameHandler("Hero", fameDay1)
		sendFame(h, 1000, 100)
		sendChallengeTotals(h, names, totals)
		if got := total(h); got == nil || *got != 6964651 {
			t.Errorf("total from %T = %v, want 6964651", totals, got)
		}
	}

	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	sendChallengeTotals(h, []string{"PSPTRACKER_MAIN_01", "PSPTRACKER_DAILY_01"}, []int16{700, 5}) // another order
	// None of these tells the total.
	sendChallengeTotals(h, nil, nil)
	sendChallengeTotals(h, "text", []int32{1})
	sendChallengeTotals(h, names, nil)
	sendChallengeTotals(h, names, []int32{1})
	sendChallengeTotals(h, names[:1], []int32{1})
	sendChallengeTotals(h, names[:1], []int32{1, 2})
	sendChallengeTotals(h, []any{1, nil}, []int32{1, 2})
	sendChallengeTotals(h, map[any]any{}, []int32{1})
	h.handleChallengeTotals(0, nil)
	h.OnResponse(116, 1, "", photon.MapParams{2: names, 3: []int32{1, 2, 3}, events.ParamOperationCode: int16(372)}) // an error
	if got := total(h); got == nil || *got != 700 {
		t.Errorf("total = %v, want 700", got)
	}
	// A new month, before its first points.
	sendChallengeTotals(h, []string{}, []byte{})
	if got := total(h); got == nil || *got != 0 {
		t.Errorf("total = %v, want 0", got)
	}
}

// The code of an operation does not fit in a byte: 553 is not 41.
func TestOtherOperationIsNotAMapChange(t *testing.T) {
	for _, code := range []any{int16(553), int32(553), int64(553), 553} {
		if got := resolveOperationCode(41, photon.MapParams{events.ParamOperationCode: code}); got != 553 {
			t.Errorf("code from %T = %d, want 553", code, got)
		}
	}
}

func TestPointsWithoutValues(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	h.handleMightAndFavor(nil)
	h.handleJoinPoints("Hero", nil)
	sendPoints(h, nil, nil, nil)
	h.handleMightAndFavor(photon.MapParams{7: nil})
	for _, balances := range []any{nil, "text", map[any]any{}, map[any]any{byte(8): int64(5)}, map[any]any{byte(3): nil}, map[any]any{byte(7): nil}} {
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
		"fight":     func(h *AlbionHandler) { sendPoints(h, int32(100), int32(20), int64(5000)) },
		"challenge": func(h *AlbionHandler) { sendChallenge(h, int32(100)) },
		"challenge total": func(h *AlbionHandler) {
			sendChallengeTotals(h, []string{"PSPTRACKER_MAIN_01"}, []int32{5})
		},
		"faction points":   func(h *AlbionHandler) { sendFactionPoints(h, byte(3), int32(100), int64(5000)) },
		"faction standing": func(h *AlbionHandler) { sendStanding(h, byte(4), int32(100), int64(5000)) },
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
		if len(h.FameHistory()["Hero"].Points) == 0 {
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
