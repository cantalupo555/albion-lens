package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// TestManagerStopWithoutStartIsNoOp confirms a Manager that never started can
// be stopped safely (the TUI exits early on flag errors, and the GUI can fail
// before Start). The backend is constructed eagerly so frontends can subscribe
// before Start; it is not running yet.
func TestManagerStopWithoutStartIsNoOp(t *testing.T) {
	m := New(Options{})
	svc := m.Service()
	if svc == nil {
		t.Fatal("Service() = nil before Start, want the constructed backend")
	}
	if svc.IsRunning() {
		t.Error("Service().IsRunning() = true before Start")
	}
	m.Stop()
	m.Stop()
	if m.Service() != svc {
		t.Error("Service() changed after Stop on a never-started manager")
	}

	// Stop on a never-started manager must not poison the stopped guard: a
	// later Start must reach startService (and fail on the injected error), not
	// return "already stopped".
	called := false
	m.startService = func() error {
		called = true
		return errors.New("start failed")
	}
	if err := m.Start(); err == nil {
		t.Fatal("Start after Stop-on-never-started returned nil")
	}
	if !called {
		t.Error("Start was rejected before startService; Stop poisoned the stopped guard")
	}
}

// TestManagerStartStopLifecycle drives the successful Start path and Stop
// teardown with the startService seam, asserting the state published by Start
// and that Stop does not hang on an uncancelled periodic saver.
func TestManagerStartStopLifecycle(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	m := New(Options{})
	m.startService = func() error { return nil }

	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	m.mu.RLock()
	paths := m.paths
	coordinator := m.coordinator
	saveCancel := m.saveCancel
	m.mu.RUnlock()
	if paths == nil {
		t.Error("Start did not publish persistence paths")
	}
	if coordinator == nil {
		t.Error("Start did not publish the cluster-save coordinator")
	}
	if saveCancel == nil {
		t.Error("Start did not publish the periodic-save cancel")
	}

	if err := m.Start(); err == nil {
		t.Error("second Start returned nil, want an already-running error")
	}

	done := make(chan struct{})
	go func() {
		m.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop did not complete; the periodic saver was not cancelled")
	}

	m.mu.RLock()
	running := m.running
	stopped := m.stopped
	m.mu.RUnlock()
	if running {
		t.Error("manager still running after Stop")
	}
	if !stopped {
		t.Error("manager not marked stopped after Stop")
	}
	if err := m.Start(); err == nil {
		t.Error("Start after Stop returned nil, want already-stopped error")
	}
}

// TestManagerNewAppliesDiscovery verifies New makes Options.Discovery
// authoritative at the backend boundary (the export gate alone does not prove
// tracking was enabled).
func TestManagerNewAppliesDiscovery(t *testing.T) {
	if !New(Options{Discovery: true}).Service().IsDiscovery() {
		t.Error("New(Discovery: true) did not enable backend discovery")
	}
	if New(Options{Discovery: false}).Service().IsDiscovery() {
		t.Error("New(Discovery: false) enabled backend discovery")
	}

	// Discovery must win over a conflicting caller option.
	conflicting := New(Options{
		Discovery:      true,
		BackendOptions: []backend.Option{backend.WithDiscovery(false)},
	})
	if !conflicting.Service().IsDiscovery() {
		t.Error("Options.Discovery did not override backend.WithDiscovery(false)")
	}

	// Discovery=false must likewise win over a conflicting true option:
	// otherwise tracking runs while export always refuses.
	conflictingFalse := New(Options{
		Discovery:      false,
		BackendOptions: []backend.Option{backend.WithDiscovery(true)},
	})
	if conflictingFalse.Service().IsDiscovery() {
		t.Error("Options.Discovery=false did not override backend.WithDiscovery(true)")
	}
}

