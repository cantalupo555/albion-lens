package handlers

import (
	"maps"
	"reflect"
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
func playFame(t *testing.T, h *AlbionHandler, evs []fameEvent) (counted, shown int64) {
	t.Helper()
	h.SetEventCallback(func(kind, _ string, data interface{}) {
		if d, ok := data.(*FameEventData); ok && kind == "fame" {
			shown += d.Gained
			if d.AllTime != h.GetTotalFame() {
				t.Errorf("notified %d in all, counted %d", d.AllTime, h.GetTotalFame())
			}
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
				counted, shown := playFame(t, h, tc.events)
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
		"the window does not move":        {[]fameEvent{{0, 50010000000, 10000000}, {99 * ms, 50010000000, 5000000}, {100 * ms, 50010000000, 5000000}}, 1500, 2},
		"total only, then its gain":       {[]fameEvent{{0, 50010000000, 0}, {0, 50010000000, 10000000}}, 0, 0},
		"gain above the total":            {[]fameEvent{{0, 50000000, 90000000}}, 5000, 1},
		"fractions add up":                {[]fameEvent{{0, 50000005000, 6000}, {0, 50000005000, 6000}, {0, 50000005000, 6000}}, 2, 2},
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
	var (
		mu    sync.Mutex
		seen  = make(map[int64]bool)
		shown int64
	)
	h.SetEventCallback(func(_, _ string, data interface{}) {
		d, ok := data.(*FameEventData)
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		shown += d.Gained
		if seen[d.AllTime] {
			t.Errorf("two notifications show %d in all", d.AllTime)
		}
		seen[d.AllTime] = true
	})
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
	if shown != gains {
		t.Errorf("showed %d, want %d", shown, gains)
	}
}

func TestFameHistoryTakesAllGainsOfTheFirstTotal(t *testing.T) {
	const start, total = 3_236_659, 3_237_139
	h := fameHandler("Hero", fameDay1)
	playFame(t, h, bows)
	h.nowFunc = func() time.Time { return fameDay1.Add(2391 * time.Millisecond) }
	checkFame(t, h, "Hero", start, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 480},
	})

	// The fame earned while closed must not include the other qualities.
	h = fameHandler("Hero", fameDay1)
	sendFame(h, start-1000, 0)
	h = restart(t, h, "Hero", fameDay1)
	playFame(t, h, bows)
	checkFame(t, h, "Hero", start-1000, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 480, Away: 1000},
	})

	// A profile read first already gives the exact total before the craft.
	h = fameHandler("Hero", fameDay1)
	h.fameHistory.recordProfile("Hero", FameProfile{ReadAt: fameDay1, TotalFame: start})
	playFame(t, h, bows)
	c := h.fameHistory.snapshot()["Hero"]
	if d := withoutTypes(c.Days["2026-12-27"]); c.StartTotal != start || d != (FameDay{Total: total, Gained: 480}) {
		t.Errorf("after a profile: start %d, day %+v", c.StartTotal, d)
	}
}

// Only the first total relies on the reported gains, even when the next one
// follows at once.
func TestFameGainSecondTotalAtOnce(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	counted, _ := playFame(t, h, []fameEvent{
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
	counted, _ := playFame(t, h, fractions)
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
	if counted, _ = playFame(t, h, bows[:3]); counted != 284 {
		t.Errorf("counted %d, want 284: no more than the total grew", counted)
	}
	checkFame(t, h, "Hero", start+100, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 284},
	})

	h = fameHandler("Hero", fameDay1)
	playFame(t, h, bows[:1])
	h.fameHistory.recordProfile("Hero", FameProfile{ReadAt: fameDay1, TotalFame: total})
	playFame(t, h, bows[1:3])
	checkFame(t, h, "Hero", start, total, map[string]FameDay{
		"2026-12-27": {Total: total, Gained: 384},
	})
}

// The total saved by an earlier run limits the first gain of this one.
func TestFameGainAfterRestart(t *testing.T) {
	for name, tc := range map[string]struct {
		event fameEvent
		want  int64
	}{
		"eaten fish":          {fameEvent{0, 50000000000, 150000}, 0},
		"gain while playing":  {fameEvent{0, 50020000000, 5000000}, 500},
		"gain above growth":   {fameEvent{0, 50001000000, 5000000}, 100},
		"lower than the save": {fameEvent{0, 40000000000, 10000000}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := fameHandler("Hero", fameDay1)
			sendFame(h, 5_000_000, 0)
			h = restart(t, h, "Hero", fameDay1)
			// The next gain follows the saved total or the event above it.
			next := max(tc.event.total, 50000000000) + 10000000
			if got, _ := playFame(t, h, []fameEvent{tc.event}); got != tc.want {
				t.Errorf("counted %d, want %d", got, tc.want)
			}
			if got, _ := playFame(t, h, []fameEvent{{time.Second, next, 10000000}}); got != 1000 {
				t.Errorf("next gain counted %d, want 1000", got)
			}
		})
	}
}

func TestResetPersistedStateForgetsTheTotal(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 1000)
	h.ResetPersistedState()
	sendFame(h, 300_000, 500) // the same name on another server
	if got := h.GetTotalFame(); got != 500 {
		t.Errorf("counted %d after the reset, want 500", got)
	}
}

