package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

const (
	america = "UserData-AMERICA"
	europe  = "UserData-EUROPE"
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

// play sends traffic at the given minute after gaining fame.
func (r *playRig) play(minute float64, fame int64) {
	r.clock = playStart.Add(time.Duration(minute * float64(time.Minute)))
	r.in.traffic = r.clock
	r.in.gains.Fame += fame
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
			reloaded := newPlayHistory(nil)
			if err := reloaded.Load(); err != nil {
				t.Fatal(err)
			}
			if got := reloaded.Recent(10); len(got) != 1 || got[0].Server.DirName() != europe {
				t.Errorf("reloaded = %+v, want one Europe session", got)
			}
		})
	}
}

func TestPlayHistoryStartNew(t *testing.T) {
	r := newPlayRig(t)
	r.play(0, 0)
	r.play(10, 100)
	r.in.gains.Fame += 5 // gained since the last update: still the old session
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
	r.idle(16)
	r.expect(t) // nothing was played, so nothing is recorded

	r.clock = playStart.Add(20 * time.Minute)
	r.StartNew()
	r.play(25, 10)
	r.expect(t, wantSession{"Americas", 20, 25, 10, true})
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
	if err := os.MkdirAll(filepath.Dir(r.path(europe)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.path(europe), []byte("{"), 0o644); err != nil {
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
	m.Service().Handler().SetEventCallback(nil)
	if err := m.StartPlaySession(); err != nil {
		t.Fatal(err)
	}
	seedFame(t, m.Service().Handler(), 7)
	m.Stop()

	stored := newPlayHistory(nil)
	if err := stored.Load(); err != nil {
		t.Fatal(err)
	}
	got := stored.Recent(10)
	if len(got) != 1 || got[0].StatValues != (handlers.StatValues{Fame: 7}) {
		t.Errorf("stored = %+v, want one session with 7 fame", got)
	}
	if err := m.StartPlaySession(); err == nil {
		t.Error("StartPlaySession after Stop = nil, want an error")
	}
}
