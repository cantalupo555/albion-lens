package session

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// TestClusterSaveCoordinatorDrainWaitsAndBlocksNewSaves verifies the shutdown
// contract: Drain waits for an in-flight save and any Trigger after the drain
// begins is ignored. A regression here would panic on WaitGroup reuse or let a
// save race the final save/backend shutdown.
func TestClusterSaveCoordinatorDrainWaitsAndBlocksNewSaves(t *testing.T) {
	var started atomic.Int32
	var completed atomic.Int32
	release := make(chan struct{})

	coord := newClusterSaveCoordinator(time.Hour, func() error {
		started.Add(1)
		<-release
		completed.Add(1)
		return nil
	}, nil)

	coord.Trigger()

	// Wait until the save goroutine is actually inside save().
	deadline := time.Now().Add(time.Second)
	for started.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := started.Load(); got != 1 {
		t.Fatalf("started saves = %d, want 1", got)
	}

	drained := make(chan struct{})
	drainAttempted := make(chan struct{})
	go func() {
		close(drainAttempted)
		coord.Drain()
		close(drained)
	}()
	<-drainAttempted

	// Drain must block while the in-flight save is still running.
	select {
	case <-drained:
		t.Fatal("Drain returned before the in-flight save completed")
	case <-time.After(20 * time.Millisecond):
	}

	// A trigger after Drain started must be ignored. Advance the limiter
	// clock past the window first so the rate limiter alone would allow
	// the save: only the shutdown gate can stop it now.
	coord.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	coord.Trigger()
	time.Sleep(20 * time.Millisecond)
	if got := started.Load(); got != 1 {
		t.Fatalf("post-drain Trigger started a save before the in-flight save finished (started=%d, want 1)", got)
	}

	close(release)

	select {
	case <-drained:
	case <-time.After(time.Second):
		t.Fatal("Drain did not return after the in-flight save completed")
	}

	if got := completed.Load(); got != 1 {
		t.Errorf("completed saves = %d, want 1", got)
	}
	if got := started.Load(); got != 1 {
		t.Errorf("post-drain Trigger started a save (started=%d, want 1)", got)
	}

	// A trigger after Drain returned must also be ignored (the limiter
	// clock is still past the window, so only the gate can stop it).
	coord.Trigger()
	time.Sleep(20 * time.Millisecond)
	if got := started.Load(); got != 1 {
		t.Errorf("Trigger after Drain started a save (started=%d, want 1)", got)
	}
}

// TestClusterSaveCoordinatorNotifiesSaveError verifies a failed cluster save
// reaches the frontend callback with the distinct cluster-change message.
func TestClusterSaveCoordinatorNotifiesSaveError(t *testing.T) {
	notes := make(chan string, 1)
	coord := newClusterSaveCoordinator(time.Hour, func() error {
		return errors.New("boom")
	}, func(level, format string, args ...any) {
		notes <- level + ": " + fmt.Sprintf(format, args...)
	})

	coord.Trigger()
	select {
	case note := <-notes:
		if !strings.HasPrefix(note, "warning: ") || !strings.Contains(note, "cluster-change save failed") || !strings.Contains(note, "boom") {
			t.Errorf("note = %q, want warning-level cluster-change failure including the save error", note)
		}
	case <-time.After(time.Second):
		t.Fatal("cluster-save failure was not reported")
	}
	coord.Drain()

	// A successful save must not notify.
	okNotes := make(chan string, 1)
	okCoord := newClusterSaveCoordinator(time.Hour, func() error { return nil }, func(level, format string, args ...any) {
		okNotes <- level + ": " + fmt.Sprintf(format, args...)
	})
	okCoord.Trigger()
	okCoord.Drain()
	select {
	case note := <-okNotes:
		t.Errorf("successful save notified %q, want silence", note)
	default:
	}
}