// TestManagerDefaultIntervals guards the zero-value defaults that would make
// time.NewTicker panic if removed.
func TestManagerDefaultIntervals(t *testing.T) {
	m := New(Options{})
	if m.opts.SaveInterval != 5*time.Minute {
		t.Errorf("SaveInterval = %v, want 5m", m.opts.SaveInterval)
	}
	if m.opts.ClusterSaveWindow != 15*time.Minute {
		t.Errorf("ClusterSaveWindow = %v, want 15m", m.opts.ClusterSaveWindow)
	}

	// Zero and negative values fall back to the defaults.
	for _, d := range []time.Duration{0, -time.Minute} {
		m := New(Options{SaveInterval: d, ClusterSaveWindow: d})
		if m.opts.SaveInterval != 5*time.Minute {
			t.Errorf("SaveInterval for %v = %v, want 5m default", d, m.opts.SaveInterval)
		}
		if m.opts.ClusterSaveWindow != 15*time.Minute {
			t.Errorf("ClusterSaveWindow for %v = %v, want 15m default", d, m.opts.ClusterSaveWindow)
		}
	}

	// Positive custom values are preserved.
	custom := New(Options{SaveInterval: time.Minute, ClusterSaveWindow: 2 * time.Minute})
	if custom.opts.SaveInterval != time.Minute {
		t.Errorf("custom SaveInterval = %v, want 1m", custom.opts.SaveInterval)
	}
	if custom.opts.ClusterSaveWindow != 2*time.Minute {
		t.Errorf("custom ClusterSaveWindow = %v, want 2m", custom.opts.ClusterSaveWindow)
	}
}

// TestManagerStopFinalSave drives the full Manager.Stop sequence with a real
// backend handler. The backend capture start is intentionally ignored: a
// failed backend Start still leaves its handler available, which is exactly
// what the final save needs. This guards the final-save call and its ordering
// before backend shutdown.
func TestManagerStopFinalSave(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		// Populate handler/parser and fail capture without failing Manager.Start.
		_ = m.Service().Start()
		return nil
	}

	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	liveHandler := m.Service().Handler()
	liveHandler.SetEventCallback(nil) // capture failed and channels closed; seeding must not emit
	seedFame(t, liveHandler, 7)
	files := []string{dungeonRunsFile, sessionStatsFile, killDeathLogFile, fameHistoryFile, gatheringFile, lootFile}
	m.beforeBackendStopHook = func() {
		for _, name := range files {
			path := filepath.Join(root, "albion-lens", name)
			if _, err := os.Stat(path); err != nil {
				t.Errorf("final save missing before backend stop (%s): %v", name, err)
			}
		}
	}
	m.Stop()

	for _, name := range files {
		path := filepath.Join(root, "albion-lens", name)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("final save did not write %s: %v", name, err)
		}
	}

	// The saved content must come from the live handler, not a fresh one:
	// reload and check the seeded fame round-trips.
	fresh := handlers.NewAlbionHandler()
	if err := m.paths.Load(fresh); err != nil {
		t.Fatalf("reload final save: %v", err)
	}
	if got := fresh.GetTotalFame(); got != 7 {
		t.Errorf("saved total fame = %d, want seeded 7 (final save must persist the live handler)", got)
	}
}

