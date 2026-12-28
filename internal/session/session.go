// Package session owns one Albion Lens capture session: backend lifecycle,
// per-region persistence, periodic and cluster-change saves, region switching,
// and discovered-event export. The TUI uses it today; the desktop GUI will
// reuse it.
package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

const (
	// DefaultSaveInterval bounds data loss on crash or kill.
	DefaultSaveInterval = 5 * time.Minute
	// DefaultClusterSaveWindow coalesces rapid map transitions into one save.
	DefaultClusterSaveWindow = 15 * time.Minute
)

// Options configures a Manager.
type Options struct {
	// BackendOptions are forwarded to backend.New. Do not pass
	// backend.WithDiscovery or backend.WithPreCaptureHook here:
	// Discovery below is authoritative and New applies it after these
	// options, and the Manager's own pre-capture hook (persistence load
	// and cluster-callback wiring) likewise replaces any hook passed
	// here.
	BackendOptions []backend.Option
	// Discovery enables both backend event tracking and discovered-event
	// export. It is the single source of truth for discovery mode.
	Discovery bool
	// Notify receives already-formatted info/warning diagnostics. It may be
	// called synchronously from Start and Stop as well as from the periodic
	// save, cluster save, and region-watcher goroutines, so it must not block
	// and must not call Start/Stop on the Manager. Nil is a no-op for tests;
	// non-test frontends should set it or persistence degradation is silent.
	Notify func(level, message string)
	// SaveInterval defaults to DefaultSaveInterval.
	SaveInterval time.Duration
	// ClusterSaveWindow defaults to DefaultClusterSaveWindow.
	ClusterSaveWindow time.Duration
}

// Manager owns the backend and persistence for one capture session.
type Manager struct {
	opts Options

	// lifecycleMu serializes Start and Stop. Start may block opening capture
	// devices; a shutdown must wait for it to finish instead of tearing down a
	// half-initialized session.
	lifecycleMu sync.Mutex

	mu          sync.RWMutex
	running     bool
	stopped     bool
	svc         *backend.Service
	paths       *persistPaths
	coordinator *clusterSaveCoordinator
	history     *playHistory
	saveCancel  context.CancelFunc
	saveWg      sync.WaitGroup
	watchWg     sync.WaitGroup

	// startService activates the pre-constructed backend. It is a field so
	// tests can block or fail startup without pcap; production defaults to
	// svc.Start. Contract for any replacement: an implementation that
	// returns an error must tear the backend down before returning an
	// error, so channels subscribed before Start close; svc.Start already
	// does. A replacement that skips teardown leaves those channels open.
	// Only in-package tests replace this field.
	startService func() error

	// watcherStartHook is called after startRegionWatcher launches its
	// goroutine. Tests use it to observe registration without a live capture.
	watcherStartHook func()

	// beforeBackendStopHook is called after the final save and before the
	// backend stops. Tests use it to assert the save-before-stop ordering.
	beforeBackendStopHook func()
}

// New creates a Manager and constructs its backend without starting capture.
// Frontends may subscribe to Service().Events/Stats before Start; a failed
// Start closes those channels, so subscribing requires that Start will be
// called. Stop before Start does not close these channels. Discovery is the
// single source of truth: New applies backend.WithDiscovery(Discovery) after
// the caller's options.
func New(opts Options) *Manager {
	if opts.SaveInterval <= 0 {
		opts.SaveInterval = DefaultSaveInterval
	}
	if opts.ClusterSaveWindow <= 0 {
		opts.ClusterSaveWindow = DefaultClusterSaveWindow
	}
	// Copy the slice so a caller mutating it after New cannot race the backend
	// construction.
	opts.BackendOptions = append([]backend.Option(nil), opts.BackendOptions...)
	opts.BackendOptions = append(opts.BackendOptions, backend.WithDiscovery(opts.Discovery))

	var m *Manager
	svc := backend.New(append(opts.BackendOptions, backend.WithPreCaptureHook(func(h *handlers.AlbionHandler) {
		// m is assigned below, before Start can ever invoke the hook.
		m.onPreCapture(h)
	}))...)
	m = &Manager{
		opts:         opts,
		svc:          svc,
		startService: svc.Start,
	}
	m.history = newPlayHistory(m.samplePlay)
	return m
}

