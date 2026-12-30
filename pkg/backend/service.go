// Package backend provides a unified service layer for Albion Online packet capture and event processing.
// It serves as the backend for multiple frontends (TUI, Wails, Web API).
package backend

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/pkg/capture"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/items"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const (
	defaultEventBufferSize = 250
	defaultStatsBufferSize = 10
)

// Service encapsulates the Albion Online packet capture and event processing backend.
// It provides channels for frontend communication and can be used by TUI, Wails, or Web API.
type Service struct {
	// Configuration
	device          string
	debug           bool
	damagePerMap    bool // whether the damage meter starts again on each map
	discovery       bool
	gameFolder      string
	installedGame   bool
	gameData        GameDataStatus
	bpfFilter       string
	eventBufferSize int
	statsBufferSize int
	detectorOpts    []serverdetect.Option

	// Internal components
	handler        *handlers.AlbionHandler
	parser         *photon.Parser
	capture        *capture.Capture
	detector       *serverdetect.Detector
	stopChan       chan struct{}
	wg             sync.WaitGroup // Tracks statsUpdater goroutine
	captureStarter func() error   // Test hook; nil uses the real capture path
	preCaptureHook func(*handlers.AlbionHandler)

	// lifecycleMu serializes Start and Stop so a Stop issued during Start
	// blocks until startup resolves instead of tearing down a
	// half-initialized service. failStart is only called from Start paths
	// that already hold it and must never lock it.
	lifecycleMu sync.Mutex

	// serverChangesDropped counts region transitions that could not be forwarded
	// to serverChangedCh because its buffer was full. Exposed for diagnostics
	// (the buffer is small and region changes are rare, so this stays at zero
	// in normal use; a non-zero value signals the frontend is not draining).
	serverChangesDropped atomic.Int64

	// Public channels (read-only for frontends)
	Events       <-chan GameEvent
	Stats        <-chan *photon.Stats
	OnlineStatus <-chan bool

	// Internal writable channels
	eventsChan       chan GameEvent
	statsChan        chan *photon.Stats
	onlineStatusChan chan bool
	serverChangedCh  chan serverdetect.ChangeEvent

	// serverChanged exposes region transitions to frontends (e.g. so the TUI
	// can re-resolve persistence paths and reload per-region state). It is
	// buffered because region changes are rare and the capture goroutine that
	// produces them must not block.
	serverChanged <-chan serverdetect.ChangeEvent

	// State
	running bool
	stopped bool
	mu      sync.RWMutex
}

// New creates a new Service with the given options.
func New(opts ...Option) *Service {
	s := &Service{
		eventBufferSize: defaultEventBufferSize,
		statsBufferSize: defaultStatsBufferSize,
	}

	// Apply options
	for _, opt := range opts {
		opt(s)
	}

	// Create channels
	s.eventsChan = make(chan GameEvent, s.eventBufferSize)
	s.statsChan = make(chan *photon.Stats, s.statsBufferSize)
	s.onlineStatusChan = make(chan bool, 1)
	// serverChangedCh is intentionally small: region transitions are rare
	// (typically one per login). The buffer absorbs the burst between the
	// capture goroutine producing the event and the frontend draining it.
	s.serverChangedCh = make(chan serverdetect.ChangeEvent, 4)
	s.stopChan = make(chan struct{})

	// Expose read-only channels
	s.Events = s.eventsChan
	s.Stats = s.statsChan
	s.OnlineStatus = s.onlineStatusChan
	s.serverChanged = s.serverChangedCh

	return s
}