// TestManagerStopFinalSaveFailureWarns verifies Stop reports a failed final
// save through Notify instead of dropping the error. The data directory is
// replaced by a regular file so the save fails deterministically on any OS
// (and for root, where permission bits would not bite).
func TestManagerStopFinalSaveFailureWarns(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	var mu sync.Mutex
	var notes []string
	m := New(Options{
		Notify: func(level, message string) {
			mu.Lock()
			notes = append(notes, level+": "+message)
			mu.Unlock()
		},
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		// Populate handler/parser and fail capture without failing Manager.Start.
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	dir := filepath.Join(root, "albion-lens")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("remove data dir: %v", err)
	}
	if err := os.WriteFile(dir, []byte("block"), 0o644); err != nil {
		t.Fatalf("replace data dir with file: %v", err)
	}

	m.Stop()

	mu.Lock()
	defer mu.Unlock()
	for _, note := range notes {
		if strings.HasPrefix(note, "warning: ") && strings.Contains(note, "final save failed") {
			return
		}
	}
	t.Errorf("missing final-save failure warning; notes=%v", notes)
}

// TestManagerExportDiscoveryWithHandler exercises the Manager export wiring
// against a real handler populated by the backend start path.
func TestManagerExportDiscoveryWithHandler(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	m := New(Options{
		Discovery:      true,
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start() // populate the handler; capture start fails
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	h := m.Service().Handler()
	if h == nil {
		t.Fatal("handler is nil after Start")
	}
	// The injected backend start fails capture and closes the event channel;
	// disable emission so seeding discovery data cannot send on it.
	h.SetEventCallback(nil)
	h.OnEvent(200, photon.MapParams{1: "sample"})

	// Production exports after Manager.Stop; the handler must survive teardown.
	m.Stop()
	path, err := m.ExportDiscoveredEvents(t.TempDir())
	if err != nil {
		t.Fatalf("ExportDiscoveredEvents after Stop: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "200") {
		t.Errorf("exported file does not contain the discovered code 200:\n%s", data)
	}
}

// TestManagerServiceAvailableBeforeStart verifies the pre-start handle is
// stable across a failed Start. Frontends subscribe to this handle before
// activation, matching the pre-extraction TUI order.
func TestManagerServiceAvailableBeforeStart(t *testing.T) {
	m := New(Options{})
	svc := m.Service()
	if svc == nil {
		t.Fatal("Service() = nil before Start, want the constructed backend")
	}

	m.startService = func() error {
		return errors.New("start failed")
	}
	if err := m.Start(); err == nil {
		t.Fatal("Start returned nil, want the injected failure")
	}
	if got := m.Service(); got != svc {
		t.Errorf("Service() after failed Start = %p, want pre-start handle %p", got, svc)
	}
	if svc.IsRunning() {
		t.Error("pre-start service is running after failed Start")
	}
}

// TestManagerStartFailureClosesPreStartEvents uses a real backend failure (an
// invalid capture device) to confirm the pre-start handle's Events channel is
// closed, terminating any bridge subscribed before Start.
func TestManagerStartFailureClosesPreStartEvents(t *testing.T) {
	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	svc := m.Service()
	if svc == nil {
		t.Fatal("Service() = nil before Start")
	}

	if err := m.Start(); err == nil {
		t.Fatal("Start with a nonexistent device returned nil, want error")
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-svc.Events:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("pre-start Events channel did not close after failed Start")
		}
	}
}

// TestManagerStopWaitsForStart verifies Stop serializes with an in-progress
// Start. Without this, a shutdown racing startup can return while Start is
// still creating goroutines, leaving a session that is never torn down.
func TestManagerStopWaitsForStart(t *testing.T) {
	m := New(Options{})
	entered := make(chan struct{})
	release := make(chan struct{})
	m.startService = func() error {
		close(entered)
		<-release
		return errors.New("start failed")
	}

	startDone := make(chan error, 1)
	go func() {
		startDone <- m.Start()
	}()

	<-entered

	stopDone := make(chan struct{})
	go func() {
		m.Stop()
		close(stopDone)
	}()

	select {
	case <-stopDone:
		t.Fatal("Stop returned while Start was still running")
	case <-time.After(20 * time.Millisecond):
	}

	close(release)

	if err := <-startDone; err == nil {
		t.Fatal("Start returned nil, want the injected failure")
	}

	select {
	case <-stopDone:
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after Start finished")
	}
}

// TestManagerExportDiscoveryDisabled confirms export refuses to run when
// discovery mode is off instead of writing an empty file.
func TestManagerExportDiscoveryDisabled(t *testing.T) {
	m := New(Options{Discovery: false})
	if _, err := m.ExportDiscoveredEvents(t.TempDir()); err == nil {
		t.Fatal("ExportDiscoveredEvents with discovery disabled returned nil error")
	}
}

// TestManagerExportDiscoveryNoHandler confirms export fails clearly when the
// session never started.
func TestManagerExportDiscoveryNoHandler(t *testing.T) {
	m := New(Options{Discovery: true})
	if _, err := m.ExportDiscoveredEvents(t.TempDir()); err == nil {
		t.Fatal("ExportDiscoveredEvents without a running service returned nil error")
	}
}

// TestExportDiscoveredEventsWritesFile exercises the pure export helper: a
// discovered event code is serialized to the timestamped JSON file.
func TestExportDiscoveredEventsWritesFile(t *testing.T) {
	dir := t.TempDir()
	h := handlers.NewAlbionHandler()
	h.SetDiscoveryMode(true)
	h.OnEvent(200, photon.MapParams{1: "sample"})

	now := time.Date(2026, 12, 6, 15, 4, 5, 0, time.UTC)
	path, err := exportDiscoveredEvents(h, dir, now)
	if err != nil {
		t.Fatalf("exportDiscoveredEvents: %v", err)
	}
	wantName := "discovered-events-20261206-150405.json"
	if filepath.Base(path) != wantName {
		t.Errorf("path = %q, want basename %q", path, wantName)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "200") {
		t.Errorf("exported file does not contain the discovered code 200:\n%s", data)
	}
}

// TestNotifyfFormatsAndTrims verifies the diagnostic sink formats arguments,
// trims outer whitespace, and keeps the level. A nil sink must stay silent.
func TestNotifyfFormatsAndTrims(t *testing.T) {
	var got []string
	m := New(Options{Notify: func(level, message string) {
		got = append(got, level+": "+message)
	}})
	m.notifyf("info", "  hello %d  ", 7)
	m.warnf("warn %s", "x")

	want := []string{"info: hello 7", "warning: warn x"}
	if len(got) != len(want) {
		t.Fatalf("notifications = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("notification[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	New(Options{}).notifyf("info", "no sink should not panic")
}

// TestExportDiscoveredEventsError verifies the pure export helper propagates a
// filesystem error instead of returning a bogus path.
func TestExportDiscoveredEventsError(t *testing.T) {
	h := handlers.NewAlbionHandler()
	h.SetDiscoveryMode(true)
	h.OnEvent(200, photon.MapParams{1: "sample"})

	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	path, err := exportDiscoveredEvents(h, blocker, time.Now())
	if path != "" {
		t.Errorf("exportDiscoveredEvents path = %q, want empty on error", path)
	}
	if err == nil {
		t.Fatal("exportDiscoveredEvents into a file path returned nil error")
	}
}

// TestPeriodicSaveFiresAndStopsOnCancel confirms the loop saves once per
// interval and exits on cancellation. It runs on the synctest fake clock, so a
// slow machine cannot change the number of ticks.
func TestPeriodicSaveFiresAndStopsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const interval = time.Minute
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		calls := 0
		done := make(chan struct{})
		go func() {
			defer close(done)
			periodicSave(ctx, interval, func() error {
				calls++
				return nil
			}, nil)
		}()

		time.Sleep(3*interval + interval/2)
		cancel()
		<-done // synctest fails the test if the loop never exits
		if calls != 3 {
			t.Errorf("saves = %d, want 3", calls)
		}
	})
}

// TestPeriodicSaveContinuesAfterError confirms a transient save failure does
// not stop the loop and that each failure is reported.
func TestPeriodicSaveContinuesAfterError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const interval = time.Minute
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var notes []string
		done := make(chan struct{})
		go func() {
			defer close(done)
			periodicSave(ctx, interval, func() error {
				return errors.New("boom")
			}, func(level, format string, args ...any) {
				notes = append(notes, level+": "+fmt.Sprintf(format, args...))
			})
		}()

		time.Sleep(3*interval + interval/2)
		cancel()
		<-done
		if len(notes) != 3 {
			t.Fatalf("notes = %q, want one for each of 3 saves", notes)
		}
		for _, note := range notes {
			if !strings.HasPrefix(note, "warning: ") || !strings.Contains(note, "periodic save failed") || !strings.Contains(note, "boom") {
				t.Errorf("note = %q, want a warning with the cause", note)
			}
		}
	})
}

