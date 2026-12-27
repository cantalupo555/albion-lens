package handlers

import (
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
		h.OnEvent(byte(events.EventUpdateFame), photon.MapParams{
			1:                     e.total,
			2:                     e.gained,
			events.ParamEventCode: int16(events.EventUpdateFame),
		})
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
