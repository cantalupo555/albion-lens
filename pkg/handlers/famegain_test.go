package handlers

import (
	"sync"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// fameEvent is one fame event in the game's units, 10000 per fame.
type fameEvent struct {
	at            time.Duration
	total, gained int64
}

func feedFame(h *AlbionHandler, e fameEvent) {
	h.OnEvent(byte(events.EventUpdateFame), photon.MapParams{
		1:                     e.total,
		2:                     e.gained,
		events.ParamEventCode: int16(events.EventUpdateFame),
	})
}

// playFame feeds the events and returns the fame counted and the fame shown
// in the notifications.
func playFame(h *AlbionHandler, evs []fameEvent) (counted, shown int64) {
	h.SetEventCallback(func(kind, _ string, data interface{}) {
		if d, ok := data.(*FameEventData); ok && kind == "fame" {
			shown += d.Gained
		}
	})
	before := h.GetTotalFame()
	for _, e := range evs {
		h.nowFunc = func() time.Time { return fameDay1.Add(e.at) }
		feedFame(h, e)
	}
	return h.GetTotalFame() - before, shown
}

// Recorded from the game on 2026-12-27.
var (
	// Ten T2 bows in two batches, one event per quality: 480 fame.
	bowsBefore int64 = 32366591518
	bows             = []fameEvent{
		{0, 32370431518, 2400000},
		{0, 32370431518, 960000},
		{0, 32370431518, 480000},
		{2391 * time.Millisecond, 32371391518, 480000},
		{2391 * time.Millisecond, 32371391518, 480000},
	}
	// 319 T2 planks, the first batch sent twice: 478.5 fame.
	planksBefore int64 = 32355881518
	planks             = []fameEvent{
		{0, 32358881518, 3000000},
		{262 * time.Millisecond, 32358881518, 3000000},
		{6710 * time.Millisecond, 32359976518, 1095000},
		{10983 * time.Millisecond, 32360381518, 405000},
		{14308 * time.Millisecond, 32360531518, 150000},
		{17574 * time.Millisecond, 32360591518, 60000},
		{20873 * time.Millisecond, 32360621518, 30000},
		{22140 * time.Millisecond, 32360636518, 15000},
		{23810 * time.Millisecond, 32360651518, 15000},
		{24952 * time.Millisecond, 32360666518, 15000},
	}
	// A fish caught, then eaten: only the catch is part of the total.
	fishBefore int64 = 32354537518
	fish             = []fameEvent{
		{0, 32354837518, 300000},
		{4 * time.Minute, 32354837518, 150000},
	}
)

func TestFameGainFollowsTheTotal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before int64
		events []fameEvent
		want   int64
	}{
		{"several qualities", bowsBefore, bows, 480},
		{"repeated batch and fractions", planksBefore, planks, 478},
		{"eaten fish", fishBefore, fish, 30},
		{"gain above the reported one", 50000000000, []fameEvent{{0, 50015000000, 10000000}}, 1500},
	} {
		for _, first := range []bool{false, true} {
			name := tc.name
			if first {
				if tc.name == "gain above the reported one" {
					continue // needs a previous total
				}
				name += ", first after launch"
			}
			t.Run(name, func(t *testing.T) {
				h := fameHandler("Hero", fameDay1)
				if !first {
					h.totalFame.Store(tc.before)
				}
				counted, shown := playFame(h, tc.events)
				if counted != tc.want || shown != tc.want {
					t.Errorf("counted %d and showed %d, want %d", counted, shown, tc.want)
				}
			})
		}
	}
}