// TestManagerStartFailureMarksStopped verifies a failed Start leaves the
// manager stopped, not running, so the next call reports the documented
// create-a-new-Manager contract instead of "already running".
func TestManagerStartFailureMarksStopped(t *testing.T) {
	m := New(Options{})
	m.startService = func() error { return errors.New("boom") }

	if err := m.Start(); err == nil {
		t.Fatal("Start returned nil, want the injected failure")
	}
	m.mu.RLock()
	running := m.running
	stopped := m.stopped
	m.mu.RUnlock()
	if running {
		t.Error("manager running after failed Start")
	}
	if !stopped {
		t.Error("manager not stopped after failed Start")
	}
	m.mu.RLock()
	pathsCleared := m.paths == nil
	coordinatorCleared := m.coordinator == nil
	m.mu.RUnlock()
	if !pathsCleared || !coordinatorCleared {
		t.Error("paths/coordinator not cleared after failed Start")
	}
	if err := m.Start(); err == nil {
		t.Error("Start after failed Start returned nil, want already-stopped error")
	}
}

// TestManagerStopDrainsClusterSave verifies Manager.Stop calls
// coordinator.Drain before the final save and backend shutdown.
func TestManagerStopDrainsClusterSave(t *testing.T) {
	m := New(Options{})
	m.startService = func() error { return nil }
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	var completed atomic.Int32
	blocking := newClusterSaveCoordinator(time.Hour, func() error {
		close(started)
		<-release
		completed.Add(1)
		return nil
	}, nil)
	m.mu.Lock()
	m.coordinator = blocking
	m.mu.Unlock()

	m.beforeBackendStopHook = func() {
		if got := completed.Load(); got != 1 {
			t.Errorf("in-flight cluster save completed = %d at final save, want 1 (Drain must run before saveState)", got)
		}
	}

	blocking.Trigger()
	<-started

	stopDone := make(chan struct{})
	go func() {
		m.Stop()
		close(stopDone)
	}()
	select {
	case <-stopDone:
		t.Fatal("Stop returned before the in-flight cluster save drained")
	case <-time.After(20 * time.Millisecond):
	}

	close(release)
	select {
	case <-stopDone:
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after the cluster save completed")
	}
}

