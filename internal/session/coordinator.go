package session

import (
	"sync"
	"time"
)

// clusterSaveCoordinator serializes the rate-limited cluster-change save path
// with the final shutdown drain. Trigger is called from the parser/handler hot
// path; Drain is called by Manager.Stop before the final save.
//
// The shutdown flag and the WaitGroup add are guarded by the same mutex so a
// trigger can never Add(1) after Drain starts waiting (which would panic).
type clusterSaveCoordinator struct {
	mu       sync.Mutex
	shutdown bool
	wg       sync.WaitGroup
	limiter  *rateLimiter
	save     func() error
	notify   func(msgType, format string, args ...any)
	now      func() time.Time
}

func newClusterSaveCoordinator(window time.Duration, save func() error, notify func(msgType, format string, args ...any)) *clusterSaveCoordinator {
	return &clusterSaveCoordinator{
		limiter: newRateLimiter(window),
		save:    save,
		notify:  notify,
		now:     time.Now,
	}
}

// Trigger starts a cluster-change save when the rate-limit window allows it
// and the coordinator is not shutting down. The WaitGroup Add happens under
// the same mutex as the shutdown gate, so Drain can safely wait without a
// concurrent Add racing a Wait.
func (c *clusterSaveCoordinator) Trigger() {
	c.mu.Lock()
	if c.shutdown || c.save == nil || !c.limiter.Allow(c.now()) {
		c.mu.Unlock()
		return
	}
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		if err := c.save(); err != nil && c.notify != nil {
			c.notify("warning", "Warning: cluster-change save failed: %v\n", err)
		}
	}()
}

// Drain closes the trigger gate and waits for every in-flight save. It is
// idempotent and must be called before the final save and backend shutdown.
func (c *clusterSaveCoordinator) Drain() {
	c.mu.Lock()
	c.shutdown = true
	c.mu.Unlock()
	c.wg.Wait()
}
