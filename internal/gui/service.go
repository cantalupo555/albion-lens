package gui

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
)

// Frontend event names emitted by Service.
const (
	EventNameEvents   = "albion:events"
	EventNameLog      = "albion:log"
	EventNameSnapshot = "albion:snapshot"
)

const maxBufferedLogs = 200

// maxBufferedEvents bounds pre-ready event buffering (drop-oldest), mirroring
// the log buffer: events captured before the frontend mounts ride the first
// GetSnapshot flush instead of being emitted to no listener.
const maxBufferedEvents = 200

// hiddenDebugCodes is the TUI default-hidden debug set
// (defaultHiddenDebugEvents in internal/tui/model.go): high-frequency
// default-hidden codes dropped before conversion so flood cannot evict real events from
// the frontend cap. Each Service copies it at construction and counts
// every debug code (hidden ones included) for the Debug Filter view.
var hiddenDebugCodes = map[events.EventCode]bool{
	events.EventLeave:                    true,
	events.EventMove:                     true,
	events.EventActiveSpellEffectsUpdate: true,
	events.EventTimeSync:                 true,
	events.EventPlayerCounts:             true,
	events.EventBattlEyeServerMessage:    true,
}

// Emitter delivers one event to the frontend. The cmd/gui host adapts the
// Wails application event bus to this interface; tests substitute a fake.
// Emit must be safe for concurrent use, must not block, and must not call
// back into Service methods (direct log emits are serialized under the
// log lock), mirroring the Manager Notify contract.
type Emitter interface {
	Emit(name string, data any)
}

// ServiceOptions configures NewService.
type ServiceOptions struct {
	// NewSession builds the capture session. It receives the service's
	// diagnostic notify callback, which the session must call (never
	// block, never call back into Start/Stop) for warnings to reach the
	// frontend as albion:log events.
	NewSession func(notify func(level, message string)) SessionHandle
	// PickFolder asks the user for the game's folder, and returns nothing when
	// they give up.
	PickFolder func() (string, error)
	// PickNewFile asks the user where to save a file, with name as a suggestion. It
	// returns nothing when they give up.
	PickNewFile func(name string) (string, error)
	// Updates tells about new releases. Without it none is announced.
	Updates UpdateChecker
	// OpenURL shows an address in the user's browser.
	OpenURL func(url string) error
	// Emitter receives every frontend event.
	Emitter Emitter
	// BatchWindow bounds event-batch latency (default 50ms, matching the TUI
	// bridge cadence).
	BatchWindow time.Duration
	// FlushSize bounds batch length before an immediate flush (default 50).
	FlushSize int
}

// Service drives one capture session and forwards its events, stats, and
// diagnostics to the frontend. A Service is single-use: Start once, then Stop.
type Service struct {
	newSession  func(notify func(level, message string)) SessionHandle
	pickFolder  func() (string, error)
	pickNewFile func(name string) (string, error)
	updates     UpdateChecker
	openURL     func(url string) error
	emitter     Emitter
	batchWindow time.Duration
	flushSize   int

	done     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup

	// lifecycleMu serializes Start and Stop for their whole bodies (the
	// Manager/backend pattern), so a Stop during startup waits instead of
	// tearing down a half-started service. stopped is guarded by it.
	lifecycleMu sync.Mutex
	stopped     bool

	mu      sync.Mutex
	session SessionHandle
	src     Source
	// damagePerMap is kept for the session, since the page can choose it before Start.
	damagePerMap bool

	debugMu     sync.Mutex
	debugCounts map[events.EventCode]int
	debugHidden map[events.EventCode]bool

	logMu         sync.Mutex
	pendingLogs   []LogDTO
	pendingEvents []EventDTO
	droppedEvents int
	droppedLogs   int
	fallback      io.Writer
	ready         bool
}

// NewService builds a Service from the given options, applying the TUI
// bridge cadence defaults (50 events / 50ms) when unset.
func NewService(opts ServiceOptions) *Service {
	batchWindow := opts.BatchWindow
	if batchWindow <= 0 {
		batchWindow = 50 * time.Millisecond
	}
	flushSize := opts.FlushSize
	if flushSize <= 0 {
		flushSize = 50
	}
	hidden := make(map[events.EventCode]bool, len(hiddenDebugCodes))
	for code := range hiddenDebugCodes {
		hidden[code] = true
	}
	return &Service{
		newSession:  opts.NewSession,
		pickFolder:  opts.PickFolder,
		pickNewFile: opts.PickNewFile,
		updates:     opts.Updates,
		openURL:     opts.OpenURL,
		emitter:     opts.Emitter,
		batchWindow: batchWindow,
		flushSize:   flushSize,
		done:        make(chan struct{}),
		debugCounts: make(map[events.EventCode]int),
		debugHidden: hidden,
	}
}