// TestManagerClusterChangeCallbackSaves verifies Start wires the handler's
// cluster-change callback to the coordinator, so a zone transition flushes
// persistence before the periodic ticker.
func TestManagerClusterChangeCallbackSaves(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	m := New(Options{
		ClusterSaveWindow: time.Hour,
		BackendOptions:    []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	h := m.Service().Handler()
	if h == nil {
		t.Fatal("handler is nil after Start")
	}
	// The injected backend start fails capture and closes the event channel,
	// but leaves the handler available. Disable event emission so this test
	// exercises only the cluster callback wiring.
	h.SetEventCallback(nil)

	coord := m.coordinator
	if coord == nil {
		t.Fatal("coordinator is nil after Start")
	}
	var saves atomic.Int32
	origSave := coord.save
	coord.save = func() error {
		saves.Add(1)
		return origSave()
	}
	now := time.Unix(1_000_000, 0)
	coord.now = func() time.Time { return now }

	fireClusterChange := func(index string) {
		h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: index})
	}
	waitSaves := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for saves.Load() < want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if got := saves.Load(); got < want {
			t.Fatalf("cluster-change saves = %d, want at least %d", got, want)
		}
	}

	// First change saves through the coordinator.
	fireClusterChange("4000")
	waitSaves(1)

	// A second change inside the window is coalesced, even though it is
	// past SaveInterval (5m default): the cluster window, not the save
	// interval, gates cluster saves.
	now = now.Add(10 * time.Minute)
	fireClusterChange("4001")
	time.Sleep(50 * time.Millisecond)
	if got := saves.Load(); got != 1 {
		t.Fatalf("cluster-change saves in window = %d, want 1 coalesced", got)
	}

	// After the window, the next change saves again.
	now = now.Add(time.Hour)
	fireClusterChange("4002")
	waitSaves(2)

	m.Stop()
}

// TestManagerLoadsPersistedStateOnStart verifies the pre-capture hook loads the
// persisted stats into the handler before the session becomes active.
func TestManagerLoadsPersistedStateOnStart(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	seed := handlers.NewAlbionHandler()
	seedFame(t, seed, 1234)
	entered := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	seed.EnterDungeon(entered)
	seed.ExitDungeon(entered.Add(10 * time.Minute))

	paths := newPersistPaths("", nil)
	if err := paths.Save(seed); err != nil {
		t.Fatalf("seeded save: %v", err)
	}
	kdPath := filepath.Join(root, "albion-lens", killDeathLogFile)
	kdData, err := json.Marshal([]handlers.KillDeathLogEntry{{
		Type: handlers.KillTypeKill, Timestamp: entered, Victim: "Victim", Killer: "Killer",
	}})
	if err != nil {
		t.Fatalf("marshal kill/death seed: %v", err)
	}
	if err := os.WriteFile(kdPath, kdData, 0o644); err != nil {
		t.Fatalf("write kill/death seed: %v", err)
	}

	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	h := m.Service().Handler()
	if got := h.GetTotalFame(); got != 1234 {
		t.Errorf("loaded fame = %d, want 1234", got)
	}
	runs := h.GetDungeonRuns()
	if len(runs) != 1 {
		t.Fatalf("loaded dungeon runs = %d, want 1 seeded run", len(runs))
	}
	if runs[0].Status != handlers.RunStatusDone {
		t.Errorf("loaded dungeon run status = %v, want done", runs[0].Status)
	}
	kd := h.KillDeathLog()
	if len(kd) != 1 || kd[0].Victim != "Victim" || kd[0].Type != handlers.KillTypeKill {
		t.Errorf("loaded kill/death log = %#v, want one seeded kill entry", kd)
	}
	m.Stop()
}

// TestManagerRegionWatcherStartsWithoutHint verifies the watcher is registered
// when no server hint pins the region.
func TestManagerRegionWatcherStartsWithoutHint(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	started := make(chan struct{})
	m.watcherStartHook = func() { close(started) }
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("region watcher was not started without a hint")
	}
	m.Stop()
}