// Start initializes and starts the packet capture and event processing.
// Start is serialized with Stop: a Stop issued while Start is running
// blocks until startup succeeds or fails, and a concurrent second Start
// blocks then fails. Callbacks and the pre-capture hook invoked during
// Start must not call Start or Stop synchronously.
//
// Returns an error if capture fails to start. A Service is single-use after a
// Stop on a running Service or a failed Start; construct a new Service to
// retry. Stop on a never-started Service is a no-op and leaves it startable.
func (s *Service) Start() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return fmt.Errorf("service already running")
	}
	if s.stopped {
		s.mu.Unlock()
		return fmt.Errorf("service already stopped; create a new Service to retry")
	}
	s.running = true
	s.mu.Unlock()

	// Read the mutable configuration under the lock. SetDebug may run before
	// capture starts; discovery is fixed at construction but stays under the
	// same lock for consistency.
	s.mu.RLock()
	debug := s.debug
	discovery := s.discovery
	s.mu.RUnlock()

	// Create handler
	handler := handlers.NewAlbionHandler()
	handler.SetDebug(debug)
	handler.SetDiscoveryMode(discovery)

	// The parser is created below but the handler callback may only run once
	// capture starts, after the local is assigned and the components are
	// published. Capturing the local avoids a lock on the event hot path.
	var parser *photon.Parser
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		event := GameEvent{
			Type:      EventType(eventType),
			Message:   message,
			Timestamp: time.Now(),
			Data:      data,
		}

		// Update peak buffer usage stats before sending
		if parser != nil && parser.Stats != nil {
			parser.Stats.UpdateBufferPeak(len(s.eventsChan))
		}

		s.emitEvent(event)
	})

	// Load items, mobs and zones (errors are non-fatal, but the user must know
	// why loot and maps show numbers)
	if err := s.loadGameData(handler); err != nil {
		s.emitEvent(GameEvent{
			Type:      EventTypeWarning,
			Message:   fmt.Sprintf("Could not read the game's data, so loot and maps may show numbers instead of names: %v", err),
			Timestamp: time.Now(),
		})
	}

	// Create parser
	parser = photon.NewParser(handler)
	parser.Stats.BufferCapacity = cap(s.eventsChan) // Set once at startup
	// Note: Parser debug is not enabled because it uses fmt.Printf which interferes with TUI

	// Server region detector: identifies Americas/Europe/Asia from the Photon
	// server's IP. The detector's onChange forwards transitions to
	// serverChangedCh for frontends to act on (e.g. switching persistence
	// directories). Created here so it lives for the whole capture session.
	detectorOpts := append([]serverdetect.Option{}, s.detectorOpts...)
	detectorOpts = append(detectorOpts, serverdetect.WithOnChange(func(e serverdetect.ChangeEvent) {
		select {
		case s.serverChangedCh <- e:
		default:
			// Buffer full: drop rather than block the capture hot path.
			// Region changes are rare; the periodic save + save-on-exit
			// remain as safety nets so a dropped transition is recoverable.
			s.serverChangesDropped.Add(1)
		}
	}))
	detector := serverdetect.NewDetector(detectorOpts...)

	// Create capture. NewCaptureWithFilter falls back to the default Albion
	// port set when s.bpfFilter is empty, so WithBPFFilter("") and omitting
	// the option behave identically.
	captureLayer := capture.NewCaptureWithFilter(s.handlePacket, s.bpfFilter)

	// Set online/offline callback
	captureLayer.OnlineCallback = func(online bool) {
		select {
		case s.onlineStatusChan <- online:
		default:
			// Status updates are idempotent, drop is safe
		}

		// Also send as info event
		msg := "Waiting for Albion Online traffic..."
		if online {
			msg = "Albion Online detected! Capturing packets..."
		}
		s.emitEvent(GameEvent{
			Type:      EventTypeInfo,
			Message:   msg,
			Timestamp: time.Now(),
		})
	}

	// Set device error callback: surfaces per-device open failures (partial
	// failures during Start) as warning events so the user knows some capture
	// interfaces were skipped. Fatal "no device opened" errors are returned
	// from Start() instead and handled by the caller.
	captureLayer.DeviceErrorCallback = func(deviceName string, err error) {
		s.emitEvent(GameEvent{
			Type:      EventTypeWarning,
			Message:   fmt.Sprintf("Could not capture on %s: %v", deviceName, err),
			Timestamp: time.Now(),
		})
	}

	// Publish the components under the lock before any goroutine can observe
	// them. Frontends may subscribe to Events before Start; accessors take the
	// read lock and must never see a partially initialized service.
	s.mu.Lock()
	s.handler = handler
	s.parser = parser
	s.detector = detector
	s.capture = captureLayer
	// Apply the latest debug setting under the same lock that publishes
	// the handler: SetDebug calls that landed while Start was preparing
	// (when currentHandler was still nil) take effect here instead of
	// leaving the handler with the snapshot taken at Start entry.
	handler.SetDebug(s.debug)
	handler.SetDamageResetOnMap(s.damagePerMap)
	s.mu.Unlock()

	if err := s.invokePreCaptureHook(handler); err != nil {
		s.failStart()
		return err
	}

	// Start stats updater
	s.wg.Add(1)
	go s.statsUpdater()

	// Start capture
	var err error
	switch {
	case s.captureStarter != nil:
		err = s.captureStarter()
	case s.device != "":
		err = captureLayer.StartOnDevice(s.device)
	default:
		err = captureLayer.Start()
	}

	if err != nil {
		s.failStart()
		return fmt.Errorf("failed to start capture: %w", err)
	}

	return nil
}