// Start creates the session, subscribes to its channels before activating
// capture and launches the forwarding loops. Snapshot emits are suppressed
// until the first GetSnapshot flips ready — the poll delivers the first
// snapshot (with buffered logs/events) exactly once, so no pre-ready live
// emit can latch an empty-logs snapshot ahead of that flush.
func (s *Service) Start() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	if s.newSession == nil {
		return errors.New("gui: session factory is required")
	}
	if s.emitter == nil {
		return errors.New("gui: emitter is required")
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errors.New("gui: service already stopped")
	}
	if s.session != nil {
		s.mu.Unlock()
		return errors.New("gui: service already started")
	}
	s.mu.Unlock()

	sess := s.newSession(s.notify)
	if sess == nil {
		return errors.New("gui: session factory returned nil")
	}
	src := sess.Source()
	if src == nil {
		return errors.New("gui: session source is required")
	}

	s.mu.Lock()
	s.session = sess
	s.src = src
	sess.SetDamageResetOnMap(s.damagePerMap)
	s.mu.Unlock()

	s.wg.Add(3)
	go s.eventsLoop(src)
	go s.statsLoop(src)
	go s.onlineLoop(src)

	if err := sess.Start(); err != nil {
		s.closeDone()
		s.wg.Wait()
		return err
	}

	s.emitSnapshot(src)
	return nil
}

// Stop signals the forwarding loops, stops the session, and waits for the
// loops to exit. It is safe to call after a failed Start.
func (s *Service) Stop() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	s.stopped = true
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess != nil {
		// Stop the session first: closing its channels lets eventsLoop
		// drain the backend queue via the channel-close flush instead of
		// racing the done case and abandoning queued events.
		sess.Stop()
	}
	s.closeDone()
	s.wg.Wait()
}

// SetLogFallback redirects diagnostics to w instead of the emitter
// whenever a writer is set: notify checks the fallback before the ready
// gate, so it takes precedence over both buffering and emitting, and
// setting w flushes any buffered pre-ready logs to it. The host calls it
// after the frontend app has exited, so Stop-time warnings (e.g. a failed
// final save) reach stderr instead of being emitted to a closed frontend.
// Passing nil clears the writer and resumes emitter delivery.
func (s *Service) SetLogFallback(w io.Writer) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	s.fallback = w
	if w == nil {
		return
	}
	if s.droppedLogs > 0 {
		fmt.Fprintf(w, "warning: %d diagnostic(s) dropped before startup completed\n", s.droppedLogs)
	}
	for _, dto := range s.pendingLogs {
		fmt.Fprintf(w, "%s: %s\n", dto.Level, dto.Message)
	}
	s.pendingLogs = nil
	s.droppedLogs = 0
}

func (s *Service) closeDone() {
	s.stopOnce.Do(func() { close(s.done) })
}

// GameFolder returns the folder with the data of the game in use, or nothing
// without one. It is cheap, and unlike GetSnapshot leaves the buffered diagnostics
// alone.
func (s *Service) GameFolder() string {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return ""
	}
	return sess.GameFolder()
}