// TestManagerRegionWatcherSkippedWithHint verifies a server hint pins the
// region, suppresses the watcher, and emits the hint diagnostic.
func TestManagerRegionWatcherSkippedWithHint(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	hintPath := filepath.Join(root, "albion-lens", serverHintFile)
	if err := os.MkdirAll(filepath.Dir(hintPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hintPath, []byte("Europe"), 0o644); err != nil {
		t.Fatal(err)
	}

	var notes []string
	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
		Notify: func(level, message string) {
			notes = append(notes, level+": "+message)
		},
	})
	started := make(chan struct{})
	m.watcherStartHook = func() { close(started) }
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	m.mu.RLock()
	pinned := m.paths
	m.mu.RUnlock()
	if got := pinned.Region(); got != "UserData-EUROPE" {
		t.Errorf("pinned region = %q, want UserData-EUROPE", got)
	}

	select {
	case <-started:
		t.Error("region watcher started despite a server hint")
	case <-time.After(20 * time.Millisecond):
	}

	found := false
	for _, n := range notes {
		if strings.HasPrefix(n, "info: ") && strings.Contains(n, "Server hint active") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("missing server-hint diagnostic; notes=%v", notes)
	}
	m.Stop()
}

// TestManagerPersistenceDisabledWarns verifies a disabled data directory is
// reported through Notify instead of silently skipping persistence.
func TestManagerPersistenceDisabledWarns(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	var notes []string
	m := New(Options{
		Notify: func(level, message string) {
			notes = append(notes, level+": "+message)
		},
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	watcherFired := false
	m.watcherStartHook = func() { watcherFired = true }
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	m.Stop()

	found := false
	for _, n := range notes {
		if strings.HasPrefix(n, "warning: ") && strings.Contains(n, "persistence disabled") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("missing persistence-disabled warning at warning level; notes=%v", notes)
	}
	if slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "session history") }) {
		t.Errorf("extra session history warning with persistence disabled; notes=%v", notes)
	}
	if watcherFired {
		t.Error("region watcher started despite disabled persistence")
	}
}