func TestFameHistoryExtendFirst(t *testing.T) {
	day := fameDay1.Format("2006-01-02")
	saved := func() map[string]CharacterFame {
		return map[string]CharacterFame{"Hero": {
			StartTotal: 900, Total: 1000, UpdatedAt: fameDay1,
			Days: map[string]FameDay{day: {Total: 1000, Gained: 100}},
		}}
	}

	var f fameHistory
	f.extendFirst("", 10) // no character yet
	if got := f.snapshot(); len(got) != 0 {
		t.Errorf("history without a character = %+v", got)
	}

	// A file loaded in between holds none of the gains.
	f.record("Hero", 900, 1000, fameDay1)
	f.replace(saved())
	f.extendFirst("Hero", 10)
	if got := f.snapshot(); !reflect.DeepEqual(got, saved()) {
		t.Errorf("after a load: %+v", got)
	}

	// Fame booked as away for one character says nothing about the next.
	f.record("Hero", 1100, 1200, fameDay1)
	f.record("Alt", 400, 500, fameDay1)
	f.extendFirst("Alt", 10)
	if c := f.snapshot()["Alt"]; c.StartTotal != 390 || c.Days[day] != (FameDay{Total: 500, Gained: 110}) {
		t.Errorf("new character: %+v", c)
	}
	f.record("Hero", 1200, 1200, fameDay1) // back, with the same total
	f.extendFirst("Hero", 10)
	if c := f.snapshot()["Hero"]; c.StartTotal != 900 || c.Days[day] != (FameDay{Total: 1200, Gained: 200, Away: 100}) {
		t.Errorf("back to a known character: %+v", c)
	}

	// The gain belongs to the day of the last record, not of the first.
	next := fameDay1.AddDate(0, 0, 1)
	first := saved()["Hero"]
	first.StartedAt = fameDay1
	f.replace(map[string]CharacterFame{"Hero": first})
	f.record("Hero", 1100, 1200, next)
	f.extendFirst("Hero", 10)
	if c := f.snapshot()["Hero"]; c.Days[day] != (FameDay{Total: 1000, Gained: 100}) ||
		c.Days[next.Format("2006-01-02")] != (FameDay{Total: 1200, Gained: 110, Away: 90}) {
		t.Errorf("on the next day: %+v", c)
	}

	// A profile read after midnight leaves the gain on the day it was booked.
	after := next.AddDate(0, 0, 1)
	f.recordProfile("Hero", FameProfile{ReadAt: after, TotalFame: 1200})
	f.extendFirst("Hero", 10)
	if c := f.snapshot()["Hero"]; withoutTypes(c.Days[after.Format("2006-01-02")]) != (FameDay{Total: 1200}) ||
		c.Days[next.Format("2006-01-02")] != (FameDay{Total: 1200, Gained: 120, Away: 80}) {
		t.Errorf("after midnight: %+v", c)
	}
}

// While an event is being compared with the last total, neither the character
// nor the server may change, and no profile may be recorded.
func TestFameBaselineChangesWithItsOwner(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(*AlbionHandler)
		changed func(*AlbionHandler) bool
	}{
		"character": {
			func(h *AlbionHandler) { h.SetLocalPlayer("Alt") },
			func(h *AlbionHandler) bool { return h.GetLocalPlayer() == "Alt" },
		},
		"server": {
			(*AlbionHandler).ResetPersistedState,
			func(h *AlbionHandler) bool { return len(h.FameHistory()) == 0 || h.GetTotalFame() == 0 },
		},
		"profile": {
			func(h *AlbionHandler) {
				p := profileParams("Hero")
				p[7] = int64(5_000_000 * 10000)
				openProfile(h, p)
			},
			func(h *AlbionHandler) bool { return len(h.FameHistory()["Hero"].Profiles) != 0 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := fameHandler("Hero", fameDay1)
			sendFame(h, 5_000_000, 1000)
			started, done := make(chan struct{}), make(chan struct{})
			h.fameMu.Lock()
			go func() {
				close(started)
				tc.change(h)
				close(done)
			}()
			<-started
			time.Sleep(20 * time.Millisecond)
			early := tc.changed(h)
			h.fameMu.Unlock()
			<-done
			if early {
				t.Error("changed in the middle of a fame event")
			}
			if !tc.changed(h) {
				t.Error("not changed afterwards")
			}
			if reset := h.totalFame.Load() == 0; reset != (name != "profile") {
				t.Errorf("last total reset = %v", reset)
			}
		})
	}
}

// The bonuses matter only while there is no earlier total to compare with.
func TestFameGainBonuses(t *testing.T) {
	const before = 50000000000
	for name, tc := range map[string]struct {
		bonus  photon.MapParams
		growth int64 // of the total, in whole fame
	}{
		"none":                {photon.MapParams{}, 1000},
		"premium":             {photon.MapParams{5: true}, 1500},
		"premium off":         {photon.MapParams{5: false}, 1000},
		"satchel":             {photon.MapParams{10: int64(2000000)}, 1200},
		"premium and satchel": {photon.MapParams{5: true, 10: int64(2000000)}, 1700},
		"negative satchel":    {photon.MapParams{10: int64(-2000000)}, 1000},
	} {
		t.Run(name, func(t *testing.T) {
			p := photon.MapParams{
				1:                     before + tc.growth*10000,
				2:                     int64(10000000),
				events.ParamEventCode: int16(events.EventUpdateFame),
			}
			maps.Copy(p, tc.bonus)

			h := fameHandler("Hero", fameDay1)
			h.OnEvent(byte(events.EventUpdateFame), p)
			if got := h.GetTotalFame(); got != tc.growth {
				t.Errorf("first event counted %d, want %d", got, tc.growth)
			}
			checkFame(t, h, "Hero", before/10000, before/10000+tc.growth, map[string]FameDay{
				"2026-12-27": {Total: before/10000 + tc.growth, Gained: tc.growth},
			})

			h = fameHandler("Hero", fameDay1)
			feedFame(h, fameEvent{total: before})
			h.OnEvent(byte(events.EventUpdateFame), p)
			if got := h.GetTotalFame(); got != tc.growth {
				t.Errorf("later event counted %d, want %d", got, tc.growth)
			}
		})
	}
}