// GetSnapshot returns the current snapshot. The first call after Start
// also carries the diagnostics buffered before the frontend was ready
// (flushed exactly once); later calls add no buffered logs. A call before
// Start does not flip the ready gate.
func (s *Service) GetSnapshot() Snapshot {
	s.mu.Lock()
	src := s.src
	s.mu.Unlock()

	var snap Snapshot
	if src != nil {
		snap = src.Snapshot()
	} else {
		snap = BuildSnapshot(nil)
	}
	if snap.RecentRuns == nil {
		snap.RecentRuns = []DungeonRunDTO{}
	}
	if snap.PlaySessions == nil {
		snap.PlaySessions = []PlaySessionDTO{}
	}
	if snap.Logs == nil {
		snap.Logs = []LogDTO{}
	}
	snap.Version = s.version()
	s.mergeDebugFilter(&snap)

	s.logMu.Lock()
	if !s.ready && src != nil {
		s.ready = true
		logs := s.pendingLogs
		if s.droppedLogs > 0 {
			dropped := s.droppedLogs
			if len(logs) > maxBufferedLogs-1 {
				logs = logs[len(logs)-(maxBufferedLogs-1):]
				dropped++ // the entry displaced to reserve the marker slot
			}
			marker := LogDTO{
				Level:     "warning",
				Message:   fmt.Sprintf("%d diagnostic(s) dropped before startup completed", dropped),
				Timestamp: time.Now(),
			}
			logs = append([]LogDTO{marker}, logs...)
			s.droppedLogs = 0
		}
		snap.Logs = append(snap.Logs, logs...)
		s.pendingLogs = nil
		if len(s.pendingEvents) > 0 {
			buffered := s.pendingEvents
			s.pendingEvents = nil
			if s.droppedEvents > 0 {
				dropped := s.droppedEvents
				if len(buffered) > maxBufferedEvents-1 {
					buffered = buffered[len(buffered)-(maxBufferedEvents-1):]
					dropped++ // the entry displaced to reserve the marker slot
				}
				marker := EventDTO{
					Type:      "warning",
					Message:   fmt.Sprintf("%d event(s) dropped before startup completed", dropped),
					Timestamp: time.Now(),
				}
				s.droppedEvents = 0
				buffered = append([]EventDTO{marker}, buffered...)
			}
			if s.emitter != nil {
				s.emitter.Emit(EventNameEvents, buffered)
			}
		}
	}
	s.logMu.Unlock()
	return snap
}

// SetDebug forwards the debug toggle to the backend handler.
func (s *Service) SetDebug(enabled bool) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess != nil {
		sess.SetDebug(enabled)
	}
}

// StartPlaySession ends the current play session and starts a new one, then
// sends a snapshot so the frontend shows it at once.
func (s *Service) StartPlaySession() error {
	s.mu.Lock()
	sess, src := s.session, s.src
	s.mu.Unlock()
	if sess == nil {
		return errors.New("gui: session not started")
	}
	if err := sess.StartPlaySession(); err != nil {
		return err
	}
	s.emitSnapshot(src)
	return nil
}

// ChooseGameFolder asks the user for the game's folder and reads its data. The
// folder does not come from the frontend, which must not reach the disk.
func (s *Service) ChooseGameFolder() error {
	s.mu.Lock()
	sess, src := s.session, s.src
	s.mu.Unlock()
	if sess == nil || s.pickFolder == nil {
		return errors.New("gui: session not started")
	}
	folder, err := s.pickFolder()
	if err != nil || folder == "" {
		return err
	}
	err = sess.ChooseGameFolder(folder)
	s.emitSnapshot(src) // also on error: the folder may be in use but not saved
	return err
}

// ExportDiscoveredEvents delegates to the session's discovery export,
// always writing under "output" (the directory is not frontend-controlled:
// the method is reachable from webview JS via the bound service).
func (s *Service) ExportDiscoveredEvents() (string, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return "", errors.New("gui: session not started")
	}
	return sess.ExportDiscoveredEvents("output")
}

// notify is the diagnostic callback handed to the session factory. A set
// fallback writer takes precedence whenever set (before or after ready):
// the diagnostic goes straight to it. Otherwise, before the first
// GetSnapshot it buffers (at most 200 entries, drop-oldest with a
// dropped-count marker on flush) so startup warnings survive until the
// frontend mounts; after ready it emits directly (serialized under logMu
// with the flush).
func (s *Service) notify(level, message string) {
	dto := LogDTO{Level: level, Message: message, Timestamp: time.Now()}

	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.fallback != nil {
		fmt.Fprintf(s.fallback, "%s: %s\n", dto.Level, dto.Message)
		return
	}
	if !s.ready {
		s.pendingLogs = append(s.pendingLogs, dto)
		if len(s.pendingLogs) > maxBufferedLogs {
			s.droppedLogs += len(s.pendingLogs) - maxBufferedLogs
			s.pendingLogs = s.pendingLogs[len(s.pendingLogs)-maxBufferedLogs:]
		}
		return
	}
	if s.emitter != nil {
		s.emitter.Emit(EventNameLog, dto)
	}
}