func TestFameGainFirstTotal(t *testing.T) {
	const ms = time.Millisecond
	for name, tc := range map[string]struct {
		events []fameEvent
		want   int64
		notify int
	}{
		"another gain inside the window":  {[]fameEvent{{0, 50010000000, 10000000}, {99 * ms, 50010000000, 5000000}}, 1500, 2},
		"repeat at the end of the window": {[]fameEvent{{0, 50010000000, 10000000}, {100 * ms, 50010000000, 10000000}}, 1000, 1},
		"total only, then its gain":       {[]fameEvent{{0, 50010000000, 0}, {0, 50010000000, 10000000}}, 0, 0},
		"gain above the total":            {[]fameEvent{{0, 50000000, 90000000}}, 5000, 1},
		"less than one fame":              {[]fameEvent{{0, 50010005000, 4000}, {200 * ms, 50010009000, 4000}}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := fameHandler("Hero", fameDay1)
			notified := 0
			h.SetEventCallback(func(kind, _ string, _ interface{}) {
				if kind == "fame" {
					notified++
				}
			})
			for _, e := range tc.events {
				h.nowFunc = func() time.Time { return fameDay1.Add(e.at) }
				feedFame(h, e)
			}
			if got := h.GetTotalFame(); got != tc.want || notified != tc.notify {
				t.Errorf("counted %d in %d notifications, want %d in %d", got, notified, tc.want, tc.notify)
			}
		})
	}
}

// Each capture device handles its packets in its own goroutine.
func TestFameGainFromSeveralDevices(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	const start, gains = 50000000000, 200
	feedFame(h, fameEvent{total: start})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for i := int64(1); i <= gains; i++ {
				feedFame(h, fameEvent{total: start + i*10000, gained: 10000})
			}
		})
	}
	wg.Wait()
	if got := h.GetTotalFame(); got != gains {
		t.Errorf("counted %d, want %d", got, gains)
	}
}

func TestFameHistoryTakesAllGainsOfTheFirstTotal(t *testing.T) {
	const start, total = 3_236_659, 3_237_139
	h := fameHandler("Hero", fameDay1)
	playFame(h, bows)
	h.nowFunc = func() time.Time { return fameDay1.Add(2391 * time.Millisecond) }
	checkFame(t, h, "Hero", start, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 480},
	})

	// The fame earned while closed must not include the other qualities.
	h = fameHandler("Hero", fameDay1)
	sendFame(h, start-1000, 0)
	h = restart(t, h, "Hero", fameDay1)
	playFame(h, bows)
	checkFame(t, h, "Hero", start-1000, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 480, Away: 1000},
	})

	// A profile read first already gives the exact total before the craft.
	h = fameHandler("Hero", fameDay1)
	h.fameHistory.recordProfile("Hero", FameProfile{ReadAt: fameDay1, TotalFame: start})
	playFame(h, bows)
	c := h.fameHistory.snapshot()["Hero"]
	if d := c.Days["2026-12-27"]; c.StartTotal != start || d != (FameDay{Total: total, Gained: 480}) {
		t.Errorf("after a profile: start %d, day %+v", c.StartTotal, d)
	}
}

// Only the first total relies on the reported gains, even when the next one
// follows at once.
func TestFameGainSecondTotalAtOnce(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	counted, _ := playFame(h, []fameEvent{
		{0, 50010000000, 10000000},
		{time.Millisecond, 50020000000, 10000000},
		{2 * time.Millisecond, 50020000000, 10000000},
	})
	if counted != 2000 {
		t.Errorf("counted %d, want 2000", counted)
	}
}

// The history must follow the session when the first gains have fractions,
// when little was earned while away, and when a profile comes in between.
func TestFameHistoryMatchesTheFirstGains(t *testing.T) {
	fractions := []fameEvent{
		{0, 32358881518, 3000000},
		{0, 32358881518, 1095000},
	}
	h := fameHandler("Hero", fameDay1)
	counted, _ := playFame(h, fractions)
	if counted != 410 {
		t.Errorf("counted %d, want 410", counted)
	}
	checkFame(t, h, "Hero", 3_235_478, 3_235_888, map[string]FameDay{
		"2026-12-27": {Total: 3_235_888, Gained: 410},
	})

	const start, total = 3_236_659, 3_237_043 // the first batch of bows
	h = fameHandler("Hero", fameDay1)
	sendFame(h, start+100, 0)
	h = restart(t, h, "Hero", fameDay1)
	playFame(h, bows[:3])
	checkFame(t, h, "Hero", start+100, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 284},
	})

	h = fameHandler("Hero", fameDay1)
	playFame(h, bows[:1])
	h.fameHistory.recordProfile("Hero", FameProfile{ReadAt: fameDay1, TotalFame: total})
	playFame(h, bows[1:3])
	checkFame(t, h, "Hero", start, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 384},
	})
}