// invokePreCaptureHook runs the registered pre-capture hook, converting
// a panic into a Start failure so the service is torn down through the
// same single-shot path as a capture failure instead of being left
// running with no goroutines started.
func (s *Service) invokePreCaptureHook(h *handlers.AlbionHandler) (err error) {
	if s.preCaptureHook == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pre-capture hook panicked: %v", r)
		}
	}()
	s.preCaptureHook(h)
	return nil
}

// SetDetectorForTest attaches a pre-configured detector, bypassing Start().
// Intended only for tests that need a known server region without live packet
// capture. The detector's onChange callback is NOT wired to serverChangedCh,
// so CurrentServer() works but ServerChanged() will not emit events.
func (s *Service) SetDetectorForTest(d *serverdetect.Detector) {
	s.mu.Lock()
	s.detector = d
	s.mu.Unlock()
}

// Stop stops the service and cleans up resources. It blocks until the
// statsUpdater goroutine has fully exited, then closes all public channels.
// Safe to call multiple times (subsequent calls are no-ops). If Start is
// still running, Stop blocks until startup succeeds or fails. Stop on a Service
// that was never started is a no-op and leaves it startable. After a Stop on a
// running Service (or a failed Start), the Service is terminal; construct a
// new one to retry.
func (s *Service) Stop() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	if !s.markStopped(true) {
		return
	}
	s.teardown()
}

// failStart tears the service down after a failed Start so callers can retry
// with a fresh Service without leaking the statsUpdater goroutine or leaving
// public channels open.
func (s *Service) failStart() {
	if !s.markStopped(false) {
		return
	}
	s.teardown()
}

// markStopped performs the single running/stopped transition that makes
// teardown single-shot. onlyIfRunning preserves Stop's historical no-op
// behavior for a Service that was never started.
func (s *Service) markStopped(onlyIfRunning bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || (onlyIfRunning && !s.running) {
		return false
	}
	s.running = false
	s.stopped = true
	return true
}

// teardown releases every resource acquired by Start. Callers must transition
// through markStopped so exactly one Stop/failStart reaches teardown.
func (s *Service) teardown() {
	// Signal stop
	close(s.stopChan)

	// Stop capture
	if c := s.currentCapture(); c != nil {
		c.Stop()
	}

	// Close parser
	if p := s.currentParser(); p != nil {
		p.Close()
	}

	// Wait for statsUpdater to exit before closing channels,
	// preventing send-on-closed-channel panics during shutdown.
	s.wg.Wait()

	// Close channels
	close(s.eventsChan)
	close(s.statsChan)
	close(s.onlineStatusChan)
	close(s.serverChangedCh)
}

// emitEvent sends a game event to the events channel without blocking. If the
// channel is full the event is dropped and the parser's dropped-events counter
// is incremented (when available). Centralized so all event sources route
// through a single place.
func (s *Service) emitEvent(event GameEvent) {
	select {
	case s.eventsChan <- event:
	default:
		if s.parser != nil && s.parser.Stats != nil {
			s.parser.Stats.IncrEventsDropped()
		}
	}
}

