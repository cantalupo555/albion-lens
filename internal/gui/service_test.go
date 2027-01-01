package gui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/market"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/items"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

type emission struct {
	name string
	data any
}

type fakeEmitter struct {
	mu           sync.Mutex
	calls        []emission
	onEventsEmit func()
}

func (e *fakeEmitter) Emit(name string, data any) {
	e.mu.Lock()
	e.calls = append(e.calls, emission{name: name, data: data})
	hook := e.onEventsEmit
	e.mu.Unlock()
	if hook != nil && name == EventNameEvents {
		hook()
	}
}

func (e *fakeEmitter) byName(name string) []emission {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []emission
	for _, c := range e.calls {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

func (e *fakeEmitter) count(name string) int {
	return len(e.byName(name))
}

type fakeSource struct {
	mu       sync.Mutex
	eventsCh chan backend.GameEvent
	statsCh  chan *photon.Stats
	onlineCh chan bool
	snap     Snapshot
}

func (f *fakeSource) Events() <-chan backend.GameEvent { return f.eventsCh }
func (f *fakeSource) Stats() <-chan *photon.Stats      { return f.statsCh }
func (f *fakeSource) OnlineStatus() <-chan bool        { return f.onlineCh }
func (f *fakeSource) Snapshot() Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap
}
func (f *fakeSource) setSnap(snap Snapshot) {
	f.mu.Lock()
	f.snap = snap
	f.mu.Unlock()
}

type rankKey struct {
	faction  handlers.Faction
	standing int64
}

type fakeSession struct {
	pricesOf      string
	prices        []market.Price
	pricesErr     error
	searched      items.Query
	categories    []gamedata.Category
	found         []items.ItemInfo
	ranks         map[rankKey]handlers.Rank
	standingRanks map[handlers.PointKind]handlers.Rank
	characters    []session.Character
	charactersErr error
	gathering     []session.CharacterGathering
	gatheringErr  error
	loot          []session.CharacterLoot
	lootErr       error
	damagePerMap  bool
	askGold       bool
	setup         handlers.DamageSetup
	gear          []handlers.MemberGear
	partyUnknown  bool
	chests        []handlers.RunChest
	chestsOf      time.Time
	fighters      []handlers.Fighter
	lastPlay      time.Time
	challenge     *gamedata.Challenge
	factionDaily  []int64
	challengeAt   time.Time // of the last call
	src           *fakeSource
	order         *[]string
	startErr      error
	startGate     chan struct{}
	started       atomic.Bool
	stopped       atomic.Bool
	debug         atomic.Bool
	playErr       error
	folder        string
	folderErr     error
}

func (f *fakeSession) Start() error {
	*f.order = append(*f.order, "start")
	f.started.Store(true)
	if f.startGate != nil {
		<-f.startGate
	}
	return f.startErr
}

func (f *fakeSession) Stop() { f.stopped.Store(true) }

func (f *fakeSession) Source() Source {
	*f.order = append(*f.order, "source")
	return f.src
}

func (f *fakeSession) StartPlaySession() error {
	if f.playErr != nil {
		return f.playErr
	}
	f.src.setSnap(Snapshot{PlaySessions: []PlaySessionDTO{{Server: "Asia", Active: true}}})
	return nil
}

func (f *fakeSession) Gathering() ([]session.CharacterGathering, error) {
	return f.gathering, f.gatheringErr
}
func (f *fakeSession) Loot() ([]session.CharacterLoot, error) { return f.loot, f.lootErr }
func (f *fakeSession) Fighters() []handlers.Fighter           { return f.fighters }
func (f *fakeSession) PartyGear() []handlers.MemberGear       { return f.gear }
func (f *fakeSession) PartyUnknown() bool                     { return f.partyUnknown }
func (f *fakeSession) DamageSetup() handlers.DamageSetup      { return f.setup }
func (f *fakeSession) ResetFighters()                         { f.fighters = nil }
func (f *fakeSession) SetDamageResetOnMap(on bool)            { f.damagePerMap = on }
func (f *fakeSession) SetAskGoldPrice(on bool)                { f.askGold = on }
func (f *fakeSession) RunChests(entered time.Time) []handlers.RunChest {
	f.chestsOf = entered
	return f.chests
}
func (f *fakeSession) SourceName(from string) string { return "source " + from }
func (f *fakeSession) ItemName(unique string) string { return "item " + unique }
func (f *fakeSession) MarketPrices(ctx context.Context, server serverdetect.ServerLocation, item string) ([]market.Price, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	f.pricesOf = server.String() + " " + item
	return f.prices, f.pricesErr
}
func (f *fakeSession) MarketCategories() []gamedata.Category { return f.categories }
func (f *fakeSession) SearchItems(q items.Query, limit int) []items.ItemInfo {
	f.searched = q
	return f.found[:min(limit, len(f.found))]
}
func (f *fakeSession) LastPlaySession() (time.Time, bool) {
	return f.lastPlay, !f.lastPlay.IsZero()
}
func (f *fakeSession) Characters() ([]session.Character, error) {
	return f.characters, f.charactersErr
}

func (f *fakeSession) FactionDaily() []int64 { return f.factionDaily }
func (f *fakeSession) Challenge(now time.Time) (gamedata.Challenge, bool) {
	f.challengeAt = now
	if f.challenge == nil {
		return gamedata.Challenge{}, false
	}
	return *f.challenge, true
}

func (f *fakeSession) FactionRank(faction handlers.Faction, standing int64) (handlers.Rank, bool) {
	rank, ok := f.ranks[rankKey{faction, standing}]
	return rank, ok
}

func (f *fakeSession) StandingRank(kind handlers.PointKind, standing int64) (handlers.Rank, bool) {
	rank, ok := f.standingRanks[kind]
	rank.NextAt += standing / 10000 // shows which standing was asked for
	return rank, ok
}

func (f *fakeSession) ChooseGameFolder(folder string) error {
	f.folder = folder
	f.src.setSnap(Snapshot{GameData: GameDataDTO{Folder: folder, Items: 3}})
	return f.folderErr
}

func (f *fakeSession) GameFolder() string { return f.folder }

func (f *fakeSession) SetDebug(enabled bool) { f.debug.Store(enabled) }

func newFakeSession(order *[]string) *fakeSession {
	return &fakeSession{
		src: &fakeSource{
			eventsCh: make(chan backend.GameEvent, 16),
			statsCh:  make(chan *photon.Stats, 4),
			onlineCh: make(chan bool, 4),
			snap: Snapshot{
				Player: "Tester",
				Totals: StatValuesDTO{Fame: 1234},
			},
		},
		order: order,
	}
}

// newTestService builds a Service over the fake session and returns a getter
// for the notify callback the factory received.
func newTestService(t *testing.T, sess *fakeSession) (*Service, *fakeEmitter, func() func(level, message string)) {
	t.Helper()
	return newTestServiceOpts(t, sess, 10*time.Millisecond, 3)
}

func newTestServiceOpts(t *testing.T, sess *fakeSession, window time.Duration, size int) (*Service, *fakeEmitter, func() func(level, message string)) {
	t.Helper()
	emitter := &fakeEmitter{}
	var notifyFn func(level, message string)
	svc := NewService(ServiceOptions{
		NewSession: func(notify func(level, message string)) SessionHandle {
			notifyFn = notify
			return sess
		},
		Emitter:     emitter,
		BatchWindow: window,
		FlushSize:   size,
	})
	return svc, emitter, func() func(level, message string) { return notifyFn }
}

func waitForEmits(t *testing.T, emitter *fakeEmitter, name string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for emitter.count(name) < want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := emitter.count(name); got < want {
		t.Fatalf("emits %q = %d, want at least %d (all: %v)", name, got, want, emitter.byName(name))
	}
}

// TestServiceStartSubscribesBeforeStart verifies the service obtains the
// source (subscribing to the pre-start channels) before activating the
// session. No snapshot is emitted before the first GetSnapshot flips
// ready (the poll carries buffered logs exactly once; a pre-ready live
// emit would latch an empty-logs snapshot ahead of that flush).
func TestServiceStartSubscribesBeforeStart(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	sess.startGate = make(chan struct{})
	svc, emitter, _ := newTestService(t, sess)

	startDone := make(chan error, 1)
	go func() { startDone <- svc.Start() }()
	deadline := time.Now().Add(2 * time.Second)
	for !sess.started.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !sess.started.Load() {
		t.Fatal("session Start never entered")
	}

	// An event emitted while activation is blocked must be picked up by
	// the already-launched events loop (buffered pre-ready): launching
	// the loops only after sess.Start would strand it in the backend
	// channel buffer where the pre-ready cap could drop it.
	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "during-start", Timestamp: time.Unix(1_700_000_000, 0)}
	deadline = time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		n := len(svc.pendingEvents)
		svc.logMu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pendingEvents during gated Start = %d, want 1 (events loop must launch before sess.Start)", n)
		}
		time.Sleep(5 * time.Millisecond)
	}

	close(sess.startGate)
	if err := <-startDone; err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	if len(order) != 2 || order[0] != "source" || order[1] != "start" {
		t.Errorf("session call order = %v, want [source start]", order)
	}
	if got := emitter.count(EventNameSnapshot); got != 0 {
		t.Fatalf("snapshot emits before ready = %d, want 0 (poll is the single recovery point)", got)
	}
	snap := svc.GetSnapshot()
	if snap.Player != "Tester" || snap.Totals.Fame != 1234 {
		t.Errorf("GetSnapshot = %#v, want the fake source snapshot", snap)
	}
	if snap.Logs == nil {
		t.Error("GetSnapshot().Logs = nil, want empty non-nil slice")
	}
	if snap.RecentRuns == nil {
		t.Error("GetSnapshot().RecentRuns = nil, want empty non-nil slice")
	}
	if snap.DebugFilter == nil {
		t.Error("GetSnapshot().DebugFilter = nil, want empty non-nil slice")
	}

	// The during-activation event rides the first poll's buffered flush.
	batches := emitter.byName(EventNameEvents)
	if len(batches) != 1 {
		t.Fatalf("event batches after first poll = %d, want the single during-start flush", len(batches))
	}
	flushed := batches[0].data.([]EventDTO)
	if len(flushed) != 1 || flushed[0].Message != "during-start" {
		t.Errorf("flushed batch = %#v, want only the during-start event", flushed)
	}

	// A populated RecentRuns from the source must survive the poll: the
	// empty-slice normalization is nil-only, never unconditional.
	sess.src.setSnap(Snapshot{
		Player:     "Tester",
		Totals:     StatValuesDTO{Fame: 1234},
		RecentRuns: []DungeonRunDTO{{Mode: "Solo", Tier: 6, Fame: 777}},
	})
	snap = svc.GetSnapshot()
	if len(snap.RecentRuns) != 1 || snap.RecentRuns[0].Tier != 6 || snap.RecentRuns[0].Fame != 777 {
		t.Errorf("GetSnapshot().RecentRuns = %#v, want the populated source run preserved", snap.RecentRuns)
	}
}

