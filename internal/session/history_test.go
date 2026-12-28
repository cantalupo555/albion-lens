package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const (
	america = "UserData-AMERICA"
	europe  = "UserData-EUROPE"
	asia    = "UserData-ASIA"
)

var playStart = time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)

// playRig drives a playHistory with a fake capture and clock.
type playRig struct {
	*playHistory
	in    playSample
	clock time.Time
}

func newPlayRig(t *testing.T) *playRig {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	r := &playRig{clock: playStart, in: playSample{region: america}}
	r.playHistory = newPlayHistory(func() playSample { return r.in })
	r.now = func() time.Time { return r.clock }
	if err := r.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	return r
}

// gainsOf gives every stat a value of its own for one amount of fame, so a
// dropped or swapped stat shows.
func gainsOf(fame int64) handlers.StatValues {
	return handlers.StatValues{
		Fame: fame, Silver: 2 * fame, Respec: 3 * fame, RespecSilver: 4 * fame,
		Kills: 5 * fame, Deaths: 6 * fame, Loot: 7 * fame,
	}
}

// reload reads the stored history like the next launch would.
func reload(t *testing.T) []PlaySessionInfo {
	t.Helper()
	h := newPlayHistory(nil)
	if err := h.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	return h.Recent(1000)
}

// play sends traffic at the given minute after gaining fame.
func (r *playRig) play(minute float64, fame int64) {
	r.clock = playStart.Add(time.Duration(minute * float64(time.Minute)))
	r.in.traffic = r.clock
	r.in.gains = gainsOf(r.in.gains.Fame + fame)
	r.Update()
}

// idle passes time without traffic.
func (r *playRig) idle(minute float64) {
	r.clock = playStart.Add(time.Duration(minute * float64(time.Minute)))
	r.Update()
}

type wantSession struct {
	server   string
	from, to float64 // minutes after playStart
	fame     int64
	active   bool
}

func (r *playRig) expect(t *testing.T, want ...wantSession) {
	t.Helper()
	got := r.Recent(100)
	if len(got) != len(want) {
		t.Fatalf("sessions = %+v, want %+v", got, want)
	}
	for i, w := range want {
		g := wantSession{
			server: got[i].Server.String(),
			from:   got[i].StartedAt.Sub(playStart).Minutes(),
			to:     got[i].EndedAt.Sub(playStart).Minutes(),
			fame:   got[i].Fame,
			active: got[i].Active,
		}
		if g != w {
			t.Errorf("session %d = %+v, want %+v", i, g, w)
		}
		if got[i].StatValues != gainsOf(w.fame) {
			t.Errorf("session %d stats = %+v, want %+v", i, got[i].StatValues, gainsOf(w.fame))
		}
	}
}

func TestPlayHistoryKeepsSessionAcrossShortGap(t *testing.T) {
	r := newPlayRig(t)
	r.idle(0)
	r.expect(t)
	r.play(0, 0)
	r.play(10, 100)
	r.idle(24)
	r.play(24.5, 50)
	r.expect(t, wantSession{"Americas", 0, 24.5, 150, true})
}

func TestPlayHistoryEndsAfterGap(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.idle(25)
	r.expect(t, wantSession{"Americas", 0, 10, 100, false})
	// The gain that arrives with the first traffic belongs to the new session.
	r.play(600, 7)
	r.expect(t,
		wantSession{"Americas", 600, 600, 7, true},
		wantSession{"Americas", 0, 10, 100, false})
}

// A suspended computer runs no updates during the gap.
func TestPlayHistoryEndsAfterGapWithoutUpdates(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.play(600, 7)
	r.expect(t,
		wantSession{"Americas", 600, 600, 7, true},
		wantSession{"Americas", 0, 10, 100, false})
}

func TestPlayHistorySplitsOnServerChange(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.in.region = europe
	r.play(11, 5)
	r.play(20, 30)
	r.expect(t,
		wantSession{"Europe", 11, 20, 30, true},
		wantSession{"Americas", 0, 11, 105, false})
}

