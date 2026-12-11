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
	go func() {
		coord.Drain()
		close(drained)
	}()

	// Drain must block while the in-flight save is still running.
	select {
	case <-drained:
		t.Fatal("Drain returned before the in-flight save completed")
	case <-time.After(20 * time.Millisecond):
	}

	// A trigger after Drain started must be ignored.
	coord.Trigger()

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

	// A trigger after Drain returned must also be ignored.
	coord.Trigger()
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
		if !strings.Contains(note, "cluster-change save failed") {
			t.Errorf("note = %q, want cluster-change save failure", note)
		}
	case <-time.After(time.Second):
		t.Fatal("cluster-save failure was not reported")
	}
	coord.Drain()
}

// TestShutdownSequenceNoPanicOrDeadlock exercises the exact shutdown order
// Manager.Stop uses with concurrent cluster-save triggers and an active region
// watcher. A regression in the gate/WaitGroup pairing would panic here; a
// watcher closed out of order would deadlock.
func TestShutdownSequenceNoPanicOrDeadlock(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	h := handlers.NewAlbionHandler()
	h.SetLocalPlayer("Test")
	paths := newPersistPaths("", nil)

	coord := newClusterSaveCoordinator(time.Millisecond, func() error {
		return paths.Save(h)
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

	time.Sleep(20 * time.Millisecond)

	// Shutdown sequence from Manager.Stop.
	coord.Drain()
	close(stop)
	triggerWg.Wait()
	close(changes) // simulates svc.Stop() closing ServerChanged
	watchWg.Wait()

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

	now = now.Add(2 * time.Hour)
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