// TestServiceBatchesEvents verifies both flush triggers in isolation: the
// window flushes a partial batch (size cap unreachable), and the size cap
// flushes immediately (window unreachable).
func TestServiceBatchesEvents(t *testing.T) {
	fameEvent := backend.GameEvent{
		Type:      backend.EventType("fame"),
		Timestamp: time.Unix(1_700_000_000, 0),
		Data:      &handlers.FameEventData{Gained: 5, Total: 5, AllTime: 5, Daily: 5},
	}

	t.Run("window flush below size cap", func(t *testing.T) {
		var order []string
		sess := newFakeSession(&order)
		svc, emitter, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 1000)
		if err := svc.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer svc.Stop()
		_ = svc.GetSnapshot() // flip ready: live batches flow

		sess.src.eventsCh <- fameEvent
		sess.src.eventsCh <- fameEvent
		waitForEmits(t, emitter, EventNameEvents, 1)
		first := emitter.byName(EventNameEvents)[0].data.([]EventDTO)
		if len(first) != 2 {
			t.Fatalf("first batch len = %d, want 2 (window flush)", len(first))
		}

		// A distinct event after the flush must arrive alone: the flushed
		// batch is reset, never re-emitted cumulatively.
		sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "second-batch-marker", Timestamp: time.Unix(1_700_000_000, 0)}
		waitForEmits(t, emitter, EventNameEvents, 2)
		second := emitter.byName(EventNameEvents)[1].data.([]EventDTO)
		if len(second) != 1 || second[0].Message != "second-batch-marker" {
			t.Fatalf("second batch = %#v, want only the marker event", second)
		}
		if len(first) != 2 || first[0].Type != "fame" || first[1].Type != "fame" {
			t.Fatalf("first batch after second flush = %#v, want retained 2 fame events (flush must not alias)", first)
		}

		// Idle windows after a flush must not emit empty batches: the
		// flush closure guards len(batch)==0, exercised over many windows.
		time.Sleep(100 * time.Millisecond)
		if got := emitter.count(EventNameEvents); got != 2 {
			t.Fatalf("event batches after idle windows = %d, want exactly 2 (no empty flushes)", got)
		}
	})

	t.Run("size flush before window", func(t *testing.T) {
		var order []string
		sess := newFakeSession(&order)
		svc, emitter, _ := newTestServiceOpts(t, sess, time.Hour, 3)
		if err := svc.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer svc.Stop()
		_ = svc.GetSnapshot() // flip ready: live batches flow

		sess.src.eventsCh <- fameEvent
		sess.src.eventsCh <- fameEvent
		sess.src.eventsCh <- fameEvent
		waitForEmits(t, emitter, EventNameEvents, 1)
		batch := emitter.byName(EventNameEvents)[0].data.([]EventDTO)
		if len(batch) != 3 {
			t.Fatalf("batch len = %d, want 3 (size flush)", len(batch))
		}
	})
}

// TestServiceForwardsStatsAndStatus verifies stats ticks and online changes
// each re-emit a snapshot, while the service never consumes ServerChanged
// (the snapshot Source interface has no such channel to consume).
func TestServiceForwardsStatsAndStatus(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	_ = svc.GetSnapshot() // flip ready so live snapshot emits flow
	baseline := emitter.count(EventNameSnapshot)

	sess.src.statsCh <- &photon.Stats{}
	waitForEmits(t, emitter, EventNameSnapshot, baseline+1)

	sess.src.onlineCh <- true
	waitForEmits(t, emitter, EventNameSnapshot, baseline+2)

	sess.src.setSnap(Snapshot{Player: "Other"})
	sess.src.onlineCh <- false
	waitForEmits(t, emitter, EventNameSnapshot, baseline+3)
	last := emitter.byName(EventNameSnapshot)[baseline+2].data.(Snapshot)
	if last.Player != "Other" {
		t.Errorf("online-tick payload Player = %q, want Other (current source snapshot)", last.Player)
	}
}

// TestServiceStopDrainsLoops verifies Stop stops the session and no further
// events are emitted afterwards even if the source channels receive more.
// TestServiceEventNameWireLiterals pins the literal frontend event names:
// the api.ts client listens on these strings, so a mutated constant
// would silently break delivery while constant-keyed tests stay green.
func TestServiceEventNameWireLiterals(t *testing.T) {
	if EventNameEvents != "albion:events" || EventNameLog != "albion:log" || EventNameSnapshot != "albion:snapshot" {
		t.Errorf("wire event names = %q/%q/%q, want albion:events/albion:log/albion:snapshot", EventNameEvents, EventNameLog, EventNameSnapshot)
	}
}

func TestServiceStopDrainsLoops(t *testing.T) {
	NewService(ServiceOptions{}).Stop() // before Start: must not panic

	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	_ = svc.GetSnapshot() // flip ready: post-Stop ticks would emit if loops leaked past Stop
	svc.Stop()

	if !sess.stopped.Load() {
		t.Fatal("session.Stop was not called by Service.Stop")
	}
	before := len(emitter.byName(EventNameEvents)) + len(emitter.byName(EventNameLog)) + len(emitter.byName(EventNameSnapshot))

	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "late"}
	sess.src.statsCh <- &photon.Stats{}
	sess.src.onlineCh <- true
	time.Sleep(50 * time.Millisecond)

	after := len(emitter.byName(EventNameEvents)) + len(emitter.byName(EventNameLog)) + len(emitter.byName(EventNameSnapshot))
	if after != before {
		t.Errorf("emits after Stop = %d, want unchanged %d", after, before)
	}
}

// TestServiceBuffersPreReadyLogs verifies diagnostics emitted before the
// first GetSnapshot are buffered and ride that snapshot's Logs exactly
// once; diagnostics after ready emit directly as albion:log.
func TestServiceBuffersPreReadyLogs(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	if notify == nil {
		t.Fatal("factory did not receive the notify callback")
	}
	notify("warning", "early warning")
	if got := emitter.count(EventNameLog); got != 0 {
		t.Fatalf("albion:log emits before ready = %d, want 0 (buffered)", got)
	}

	snap := svc.GetSnapshot()
	if len(snap.Logs) != 1 || snap.Logs[0].Level != "warning" || !strings.Contains(snap.Logs[0].Message, "early warning") {
		t.Fatalf("first snapshot Logs = %#v, want the buffered warning", snap.Logs)
	}
	if snap.Logs[0].Timestamp.IsZero() {
		t.Error("buffered log Timestamp is zero, want notify time (frontend clock must not render year 1)")
	}

	snap2 := svc.GetSnapshot()
	if len(snap2.Logs) != 0 {
		t.Errorf("second snapshot Logs = %#v, want flushed (empty)", snap2.Logs)
	}

	notify("info", "later info")
	waitForEmits(t, emitter, EventNameLog, 1)
	logged := emitter.byName(EventNameLog)[0].data.(LogDTO)
	if logged.Level != "info" || logged.Message != "later info" {
		t.Errorf("direct log emit = %#v, want info/later info", logged)
	}
	if logged.Timestamp.IsZero() {
		t.Error("direct log Timestamp is zero, want notify time")
	}
}

// TestNewServiceAppliesDefaults verifies zero/negative options fall back to
// the TUI bridge cadence (50ms / 50), which production relies on.
func TestNewServiceAppliesDefaults(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	factory := func(func(level, message string)) SessionHandle { return sess }
	emitter := &fakeEmitter{}
	for name, tc := range map[string]struct {
		opts        ServiceOptions
		wantWindow  time.Duration
		wantFlushSz int
	}{
		"zero":         {ServiceOptions{NewSession: factory, Emitter: emitter}, 50 * time.Millisecond, 50},
		"negative":     {ServiceOptions{NewSession: factory, Emitter: emitter, BatchWindow: -time.Second, FlushSize: -1}, 50 * time.Millisecond, 50},
		"only window":  {ServiceOptions{NewSession: factory, Emitter: emitter, BatchWindow: 7 * time.Millisecond}, 7 * time.Millisecond, 50},
		"only flushSz": {ServiceOptions{NewSession: factory, Emitter: emitter, FlushSize: 9}, 50 * time.Millisecond, 9},
	} {
		svc := NewService(tc.opts)
		if svc.batchWindow != tc.wantWindow || svc.flushSize != tc.wantFlushSz {
			t.Errorf("%s opts: window/size = %v/%d, want %v/%d", name, svc.batchWindow, svc.flushSize, tc.wantWindow, tc.wantFlushSz)
		}
	}
}

// TestServiceStartFailurePropagatesAndEmitsNoSnapshot verifies a failed
// session Start returns the error, emits no snapshot, tears the loops
// down, and leaves Stop safe to call.
func TestServiceStartFailurePropagatesAndEmitsNoSnapshot(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	sentinel := errors.New("capture unavailable")
	sess.startErr = sentinel
	svc, emitter, getNotify := newTestService(t, sess)

	if err := svc.Start(); !errors.Is(err, sentinel) {
		t.Fatalf("Start error = %v, want the session sentinel", err)
	}
	if got := emitter.count(EventNameSnapshot); got != 0 {
		t.Fatalf("snapshot emits after failed Start = %d, want 0", got)
	}

	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "late"}
	time.Sleep(100 * time.Millisecond)
	if got := emitter.count(EventNameEvents); got != 0 {
		t.Fatalf("event emits after failed Start = %d, want 0 (loops torn down)", got)
	}

	// Startup diagnostics still reach the host's error report: notify after
	// the failed Start is buffered and rides the next GetSnapshot.
	getNotify()("warning", "startup diagnostics")
	if snap := svc.GetSnapshot(); len(snap.Logs) != 1 || !strings.Contains(snap.Logs[0].Message, "startup diagnostics") {
		t.Errorf("post-failure snapshot Logs = %#v, want the buffered diagnostic", snap.Logs)
	}
	// Loops were torn down on the failed Start: ticks must not emit, and
	// the GetSnapshot flush above must not have emitted the late event.
	sess.src.statsCh <- &photon.Stats{}
	sess.src.onlineCh <- true
	time.Sleep(50 * time.Millisecond)
	if got := emitter.count(EventNameSnapshot); got != 0 {
		t.Errorf("snapshot emits after failed-Start ticks = %d, want 0 (loops torn down)", got)
	}
	if got := emitter.count(EventNameEvents); got != 0 {
		t.Errorf("event emits after GetSnapshot flush = %d, want 0 (late event never consumed)", got)
	}

	svc.Stop() // must not panic or hang after a failed Start
}