// Start initializes and starts the capture session. On failure the backend is
// fully torn down (its channels close) and the manager is left stopped;
// callers that want to retry should create a new Manager.
func (m *Manager) Start() error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return errors.New("session: already running")
	}
	if m.stopped {
		m.mu.Unlock()
		return errors.New("session: already stopped; create a new Manager to retry")
	}
	m.running = true
	svc := m.svc
	m.mu.Unlock()

	if svc == nil {
		m.markFailed()
		return errors.New("session: backend is not initialized")
	}
	// Resolve persistence and create the cluster coordinator before
	// capture starts: the backend pre-capture hook (onPreCapture) loads
	// persisted state into the fresh handler and registers the cluster
	// callback from inside backend Start, before any packet is
	// processed, so no early event is overwritten by the load.
	hint, paths := m.resolvePersistence()
	if paths.Enabled() {
		if err := m.history.Load(); err != nil {
			m.warnf("Warning: could not load the session history: %v", err)
		}
	}
	coordinator := m.newClusterCoordinator(svc, paths)
	m.mu.Lock()
	m.paths = paths
	m.coordinator = coordinator
	m.mu.Unlock()

	if err := m.startService(); err != nil {
		m.markFailed()
		return fmt.Errorf("session: start capture: %w", err)
	}

	m.startRegionWatcher(svc, hint, paths)
	saveCancel := m.startPeriodicSave(svc, paths, regionWatcherEnabled(hint, paths, svc.Handler()))

	m.mu.Lock()
	m.saveCancel = saveCancel
	m.mu.Unlock()

	return nil
}

// markFailed transitions a partially started manager to stopped.
func (m *Manager) markFailed() {
	m.mu.Lock()
	m.running = false
	m.stopped = true
	coordinator := m.coordinator
	m.paths = nil
	m.coordinator = nil
	m.mu.Unlock()
	if coordinator != nil {
		coordinator.Drain()
	}
}

// resolvePersistence resolves the server hint and the persistence paths.
// Loading the persisted state itself happens in onPreCapture, from inside
// backend Start.
func (m *Manager) resolvePersistence() (serverdetect.ServerLocation, *persistPaths) {
	hint := serverHintOverride(m.notifyf)
	if hint.IsKnown() {
		m.notifyf("info", "Server hint active: persistence pinned to %s; IP detection disabled.", hint)
	}

	paths := newPersistPaths(hint.DirName(), m.notifyf)
	if !paths.Enabled() {
		m.warnf("Warning: persistence disabled, could not resolve data directory: %v", paths.InitError())
	}

	return hint, paths
}

// onPreCapture runs inside backend Start after the handler is published
// and before capture starts (see backend.WithPreCaptureHook). It loads
// persisted state into the fresh handler and registers the cluster-change
// callback, so no packet processed after capture starts can be
// overwritten by the load or miss the callback. Start stores paths and
// the coordinator under mu before invoking startService, and the hook
// runs synchronously on the Start goroutine under both lifecycleMu
// locks. A missing
// file is the first-run case (handled as empty state inside Load); a
// corrupt file leaves the in-memory state unchanged.
func (m *Manager) onPreCapture(h *handlers.AlbionHandler) {
	if h == nil {
		return
	}
	m.mu.RLock()
	paths := m.paths
	coordinator := m.coordinator
	m.mu.RUnlock()
	if paths == nil {
		return
	}
	if err := paths.Load(h); err != nil {
		m.warnf("Warning: could not load persisted state: %v", err)
	}
	if coordinator != nil {
		h.SetClusterChangeCallback(coordinator.Trigger)
	}
}