// TestManagerLoadFailureWarnsSummary verifies a corrupt persisted file is
// surfaced through the manager's summary diagnostic.
func TestManagerLoadFailureWarnsSummary(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	path := filepath.Join(root, "albion-lens", sessionStatsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	var notes []string
	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
		Notify: func(level, message string) {
			notes = append(notes, level+": "+message)
		},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	m.Stop()

	foundSummary := false
	foundPerFile := false
	for _, n := range notes {
		if strings.HasPrefix(n, "warning: ") && strings.Contains(n, "could not load persisted state") {
			foundSummary = true
		}
		if strings.HasPrefix(n, "warning: ") && strings.Contains(n, "could not load "+sessionStatsFile) {
			foundPerFile = true
		}
	}
	if !foundSummary {
		t.Errorf("missing load-failure summary; notes=%v", notes)
	}
	if !foundPerFile {
		t.Errorf("missing per-file load warning with level; notes=%v", notes)
	}
}

// TestManagerExportDiscoveryDisabledWithHandler proves the discovery gate is
// independent from the handler availability check.
func TestManagerExportDiscoveryDisabledWithHandler(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	m := New(Options{
		Discovery:      false,
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := m.ExportDiscoveredEvents(t.TempDir()); err == nil || !strings.Contains(err.Error(), "discovery mode is not enabled") {
		t.Errorf("ExportDiscoveredEvents error = %v, want discovery-disabled error", err)
	}
	m.Stop()
}

// TestShouldWarnDropped pins the dropped-change warning gate: warn only on
// an increase of the monotonic counter, and only while the watcher runs.
func TestShouldWarnDropped(t *testing.T) {
	cases := []struct {
		name       string
		last       int64
		dropped    int64
		active     bool
		wantLast   int64
		wantWarned bool
	}{
		{"no drops yet", 0, 0, true, 0, false},
		{"first drop warns", 0, 3, true, 3, true},
		{"same count does not repeat", 3, 3, true, 3, false},
		{"increase warns again", 3, 5, true, 5, true},
		{"inactive watcher never warns", 0, 5, false, 0, false},
		{"decrease does not warn", 3, 2, true, 3, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			last, warned := shouldWarnDropped(tc.last, tc.dropped, tc.active)
			if last != tc.wantLast || warned != tc.wantWarned {
				t.Errorf("shouldWarnDropped(%d, %d, %v) = (%d, %v), want (%d, %v)",
					tc.last, tc.dropped, tc.active, last, warned, tc.wantLast, tc.wantWarned)
			}
		})
	}
}

// TestManagerPeriodicSaveWritesState verifies the periodic save loop writes
// persisted state on its interval, before Stop is involved. The synctest fake
// clock stands still during disk writes, so slow storage cannot time it out.
func TestManagerPeriodicSaveWritesState(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	synctest.Test(t, func(t *testing.T) {
		const interval = time.Minute
		m := New(Options{
			SaveInterval:   interval,
			BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
		})
		m.startService = func() error {
			_ = m.Service().Start()
			return nil
		}
		if err := m.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer m.Stop()

		time.Sleep(interval + interval/2) // one tick, with room for its save
		synctest.Wait()

		path := filepath.Join(root, "albion-lens", sessionStatsFile)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("periodic save did not write %s before Stop: %v", path, err)
		}
	})
}

// TestManagerStopWaitsForSuccessfulStart verifies Stop also serializes with
// a Start that is past capture startup (blocked in the watcher hook, before
// publication of the save cancel): Stop must wait for Start to publish and
// return, then tear the session down.
func TestManagerStopWaitsForSuccessfulStart(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	m := New(Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	released := false
	doRelease := func() {
		if !released {
			released = true
			close(release)
		}
	}
	defer doRelease()
	m.watcherStartHook = func() {
		close(entered)
		<-release
	}

	startDone := make(chan error, 1)
	go func() {
		startDone <- m.Start()
	}()

	<-entered

	stopDone := make(chan struct{})
	stopAttempted := make(chan struct{})
	go func() {
		close(stopAttempted)
		m.Stop()
		close(stopDone)
	}()
	<-stopAttempted
	waitForMutexBlock(t, "(*Manager).Stop")

	select {
	case <-stopDone:
		t.Fatal("Stop returned while Start was still running")
	case <-time.After(20 * time.Millisecond):
	}

	doRelease()

	if err := <-startDone; err != nil {
		t.Fatalf("Start: %v", err)
	}

	select {
	case <-stopDone:
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after Start finished")
	}

	if err := m.Start(); err == nil {
		t.Fatal("Start after Stop returned nil, want already-stopped error")
	}
}

// TestManagerPeriodicDroppedWarningGate drives the dropped-change warning
// through a real Manager periodic loop: with the watcher active it warns
// once per count increase at warning level; with a hint pinning the region
// (watcher inactive) it never warns.
//
// Each tick also writes the state files, so the test runs on the synctest
// fake clock: it stands still during disk writes, which makes the number of
// ticks per wait independent of storage speed.
func TestManagerPeriodicDroppedWarningGate(t *testing.T) {
	const interval = time.Minute
	// waitTicks lets several periodic ticks run and settle.
	waitTicks := func() {
		time.Sleep(3*interval + interval/2)
		synctest.Wait()
	}
	// setup must run inside a synctest bubble, with XDG_DATA_HOME already set.
	setup := func(t *testing.T) (*Manager, func() []string) {
		t.Helper()
		var mu sync.Mutex
		var notes []string
		m := New(Options{
			SaveInterval: interval,
			Notify: func(level, message string) {
				mu.Lock()
				notes = append(notes, level+": "+message)
				mu.Unlock()
			},
			BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
		})
		m.startService = func() error {
			_ = m.Service().Start()
			return nil
		}
		if err := m.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		return m, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), notes...)
		}
	}
	droppedWarnings := func(notes []string) []string {
		var out []string
		for _, n := range notes {
			if strings.Contains(n, "server-region change(s) dropped") {
				out = append(out, n)
			}
		}
		return out
	}

	t.Run("active watcher warns once per increase", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		synctest.Test(t, func(t *testing.T) {
			m, notes := setup(t)
			defer m.Stop()
			svc := m.Service()

			svc.AddServerChangesDroppedForTest(2)
			waitTicks()
			got := droppedWarnings(notes())
			if len(got) != 1 {
				t.Fatalf("dropped warnings = %v, want exactly one for a constant count", got)
			}
			if !strings.HasPrefix(got[0], "warning: ") || !strings.Contains(got[0], "2 server-region change(s) dropped") {
				t.Errorf("dropped warning = %q, want warning level with count 2", got[0])
			}

			svc.AddServerChangesDroppedForTest(1)
			waitTicks()
			got = droppedWarnings(notes())
			if len(got) != 2 || !strings.Contains(got[1], "3 server-region change(s) dropped") {
				t.Fatalf("dropped warnings after increase = %v, want a second warning with count 3", got)
			}
		})
	})

	t.Run("inactive watcher never warns", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_DATA_HOME", root)
		hintPath := filepath.Join(root, "albion-lens", serverHintFile)
		if err := os.MkdirAll(filepath.Dir(hintPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hintPath, []byte("Europe"), 0o644); err != nil {
			t.Fatal(err)
		}
		synctest.Test(t, func(t *testing.T) {
			m, notes := setup(t)
			defer m.Stop()

			m.Service().AddServerChangesDroppedForTest(5)
			waitTicks()
			if got := droppedWarnings(notes()); len(got) != 0 {
				t.Errorf("dropped warnings with inactive watcher = %v, want none", got)
			}
		})
	})
}