// TestServiceStartRejectsMissingFactoryOrEmitterAndDoubleStart verifies the
// construction guards and the single-use lifecycle guards.
func TestServiceStartRejectsMissingFactoryOrEmitterAndDoubleStart(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	var factoryCalls atomic.Int32
	factory := func(func(level, message string)) SessionHandle {
		factoryCalls.Add(1)
		return sess
	}

	rejectedNoFactory := NewService(ServiceOptions{Emitter: &fakeEmitter{}})
	if err := rejectedNoFactory.Start(); err == nil {
		t.Error("Start with nil factory = nil error, want error")
	}
	rejectedNoEmitter := NewService(ServiceOptions{NewSession: factory})
	if err := rejectedNoEmitter.Start(); err == nil {
		t.Error("Start with nil emitter = nil error, want error")
	}
	// Stop after a rejected Start (session never assigned) must not panic.
	rejectedNoFactory.Stop()
	rejectedNoEmitter.Stop()
	if got := factoryCalls.Load(); got != 0 {
		t.Fatalf("factory invoked %d times by rejected Starts, want 0", got)
	}

	emitter := &fakeEmitter{}
	svc := NewService(ServiceOptions{NewSession: factory, Emitter: emitter})
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := svc.Start(); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Errorf("second Start = %v, want already-started error", err)
	}
	if got := factoryCalls.Load(); got != 1 {
		t.Fatalf("factory invoked %d times, want exactly 1", got)
	}
	_ = svc.GetSnapshot() // flip ready so live snapshot emits flow
	baseline := emitter.count(EventNameSnapshot)
	sess.src.statsCh <- &photon.Stats{}
	waitForEmits(t, emitter, EventNameSnapshot, baseline+1)
	if got := emitter.count(EventNameSnapshot); got != baseline+1 {
		t.Errorf("snapshot emits = %d, want baseline+1=%d (one stats emit, no duplicate session)", got, baseline+1)
	}

	svc.Stop()
	if err := svc.Start(); err == nil || !strings.Contains(err.Error(), "already stopped") {
		t.Errorf("Start after Stop = %v, want already-stopped error", err)
	}
}

// TestServiceConcurrentStartSerialized verifies lifecycle serialization:
// concurrent Starts create exactly one session, and Stop waits for an
// in-progress Start instead of tearing down a half-started service.
func TestServiceConcurrentStartSerialized(t *testing.T) {
	t.Run("concurrent starts create one session", func(t *testing.T) {
		var order []string
		sess := newFakeSession(&order)
		var factoryCalls atomic.Int32
		svc := NewService(ServiceOptions{
			NewSession: func(func(level, message string)) SessionHandle {
				factoryCalls.Add(1)
				time.Sleep(2 * time.Millisecond) // widen the check-then-act window
				return sess
			},
			Emitter: &fakeEmitter{},
		})
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- svc.Start()
			}()
		}
		wg.Wait()
		close(errs)
		successes := 0
		for err := range errs {
			if err == nil {
				successes++
			}
		}
		if successes != 1 {
			t.Errorf("successful Starts = %d, want exactly 1", successes)
		}
		if got := factoryCalls.Load(); got != 1 {
			t.Errorf("factory invoked %d times, want exactly 1", got)
		}
		svc.Stop()
	})

	t.Run("stop waits for in-progress start", func(t *testing.T) {
		var order []string
		sess := newFakeSession(&order)
		sess.startGate = make(chan struct{})
		svc, emitter, _ := newTestService(t, sess)

		startDone := make(chan error, 1)
		go func() { startDone <- svc.Start() }()
		deadline := time.Now().Add(2 * time.Second)
		for !sess.started.Load() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if !sess.started.Load() {
			t.Fatal("session Start never entered")
		}
		_ = svc.GetSnapshot() // poll during gated Start flips ready; final emit still fires once

		stopDone := make(chan struct{})
		go func() {
			svc.Stop()
			close(stopDone)
		}()
		select {
		case <-stopDone:
			t.Fatal("Stop returned while Start was still in progress")
		case <-time.After(50 * time.Millisecond):
		}

		close(sess.startGate)
		if err := <-startDone; err != nil {
			t.Fatalf("Start: %v", err)
		}
		if got := emitter.count(EventNameSnapshot); got != 1 {
			t.Errorf("snapshot emits after gated Start = %d, want exactly 1 (final emitSnapshot)", got)
		}
		<-stopDone
		if !sess.stopped.Load() {
			t.Error("session.Stop was not called after the serialized Stop")
		}
	})
}

// TestServiceStopFlushesRemainder verifies Stop flushes a below-cap batch
// before returning.
func TestServiceStopFlushesRemainder(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	sess.src.eventsCh = make(chan backend.GameEvent) // unbuffered: sends sync on loop receipt
	svc, emitter, _ := newTestServiceOpts(t, sess, time.Hour, 1000)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = svc.GetSnapshot() // flip ready: live batches flow

	ev := backend.GameEvent{Type: backend.EventType("info"), Message: "pending"}
	sess.src.eventsCh <- ev // blocks until the loop receives
	sess.src.eventsCh <- ev

	svc.Stop()
	batches := emitter.byName(EventNameEvents)
	if len(batches) != 1 {
		t.Fatalf("event batches after Stop = %d, want 1 flushed remainder", len(batches))
	}
	if batch := batches[0].data.([]EventDTO); len(batch) != 2 {
		t.Errorf("flushed batch len = %d, want 2", len(batch))
	}
}

// TestServiceChannelCloseFlushesAndExits verifies a closed events channel
// flushes the pending batch and exits; closed stats/online channels exit
// their loops without spinning.
func TestServiceChannelCloseFlushesAndExits(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	sess.src.eventsCh = make(chan backend.GameEvent) // unbuffered: send syncs on loop receipt (no sleep sync)
	svc, emitter, _ := newTestServiceOpts(t, sess, time.Hour, 1000)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = svc.GetSnapshot() // flip ready: live batches flow

	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "tail"}
	close(sess.src.eventsCh)
	waitForEmits(t, emitter, EventNameEvents, 1)
	if batch := emitter.byName(EventNameEvents)[0].data.([]EventDTO); len(batch) != 1 {
		t.Fatalf("close-flushed batch len = %d, want 1", len(batch))
	}

	snapshotsBefore := emitter.count(EventNameSnapshot)
	close(sess.src.statsCh)
	close(sess.src.onlineCh)
	time.Sleep(50 * time.Millisecond) // a spinning loop would emit here
	if got := emitter.count(EventNameEvents); got != 1 {
		t.Errorf("event batches after channel closes = %d, want exactly 1 (no spin)", got)
	}
	if got := emitter.count(EventNameSnapshot); got != snapshotsBefore {
		t.Errorf("snapshot emits after channel closes = %d, want unchanged %d (no spin)", got, snapshotsBefore)
	}
	svc.Stop() // returns only if every loop exited
}

// TestServiceBuffersPreReadyLogsCap verifies the bounded pre-ready buffer
// keeps the newest 200 diagnostics and surfaces a dropped-count marker.
func TestServiceBuffersPreReadyLogsCap(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	for i := 1; i <= 250; i++ {
		notify("warning", fmt.Sprintf("msg %d", i))
	}
	snap := svc.GetSnapshot()
	if len(snap.Logs) != 200 {
		t.Fatalf("buffered logs = %d, want the 200 cap", len(snap.Logs))
	}
	if snap.Logs[0].Message != "51 diagnostic(s) dropped before startup completed" {
		t.Errorf("first buffered log = %q, want the 51-count dropped marker (50 cap drops + 1 trim-displaced, accumulated, not assigned)", snap.Logs[0].Message)
	}
	if snap.Logs[0].Level != "warning" {
		t.Errorf("dropped marker Level = %q, want warning", snap.Logs[0].Level)
	}
	if !strings.Contains(snap.Logs[1].Message, "msg 52") {
		t.Errorf("second buffered log = %q, want msg 52 (marker reserves the head slot)", snap.Logs[1].Message)
	}
	if !strings.Contains(snap.Logs[len(snap.Logs)-1].Message, "msg 250") {
		t.Errorf("last buffered log = %q, want msg 250", snap.Logs[len(snap.Logs)-1].Message)
	}
}

// TestServiceSetDebugDelegates verifies the debug toggle reaches the
// session after Start and is a no-op before it.
func TestServiceSetDebugDelegates(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, _ := newTestService(t, sess)

	svc.SetDebug(true) // pre-Start: must not panic
	if sess.debug.Load() {
		t.Fatal("pre-Start SetDebug reached the session, want no-op")
	}

	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	svc.SetDebug(true)
	if !sess.debug.Load() {
		t.Error("session debug = false after SetDebug(true), want true")
	}
	svc.SetDebug(false)
	if sess.debug.Load() {
		t.Error("session debug = true after SetDebug(false), want false")
	}
}

// TestServiceGetSnapshotBeforeStartDoesNotFlipReady verifies a pre-Start
// GetSnapshot does not disable pre-ready log buffering.
func TestServiceGetSnapshotBeforeStartDoesNotFlipReady(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)

	_ = svc.GetSnapshot() // pre-Start read

	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	getNotify()("warning", "early warning")
	snap := svc.GetSnapshot()
	if len(snap.Logs) != 1 || !strings.Contains(snap.Logs[0].Message, "early warning") {
		t.Errorf("first post-Start snapshot Logs = %#v, want the buffered warning", snap.Logs)
	}
}

// TestServiceLogFallbackAfterReady verifies post-ready diagnostics go to
// the fallback writer once the host sets one (frontend gone), not to the
// emitter.
func TestServiceLogFallbackAfterReady(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	_ = svc.GetSnapshot() // flip ready
	var buf bytes.Buffer
	svc.SetLogFallback(&buf)
	getNotify()("error", "late failure")

	if buf.String() != "error: late failure\n" {
		t.Errorf("fallback = %q, want exactly the late diagnostic line (no spurious marker)", buf.String())
	}
	if got := emitter.count(EventNameLog); got != 0 {
		t.Errorf("albion:log emits = %d, want 0 with fallback set", got)
	}
}

// TestServiceEmitSnapshotBlocksOnLogMu pins the ready read under logMu:
// while the lock is held (e.g. mid ready-flip flush in GetSnapshot), a
// concurrent emitSnapshot must block instead of racing the flush.
func TestServiceEmitSnapshotBlocksOnLogMu(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()
	_ = svc.GetSnapshot() // ready: emitSnapshot would emit if it ran

	svc.logMu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.emitSnapshot(sess.src)
	}()
	select {
	case <-done:
		t.Fatal("emitSnapshot returned while logMu held, want it blocked on the ready read")
	case <-time.After(50 * time.Millisecond):
	}
	svc.logMu.Unlock()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("emitSnapshot did not return after logMu released")
	}
	if got := emitter.count(EventNameSnapshot); got != 1 {
		t.Errorf("snapshot emits = %d, want 1 after the gate opened", got)
	}
}

// TestServiceEmitsSnapshotPayload verifies no snapshot is emitted before
// ready, and that post-ready emitted payloads (not just counts) track the
// source snapshot on stats ticks.
func TestServiceEmitsSnapshotPayload(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	if got := emitter.count(EventNameSnapshot); got != 0 {
		t.Fatalf("snapshot emits before ready = %d, want 0 (poll is the single recovery point)", got)
	}
	_ = svc.GetSnapshot() // flip ready: live emits start flowing

	sess.src.setSnap(Snapshot{Player: "Other", Totals: StatValuesDTO{Fame: 77}})
	sess.src.statsCh <- &photon.Stats{}
	waitForEmits(t, emitter, EventNameSnapshot, 1)
	second := emitter.byName(EventNameSnapshot)[0].data.(Snapshot)
	if second.Player != "Other" || second.Totals.Fame != 77 {
		t.Errorf("stats-tick emit = %#v, want the updated source snapshot", second)
	}
}