// regionWatcherEnabled reports whether Start launches the region watcher
// goroutine. startPeriodicSave shares this predicate to gate the
// dropped-change warning on the watcher actually running.
func regionWatcherEnabled(hint serverdetect.ServerLocation, paths *persistPaths, h *handlers.AlbionHandler) bool {
	return hint == serverdetect.ServerLocationUnknown && paths.Enabled() && h != nil
}

// startRegionWatcher starts the region-transition watcher when no hint pins
// the region and persistence is enabled.
func (m *Manager) startRegionWatcher(svc *backend.Service, hint serverdetect.ServerLocation, paths *persistPaths) {
	h := svc.Handler()
	if !regionWatcherEnabled(hint, paths, h) {
		return
	}

	m.watchWg.Add(1)
	go func() {
		defer m.watchWg.Done()
		watchServerChanges(svc.ServerChanged(), h, paths, m.notifyf)
	}()
	if m.watcherStartHook != nil {
		m.watcherStartHook()
	}
}

// startPeriodicSave starts the periodic flush and the play session tracking,
// and returns the function that cancels both.
// The dropped-region warning stays here so the saveState helper remains a pure
// error return.
func (m *Manager) startPeriodicSave(svc *backend.Service, paths *persistPaths, watcherActive bool) context.CancelFunc {
	saveCtx, saveCancel := context.WithCancel(context.Background())
	m.saveWg.Add(2)
	go func() {
		defer m.saveWg.Done()
		m.trackPlay(saveCtx)
	}()
	go func() {
		defer m.saveWg.Done()
		var lastDropped int64
		periodicSave(saveCtx, m.opts.SaveInterval, func() error {
			dropped := svc.ServerChangesDropped()
			var warn bool
			lastDropped, warn = shouldWarnDropped(lastDropped, dropped, watcherActive)
			if warn {
				m.warnf("Warning: %d server-region change(s) dropped; persistence may not have switched to the correct region.", dropped)
			}
			return m.saveState(svc, paths)
		}, m.notifyf)
	}()
	return saveCancel
}

// shouldWarnDropped gates the dropped-region warning: the backend counter
// is monotonic, so warn only when it increased since the last warning,
// and only while the region watcher is running (where drops are
// unexpected). It returns the count to remember for the next tick.
func shouldWarnDropped(last, dropped int64, watcherActive bool) (int64, bool) {
	if !watcherActive || dropped <= last {
		return last, false
	}
	return dropped, true
}

// newClusterCoordinator builds the cluster-save coordinator. The handler
// callback is registered in onPreCapture, before capture starts.
func (m *Manager) newClusterCoordinator(svc *backend.Service, paths *persistPaths) *clusterSaveCoordinator {
	return newClusterSaveCoordinator(m.opts.ClusterSaveWindow, func() error {
		return m.saveState(svc, paths)
	}, m.notifyf)
}

// saveState writes the handler's persisted surfaces and the play session
// history. It returns the error and
// leaves the caller-specific diagnostics ("periodic save failed",
// "cluster-change save failed", "final save failed") to the callers.
func (m *Manager) saveState(svc *backend.Service, paths *persistPaths) error {
	if svc == nil || paths == nil {
		return nil
	}
	h := svc.Handler()
	if h == nil {
		return nil
	}
	return errors.Join(paths.Save(h), m.history.Save())
}

// samplePlay reads what the play history needs from the running capture.
func (m *Manager) samplePlay() playSample {
	m.mu.RLock()
	svc, paths := m.svc, m.paths
	m.mu.RUnlock()

	var s playSample
	if paths != nil {
		s.region = paths.Region()
	}
	if h := svc.Handler(); h != nil {
		s.gains = h.CurrentStats(time.Now()).Session
	}
	s.traffic = svc.LastTraffic()
	return s
}

// trackPlay keeps the running play session up to date until ctx is cancelled.
func (m *Manager) trackPlay(ctx context.Context) {
	ticker := time.NewTicker(playSessionPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.history.Update()
		}
	}
}