// TestOnPreCaptureNilGuards exercises the defensive nil branches of
// onPreCapture directly: a nil handler must return before any load, nil
// paths (Manager never started) must return before Load, and a nil
// coordinator must still load state while skipping registration.
func TestOnPreCaptureNilGuards(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	seed := handlers.NewAlbionHandler()
	seedFame(t, seed, 4321)
	paths := newPersistPaths("", nil)
	if err := paths.Save(seed); err != nil {
		t.Fatalf("seed save: %v", err)
	}

	m := New(Options{})
	h := handlers.NewAlbionHandler()

	// Paths set, handler nil: must return before Load runs.
	m.mu.Lock()
	m.paths = paths
	m.mu.Unlock()
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("onPreCapture(nil) panicked: %v", r)
			}
		}()
		m.onPreCapture(nil)
	}()

	// Coordinator nil: load still runs, registration is skipped, so a
	// subsequent cluster change is inert instead of invoking a callback
	// stored with a nil receiver.
	m.onPreCapture(h)
	if got := h.GetTotalFame(); got != 4321 {
		t.Errorf("fame after load with nil coordinator = %d, want seeded 4321", got)
	}
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "4000"})

	// Paths nil (fresh Manager, never started): must return before Load.
	fresh := New(Options{})
	fresh.onPreCapture(h)
}

// TestManagerStartFailureStillWarnsPersistenceDisabled verifies persistence
// resolution warnings fire before startService is attempted, so a failed
// start still surfaces why persistence is off.
func TestManagerStartFailureStillWarnsPersistenceDisabled(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	var notes []string
	m := New(Options{Notify: func(level, message string) {
		notes = append(notes, level+": "+message)
	}})
	m.startService = func() error { return errors.New("boom") }

	if err := m.Start(); err == nil {
		t.Fatal("Start returned nil, want the injected failure")
	}
	found := false
	for _, n := range notes {
		if strings.HasPrefix(n, "warning: ") && strings.Contains(n, "persistence disabled") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("missing persistence-disabled warning on failed start; notes=%v", notes)
	}
}

// TestManagerPeriodicSaveFailureWarns verifies a failing periodic save is
// reported through Notify at warning level by the Manager wiring (not just
// the standalone periodicSave loop). The data directory is replaced by a
// regular file so every save fails deterministically.
func TestManagerPeriodicSaveFailureWarns(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)

	var mu sync.Mutex
	var notes []string
	m := New(Options{
		SaveInterval: 10 * time.Millisecond,
		Notify: func(level, message string) {
			mu.Lock()
			notes = append(notes, level+": "+message)
			mu.Unlock()
		},
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")},
	})
	m.startService = func() error {
		_ = m.Service().Start()
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer m.Stop()

	dir := filepath.Join(root, "albion-lens")
	replaceDeadline := time.Now().Add(2 * time.Second)
	for {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir, []byte("block"), 0o644); err == nil {
			break
		}
		if time.Now().After(replaceDeadline) {
			t.Fatal("could not replace data dir with a regular file")
		}
		time.Sleep(time.Millisecond)
	}

	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), notes...)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		found := false
		for _, n := range snapshot() {
			if strings.HasPrefix(n, "warning: ") && strings.Contains(n, "periodic save failed") {
				found = true
				break
			}
		}
		if found {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("periodic save failure warning missing; notes=%v", snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitForMutexBlock polls the goroutine dump until a goroutine running fnName
// is observed blocked acquiring a mutex in the same goroutine block. It
// synchronizes negative assertions on the actor goroutine having actually
// attempted the call, instead of hoping it was scheduled inside a
// wall-clock window.
func waitForMutexBlock(t *testing.T, fnName string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	buf := make([]byte, 1<<20)
	for time.Now().Before(deadline) {
		n := runtime.Stack(buf, true)
		if n == len(buf) {
			buf = make([]byte, len(buf)*2)
			continue
		}
		for _, block := range strings.Split(string(buf[:n]), "\n\ngoroutine ") {
			if strings.Contains(block, fnName) && strings.Contains(block, "sync.(*Mutex).Lock") {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("goroutine blocked on mutex in %s not observed", fnName)
}