// TestServiceFiltersHiddenDebugEvents verifies that only the three TUI-default-hidden
// debug codes are dropped before conversion, while non-hidden debug codes,
// debug-string payloads, nil-data events, and data events pass through.
func TestServiceFiltersHiddenDebugEvents(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 100)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	hidden := []events.EventCode{
		events.EventHealthUpdate, events.EventHealthUpdates, events.EventRegenerationHealthChanged,
	}
	if got := slices.Sorted(maps.Keys(hiddenDebugCodes)); !slices.Equal(got, slices.Sorted(slices.Values(hidden))) {
		t.Errorf("hidden by default = %v, want %v", got, hidden)
	}
	for _, code := range hidden {
		sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "spam", Timestamp: ts, Data: code}
	}
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "visible-code", Timestamp: ts, Data: events.EventCode(231)}
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "named", Timestamp: ts, Data: "Tester"}
	sess.src.eventsCh <- backend.GameEvent{Type: "fame", Timestamp: ts, Data: &handlers.FameEventData{Gained: 5, Total: 5, AllTime: 5, Daily: 5}}
	sess.src.eventsCh <- backend.GameEvent{Type: "info", Message: "plain", Timestamp: ts}
	_ = svc.GetSnapshot() // flip ready: buffered pass-throughs flush

	deadline := time.Now().Add(2 * time.Second)
	var got []EventDTO
	for time.Now().Before(deadline) {
		got = got[:0]
		for _, e := range emitter.byName(EventNameEvents) {
			got = append(got, e.data.([]EventDTO)...)
		}
		if len(got) >= 4 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(got) != 4 {
		t.Fatalf("forwarded events = %d (%#v), want 4 pass-throughs and 3 hidden drops", len(got), got)
	}
	hiddenSet := map[events.EventCode]bool{}
	for _, code := range hidden {
		hiddenSet[code] = true
	}
	for _, ev := range got {
		if ev.Data != nil && ev.Data.DebugCode != nil && hiddenSet[events.EventCode(*ev.Data.DebugCode)] {
			t.Errorf("hidden debug code %d reached the frontend via %#v", *ev.Data.DebugCode, ev)
		}
		if !ev.Timestamp.Equal(ts) {
			t.Errorf("forwarded event timestamp = %v, want the source timestamp %v", ev.Timestamp, ts)
		}
	}
	byType := map[string]EventDTO{}
	for _, ev := range got {
		byType[ev.Type+"|"+ev.Message] = ev
	}
	if ev, ok := byType["debug|visible-code"]; !ok || ev.Data == nil || ev.Data.DebugCode == nil || *ev.Data.DebugCode != 231 {
		t.Errorf("visible-code pass-through = %#v, want DebugCode 231 preserved", got)
	}
	if ev, ok := byType["debug|named"]; !ok || ev.Data == nil || ev.Data.DebugName != "Tester" {
		t.Errorf("named pass-through = %#v, want DebugName Tester preserved", got)
	}
	fameOK := false
	for _, ev := range got {
		if ev.Type == "fame" && ev.Data != nil && ev.Data.Fame != nil && ev.Data.Fame.Gained == 5 {
			fameOK = true
		}
	}
	if !fameOK {
		t.Errorf("fame pass-through = %#v, want the fame payload preserved", got)
	}

	// Post-ready steady state: hidden codes stay dropped, visible passes.
	baseline := emitter.count(EventNameEvents)
	for _, code := range hidden {
		sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "spam2", Timestamp: ts, Data: code}
	}
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "visible-again", Timestamp: ts, Data: events.EventCode(231)}
	deadline2 := time.Now().Add(2 * time.Second)
	for emitter.count(EventNameEvents) <= baseline && time.Now().Before(deadline2) {
		time.Sleep(5 * time.Millisecond)
	}
	batches := emitter.byName(EventNameEvents)
	last := batches[len(batches)-1].data.([]EventDTO)
	if len(last) != 1 || last[0].Message != "visible-again" {
		t.Errorf("post-ready batch = %#v, want only visible-again (hidden codes dropped steady-state)", last)
	}
}

// TestServiceBuffersPreReadyEvents verifies game events captured before
// the first GetSnapshot are buffered (not emitted to no listener) and
// flush as one batch on that first snapshot; later events batch normally.
func TestServiceBuffersPreReadyEvents(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "early-1", Timestamp: ts}
	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "early-2", Timestamp: ts}

	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		n := len(svc.pendingEvents)
		svc.logMu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pendingEvents = %d, want both early events buffered", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := emitter.count(EventNameEvents); got != 0 {
		t.Fatalf("albion:events emits before ready = %d, want 0 (buffered)", got)
	}

	_ = svc.GetSnapshot()
	batches := emitter.byName(EventNameEvents)
	if len(batches) != 1 {
		t.Fatalf("batches after first GetSnapshot = %d, want the buffered flush", len(batches))
	}
	flushed := batches[0].data.([]EventDTO)
	if len(flushed) != 2 {
		t.Fatalf("flushed batch len = %d, want 2 buffered events", len(flushed))
	}
	if flushed[0].Message != "early-1" || flushed[1].Message != "early-2" {
		t.Fatalf("flushed batch = %#v, want early-1 then early-2", flushed)
	}
	svc.logMu.Lock()
	pendingAfter := len(svc.pendingEvents)
	svc.logMu.Unlock()
	if pendingAfter != 0 {
		t.Errorf("pendingEvents after flush = %d, want 0 (buffer cleared exactly once)", pendingAfter)
	}

	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "after-ready", Timestamp: ts}
	waitForEmits(t, emitter, EventNameEvents, 2)
	live := emitter.byName(EventNameEvents)[1].data.([]EventDTO)
	if len(live) != 1 || live[0].Message != "after-ready" {
		t.Errorf("live batch = %#v, want only after-ready", live)
	}

	// The buffered flush is exactly-once: a later GetSnapshot re-emits nothing.
	_ = svc.GetSnapshot()
	if got := emitter.count(EventNameEvents); got != 2 {
		t.Errorf("event batches after second GetSnapshot = %d, want still 2 (no re-emit)", got)
	}
}

// TestServiceLogFallbackBeforeReady verifies a fallback set before ready
// flushes buffered diagnostics to the writer and captures later ones
// directly instead of buffering them to a frontend that never mounts.
func TestServiceLogFallbackBeforeReady(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	notify("warning", "early buffered")

	var buf bytes.Buffer
	svc.SetLogFallback(&buf)
	if buf.String() != "warning: early buffered\n" {
		t.Fatalf("fallback after set = %q, want exactly the flushed buffered line (no spurious marker)", buf.String())
	}

	notify("error", "late direct")
	if buf.String() != "warning: early buffered\nerror: late direct\n" {
		t.Errorf("fallback after late notify = %q, want exact flushed + direct lines", buf.String())
	}
	if got := emitter.count(EventNameLog); got != 0 {
		t.Errorf("albion:log emits = %d, want 0 with fallback set", got)
	}
	if snap := svc.GetSnapshot(); len(snap.Logs) != 0 {
		t.Errorf("snapshot Logs = %#v, want none left buffered", snap.Logs)
	}
}

// nilSourceSession is a SessionHandle whose Source is nil, exercising the
// factory-result guard in Start.
type nilSourceSession struct{}

func (nilSourceSession) MarketPrices(context.Context, serverdetect.ServerLocation, string) ([]market.Price, error) {
	return nil, nil
}
func (nilSourceSession) MarketCategories() []gamedata.Category         { return nil }
func (nilSourceSession) SearchItems(items.Query, int) []items.ItemInfo { return nil }

func (nilSourceSession) Start() error                                     { return nil }
func (nilSourceSession) Stop()                                            {}
func (nilSourceSession) Source() Source                                   { return nil }
func (nilSourceSession) StartPlaySession() error                          { return nil }
func (nilSourceSession) GameFolder() string                               { return "" }
func (nilSourceSession) Gathering() ([]session.CharacterGathering, error) { return nil, nil }
func (nilSourceSession) Loot() ([]session.CharacterLoot, error)           { return nil, nil }
func (nilSourceSession) Fighters() []handlers.Fighter                     { return nil }
func (nilSourceSession) PartyGear() []handlers.MemberGear                 { return nil }
func (nilSourceSession) PartyUnknown() bool                               { return false }
func (nilSourceSession) DamageSetup() handlers.DamageSetup                { return handlers.DamageSetup{} }
func (nilSourceSession) ResetFighters()                                   {}
func (nilSourceSession) SetDamageResetOnMap(bool)                         {}
func (nilSourceSession) SetAskGoldPrice(bool)                             {}
func (nilSourceSession) RunChests(time.Time) []handlers.RunChest          { return nil }
func (nilSourceSession) SourceName(from string) string                    { return from }
func (nilSourceSession) ItemName(string) string                           { return "" }
func (nilSourceSession) LastPlaySession() (time.Time, bool)               { return time.Time{}, false }
func (nilSourceSession) Characters() ([]session.Character, error) {
	return nil, nil
}

func (nilSourceSession) FactionRank(handlers.Faction, int64) (handlers.Rank, bool) {
	return handlers.Rank{}, false
}
func (nilSourceSession) StandingRank(handlers.PointKind, int64) (handlers.Rank, bool) {
	return handlers.Rank{}, false
}

func (nilSourceSession) FactionDaily() []int64 { return nil }
func (nilSourceSession) Challenge(time.Time) (gamedata.Challenge, bool) {
	return gamedata.Challenge{}, false
}

func (nilSourceSession) ChooseGameFolder(string) error { return nil }
func (nilSourceSession) SetDebug(bool)                 {}

// TestServiceStartRejectsNilSessionAndSource verifies a factory returning
// nil (or a session with a nil Source) fails Start with an error instead of
// panicking in the forwarding goroutines.
func TestServiceStartRejectsNilSessionAndSource(t *testing.T) {
	emitter := &fakeEmitter{}

	nilSvc := NewService(ServiceOptions{
		NewSession: func(func(level, message string)) SessionHandle { return nil },
		Emitter:    emitter,
	})
	if err := nilSvc.Start(); err == nil || !strings.Contains(err.Error(), "nil") {
		t.Errorf("Start with nil session = %v, want a nil-session error", err)
	}
	nilSvc.Stop() // must not panic after the rejected Start

	srcSvc := NewService(ServiceOptions{
		NewSession: func(func(level, message string)) SessionHandle { return nilSourceSession{} },
		Emitter:    emitter,
	})
	if err := srcSvc.Start(); err == nil || !strings.Contains(err.Error(), "source") {
		t.Errorf("Start with nil source = %v, want a source error", err)
	}
	srcSvc.Stop()
}