// PlaySessions returns up to limit play sessions of all servers, newest first.
func (m *Manager) PlaySessions(limit int) []PlaySessionInfo {
	return m.history.Recent(limit)
}

// StartPlaySession ends the current play session and starts a new one now,
// whether or not the game is sending traffic. It is serialized with Start and
// Stop, so the final save of Stop never misses the new session.
func (m *Manager) StartPlaySession() error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.RLock()
	running := m.running
	m.mu.RUnlock()
	if !running {
		return errors.New("session: capture is not running")
	}
	m.history.StartNew()
	if h := m.Service().Handler(); h != nil {
		h.SplitGathering()
		h.SplitLoot()
	}
	// The session did start; a failed write is retried by the next save.
	if err := m.history.Save(); err != nil {
		m.warnf("Warning: could not save the session history: %v", err)
	}
	return nil
}

// Stop tears the session down. It is idempotent and follows the TUI's original
// shutdown order: gate cluster saves, cancel the periodic flush, drain
// in-flight saves, final save, stop the backend, then drain the region watcher.
// On a manager that never started it is a no-op: the manager stays
// startable and pre-subscribed channels stay open (see New — subscribing
// requires that Start will be called). A backend whose Start failed
// already had its channels closed by the backend failure path.
func (m *Manager) Stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	m.running = false
	m.stopped = true
	coordinator := m.coordinator
	saveCancel := m.saveCancel
	svc := m.svc
	paths := m.paths
	m.mu.Unlock()

	// 1. Gate the cluster-change callback so no new save can start after the
	//    drain (Add on a waited WaitGroup panics).
	if coordinator != nil {
		coordinator.Drain()
	}

	// 2. Stop the periodic flush and drain it.
	if saveCancel != nil {
		saveCancel()
	}
	m.saveWg.Wait()

	// 3. Final save-on-exit.
	if err := m.saveState(svc, paths); err != nil {
		m.warnf("Warning: final save failed: %v", err)
	}
	if m.beforeBackendStopHook != nil {
		m.beforeBackendStopHook()
	}

	// 4. Stop capture (closes ServerChanged).
	if svc != nil {
		svc.Stop()
	}

	// 5. Drain the region-change watcher.
	m.watchWg.Wait()
}

// Service returns the constructed backend before and after Start. A failed
// Start closes this handle's channels.
func (m *Manager) Service() *backend.Service {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.svc
}

// ExportDiscoveredEvents writes the discovery map to dir and returns the file
// path. It fails when discovery mode is off or the backend handler has not
// been published (Start has not reached handler creation).
func (m *Manager) ExportDiscoveredEvents(dir string) (string, error) {
	if !m.opts.Discovery {
		return "", errors.New("session: discovery mode is not enabled")
	}
	h := m.Service().Handler()
	if h == nil {
		return "", errors.New("session: handler is not available yet")
	}
	return exportDiscoveredEvents(h, dir, time.Now())
}

// exportDiscoveredEvents is the pure file-writing half of
// ExportDiscoveredEvents, testable with a seeded handler and fixed clock.
func exportDiscoveredEvents(h *handlers.AlbionHandler, dir string, now time.Time) (string, error) {
	if h == nil {
		return "", errors.New("session: nil handler")
	}
	path := filepath.Join(dir, fmt.Sprintf("discovered-events-%s.json", now.Format("20060102-150405")))
	if err := h.SaveDiscoveredEvents(path); err != nil {
		return "", err
	}
	return path, nil
}

// notifyf formats a diagnostic and forwards it to the configured Notify
// callback. Nil is a no-op so tests stay quiet.
func (m *Manager) notifyf(level, format string, args ...any) {
	if m.opts.Notify == nil {
		return
	}
	m.opts.Notify(level, strings.TrimSpace(fmt.Sprintf(format, args...)))
}

// warnf forwards a warning diagnostic.
func (m *Manager) warnf(format string, args ...any) {
	m.notifyf("warning", format, args...)
}
