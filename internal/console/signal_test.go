package console

import (
	"sync"
	"testing"
)

// TestOnceIsSafeForConcurrentEvents verifies quit runs once when events arrive
// together. The race detector, which CI runs, reports a missing lock.
func TestOnceIsSafeForConcurrentEvents(t *testing.T) {
	quits := 0
	quit := once(func() { quits++ })
	var events sync.WaitGroup
	for range 8 {
		events.Go(quit)
	}
	events.Wait()
	if quits != 1 {
		t.Errorf("quit %d times, want 1", quits)
	}
}