// TestServiceBuffersPreReadyEventsCap verifies the bounded pre-ready event
// buffer drops the oldest beyond 200 and flushes the newest 200.
func TestServiceBuffersPreReadyEventsCap(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	sess.src.eventsCh = make(chan backend.GameEvent) // unbuffered: sends sync on receipt
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	for i := 1; i <= 250; i++ {
		sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: fmt.Sprintf("evt %d", i), Timestamp: ts}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		n := len(svc.pendingEvents)
		last := ""
		if n > 0 {
			last = svc.pendingEvents[n-1].Message
		}
		svc.logMu.Unlock()
		if n == 200 && last == "evt 250" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pendingEvents = %d (last %q), want the 200 cap ending at evt 250", n, last)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := emitter.count(EventNameEvents); got != 0 {
		t.Fatalf("albion:events emits before ready = %d, want 0 (buffered)", got)
	}

	_ = svc.GetSnapshot()
	batches := emitter.byName(EventNameEvents)
	if len(batches) != 1 {
		t.Fatalf("batches after GetSnapshot = %d, want the single buffered flush", len(batches))
	}
	flushed := batches[0].data.([]EventDTO)
	if len(flushed) != 200 {
		t.Fatalf("flushed batch len = %d, want 200 (marker + newest 199)", len(flushed))
	}
	if flushed[0].Type != "warning" || flushed[0].Message != "51 event(s) dropped before startup completed" || flushed[1].Message != "evt 52" || flushed[199].Message != "evt 250" {
		t.Fatalf("flushed batch first/marker/last = %q/%q/%q len %d, want dropped marker + evt 52..evt 250 newest 199", flushed[0].Message, flushed[1].Message, flushed[199].Message, len(flushed))
	}
}

// TestServiceLogFallbackFlushesDroppedMarker verifies setting the fallback
// writer flushes buffered diagnostics WITH the dropped-count marker and
// resets the count so the next GetSnapshot re-emits no stale marker.
func TestServiceLogFallbackFlushesDroppedMarker(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	for i := 1; i <= 250; i++ {
		notify("warning", fmt.Sprintf("msg %d", i))
	}
	var buf bytes.Buffer
	svc.SetLogFallback(&buf)
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 201 {
		t.Fatalf("fallback lines = %d, want marker + 200 buffered entries", len(lines))
	}
	if !strings.Contains(lines[0], "50 diagnostic(s) dropped") {
		t.Errorf("first fallback line = %q, want the accumulated dropped-count marker", lines[0])
	}
	if !strings.Contains(lines[1], "msg 51") || !strings.Contains(lines[len(lines)-1], "msg 250") {
		t.Errorf("fallback entries = %q..%q, want msg 51..msg 250", lines[1], lines[len(lines)-1])
	}
	if snap := svc.GetSnapshot(); len(snap.Logs) != 0 {
		t.Errorf("snapshot after fallback flush Logs = %#v, want none (dropped count reset)", snap.Logs)
	}
}

// TestServiceLogFallbackNilKeepsBuffering verifies SetLogFallback(nil) is a
// no-panic no-op that neither flushes nor drops buffered diagnostics.
func TestServiceLogFallbackNilKeepsBuffering(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	getNotify()("warning", "early")
	svc.SetLogFallback(nil)
	snap := svc.GetSnapshot()
	if len(snap.Logs) != 1 || !strings.Contains(snap.Logs[0].Message, "early") {
		t.Errorf("snapshot Logs after nil fallback = %#v, want the buffered diagnostic kept", snap.Logs)
	}
}

// TestServiceLogFallbackNilClearsWriter verifies SetLogFallback(nil) clears
// a previously installed writer: later diagnostics resume emitter delivery
// instead of being written to the stale fallback.
func TestServiceLogFallbackNilClearsWriter(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	_ = svc.GetSnapshot() // ready: notify emits to the emitter by default
	var buf bytes.Buffer
	svc.SetLogFallback(&buf)
	getNotify()("warning", "to-buffer")
	svc.SetLogFallback(nil)
	getNotify()("warning", "to-emitter")

	if !strings.Contains(buf.String(), "to-buffer") || strings.Contains(buf.String(), "to-emitter") {
		t.Errorf("fallback = %q, want to-buffer only (nil cleared the writer)", buf.String())
	}
	found := false
	for _, e := range emitter.byName(EventNameLog) {
		if dto, ok := e.data.(LogDTO); ok && dto.Message == "to-emitter" {
			found = true
		}
	}
	if !found {
		t.Errorf("albion:log emits = %#v, want the to-emitter diagnostic after nil fallback", emitter.byName(EventNameLog))
	}
}

// TestServiceReadyFlipOrdersBufferedBeforeLive verifies an event arriving
// while the first GetSnapshot is emitting the buffered batch cannot
// overtake it: the buffered batch is emitted under logMu before the live
// event (which blocks on the same lock) can batch.
func TestServiceReadyFlipOrdersBufferedBeforeLive(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	emitter.onEventsEmit = func() {
		once.Do(func() {
			close(entered)
			<-release
		})
	}
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "early-1", Timestamp: ts}
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		n := len(svc.pendingEvents)
		svc.logMu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pendingEvents = %d, want early-1 buffered", n)
		}
		time.Sleep(5 * time.Millisecond)
	}

	snapCh := make(chan Snapshot, 1)
	go func() { snapCh <- svc.GetSnapshot() }()
	<-entered // buffered emit in progress, logMu held

	sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "early-2", Timestamp: ts}
	time.Sleep(50 * time.Millisecond) // ticker (10ms) would fire a live batch if unlocked
	if got := emitter.count(EventNameEvents); got != 1 {
		t.Fatalf("event batches while buffered emit blocked = %d, want only the buffered one", got)
	}
	close(release)
	<-snapCh

	waitForEmits(t, emitter, EventNameEvents, 2)
	batches := emitter.byName(EventNameEvents)
	first := batches[0].data.([]EventDTO)
	second := batches[1].data.([]EventDTO)
	if len(first) != 1 || first[0].Message != "early-1" {
		t.Fatalf("first batch = %#v, want buffered early-1", first)
	}
	if len(second) != 1 || second[0].Message != "early-2" {
		t.Errorf("second batch = %#v, want live early-2 after the buffered batch", second)
	}
}

// TestServiceConcurrentNotifyBeforeReady drives notify from many
// goroutines before ready: the logMu lock in notify must keep the bounded
// buffer consistent (capped, accumulated marker, unique kept entries).
func TestServiceConcurrentNotifyBeforeReady(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				notify("warning", fmt.Sprintf("g%d-msg%d", g, i))
			}
		}(g)
	}
	wg.Wait()

	snap := svc.GetSnapshot()
	if len(snap.Logs) != 200 {
		t.Fatalf("snapshot Logs = %d, want the 200 cap", len(snap.Logs))
	}
	if snap.Logs[0].Message != "601 diagnostic(s) dropped before startup completed" {
		t.Errorf("first log = %q, want the accumulated 601-count marker (600 cap drops + 1 trim-displaced)", snap.Logs[0].Message)
	}
	seen := map[string]bool{}
	for _, entry := range snap.Logs[1:] {
		if seen[entry.Message] {
			t.Errorf("duplicate buffered log %q under concurrent notify", entry.Message)
		}
		seen[entry.Message] = true
	}
	if len(seen) != 199 {
		t.Errorf("distinct buffered entries = %d, want 199 plus marker", len(seen))
	}
}

// TestServiceFallbackAfterSnapshotFlushNoMarker verifies the dropped
// marker is delivered exactly once: after GetSnapshot flushes it into the
// snapshot, a later SetLogFallback writes no second marker.
func TestServiceFallbackAfterSnapshotFlushNoMarker(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	for i := 1; i <= 250; i++ {
		notify("warning", fmt.Sprintf("msg %d", i))
	}
	snap := svc.GetSnapshot()
	if len(snap.Logs) == 0 || snap.Logs[0].Message != "51 diagnostic(s) dropped before startup completed" {
		t.Fatalf("snapshot first log = %#v, want the dropped-count marker", snap.Logs)
	}
	var buf bytes.Buffer
	svc.SetLogFallback(&buf)
	if buf.Len() != 0 {
		t.Errorf("fallback after snapshot flush = %q, want empty (marker already delivered, no stale re-write)", buf.String())
	}
}

// TestServiceLogFallbackFlushOneDroppedExact pins the exactly-one-dropped
// boundary of the fallback marker guard (>0, not >=0 and not >1).
func TestServiceLogFallbackFlushOneDroppedExact(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	for i := 1; i <= 201; i++ {
		notify("warning", fmt.Sprintf("msg %d", i))
	}
	var buf bytes.Buffer
	svc.SetLogFallback(&buf)
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 201 {
		t.Fatalf("fallback lines = %d, want marker + 200 entries", len(lines))
	}
	if lines[0] != "warning: 1 diagnostic(s) dropped before startup completed" {
		t.Errorf("first fallback line = %q, want the exact one-dropped marker", lines[0])
	}
	if lines[1] != "warning: msg 2" || lines[len(lines)-1] != "warning: msg 201" {
		t.Errorf("fallback entries = %q..%q, want msg 2..msg 201", lines[1], lines[len(lines)-1])
	}
}

// lockedBuffer is a goroutine-safe bytes.Buffer stand-in for concurrent
// fallback writes.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestServiceConcurrentSetLogFallback drives notify concurrently while the
// host sets the fallback writer: every diagnostic must be delivered
// exactly once across the buffered flush and direct writes (race-clean).
// gatedWriter blocks inside its first Write (holding mu) until release
// is closed, holding a fallback flush open mid-write.
type gatedWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *gatedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.once.Do(func() { close(w.entered) })
	<-w.release
	return w.buf.Write(p)
}

func (w *gatedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestServiceConcurrentSetLogFallback(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				notify("warning", fmt.Sprintf("g%d-msg%d", g, i))
			}
		}(g)
	}
	// Set the fallback while notifies are in flight (after overflow is
	// guaranteed so the dropped marker is written exactly once). The
	// gated writer holds the flush open so the remaining notifies
	// execute concurrently with it: dropping logMu from
	// SetLogFallback then races the shared buffer state (-race).
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		dropped := svc.droppedLogs
		svc.logMu.Unlock()
		if dropped > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("droppedLogs never exceeded 0 under concurrent notify")
		}
		time.Sleep(time.Millisecond)
	}
	gw := &gatedWriter{entered: make(chan struct{}), release: make(chan struct{})}
	fallbackDone := make(chan struct{})
	go func() {
		svc.SetLogFallback(gw)
		close(fallbackDone)
	}()
	<-gw.entered // flush in progress, first write held
	time.Sleep(100 * time.Millisecond)
	close(gw.release)
	<-fallbackDone
	wg.Wait()

	out := gw.String()
	var markerN int
	if _, err := fmt.Sscanf(out, "warning: %d diagnostic(s) dropped before startup completed", &markerN); err != nil {
		t.Fatalf("parse dropped marker from fallback output: %v (head: %.120q)", err, out)
	}
	markers := strings.Count(out, "diagnostic(s) dropped before startup completed")
	if markers != 1 {
		t.Errorf("dropped markers in fallback output = %d, want exactly 1 (output head: %.120q)", markers, out)
	}
	seen := map[string]bool{}
	delivered := 0
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.Contains(line, "diagnostic(s) dropped") {
			continue
		}
		if seen[line] {
			t.Errorf("duplicate fallback delivery %q", line)
		}
		seen[line] = true
		delivered++
	}
	if delivered == 0 || delivered > 800 {
		t.Errorf("delivered fallback lines = %d, want 1..800 unique messages", delivered)
	}
	if delivered+markerN != 800 {
		t.Errorf("delivered %d + dropped %d = %d, want exact accounting of all 800 messages", delivered, markerN, delivered+markerN)
	}
}