// TestShutdownSequenceNoPanicOrDeadlock exercises the exact shutdown order
// Manager.Stop uses with concurrent cluster-save triggers and an active region
// watcher. A regression in the gate/WaitGroup pairing would panic here; a
// watcher closed out of order would deadlock. Saves are signalled on entry
// and blocked until released, so the assertions can prove Drain waits for
// in-flight saves and no save starts after the drain.
func TestShutdownSequenceNoPanicOrDeadlock(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	h := handlers.NewAlbionHandler()
	h.SetLocalPlayer("Test")
	paths := newPersistPaths("", nil)

	releaseSave := make(chan struct{})
	var started atomic.Int32
	var completed atomic.Int32
	coord := newClusterSaveCoordinator(time.Millisecond, func() error {
		started.Add(1)
		<-releaseSave
		err := paths.Save(h)
		completed.Add(1)
		return err
	}, nil)

	// Simulate the capture path firing cluster-change callbacks.
	stop := make(chan struct{})
	var triggerWg sync.WaitGroup
	triggerWg.Add(1)
	go func() {
		defer triggerWg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				coord.Trigger()
				time.Sleep(time.Millisecond)
			}
		}
	}()

	// Region watcher, mirroring Manager.Start's goroutine.
	changes := make(chan serverdetect.ChangeEvent, 4)
	var watchWg sync.WaitGroup
	watchWg.Add(1)
	go func() {
		defer watchWg.Done()
		watchServerChanges(changes, h, paths, nil)
	}()

	// Require at least one signalled in-flight save and one processed
	// region event before shutdown begins (no fixed sleeps).
	changes <- serverdetect.ChangeEvent{Current: serverdetect.MatchByIPString("5.188.125.1")}
	deadline := time.Now().Add(2 * time.Second)
	for (started.Load() == 0 || paths.Region() != "UserData-AMERICA") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if started.Load() == 0 {
		t.Fatal("no cluster save started before shutdown")
	}
	if got := paths.Region(); got != "UserData-AMERICA" {
		t.Fatalf("region event not processed before shutdown (region=%q)", got)
	}

	waitDone := func(name string, wg *sync.WaitGroup) {
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not finish (possible deadlock)", name)
		}
	}

	// Shutdown sequence from Manager.Stop: Drain first, with saves blocked.
	drained := make(chan struct{})
	drainAttempted := make(chan struct{})
	go func() {
		close(drainAttempted)
		coord.Drain()
		close(drained)
	}()
	<-drainAttempted
	select {
	case <-drained:
		t.Fatal("Drain returned while saves were still in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseSave)
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("Drain did not return after saves completed")
	}
	if gotStarted, gotCompleted := started.Load(), completed.Load(); gotStarted != gotCompleted {
		t.Errorf("completed saves = %d, want all %d started saves completed at Drain return", gotCompleted, gotStarted)
	}
	close(stop)
	waitDone("trigger goroutine", &triggerWg)

	// No save may start after the drain.
	before := started.Load()
	coord.Trigger()
	time.Sleep(20 * time.Millisecond)
	if got := started.Load(); got != before {
		t.Errorf("save started after Drain (started %d -> %d)", before, got)
	}

	close(changes) // simulates svc.Stop() closing ServerChanged
	waitDone("region watcher", &watchWg)

	// The final save after the drain must still succeed.
	if err := paths.Save(h); err != nil {
		t.Fatalf("final save after drain: %v", err)
	}
}

// TestClusterSaveCoordinatorRateLimits verifies the window: two triggers at
// the same instant run one save, and a trigger after the window runs another.
func TestClusterSaveCoordinatorRateLimits(t *testing.T) {
	var saves atomic.Int32
	coord := newClusterSaveCoordinator(time.Hour, func() error {
		saves.Add(1)
		return nil
	}, nil)

	now := time.Unix(1_000_000, 0)
	coord.now = func() time.Time { return now }

	coord.Trigger()
	coord.Trigger()

	deadline := time.Now().Add(time.Second)
	for saves.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := saves.Load(); got != 1 {
		t.Fatalf("saves in first window = %d, want 1", got)
	}

	// Half-way through the window the limiter still denies.
	now = now.Add(30 * time.Minute)
	coord.Trigger()
	time.Sleep(20 * time.Millisecond)
	if got := saves.Load(); got != 1 {
		t.Fatalf("saves at half window = %d, want 1 (still limited)", got)
	}

	// Exactly at the window boundary the next trigger is allowed.
	now = now.Add(30 * time.Minute)
	coord.Trigger()

	deadline = time.Now().Add(time.Second)
	for saves.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := saves.Load(); got != 2 {
		t.Errorf("saves after window = %d, want 2", got)
	}

	coord.Drain()
}