// statsUpdater periodically sends stats to the channel, and silver whose source
// did not come.
func (s *Service) statsUpdater() {
	defer s.wg.Done()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			// Done here because this goroutine ends before the channels close.
			if h := s.Handler(); h != nil {
				h.ReportLateSilver()
			}
			if s.parser != nil {
				// Snapshot buffer metrics (Peak usage in last interval)
				s.parser.Stats.SnapshotBufferPeak()

				select {
				case s.statsChan <- s.parser.Stats:
				default:
					// Stats channel full - this is less critical than events
					// We don't increment EventsDropped for stats updates
				}
			}
		}
	}
}

// GameDataStatus tells where the names of items come from.
type GameDataStatus struct {
	Folder string // empty when there are no names
	Items  int
}

// GameData returns where the names of items come from.
func (s *Service) GameData() GameDataStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.gameData
}

func (s *Service) setGameData(folder string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gameData = GameDataStatus{Folder: folder, Items: items.GetDatabase().ItemCount()}
}

// ChooseGameFolder reads the game at or below folder, uses it at once and
// remembers it for the next start. The data in use is kept when the folder cannot
// be read; when only remembering it fails, the new data is used all the same.
func (s *Service) ChooseGameFolder(folder string) error {
	h := s.currentHandler()
	if h == nil {
		return errors.New("service not started")
	}
	data, found, err := gamedata.Choose(folder)
	if data != nil {
		h.LoadGameData(data)
		s.setGameData(found)
	}
	return err
}

// loadGameData loads items, mobs and zones into h, from the folder given by the
// user or else from the installed game.
func (s *Service) loadGameData(h *handlers.AlbionHandler) error {
	var data *gamedata.Data
	var folder string
	var err error
	switch {
	case s.gameFolder != "":
		data, folder, err = gamedata.LoadFrom(s.gameFolder)
	case s.installedGame:
		data, folder, err = gamedata.LoadInstalled()
	default:
		err = gamedata.ErrNotFound
	}
	if errors.Is(err, gamedata.ErrNotFound) {
		return fmt.Errorf("%w; choose its folder in Settings, or give it with -items", err)
	}
	if err != nil {
		return err
	}
	h.LoadGameData(data)
	s.setGameData(folder)
	return nil
}

func (s *Service) currentHandler() *handlers.AlbionHandler {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.handler
}

func (s *Service) currentParser() *photon.Parser {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.parser
}

func (s *Service) currentCapture() *capture.Capture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.capture
}

func (s *Service) currentDetector() *serverdetect.Detector {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.detector
}

// IsRunning returns whether the service is currently running.
func (s *Service) IsRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// IsOnline returns whether Albion Online traffic is currently being detected.
func (s *Service) IsOnline() bool {
	c := s.currentCapture()
	if c == nil {
		return false
	}
	return c.IsOnline()
}

// LastTraffic returns when the last game packet arrived, zero when none did.
func (s *Service) LastTraffic() time.Time {
	c := s.currentCapture()
	if c == nil {
		return time.Time{}
	}
	return c.LastPacketTime()
}

// SetLastTrafficForTest replaces the last packet time of the capture, which
// exists once Start has run, also when Start failed. Intended only for tests
// that need known game traffic without live packet capture.
func (s *Service) SetLastTrafficForTest(t time.Time) {
	if c := s.currentCapture(); c != nil {
		c.SetLastPacketTimeForTest(t)
	}
}

// TotalFame returns the cumulative fame gained across all launches.
func (s *Service) TotalFame() int64 {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalFame()
}

// TotalSilver returns the cumulative silver gained across all launches.
func (s *Service) TotalSilver() int64 {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalSilver()
}

// TotalRespec returns the cumulative combat fame credits gained across all launches.
func (s *Service) TotalRespec() int64 {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalRespec()
}

// TotalRespecSilver returns the cumulative silver spent on auto-respec across all launches.
func (s *Service) TotalRespecSilver() int64 {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalRespecSilver()
}

// TotalKills returns the cumulative number of kills across all launches.
func (s *Service) TotalKills() int {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalKills()
}

// TotalDeaths returns the cumulative number of deaths across all launches.
func (s *Service) TotalDeaths() int {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalDeaths()
}