// closingSession is a SessionHandle whose Stop closes the source
// channels, mirroring the real backend teardown.
type closingSession struct {
	src  *fakeSource
	once sync.Once
}

func (*closingSession) MarketPrices(context.Context, serverdetect.ServerLocation, string) ([]market.Price, error) {
	return nil, nil
}
func (*closingSession) MarketCategories() []gamedata.Category         { return nil }
func (*closingSession) SearchItems(items.Query, int) []items.ItemInfo { return nil }

func (s *closingSession) Start() error { return nil }
func (s *closingSession) Stop() {
	s.once.Do(func() {
		close(s.src.eventsCh)
		close(s.src.statsCh)
		close(s.src.onlineCh)
	})
}
func (s *closingSession) Source() Source          { return s.src }
func (s *closingSession) StartPlaySession() error { return nil }
func (s *closingSession) GameFolder() string      { return "" }
func (s *closingSession) FactionRank(handlers.Faction, int64) (handlers.Rank, bool) {
	return handlers.Rank{}, false
}
func (s *closingSession) StandingRank(handlers.PointKind, int64) (handlers.Rank, bool) {
	return handlers.Rank{}, false
}

func (s *closingSession) FactionDaily() []int64 { return nil }
func (s *closingSession) Challenge(time.Time) (gamedata.Challenge, bool) {
	return gamedata.Challenge{}, false
}
func (*closingSession) Gathering() ([]session.CharacterGathering, error) { return nil, nil }
func (*closingSession) Loot() ([]session.CharacterLoot, error)           { return nil, nil }
func (*closingSession) Fighters() []handlers.Fighter                     { return nil }
func (*closingSession) PartyGear() []handlers.MemberGear                 { return nil }
func (*closingSession) PartyUnknown() bool                               { return false }
func (*closingSession) DamageSetup() handlers.DamageSetup                { return handlers.DamageSetup{} }
func (*closingSession) ResetFighters()                                   {}
func (*closingSession) SetDamageResetOnMap(bool)                         {}
func (*closingSession) SetAskGoldPrice(bool)                             {}
func (*closingSession) RunChests(time.Time) []handlers.RunChest          { return nil }
func (*closingSession) SourceName(from string) string                    { return from }
func (*closingSession) ItemName(string) string                           { return "" }
func (*closingSession) LastPlaySession() (time.Time, bool)               { return time.Time{}, false }
func (s *closingSession) Characters() ([]session.Character, error) {
	return nil, nil
}

func (s *closingSession) ChooseGameFolder(string) error { return nil }
func (s *closingSession) SetDebug(bool)                 {}

// TestServiceStopDrainsQueuedEvents verifies events still queued in the
// backend channel at shutdown are flushed deterministically: repeated
// fresh services where Stop races the loop must always deliver both.
func TestServiceStopDrainsQueuedEvents(t *testing.T) {
	for iter := 0; iter < 20; iter++ {
		var order []string
		base := newFakeSession(&order)
		stub := &closingSession{src: base.src}
		emitter := &fakeEmitter{}
		svc := NewService(ServiceOptions{
			NewSession:  func(func(level, message string)) SessionHandle { return stub },
			Emitter:     emitter,
			BatchWindow: time.Hour,
			FlushSize:   1000,
		})
		if err := svc.Start(); err != nil {
			t.Fatalf("iter %d Start: %v", iter, err)
		}
		_ = svc.GetSnapshot() // flip ready: live batch path
		ts := time.Unix(1_700_000_000, 0)
		base.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "drain-1", Timestamp: ts}
		base.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "drain-2", Timestamp: ts}
		svc.Stop()

		var got []string
		for _, b := range emitter.byName(EventNameEvents) {
			for _, ev := range b.data.([]EventDTO) {
				got = append(got, ev.Message)
			}
		}
		if len(got) != 2 || got[0] != "drain-1" || got[1] != "drain-2" {
			t.Fatalf("iter %d delivered = %v, want [drain-1 drain-2] (queued events drained on stop)", iter, got)
		}
	}
}

// stopEnqueueSession enqueues one final event during Stop (after a
// delay) before closing its channels, modelling a backend that emits
// its last event while tearing down.
type stopEnqueueSession struct {
	src  *fakeSource
	once sync.Once
}

func (*stopEnqueueSession) MarketPrices(context.Context, serverdetect.ServerLocation, string) ([]market.Price, error) {
	return nil, nil
}
func (*stopEnqueueSession) MarketCategories() []gamedata.Category         { return nil }
func (*stopEnqueueSession) SearchItems(items.Query, int) []items.ItemInfo { return nil }

func (s *stopEnqueueSession) Start() error { return nil }
func (s *stopEnqueueSession) Stop() {
	s.once.Do(func() {
		time.Sleep(25 * time.Millisecond) // let a done-first Stop exit the loop before the final event lands
		s.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "final-during-stop", Timestamp: time.Unix(1_700_000_000, 0)}
		close(s.src.eventsCh)
		close(s.src.statsCh)
		close(s.src.onlineCh)
	})
}
func (s *stopEnqueueSession) Source() Source          { return s.src }
func (s *stopEnqueueSession) StartPlaySession() error { return nil }
func (s *stopEnqueueSession) GameFolder() string      { return "" }
func (s *stopEnqueueSession) FactionRank(handlers.Faction, int64) (handlers.Rank, bool) {
	return handlers.Rank{}, false
}
func (s *stopEnqueueSession) StandingRank(handlers.PointKind, int64) (handlers.Rank, bool) {
	return handlers.Rank{}, false
}

func (s *stopEnqueueSession) FactionDaily() []int64 { return nil }
func (s *stopEnqueueSession) Challenge(time.Time) (gamedata.Challenge, bool) {
	return gamedata.Challenge{}, false
}
func (*stopEnqueueSession) Gathering() ([]session.CharacterGathering, error) { return nil, nil }
func (*stopEnqueueSession) Loot() ([]session.CharacterLoot, error)           { return nil, nil }
func (*stopEnqueueSession) Fighters() []handlers.Fighter                     { return nil }
func (*stopEnqueueSession) PartyGear() []handlers.MemberGear                 { return nil }
func (*stopEnqueueSession) PartyUnknown() bool                               { return false }
func (*stopEnqueueSession) DamageSetup() handlers.DamageSetup                { return handlers.DamageSetup{} }
func (*stopEnqueueSession) ResetFighters()                                   {}
func (*stopEnqueueSession) SetDamageResetOnMap(bool)                         {}
func (*stopEnqueueSession) SetAskGoldPrice(bool)                             {}
func (*stopEnqueueSession) RunChests(time.Time) []handlers.RunChest          { return nil }
func (*stopEnqueueSession) SourceName(from string) string                    { return from }
func (*stopEnqueueSession) ItemName(string) string                           { return "" }
func (*stopEnqueueSession) LastPlaySession() (time.Time, bool)               { return time.Time{}, false }
func (s *stopEnqueueSession) Characters() ([]session.Character, error) {
	return nil, nil
}

func (s *stopEnqueueSession) ChooseGameFolder(string) error { return nil }
func (s *stopEnqueueSession) SetDebug(bool)                 {}

// TestServiceStopDeliversEventEnqueuedDuringStop pins Stop ordering
// (session Stop before closeDone): an event enqueued by the session
// during its own Stop must still be delivered. With the order swapped
// the events loop exits via done during the stub's delay and the final
// event is abandoned in the channel buffer.
func TestServiceStopDeliversEventEnqueuedDuringStop(t *testing.T) {
	var order []string
	base := newFakeSession(&order)
	stub := &stopEnqueueSession{src: base.src}
	emitter := &fakeEmitter{}
	svc := NewService(ServiceOptions{
		NewSession:  func(func(level, message string)) SessionHandle { return stub },
		Emitter:     emitter,
		BatchWindow: time.Hour,
		FlushSize:   1000,
	})
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = svc.GetSnapshot() // flip ready: live batch path
	ts := time.Unix(1_700_000_000, 0)
	base.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "drain-1", Timestamp: ts}
	base.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: "drain-2", Timestamp: ts}
	svc.Stop()

	var got []string
	for _, b := range emitter.byName(EventNameEvents) {
		for _, ev := range b.data.([]EventDTO) {
			got = append(got, ev.Message)
		}
	}
	if len(got) != 3 || got[0] != "drain-1" || got[1] != "drain-2" || got[2] != "final-during-stop" {
		t.Fatalf("delivered = %v, want [drain-1 drain-2 final-during-stop] (Stop must run the session before closing done)", got)
	}
}

// TestServiceBuffersPreReadyCapsOneDropped pins the exactly-1-dropped
// boundary of BOTH pre-ready buffers on the GetSnapshot flush path:
// marker guards are >0, not >1.
func TestServiceBuffersPreReadyCapsOneDropped(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, getNotify := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	notify := getNotify()
	for i := 1; i <= 201; i++ {
		notify("warning", fmt.Sprintf("msg %d", i))
	}
	ts := time.Unix(1_700_000_000, 0)
	for i := 1; i <= 201; i++ {
		sess.src.eventsCh <- backend.GameEvent{Type: backend.EventType("info"), Message: fmt.Sprintf("evt %d", i), Timestamp: ts}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		n := len(svc.pendingEvents)
		last := ""
		if n > 0 {
			last = svc.pendingEvents[n-1].Message
		}
		svc.logMu.Unlock()
		if n == 200 && last == "evt 201" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pendingEvents = %d (last %q), want evt 201 processed at the 200 cap", n, last)
		}
		time.Sleep(5 * time.Millisecond)
	}

	snap := svc.GetSnapshot()
	if len(snap.Logs) != 200 || snap.Logs[0].Message != "2 diagnostic(s) dropped before startup completed" || !strings.Contains(snap.Logs[1].Message, "msg 3") {
		t.Fatalf("snapshot Logs = %d entries first %q, want 200 with the exact 2-dropped marker (1 cap drop + 1 trim-displaced) then msg 3", len(snap.Logs), snap.Logs[0].Message)
	}
	if snap.Logs[0].Level != "warning" {
		t.Errorf("log dropped marker Level = %q, want warning", snap.Logs[0].Level)
	}
	if snap.Logs[0].Timestamp.IsZero() {
		t.Error("log dropped marker Timestamp is zero, want flush time")
	}
	batches := emitter.byName(EventNameEvents)
	if len(batches) != 1 {
		t.Fatalf("batches after GetSnapshot = %d, want the single buffered flush", len(batches))
	}
	flushed := batches[0].data.([]EventDTO)
	if len(flushed) != 200 {
		t.Fatalf("flushed batch len = %d, want 200 (marker + newest 199)", len(flushed))
	}
	if flushed[0].Timestamp.IsZero() {
		t.Error("event dropped marker Timestamp is zero, want flush time")
	}
	if flushed[0].Message != "2 event(s) dropped before startup completed" || flushed[1].Message != "evt 3" || flushed[199].Message != "evt 201" {
		t.Fatalf("flushed first/second/last = %q/%q/%q len %d, want 2-dropped marker (1 cap drop + 1 trim-displaced) + evt 3..evt 201", flushed[0].Message, flushed[1].Message, flushed[199].Message, len(flushed))
	}
}