func (s *Service) emitSnapshot(src Source) {
	if s.emitter == nil {
		return
	}
	// Until the first GetSnapshot flips ready, live snapshot emits would
	// latch an empty-logs snapshot ahead of the buffered-logs flush the
	// poll delivers exactly once; the poll is the single recovery point,
	// so pre-ready emits are dropped (state recovers on the poll).
	s.logMu.Lock()
	ready := s.ready
	s.logMu.Unlock()
	if !ready {
		return
	}
	snap := src.Snapshot()
	snap.Version = s.version()
	s.mergeDebugFilter(&snap)
	s.emitter.Emit(EventNameSnapshot, snap)
}

// SetDebugHidden toggles whether a debug event code is dropped before
// conversion (TUI filter-overlay parity). State lives on the Service,
// so it can be set before Start and applies from the first matching debug event.
// Counting is unaffected: hidden codes keep counting.
func (s *Service) SetDebugHidden(code int, hidden bool) {
	if code != int(events.EventCode(code)) {
		return // out-of-range codes alias real ones via int16 truncation; ignore
	}
	s.debugMu.Lock()
	s.debugHidden[events.EventCode(code)] = hidden
	s.debugMu.Unlock()
}

// mergeDebugFilter stamps the counted debug-code entries (sorted
// ascending, counted codes only) onto a snapshot. Counts/hidden flags
// are copied under the lock; sorting and DTO building happen after
// unlocking so the counting path never waits on snapshot-side work.
func (s *Service) mergeDebugFilter(snap *Snapshot) {
	type rawEntry struct {
		code   events.EventCode
		count  int
		hidden bool
	}
	s.debugMu.Lock()
	raw := make([]rawEntry, 0, len(s.debugCounts))
	for code, count := range s.debugCounts {
		raw = append(raw, rawEntry{code, count, s.debugHidden[code]})
	}
	s.debugMu.Unlock()
	sort.Slice(raw, func(i, j int) bool { return raw[i].code < raw[j].code })
	entries := make([]DebugCodeDTO, 0, len(raw))
	for _, r := range raw {
		name, ok := events.EventCodeNames[r.code]
		if !ok {
			name = "?"
		}
		entries = append(entries, DebugCodeDTO{
			Code:   int(r.code),
			Name:   name,
			Count:  r.count,
			Hidden: r.hidden,
		})
	}
	snap.DebugFilter = entries
}

func (s *Service) eventsLoop(src Source) {
	defer s.wg.Done()
	ch := src.Events()

	ticker := time.NewTicker(s.batchWindow)
	defer ticker.Stop()

	var batch []EventDTO
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if s.emitter != nil {
			s.emitter.Emit(EventNameEvents, batch)
		}
		batch = nil
	}

	addEvent := func(ev backend.GameEvent) {
		if code, isCode := ev.Data.(events.EventCode); string(ev.Type) == "debug" && isCode {
			s.debugMu.Lock()
			s.debugCounts[code]++
			hidden := s.debugHidden[code]
			s.debugMu.Unlock()
			if hidden {
				return // counted above; dropped before conversion (TUI filter parity)
			}
		}
		dto := ConvertEvent(ev)
		s.logMu.Lock()
		if !s.ready {
			s.pendingEvents = append(s.pendingEvents, dto)
			if len(s.pendingEvents) > maxBufferedEvents {
				s.droppedEvents += len(s.pendingEvents) - maxBufferedEvents
				s.pendingEvents = s.pendingEvents[len(s.pendingEvents)-maxBufferedEvents:]
			}
			s.logMu.Unlock()
			return
		}
		s.logMu.Unlock()
		batch = append(batch, dto)
		if len(batch) >= s.flushSize {
			flush()
		}
	}

	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				flush()
				return
			}
			addEvent(ev)
		case <-ticker.C:
			flush()
		case <-s.done:
			// Drain queued events before the final flush: session Stop
			// closes the channel first, so queued events are still
			// receivable; taking done without draining could abandon
			// them in the backend buffer.
			for {
				select {
				case ev, ok := <-ch:
					if !ok {
						flush()
						return
					}
					addEvent(ev)
				default:
					flush()
					return
				}
			}
		}
	}
}

func (s *Service) statsLoop(src Source) {
	defer s.wg.Done()
	ch := src.Stats()
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
			s.emitSnapshot(src)
		case <-s.done:
			return
		}
	}
}

func (s *Service) onlineLoop(src Source) {
	defer s.wg.Done()
	ch := src.OnlineStatus()
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
			s.emitSnapshot(src)
		case <-s.done:
			return
		}
	}
}