// TotalLoot returns the cumulative number of loot items across all launches.
func (s *Service) TotalLoot() int {
	h := s.currentHandler()
	if h == nil {
		return 0
	}
	return h.GetTotalLoot()
}

// LocalPlayerName returns the auto-detected local player name, or "" if the
// OpJoin response has not been captured yet.
func (s *Service) LocalPlayerName() string {
	h := s.currentHandler()
	if h == nil {
		return ""
	}
	return h.GetLocalPlayer()
}

// CurrentZone returns the current zone identity, or a zero-value ZoneInfo if
// the ChangeCluster response has not been captured yet.
func (s *Service) CurrentZone() handlers.ZoneInfo {
	h := s.currentHandler()
	if h == nil {
		return handlers.ZoneInfo{}
	}
	return h.GetCurrentZone()
}

// CurrentServer returns the currently detected Albion server region, or
// ServerLocationUnknown if no region has been confirmed yet (the detector
// requires a stable Photon server IP for 5 seconds before promoting).
func (s *Service) CurrentServer() serverdetect.ServerLocation {
	d := s.currentDetector()
	if d == nil {
		return serverdetect.ServerLocationUnknown
	}
	return d.Current().Location
}

// ServerChanged returns a channel that receives an event each time the
// detected Albion server region transitions (Unknown→region, region→Unknown,
// or region→region). The channel is closed when the service stops or fails to
// start.
//
// Frontends use this to re-resolve per-region persistence directories and
// reload state for the newly active region.
func (s *Service) ServerChanged() <-chan serverdetect.ChangeEvent {
	return s.serverChanged
}

// AddServerChangesDroppedForTest increments the dropped-change counter
// by n. Intended only for tests that need a known dropped count without
// driving live region transitions.
func (s *Service) AddServerChangesDroppedForTest(n int64) {
	s.serverChangesDropped.Add(n)
}

// ServerChangesDropped returns the count of region transitions that were
// discarded because the ServerChanged buffer was full. Non-zero in normal use
// means the frontend is not draining the channel fast enough.
func (s *Service) ServerChangesDropped() int64 {
	return s.serverChangesDropped.Load()
}

// handlePacket is the per-packet callback wired into the capture layer. It
// feeds both packet endpoints to the region detector (for incoming packets the
// server is the source IP, for outgoing it is the destination; the detector
// ignores non-matching local IPs) and then forwards the payload to the Photon
// parser.
//
// Extracted as a method so the capture→detector→parser wiring is unit-testable
// without a real capture device.
func (s *Service) handlePacket(payload []byte, srcIP, dstIP net.IP, srcPort, dstPort uint16) {
	if s.detector != nil {
		s.detector.DetectFromIP(srcIP)
		s.detector.DetectFromIP(dstIP)
	}
	if s.parser != nil {
		_ = s.parser.ParsePacket(payload)
	}
}

// ParserStats returns the current parser statistics.
func (s *Service) ParserStats() *photon.Stats {
	p := s.currentParser()
	if p == nil {
		return nil
	}
	return p.Stats
}

// Handler returns the underlying AlbionHandler for advanced usage.
// This is useful for discovery mode operations.
func (s *Service) Handler() *handlers.AlbionHandler {
	return s.currentHandler()
}

// SetDebug enables or disables debug mode at runtime.
// This propagates to the handler only (not parser, which uses fmt.Printf).
func (s *Service) SetDebug(debug bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.debug = debug
	if s.handler != nil {
		s.handler.SetDebug(debug)
	}
	// Note: We don't propagate to parser because it uses fmt.Printf
	// which interferes with the TUI. Handler sends events via callback instead.
}

// SetDamageResetOnMap chooses whether each map change starts the damage meter from
// zero. It can come before Start.
func (s *Service) SetDamageResetOnMap(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.damagePerMap = on
	if s.handler != nil {
		s.handler.SetDamageResetOnMap(on)
	}
}

// IsDebug returns whether debug mode is enabled.
func (s *Service) IsDebug() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.debug
}

// IsDiscovery returns whether discovery mode is enabled.
func (s *Service) IsDiscovery() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.discovery
}