// TestServiceDebugFilterCountingAndToggle verifies debug codes are counted
// before the hidden drop (hidden ones included), toggles change what the
// next events do, and the merged entries ride both GetSnapshot and the
// live emitSnapshot path.
func TestServiceDebugFilterCountingAndToggle(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 100)
	if snap0 := svc.GetSnapshot(); snap0.DebugFilter == nil || len(snap0.DebugFilter) != 0 {
		t.Errorf("pre-start DebugFilter = %#v, want empty non-nil", snap0.DebugFilter)
	}
	svc.SetDebugHidden(231, true) // pre-Start toggle: state exists from NewService
	sess.src.setSnap(Snapshot{
		Player:      "Tester",
		DebugFilter: []DebugCodeDTO{{Code: 999, Name: "Bogus", Count: 5, Hidden: true}},
	})
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "health-spam", Timestamp: ts, Data: events.EventHealthUpdate}
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "party", Timestamp: ts, Data: events.EventCode(231)}
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "named", Timestamp: ts, Data: "Tester"}

	// FIFO proof: eventsLoop processes sequentially and counts before
	// the pre-ready buffer append, so once "named" (sent third) sits in
	// pendingEvents, HealthUpdate and 231 were already counted pre-ready. Only
	// then flip ready and read counts on the very first GetSnapshot.
	deadlineSync := time.Now().Add(2 * time.Second)
	for {
		svc.logMu.Lock()
		buffered := false
		for _, dto := range svc.pendingEvents {
			if dto.Message == "named" {
				buffered = true
			}
		}
		svc.logMu.Unlock()
		if buffered {
			break
		}
		if time.Now().After(deadlineSync) {
			t.Fatal("named event was never buffered pre-ready; FIFO counting cannot be proven")
		}
		time.Sleep(5 * time.Millisecond)
	}
	entries := svc.GetSnapshot().DebugFilter
	if len(entries) != 2 {
		t.Fatalf("DebugFilter entries = %#v, want HealthUpdate + 231 counted pre-ready (string debug uncounted)", entries)
	}
	if entries[0].Code != int(events.EventHealthUpdate) || entries[0].Count != 1 || !entries[0].Hidden || entries[0].Name != events.EventCodeNames[events.EventHealthUpdate] {
		t.Errorf("entries[0] = %#v, want HealthUpdate counted+hidden with its catalog name", entries[0])
	}
	if entries[1].Code != 231 || entries[1].Count != 1 || !entries[1].Hidden {
		t.Errorf("entries[1] = %#v, want 231 counted+hidden by the pre-Start toggle", entries[1])
	}
	var msgs []string
	deadline1 := time.Now().Add(2 * time.Second)
	for {
		msgs = msgs[:0]
		for _, e := range emitter.byName(EventNameEvents) {
			for _, ev := range e.data.([]EventDTO) {
				msgs = append(msgs, ev.Message)
			}
		}
		if len(msgs) > 0 {
			break
		}
		if time.Now().After(deadline1) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(msgs) != 1 || msgs[0] != "named" {
		t.Fatalf("forwarded messages = %v, want only the string debug line (both codes dropped)", msgs)
	}

	svc.SetDebugHidden(int(events.EventHealthUpdate), false)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "health-visible", Timestamp: ts, Data: events.EventHealthUpdate}
	deadline := time.Now().Add(2 * time.Second)
	for {
		found := false
		for _, e := range emitter.byName(EventNameEvents) {
			for _, ev := range e.data.([]EventDTO) {
				if ev.Message == "health-visible" {
					found = true
				}
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("unhidden HealthUpdate event never reached the frontend")
		}
		time.Sleep(5 * time.Millisecond)
	}
	entries = svc.GetSnapshot().DebugFilter
	if len(entries) != 2 || entries[0].Count != 2 || entries[0].Hidden || entries[1].Count != 1 || !entries[1].Hidden {
		t.Fatalf("entries after unhide = %#v, want HealthUpdate count=2 visible, 231 count=1 hidden", entries)
	}

	// Live emit path carries the same merged entries.
	svc.emitSnapshot(sess.src)
	emits := emitter.byName(EventNameSnapshot)
	lastSnap, ok := emits[len(emits)-1].data.(Snapshot)
	if !ok {
		t.Fatalf("snapshot emit payload = %T, want Snapshot", emits[len(emits)-1].data)
	}
	if len(lastSnap.DebugFilter) != 2 || lastSnap.DebugFilter[0].Hidden {
		t.Errorf("live emit DebugFilter = %#v, want merged entries with HealthUpdate visible", lastSnap.DebugFilter)
	}
}

// TestServiceDebugFilterConcurrentToggleAndCount races toggles against
// counting; run under -race it pins the mutex discipline, and the final
// count must equal every sent event regardless of intermediate toggles.
func TestServiceDebugFilterConcurrentToggleAndCount(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 100)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				svc.SetDebugHidden(int(events.EventHealthUpdate), i%2 == 0)
			}
		}()
	}
	// Poll merges concurrently with toggles and counting so a missing
	// debugMu in mergeDebugFilter races under -race instead of only
	// running after every write has happened-before the first merge.
	stopPoll := make(chan struct{})
	var pollWg sync.WaitGroup
	pollWg.Add(1)
	go func() {
		defer pollWg.Done()
		for {
			select {
			case <-stopPoll:
				return
			default:
				_ = svc.GetSnapshot()
			}
		}
	}()
	defer func() {
		close(stopPoll)
		pollWg.Wait()
	}()

	ts := time.Unix(1_700_000_000, 0)
	for i := 0; i < 200; i++ {
		sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "flood", Timestamp: ts, Data: events.EventHealthUpdate}
	}
	wg.Wait()

	deadline := time.Now().Add(2 * time.Second)
	for {
		entries := svc.GetSnapshot().DebugFilter
		if len(entries) == 1 && entries[0].Code == int(events.EventHealthUpdate) && entries[0].Count == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("DebugFilter entries = %#v, want HealthUpdate counted 200 times regardless of toggles", entries)
		}
		time.Sleep(5 * time.Millisecond)
	}
	svc.SetDebugHidden(int(events.EventHealthUpdate), true)
	entries := svc.GetSnapshot().DebugFilter
	if len(entries) != 1 || !entries[0].Hidden {
		t.Errorf("final entries = %#v, want HealthUpdate hidden after the last toggle", entries)
	}
}

