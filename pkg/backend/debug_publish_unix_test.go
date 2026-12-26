//go:build unix

package backend

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gametest"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// runDebugPublishScenario blocks Start inside the game data load on a
// FIFO, calls SetDebug(during) while the handler is still unpublished, then
// releases the load. It reports whether the published handler ended up in
// debug mode (observed via its Join debug event).
func runDebugPublishScenario(t *testing.T, initial, during bool) bool {
	t.Helper()

	gametest.Isolate(t)
	dir := t.TempDir()
	gametest.Write(t, dir, nil)
	fifo := filepath.Join(dir, "mobs.bin")
	content, err := os.ReadFile(fifo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fifo); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skipf("Mkfifo unavailable: %v", err)
	}

	s := New(WithGameFolder(dir), WithDebug(initial))
	s.captureStarter = func() error { return nil }

	opened := make(chan struct{})
	release := make(chan struct{})
	go func() {
		f, err := os.OpenFile(fifo, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		defer f.Close()
		close(opened)
		<-release
		_, _ = f.Write(content)
	}()

	startDone := make(chan error, 1)
	go func() {
		startDone <- s.Start()
	}()

	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("Start never opened the game data FIFO")
	}
	s.SetDebug(during)
	close(release)

	if err := <-startDone; err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Stop()

	if got := s.IsDebug(); got != during {
		t.Fatalf("IsDebug() = %v, want %v after SetDebug during Start", got, during)
	}

	h := s.Handler()
	if h == nil {
		t.Fatal("Handler() = nil after Start")
	}
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Tester"})

	select {
	case ev := <-s.Events:
		return string(ev.Type) == "debug" && strings.Contains(ev.Message, "local player detected")
	default:
		return false
	}
}

// TestServiceSetDebugDuringStartAppliesAtPublish verifies a SetDebug call
// made while Start is still preparing (game data load, handler not yet
// published) is applied to the handler at publish time instead of being
// lost to the snapshot taken at Start entry, in both directions. The load
// is blocked deterministically on a FIFO in place of mobs.bin: the writer opens
// it, which shows that the load has begun, and writes only after SetDebug has
// returned, so the handler is always published later.
func TestServiceSetDebugDuringStartAppliesAtPublish(t *testing.T) {
	t.Run("false snapshot turned true during load reaches handler", func(t *testing.T) {
		if !runDebugPublishScenario(t, false, true) {
			t.Fatal("handler debug event missing: SetDebug during Start did not reach the handler at publish")
		}
	})
	t.Run("true snapshot turned false during load clears handler", func(t *testing.T) {
		if runDebugPublishScenario(t, true, false) {
			t.Fatal("unexpected debug event after SetDebug(false) during Start")
		}
	})
}