func TestPlayHistoryMovesSessionWhenServerIsConfirmed(t *testing.T) {
	for _, before := range []string{"", america} {
		t.Run("from "+before, func(t *testing.T) {
			r := newPlayRig(t)
			r.in.region = before
			r.play(0, 0)
			r.play(0.1, 0)
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			r.in.region = europe
			r.play(0.2, 0)
			r.expect(t, wantSession{"Europe", 0, 0.2, 0, true})
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			// The file written before the move must not keep a second copy.
			if got := reload(t); len(got) != 1 || got[0].Server.DirName() != europe {
				t.Errorf("reloaded = %+v, want one Europe session", got)
			}
		})
	}
}

// The server can be confirmed between two packets.
func TestPlayHistoryMovesSavedSessionWithoutNewTraffic(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(0.1, 0)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	r.in.region = europe
	r.Update()
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || got[0].Server.DirName() != europe {
		t.Errorf("stored = %+v, want one Europe session", got)
	}
}

func TestPlayHistoryStartNew(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.in.gains = gainsOf(105) // gained since the last update: still the old session
	r.StartNew()
	r.play(12, 40)
	r.expect(t,
		wantSession{"Americas", 10, 12, 40, true},
		wantSession{"Americas", 0, 10, 105, false})
}

func TestPlayHistoryStartNewWithoutTraffic(t *testing.T) {
	r := newPlayRig(t)
	r.StartNew()
	r.expect(t, wantSession{"Americas", 0, 0, 0, true})
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 0 {
		t.Errorf("stored = %+v, want nothing before the first traffic", got)
	}
	r.idle(16)
	r.expect(t) // nothing was played, so nothing is recorded

	r.clock = playStart.Add(20 * time.Minute)
	r.StartNew()
	r.play(25, 10)
	r.expect(t, wantSession{"Americas", 20, 25, 10, true})
}

// A packet from before the manual start can be seen only after it.
func TestPlayHistoryStartNewIgnoresOlderTraffic(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.clock = playStart.Add(5 * time.Minute)
	r.StartNew()
	r.in.traffic = playStart.Add(3 * time.Minute)
	r.Update()
	r.expect(t, wantSession{"Americas", 5, 5, 0, true})
}

func TestPlayHistoryIdleUpdateChangesNothing(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	r.idle(11)
	if len(r.dirty) != 0 {
		t.Errorf("regions to save after an idle update = %v, want none", r.dirty)
	}
}

func TestPlayHistorySaveAndLoad(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	// Only the server that was played gets a file or a directory.
	root, _ := storage.DataDir()
	for _, path := range []string{storage.PlaySessionsFile, europe} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("%s exists (%v), want it absent", path, err)
		}
	}
	// After a crash the running session is there as a finished one.
	next := &playRig{clock: r.clock, in: playSample{region: america}}
	next.playHistory = newPlayHistory(func() playSample { return next.in })
	next.now = func() time.Time { return next.clock }
	if err := next.Load(); err != nil {
		t.Fatal(err)
	}
	next.play(12, 3)
	next.expect(t,
		wantSession{"Americas", 12, 12, 3, true},
		wantSession{"Americas", 0, 10, 100, false})
}

// A gain is handled after its packet was timed, so it can show up in an
// update without newer traffic.
func TestPlayHistorySavesGainsWithoutNewerTraffic(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	r.in.gains = gainsOf(130)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || got[0].StatValues != gainsOf(130) {
		t.Errorf("stored = %+v, want the late gain", got)
	}
}

