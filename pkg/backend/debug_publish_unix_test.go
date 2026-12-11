//go:build unix

package backend

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// TestServiceSetDebugDuringStartAppliesAtPublish verifies a SetDebug call
// made while Start is still preparing (item database load, handler not yet
// published) is applied to the handler at publish time instead of being
// lost to the snapshot taken at Start entry. The load is blocked
// deterministically on a FIFO: LoadFromFile's open unblocks only when the
// test writer opens the other end, by which point SetDebug has landed.
func TestServiceSetDebugDuringStartAppliesAtPublish(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "items.json")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skipf("Mkfifo unavailable: %v", err)
	}

	s := New(WithItemDatabasePath(dir))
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
		_, _ = f.WriteString("{}\n")
	}()

	startDone := make(chan error, 1)
	go func() {
		startDone <- s.Start()
	}()

	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("Start never opened the item database FIFO")
	}
	s.SetDebug(true)
	close(release)

	if err := <-startDone; err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Stop()

	if !s.IsDebug() {
		t.Fatal("IsDebug() = false, want true after SetDebug during Start")
	}

	h := s.Handler()
	if h == nil {
		t.Fatal("Handler() = nil after Start")
	}
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Tester"})

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-s.Events:
			if string(ev.Type) == "debug" && strings.Contains(ev.Message, "local player detected") {
				return
			}
		case <-deadline:
			t.Fatal("handler debug event missing: SetDebug during Start did not reach the handler at publish")
		}
	}
}