// TestServiceDebugFilterUnknownCodeName pins the "?" fallback for codes
// absent from the catalog.
func TestServiceDebugFilterUnknownCodeName(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 100)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "mystery", Timestamp: ts, Data: events.EventCode(32000)}
	deadline := time.Now().Add(2 * time.Second)
	for {
		entries := svc.GetSnapshot().DebugFilter
		if len(entries) == 1 {
			if entries[0].Code != 32000 || entries[0].Name != "?" || entries[0].Count != 1 || entries[0].Hidden {
				t.Errorf("unknown-code entry = %#v, want code 32000 name ? count 1 visible", entries[0])
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("DebugFilter entries = %#v, want the unknown code counted", entries)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestServiceSetDebugHiddenRejectsAliasedCode pins the int16 range
// guard: 65542 aliases EventHealthUpdate (6) via truncation and must not toggle it.
func TestServiceSetDebugHiddenRejectsAliasedCode(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 100)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()
	_ = svc.GetSnapshot() // flip ready

	svc.SetDebugHidden(int(events.EventHealthUpdate), false) // valid unhide first
	svc.SetDebugHidden(65542, true)                          // int16 truncation would alias EventHealthUpdate=6 back to hidden
	ts := time.Unix(1_700_000_000, 0)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "health-after-alias", Timestamp: ts, Data: events.EventHealthUpdate}
	deadline := time.Now().Add(2 * time.Second)
	found := false
	for time.Now().Before(deadline) && !found {
		for _, e := range emitter.byName(EventNameEvents) {
			for _, ev := range e.data.([]EventDTO) {
				if ev.Message == "health-after-alias" {
					found = true
				}
			}
		}
		if !found {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !found {
		t.Fatal("aliased SetDebugHidden(65542) hid EventHealthUpdate; out-of-range codes must be ignored")
	}
	entries := svc.GetSnapshot().DebugFilter
	if len(entries) != 1 || entries[0].Hidden {
		t.Errorf("entries = %#v, want HealthUpdate counted and still visible", entries)
	}

	svc.SetDebugHidden(-65530, true) // int16 truncation would also alias EventHealthUpdate=6
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "health-after-neg-alias", Timestamp: ts, Data: events.EventHealthUpdate}
	foundNeg := false
	deadline2 := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline2) && !foundNeg {
		for _, e := range emitter.byName(EventNameEvents) {
			for _, ev := range e.data.([]EventDTO) {
				if ev.Message == "health-after-neg-alias" {
					foundNeg = true
				}
			}
		}
		if !foundNeg {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !foundNeg {
		t.Fatal("aliased SetDebugHidden(-65530) hid EventHealthUpdate; negative out-of-range codes must be ignored")
	}

	// Valid wide codes stay toggleable: 7 (default-hidden) unhide delivers,
	// and the int16 max 32767 hides and counts.
	svc.SetDebugHidden(int(events.EventHealthUpdates), false)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "health-updates-visible", Timestamp: ts, Data: events.EventHealthUpdates}
	svc.SetDebugHidden(32767, true)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "max-code", Timestamp: ts, Data: events.EventCode(32767)}
	foundUpdates := false
	deadline3 := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline3) && !foundUpdates {
		for _, e := range emitter.byName(EventNameEvents) {
			for _, ev := range e.data.([]EventDTO) {
				if ev.Message == "health-updates-visible" {
					foundUpdates = true
				}
			}
		}
		if !foundUpdates {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !foundUpdates {
		t.Fatal("valid SetDebugHidden(7, false) did not unhide HealthUpdates")
	}
	time.Sleep(100 * time.Millisecond) // let any (incorrect) delivery land
	for _, e := range emitter.byName(EventNameEvents) {
		for _, ev := range e.data.([]EventDTO) {
			if ev.Message == "max-code" {
				t.Fatal("SetDebugHidden(32767, true) did not hide the max int16 code")
			}
		}
	}
	finalEntries := svc.GetSnapshot().DebugFilter
	var maxEntry *DebugCodeDTO
	for i := range finalEntries {
		if finalEntries[i].Code == 32767 {
			maxEntry = &finalEntries[i]
		}
	}
	if maxEntry == nil || !maxEntry.Hidden || maxEntry.Count != 1 {
		t.Errorf("max-code entry = %#v, want counted+hidden", finalEntries)
	}

	// Valid negative int16 codes stay toggleable (guard is range-based, not sign-based).
	svc.SetDebugHidden(-32768, true)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "neg-code", Timestamp: ts, Data: events.EventCode(-32768)}
	deadline4 := time.Now().Add(2 * time.Second)
	for {
		foundNegCode := false
		for _, e := range svc.GetSnapshot().DebugFilter {
			if e.Code == -32768 && e.Hidden && e.Count == 1 {
				foundNegCode = true
			}
		}
		if foundNegCode {
			break
		}
		if time.Now().After(deadline4) {
			t.Fatal("SetDebugHidden(-32768, true) was ignored; valid negative codes must toggle")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	for _, e := range emitter.byName(EventNameEvents) {
		for _, ev := range e.data.([]EventDTO) {
			if ev.Message == "neg-code" {
				t.Fatal("hidden -32768 event reached the frontend")
			}
		}
	}

	// Just-outside aliases: 32768 aliases -32768 and -32769 aliases 32767
	// through int16 truncation. Both extremes are first made visible, so
	// delivery proves the alias attempt was ignored.
	waitDelivered := func(message string) bool {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			for _, e := range emitter.byName(EventNameEvents) {
				for _, ev := range e.data.([]EventDTO) {
					if ev.Message == message {
						return true
					}
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}
	svc.SetDebugHidden(-32768, false)
	svc.SetDebugHidden(32768, true)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "alias-32768", Timestamp: ts, Data: events.EventCode(-32768)}
	if !waitDelivered("alias-32768") {
		t.Fatal("SetDebugHidden(32768, true) aliased -32768; just-outside codes must be ignored")
	}
	svc.SetDebugHidden(32767, false)
	svc.SetDebugHidden(-32769, true)
	sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "alias-neg-32769", Timestamp: ts, Data: events.EventCode(32767)}
	if !waitDelivered("alias-neg-32769") {
		t.Fatal("SetDebugHidden(-32769, true) aliased 32767; just-outside codes must be ignored")
	}
}

// TestServiceDebugFilterEntriesSortedAscending sends codes in scrambled
// order and pins the merged entries to ascending code order (map
// iteration is randomized, so an unsorted merge fails deterministically
// enough over seven codes).
func TestServiceDebugFilterEntriesSortedAscending(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, _, _ := newTestServiceOpts(t, sess, 10*time.Millisecond, 100)
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svc.Stop()

	ts := time.Unix(1_700_000_000, 0)
	for _, code := range []events.EventCode{
		events.EventCode(231), events.EventCode(32000), events.EventHealthUpdate,
		events.EventLeave, events.EventCode(-32768), events.EventTimeSync,
		events.EventHealthUpdates,
	} {
		sess.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "scramble", Timestamp: ts, Data: code}
	}
	want := []int{-32768, 1, 6, 7, 159, 231, 32000}
	deadline := time.Now().Add(2 * time.Second)
	for {
		entries := svc.GetSnapshot().DebugFilter
		if len(entries) == len(want) {
			got := make([]int, len(entries))
			for i, e := range entries {
				got[i] = e.Code
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("entry codes = %v, want ascending %v", got, want)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("DebugFilter entries = %#v, want %d counted codes", entries, len(want))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestServiceDebugFilterStateIsPerService pins that hidden state is
// copied per Service instance: toggling one service must not leak
// into a fresh service's defaults.
func TestServiceDebugFilterStateIsPerService(t *testing.T) {
	var orderA, orderB []string
	sessA := newFakeSession(&orderA)
	svcA := NewService(ServiceOptions{
		NewSession: func(func(string, string)) SessionHandle { return sessA },
		Emitter:    &fakeEmitter{},
	})
	svcA.SetDebugHidden(int(events.EventHealthUpdate), false)

	sessB := newFakeSession(&orderB)
	svcB, _, _ := newTestServiceOpts(t, sessB, 10*time.Millisecond, 100)
	if err := svcB.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer svcB.Stop()

	ts := time.Unix(1_700_000_000, 0)
	sessB.src.eventsCh <- backend.GameEvent{Type: "debug", Message: "health-b", Timestamp: ts, Data: events.EventHealthUpdate}
	deadline := time.Now().Add(2 * time.Second)
	for {
		entries := svcB.GetSnapshot().DebugFilter
		if len(entries) == 1 && entries[0].Code == int(events.EventHealthUpdate) {
			if !entries[0].Hidden {
				t.Fatalf("fresh Service HealthUpdate hidden = false; svcA toggle leaked across instances (%#v)", entries)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("entries = %#v, want HealthUpdate counted with default-hidden preserved", entries)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestServiceStartPlaySession(t *testing.T) {
	var order []string
	sess := newFakeSession(&order)
	svc, emitter, _ := newTestService(t, sess)
	if err := svc.StartPlaySession(); err == nil {
		t.Error("StartPlaySession before Start = nil, want an error")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if snap := svc.GetSnapshot(); snap.PlaySessions == nil {
		t.Error("GetSnapshot().PlaySessions = nil, want an empty slice")
	}
	if err := svc.StartPlaySession(); err != nil {
		t.Fatal(err)
	}
	emits := emitter.byName(EventNameSnapshot)
	if len(emits) != 1 {
		t.Fatalf("snapshots after the start = %d, want 1", len(emits))
	}
	// Both the pushed and the polled snapshot carry the new session and the version.
	for _, snap := range []Snapshot{emits[0].data.(Snapshot), svc.GetSnapshot()} {
		if len(snap.PlaySessions) != 1 || snap.PlaySessions[0].Server != "Asia" {
			t.Errorf("PlaySessions = %+v, want the new session", snap.PlaySessions)
		}
		if snap.Version != "dev" {
			t.Errorf("Version = %q, want dev", snap.Version)
		}
	}
	sess.playErr = errors.New("boom")
	if err := svc.StartPlaySession(); !errors.Is(err, sess.playErr) {
		t.Errorf("StartPlaySession = %v, want the session error", err)
	}
	if got := emitter.count(EventNameSnapshot); got != 1 {
		t.Errorf("snapshots after a failed start = %d, want still 1", got)
	}
}

// The frontend can ask for a session while the service is still starting.
func TestServiceStartPlaySessionDuringStart(t *testing.T) {
	for range 50 {
		var order []string
		svc, _, _ := newTestService(t, newFakeSession(&order))
		svc.logMu.Lock()
		svc.ready = true // so a start emits a snapshot, which reads the source
		svc.logMu.Unlock()
		running := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			for i := 0; ; i++ {
				if i == 1 {
					close(running)
				}
				if svc.StartPlaySession() == nil && i > 0 {
					return
				}
			}
		}()
		<-running
		if err := svc.Start(); err != nil {
			t.Fatal(err)
		}
		<-done
		svc.Stop()
	}
}

func TestChooseGameFolder(t *testing.T) {
	failed := errors.New("no game there")
	for _, tc := range []struct {
		name               string
		picked             string
		pickErr, folderErr error
		wantFolder         string
		wantErr            error
	}{
		{name: "used", picked: "/games/albion", wantFolder: "/games/albion"},
		{name: "given up"},
		{name: "dialog failed", pickErr: failed, wantErr: failed},
		{name: "not the game", picked: "/tmp", folderErr: failed, wantFolder: "/tmp", wantErr: failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var order []string
			sess := newFakeSession(&order)
			sess.folderErr = tc.folderErr
			asked := 0
			emitter := &fakeEmitter{}
			svc := NewService(ServiceOptions{
				NewSession: func(func(string, string)) SessionHandle { return sess },
				Emitter:    emitter,
				PickFolder: func() (string, error) { asked++; return tc.picked, tc.pickErr },
			})
			if err := svc.ChooseGameFolder(); err == nil || asked != 0 {
				t.Errorf("before Start: error = %v, asked %d times", err, asked)
			}
			if err := svc.Start(); err != nil {
				t.Fatal(err)
			}
			defer svc.Stop()
			svc.GetSnapshot()
			before := emitter.count(EventNameSnapshot)

			if err := svc.ChooseGameFolder(); !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v", err, tc.wantErr)
			}
			if sess.folder != tc.wantFolder {
				t.Errorf("folder = %q, want %q", sess.folder, tc.wantFolder)
			}
			sent := emitter.byName(EventNameSnapshot)[before:]
			if (len(sent) > 0) != (tc.wantFolder != "") {
				t.Fatalf("%d snapshots sent", len(sent))
			}
			if len(sent) > 0 && sent[len(sent)-1].data.(Snapshot).GameData.Folder != tc.wantFolder {
				t.Errorf("sent %+v", sent[len(sent)-1].data)
			}
		})
	}
}

func TestChooseGameFolderWithoutADialog(t *testing.T) {
	var order []string
	svc, _, _ := newTestService(t, newFakeSession(&order))
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if err := svc.ChooseGameFolder(); err == nil {
		t.Error("no error")
	}
}

func TestServiceGameFolder(t *testing.T) {
	order := []string{}
	sess := newFakeSession(&order)
	svc, _, notify := newTestService(t, sess)
	if got := svc.GameFolder(); got != "" {
		t.Errorf("before the start = %q", got)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	sess.folder = "/game"
	notify()("warning", "kept")
	if got := svc.GameFolder(); got != "/game" {
		t.Errorf("folder = %q", got)
	}
	if logs := svc.GetSnapshot().Logs; len(logs) != 1 || logs[0].Message != "kept" {
		t.Errorf("the page lost the diagnostics: %+v", logs)
	}
}

// The icons ask for the folder at any moment. The race detector does the checking.
func TestServiceGameFolderDuringStartAndStop(t *testing.T) {
	for range 50 {
		var order []string
		sess := newFakeSession(&order)
		sess.folder = "/game"
		svc, _, _ := newTestService(t, sess)
		running, stopped := make(chan struct{}), make(chan struct{})
		var group sync.WaitGroup
		group.Go(func() {
			for i := 0; ; i++ {
				if i == 1 {
					close(running)
				}
				if got := svc.GameFolder(); got != "" && got != "/game" {
					t.Errorf("folder = %q", got)
				}
				select {
				case <-stopped:
					if i > 0 {
						return
					}
				default:
				}
			}
		})
		<-running
		err := svc.Start()
		svc.Stop()
		close(stopped)
		group.Wait()
		if err != nil {
			t.Fatal(err)
		}
	}
}