func TestPlayHistoryRetention(t *testing.T) {
	r := newPlayRig(t)
	for i := range maxPlaySessions + 5 {
		r.play(float64(i*60), 1)
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	stored, err := storage.Load[[]PlaySession](r.path(america))
	if err != nil || len(stored) != maxPlaySessions {
		t.Fatalf("stored %d sessions (%v), want %d", len(stored), err, maxPlaySessions)
	}
	if want := playStart.Add(5 * time.Hour); !stored[0].StartedAt.Equal(want) {
		t.Errorf("oldest = %v, want %v", stored[0].StartedAt, want)
	}
}

func TestPlayHistoryLoadsOtherServersWhenOneIsCorrupt(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(1, 1)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	// The shared root is read first, so the servers after it must still load.
	if err := os.WriteFile(r.path(""), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newPlayHistory(nil)
	if err := h.Load(); err == nil {
		t.Error("Load = nil, want the corrupt file reported")
	}
	if got := h.Recent(10); len(got) != 1 {
		t.Errorf("sessions = %+v, want the readable one", got)
	}
}

func TestPlayHistoryLoadCapsSessions(t *testing.T) {
	r := newPlayRig(t)
	stored := make([]PlaySession, maxPlaySessions+1)
	for i := range stored {
		at := playStart.Add(time.Duration(i) * time.Hour)
		stored[i] = PlaySession{StartedAt: at, EndedAt: at.Add(time.Minute)}
	}
	if err := storage.Save(r.path(""), stored); err != nil {
		t.Fatal(err)
	}
	got := reload(t)
	if len(got) != maxPlaySessions || !got[len(got)-1].StartedAt.Equal(stored[1].StartedAt) {
		t.Errorf("loaded %d sessions, want the newest %d", len(got), maxPlaySessions)
	}
}

func TestManagerRecordsPlaySession(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := New(Options{BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")}})
	m.startService = func() error {
		_ = m.Service().Start() // creates the handler, then fails to capture
		return nil
	}
	if err := m.StartPlaySession(); err == nil {
		t.Error("StartPlaySession before Start = nil, want an error")
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	h := m.Service().Handler()
	h.SetEventCallback(nil)
	harvest := func() {
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(7), 2: "Hero"})
		h.OnEvent(byte(events.EventHarvestFinished), photon.MapParams{0: int32(7), 4: int16(979), 5: byte(1)})
		seedLoot(h)
	}
	harvest()
	for began := time.Now(); time.Since(began) < 20*time.Millisecond; { // the clock of Windows has large steps
		time.Sleep(time.Millisecond)
	}
	if err := m.StartPlaySession(); err != nil {
		t.Fatal(err)
	}
	harvest()
	if got, err := m.Gathering(); err != nil || len(got) != 1 || len(got[0].Records) != 2 {
		t.Errorf("gathering = %+v, %v; want a record for each session", got, err)
	}
	if got := h.LootHistory()["Hero"]; len(got) != 2 {
		t.Errorf("loot = %+v, want a record for each session", got)
	}
	seedFame(t, m.Service().Handler(), 7)
	m.Service().SetLastTrafficForTest(time.Now().Add(time.Second))
	m.Stop()

	stored := newPlayHistory(nil)
	if err := stored.Load(); err != nil {
		t.Fatal(err)
	}
	got := stored.Recent(10)
	if len(got) != 1 || got[0].StatValues != (handlers.StatValues{Fame: 7, Loot: 2}) {
		t.Errorf("stored = %+v, want one session with 7 fame and the loot", got)
	}
	if err := m.StartPlaySession(); err == nil {
		t.Error("StartPlaySession after Stop = nil, want an error")
	}
}

func TestPlayHistoryRegionChangeWhileIdle(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.idle(30)
	r.in.region = europe
	r.idle(31)
	r.play(40, 5)
	r.expect(t,
		wantSession{"Europe", 40, 40, 5, true},
		wantSession{"Americas", 0, 10, 100, false})
}

// The new session starts at the last traffic, not when the change is noticed.
func TestPlayHistoryRegionChangeWithinGap(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.in.region = europe
	r.idle(20)
	r.expect(t,
		wantSession{"Europe", 10, 10, 0, true},
		wantSession{"Americas", 0, 10, 100, false})
}

// The first traffic after a gap can come with the server change already made.
func TestPlayHistoryStartsOnNewServerAfterGap(t *testing.T) {
	for _, idleUpdate := range []bool{true, false} {
		r := newPlayRig(t)
		r.play(0, 0)
		r.play(10, 100)
		if idleUpdate {
			r.idle(30)
		}
		r.in.region = europe
		r.play(40, 5)
		r.expect(t,
			wantSession{"Europe", 40, 40, 5, true},
			wantSession{"Americas", 0, 10, 100, false})
	}
}

func TestPlayHistorySplitsBriefSessionWithGains(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(0.5, 10)
	r.in.region = europe
	r.Update()
	r.expect(t,
		wantSession{"Europe", 0.5, 0.5, 0, true},
		wantSession{"Americas", 0, 0.5, 10, false})
}

func TestPlayHistoryBriefSessionLimit(t *testing.T) {
	for played, sessions := range map[time.Duration]int{briefSession - time.Second: 1, briefSession: 2} {
		r := newPlayRig(t)
		r.play(0, 0)
		r.play(played.Minutes(), 0)
		r.in.region = europe
		r.Update()
		if got := r.Recent(10); len(got) != sessions {
			t.Errorf("server change after %v = %+v, want %d session(s)", played, got, sessions)
		}
	}
	if briefSession != time.Minute {
		t.Errorf("briefSession = %v, want 1m", briefSession)
	}
}

func TestPlayHistoryMovesLongSessionFromUnknownServer(t *testing.T) {
	r := newPlayRig(t)
	r.in.region = ""
	r.play(0, 0)
	r.play(10, 100)
	r.in.region = europe
	r.play(11, 5)
	r.expect(t, wantSession{"Europe", 0, 11, 105, true})
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	// Nothing was ever stored for the unknown server: no empty file either.
	if _, err := os.Stat(r.path("")); !os.IsNotExist(err) {
		t.Errorf("shared root file exists (%v), want it absent", err)
	}
}

func TestPlayHistoryRecordsSessionWithoutGains(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(5, 0)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	r.play(10, 0)
	if err := r.Save(); err != nil { // only the end time changed
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || !got[0].EndedAt.Equal(playStart.Add(10*time.Minute)) {
		t.Errorf("stored = %+v, want one session ending at minute 10", got)
	}
	r.idle(30)
	r.expect(t, wantSession{"Americas", 0, 10, 0, false})
}

// A monotonic reading stops while the computer sleeps and would hide the gap.
func TestPlayHistoryUsesWallClock(t *testing.T) {
	r := newPlayRig(t)
	r.now = time.Now
	r.in.traffic = time.Now()
	r.Update()
	first := r.Recent(1)
	r.StartNew()
	for _, s := range append(first, r.Recent(1)...) {
		for _, at := range []time.Time{s.StartedAt, s.EndedAt} {
			if strings.Contains(at.String(), "m=") {
				t.Errorf("%v has a monotonic reading", at)
			}
		}
	}
}

func TestPlayHistorySaveRetriesAfterFailure(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	if err := os.MkdirAll(r.path(america), 0o755); err != nil { // blocks the file
		t.Fatal(err)
	}
	if err := r.Save(); err == nil {
		t.Fatal("Save = nil, want the write error")
	}
	if err := os.Remove(r.path(america)); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(); err != nil { // nothing changed since the failure
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || got[0].Fame != 100 {
		t.Errorf("stored = %+v, want the session of the failed save", got)
	}
}

// A session moves between two files. If the new one cannot be written, the old
// one must keep it.
func TestPlayHistorySaveKeepsMovedSessionOnFailure(t *testing.T) {
	for _, from := range []string{"", america} { // written before and after Europe
		t.Run("from "+from, func(t *testing.T) {
			r := newPlayRig(t)
			r.in.region = from
			r.play(0, 0)
			r.play(0.5, 0)
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			r.in.region = europe
			r.play(0.6, 0)
			if err := os.MkdirAll(r.path(europe), 0o755); err != nil { // blocks the file
				t.Fatal(err)
			}
			for range 2 {
				if err := r.Save(); err == nil {
					t.Fatal("Save = nil, want the write error")
				}
				if got, err := storage.Load[[]PlaySession](r.path(from)); err != nil || len(got) != 1 {
					t.Fatalf("old file = %+v (%v), want the session still there", got, err)
				}
			}
			if err := os.Remove(r.path(europe)); err != nil {
				t.Fatal(err)
			}
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			if got := reload(t); len(got) != 1 || got[0].Server.DirName() != europe {
				t.Errorf("stored = %+v, want one Europe session", got)
			}
		})
	}
}

// A later session that moves must not release one that still waits for its
// new file.
func TestPlayHistorySaveKeepsEarlierMoveWaiting(t *testing.T) {
	for _, later := range []struct{ from, to string }{
		{asia, america}, {europe, america}, {america, asia},
	} {
		t.Run(later.from+" to "+later.to, func(t *testing.T) {
			r := newPlayRig(t)
			r.in.region = america
			r.play(0, 0)
			r.play(0.5, 0)
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(r.path(europe), 0o755); err != nil { // blocks the file
				t.Fatal(err)
			}
			r.in.region = europe
			r.play(0.6, 0)
			if err := r.Save(); err == nil {
				t.Fatal("Save = nil, want the write error")
			}
			r.in.region = later.from
			r.play(30, 0)
			r.play(30.1, 0)
			r.in.region = later.to
			r.play(30.2, 0)
			if err := r.Save(); err == nil {
				t.Fatal("Save = nil, want the write error")
			}
			got, err := storage.Load[[]PlaySession](r.path(america))
			if err != nil || len(got) == 0 || !got[0].StartedAt.Equal(playStart) {
				t.Fatalf("Americas file = %+v (%v), want the first session still there", got, err)
			}
			if err := os.Remove(r.path(europe)); err != nil {
				t.Fatal(err)
			}
			if err := r.Save(); err != nil {
				t.Fatal(err)
			}
			if got := reload(t); len(got) != 2 || got[0].Server.DirName() != later.to || got[1].Server.DirName() != europe {
				t.Errorf("stored = %+v, want one session in %q and one in Europe", got, later.to)
			}
		})
	}
}

// The stats of a packet can arrive just after the user starts a session.
func TestPlayHistoryStartNewIgnoresLateGain(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(1, 5)
	r.clock = r.clock.Add(time.Second)
	r.StartNew()
	r.in.gains = gainsOf(9)
	r.idle(2)
	r.idle(30)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || got[0].Fame != 5 {
		t.Errorf("stored = %+v, want only the first session", got)
	}
}

// The server can change while a save that keeps failing is running.
func TestPlayHistoryMovesDuringSave(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(0.1, 0)
	if err := os.MkdirAll(r.path(europe), 0o755); err != nil { // blocks the file
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 300 {
			_ = r.Save()
		}
	}()
	// Moving back is what changes the pending moves over and over.
	regions := []string{europe, america, asia, america}
	for i, saving := 0, true; saving; i++ {
		select {
		case <-done:
			saving = false
		default:
		}
		r.mu.Lock() // the save reads the sample too
		r.in.region = regions[i%len(regions)]
		r.mu.Unlock()
		r.Update()
	}
	r.in.region = asia
	r.Update()
	if err := os.Remove(r.path(europe)); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || got[0].Server.DirName() != asia {
		t.Errorf("stored = %+v, want one Asia session", got)
	}
}

func TestPlayHistoryMovedBackIsSavedOnce(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(0.1, 0)
	r.in.region = europe
	r.play(0.2, 0)
	r.in.region = america
	r.play(0.3, 0)
	// Europe no longer has the session, so a problem there must not hold it.
	if err := os.MkdirAll(r.path(europe), 0o755); err != nil { // blocks the file
		t.Fatal(err)
	}
	if err := r.Save(); err == nil {
		t.Fatal("Save = nil, want the write error")
	}
	stored, err := storage.Load[[]PlaySession](r.path(america))
	if err != nil || len(stored) != 1 || !stored[0].EndedAt.Equal(r.clock) {
		t.Errorf("Americas file = %+v (%v), want the session up to %v", stored, err, r.clock)
	}
	if err := os.Remove(r.path(europe)); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 || got[0].Server.DirName() != america {
		t.Errorf("stored = %+v, want one Americas session", got)
	}
}

func TestPlayHistoryRecentLimit(t *testing.T) {
	r := newPlayRig(t)
	for _, limit := range []int{-1, 0, 5} {
		if got := r.Recent(limit); len(got) != 0 {
			t.Errorf("Recent(%d) without history = %+v", limit, got)
		}
	}
	r.play(0, 1)
	r.play(60, 1)
	for limit, want := range map[int]int{-1: 0, 0: 0, 1: 1, 5: 2} {
		if got := r.Recent(limit); len(got) != want {
			t.Errorf("Recent(%d) = %d sessions, want %d", limit, len(got), want)
		}
	}
}

func TestPlayHistoryRecentIsNewestFirstAcrossServers(t *testing.T) {
	r := newPlayRig(t)
	for i, region := range []string{europe, america, asia, america} {
		r.in.region = region
		r.play(float64(i*60), 1)
		r.idle(float64(i*60 + 20))
	}
	r.expect(t,
		wantSession{"Americas", 180, 180, 1, false},
		wantSession{"Asia", 120, 120, 1, false},
		wantSession{"Americas", 60, 60, 1, false},
		wantSession{"Europe", 0, 0, 1, false})
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); !slices.Equal(got, r.Recent(10)) {
		t.Errorf("stored = %+v, want the same sessions", got)
	}
}

// A clock set back leaves finished sessions with a later start.
func TestPlayHistoryRecentPutsActiveFirst(t *testing.T) {
	r := newPlayRig(t)
	later := playStart.Add(24 * time.Hour)
	r.ended[europe] = []PlaySession{{StartedAt: later, EndedAt: later.Add(time.Minute)}}
	r.play(0, 0)
	if got := r.Recent(10); len(got) != 2 || !got[0].Active {
		t.Errorf("sessions = %+v, want the active one first", got)
	}
}

// Without a data directory the history stays in memory: an empty root would
// otherwise resolve to the working directory.
func TestPlayHistorySaveWithoutDataDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newPlayHistory(func() playSample {
		return playSample{gains: gainsOf(1), traffic: time.Now()}
	})
	h.StartNew()
	h.Update()
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		t.Errorf("working directory = %v (%v), want it empty", entries, err)
	}
}

func TestManagerSamplePlay(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := New(Options{BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")}})
	if got := m.samplePlay(); got != (playSample{}) {
		t.Errorf("sample before Start = %+v, want zero", got)
	}
	_ = m.Service().Start() // creates the handler, then fails to capture
	m.Service().Handler().SetEventCallback(nil)
	seedFame(t, m.Service().Handler(), 7)
	m.Service().SetLastTrafficForTest(playStart)
	m.paths = newPersistPaths(america, nil)
	want := playSample{region: america, gains: handlers.StatValues{Fame: 7}, traffic: playStart}
	if got := m.samplePlay(); got != want {
		t.Errorf("sample = %+v, want %+v", got, want)
	}
}

// The totals of a server restart when the server changes; the gains must not.
func TestManagerSamplePlayKeepsGainsAcrossServers(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := New(Options{BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")}})
	_ = m.Service().Start() // creates the handler, then fails to capture
	h := m.Service().Handler()
	h.SetEventCallback(nil)
	m.paths = newPersistPaths(america, nil)
	seedFame(t, h, 7)
	if err := m.paths.SwitchRegion(europe, h); err != nil {
		t.Fatal(err)
	}
	if got := h.GetTotalFame(); got != 0 {
		t.Fatalf("total fame on the new server = %d, want 0", got)
	}
	want := playSample{region: europe, gains: handlers.StatValues{Fame: 7}}
	if got := m.samplePlay(); got != want {
		t.Errorf("sample = %+v, want %+v", got, want)
	}
}

// A gain must never be sampled with a traffic time older than its packet, or
// it could be filed under the session before a gap.
func TestManagerSamplePlayReadsGainsBeforeTraffic(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := New(Options{BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")}})
	_ = m.Service().Start() // creates the handler, then fails to capture
	h := m.Service().Handler()
	h.SetEventCallback(nil)

	// Like the capture: packet n sets the time, then adds one fame.
	const packets = 20000
	var wg sync.WaitGroup
	wg.Go(func() {
		for n := int64(1); n <= packets; n++ {
			m.Service().SetLastTrafficForTest(playStart.Add(time.Duration(n)))
			h.OnEvent(0, photon.MapParams{
				1:                     50_000_000_000 + n*10_000,
				2:                     int64(10_000),
				events.ParamEventCode: int16(events.EventUpdateFame),
			})
		}
	})
	for fame := int64(0); fame < packets; {
		s := m.samplePlay()
		fame = s.gains.Fame
		if fame > 0 && s.traffic.Sub(playStart) < time.Duration(fame) {
			t.Errorf("gain of packet %d sampled with the time of packet %d", fame, s.traffic.Sub(playStart))
			break
		}
		if t.Context().Err() != nil {
			break
		}
	}
	wg.Wait()
}

func TestManagerSavesHistoryWhenTheStatsFail(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := New(Options{
		SaveInterval:   24 * time.Hour,
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	m.Service().Handler().SetEventCallback(nil)
	seedFame(t, m.Service().Handler(), 7)
	m.Service().SetLastTrafficForTest(time.Now())
	m.history.StartNew()
	m.Service().SetLastTrafficForTest(time.Now().Add(time.Second))
	blocked, err := storage.DataFile(dungeonRunsFile) // the first file saved
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.saveState(m.svc, m.paths); err == nil {
		t.Error("saveState = nil, want the write error")
	}
	if got := reload(t); len(got) == 0 {
		t.Error("the session history was not saved")
	}
}

func TestManagerWarnsWhenOnlyTheHistoryFails(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var notes []string
	m := New(Options{
		SaveInterval:   24 * time.Hour,
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
		Notify:         func(level, message string) { notes = append(notes, level+": "+message) },
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	m.history.sample = func() playSample {
		return playSample{region: america, gains: gainsOf(1), traffic: playStart}
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(m.history.path(america), 0o755); err != nil { // blocks the file
		t.Fatal(err)
	}
	m.history.StartNew()
	m.history.mu.Lock()
	m.history.base = handlers.StatValues{} // gives the session something to save
	m.history.mu.Unlock()
	m.Stop()
	if !slices.ContainsFunc(notes, func(n string) bool {
		return strings.HasPrefix(n, "warning: ") && strings.Contains(n, "final save failed")
	}) {
		t.Errorf("notes = %v, want the failed final save", notes)
	}
}

// The running session must follow the capture between saves.
func TestManagerTracksPlayBetweenSaves(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		m := New(Options{SaveInterval: 24 * time.Hour})
		m.startService = func() error { return nil }
		var mu sync.Mutex
		in := playSample{region: america}
		playing := true
		m.history.sample = func() playSample {
			mu.Lock()
			defer mu.Unlock()
			if playing {
				in.traffic = time.Now()
			}
			return in
		}
		if err := m.Start(); err != nil {
			t.Fatal(err)
		}
		defer m.Stop()
		wait := func(d time.Duration) []PlaySessionInfo {
			time.Sleep(d)
			synctest.Wait()
			return m.PlaySessions(10)
		}

		got := wait(2 * time.Minute)
		if len(got) != 1 || !got[0].Active || got[0].EndedAt.Sub(got[0].StartedAt) < time.Minute {
			t.Fatalf("while playing = %+v, want one growing session", got)
		}
		mu.Lock()
		in.region = europe
		mu.Unlock()
		got = wait(2 * time.Second)
		if len(got) != 2 || got[0].Server.DirName() != europe || got[1].Server.DirName() != america {
			t.Fatalf("after the server change = %+v, want Europe and Americas", got)
		}
		mu.Lock()
		playing = false
		mu.Unlock()
		for _, s := range wait(playSessionGap + 2*time.Second) {
			if s.Active {
				t.Errorf("still active after the gap: %+v", s)
			}
		}
	})
}

func TestManagerLoadsPlaySessionsOnStart(t *testing.T) {
	start := func(t *testing.T) (*Manager, []string) {
		var notes []string
		m := New(Options{Notify: func(level, message string) { notes = append(notes, level+": "+message) }})
		m.startService = func() error { return nil }
		if err := m.Start(); err != nil {
			t.Fatal(err)
		}
		m.Stop()
		return m, notes
	}

	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	m, _ := start(t)
	if got := m.PlaySessions(10); len(got) != 1 || got[0].Fame != 100 {
		t.Errorf("sessions = %+v, want the stored one", got)
	}

	if err := os.WriteFile(r.path(america), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, notes := start(t)
	if !slices.ContainsFunc(notes, func(n string) bool {
		return strings.HasPrefix(n, "warning: ") && strings.Contains(n, "could not load the session history")
	}) {
		t.Errorf("notes = %v, want a warning about the session history", notes)
	}
}

// Saves come from several goroutines; an older copy must not land last.
func TestPlayHistoryConcurrentSaves(t *testing.T) {
	r := newPlayRig(t)
	var fame int64 // guarded by the history lock, which sample runs under
	r.sample = func() playSample {
		fame++
		return playSample{region: america, gains: gainsOf(fame), traffic: playStart.Add(time.Duration(fame) * time.Millisecond)}
	}
	// One round rarely hits the bad order, so check after each of many.
	for round := range 500 {
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if err := r.Save(); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		stored, latest := reload(t), r.Recent(1)
		if len(stored) != 1 || stored[0].StatValues != latest[0].StatValues {
			t.Fatalf("round %d: stored = %+v, want the newest state %+v", round, stored, latest)
		}
	}
}

func TestManagerStartPlaySessionSavesAtOnce(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var mu sync.Mutex
	var notes []string
	m := New(Options{
		SaveInterval: 24 * time.Hour,
		Notify: func(level, message string) {
			mu.Lock()
			defer mu.Unlock()
			notes = append(notes, level+": "+message)
		},
	})
	m.startService = func() error { return nil }
	traffic := time.Now().Add(-2 * time.Minute)
	m.history.sample = func() playSample {
		mu.Lock()
		defer mu.Unlock()
		return playSample{region: america, traffic: traffic}
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	m.history.Update()
	mu.Lock()
	traffic = traffic.Add(time.Minute)
	mu.Unlock()
	if err := m.StartPlaySession(); err != nil {
		t.Fatal(err)
	}
	if got := reload(t); len(got) != 1 {
		t.Errorf("stored before Stop = %+v, want the ended session", got)
	}

	path := m.history.path(america)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil { // blocks the file
		t.Fatal(err)
	}
	if err := m.StartPlaySession(); err != nil {
		t.Errorf("StartPlaySession = %v, want nil: the session did start", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(notes, func(n string) bool {
		return strings.HasPrefix(n, "warning: ") && strings.Contains(n, "could not save the session history")
	}) {
		t.Errorf("notes = %v, want a warning about the failed save", notes)
	}
}

// Start and Stop hold lifecycleMu for their whole bodies.
func TestManagerStartPlaySessionWaitsForLifecycle(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	m := New(Options{})
	m.startService = func() error { return nil }
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	done := make(chan error, 1)
	m.lifecycleMu.Lock()
	unlock := sync.OnceFunc(m.lifecycleMu.Unlock)
	defer unlock() // before the deferred Stop, which needs the lock
	go func() { done <- m.StartPlaySession() }()
	waitForMutexBlock(t, "(*Manager).StartPlaySession")
	unlock()
	if err := <-done; err != nil {
		t.Errorf("StartPlaySession = %v", err)
	}
}
