package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// Names of the persisted JSON state files plus the server-hint override
// file. Kept in one place so the resolver, the legacy migration, and any
// diagnostics reference the same constants.
const (
	dungeonRunsFile  = "dungeon-runs.json"
	sessionStatsFile = "session-stats.json"
	killDeathLogFile = "kill-death-log.json"
	fameHistoryFile  = "fame-history.json"
	gatheringFile    = "gathering.json"
	lootFile         = "loot.json"
	serverHintFile   = "server-hint.txt"
)

// warnFn delivers a diagnostic message to the user-visible event log. It
// has the same func(string, string, ...any) shape as the coordinator and
// periodic callbacks; the level is "warning" for persistence diagnostics.
// When nil (tests, pre-TUI init), callers fall back to fmt.Printf so the
// message is not lost.
type warnFn func(level, format string, args ...any)

// persistPaths owns the on-disk locations of the persisted state files for the
// currently active server region, and serializes all save/load/switch
// operations through a single mutex.
//
// The region field is the on-disk subdirectory name (e.g. "UserData-AMERICA");
// the empty string means the legacy/shared root. When the detected region
// changes, SwitchRegion flushes the old region to disk, resets in-memory state,
// and loads the new region — observed as one atomic transition by savers.
type persistPaths struct {
	mu      sync.Mutex
	enabled bool
	region  string
	dungeon string
	stats   string
	kdlog   string
	fame    string
	gather  string
	loot    string
	initErr error
	warn    warnFn
}

// warnf emits a diagnostic message via the configured callback, or via
// fmt.Printf when no callback is set (tests).
func (p *persistPaths) warnf(format string, args ...any) {
	if p.warn != nil {
		p.warn("warning", format, args...)
		return
	}
	fmt.Printf(format, args...)
}

// newPersistPaths resolves the initial paths for the given region. If path
// resolution fails (e.g. HOME unset or data dir read-only), persistence is
// disabled: enabled=false and all operations become no-ops, matching the
// pre-region behavior of emitting a warning and continuing without persistence.
// warn routes diagnostics to the TUI event log during operation; pass nil for
// tests or pre-TUI initialization (falls back to fmt.Printf).
func newPersistPaths(initialRegion string, warn warnFn) *persistPaths {
	p := &persistPaths{enabled: true, warn: warn}
	if err := p.reassignLocked(initialRegion); err != nil {
		p.enabled = false
		p.initErr = err
	}
	return p
}

// Enabled reports whether persistence is active. When false, Load/Save/Switch
// are no-ops and the caller should skip their warnings about failed saves.
func (p *persistPaths) Enabled() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.enabled
}

// InitError returns the error that caused persistence to be disabled at
// startup, or nil if initialization succeeded. It lets the caller log the
// specific cause (e.g. HOME unset, permissions) instead of a generic message.
func (p *persistPaths) InitError() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.initErr
}

// Region returns the currently active region subdirectory name ("" = legacy).
func (p *persistPaths) Region() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.region
}

// reassignLocked re-resolves all paths for the given region. The caller
// MUST hold p.mu. An error leaves the previous paths untouched.
func (p *persistPaths) reassignLocked(region string) error {
	dungeon, err := storage.DataFileFor(region, dungeonRunsFile)
	if err != nil {
		return err
	}
	stats, err := storage.DataFileFor(region, sessionStatsFile)
	if err != nil {
		return err
	}
	kdlog, err := storage.DataFileFor(region, killDeathLogFile)
	if err != nil {
		return err
	}
	fame, err := storage.DataFileFor(region, fameHistoryFile)
	if err != nil {
		return err
	}
	gather, err := storage.DataFileFor(region, gatheringFile)
	if err != nil {
		return err
	}
	loot, err := storage.DataFileFor(region, lootFile)
	if err != nil {
		return err
	}
	p.region = region
	p.dungeon = dungeon
	p.stats = stats
	p.kdlog = kdlog
	p.fame = fame
	p.gather = gather
	p.loot = loot
	return nil
}

// Load reads all files into the handler under the current region's paths.
// A missing file is the first-run case and loads empty state (storage.Load
// contract); a corrupt file surfaces as an error and leaves state unchanged.
// A no-op when persistence is disabled.
func (p *persistPaths) Load(h *handlers.AlbionHandler) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.enabled {
		return nil
	}
	return p.loadLocked(h)
}

func (p *persistPaths) loadLocked(h *handlers.AlbionHandler) error {
	// Best-effort: attempt all files independently. Each failure is
	// logged so the user knows exactly which file is corrupt, not just the
	// first one. The first error is returned so callers can report a summary.
	// Because SwitchRegion has already reset the in-memory state to empty, a
	// corrupt file leaves that piece empty (not stale) — the new region
	// degrades to partial data rather than mixing regions.
	var firstErr error
	if err := h.LoadDungeonRuns(p.dungeon); err != nil {
		p.warnf("Warning: could not load %s: %v\n", dungeonRunsFile, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	if err := h.LoadTotalStats(p.stats); err != nil {
		p.warnf("Warning: could not load %s: %v\n", sessionStatsFile, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	if err := h.LoadKillDeathLog(p.kdlog); err != nil {
		p.warnf("Warning: could not load %s: %v\n", killDeathLogFile, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	if err := h.LoadFameHistory(p.fame); err != nil {
		p.warnf("Warning: could not load %s: %v\n", fameHistoryFile, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	if err := h.LoadGathering(p.gather); err != nil {
		p.warnf("Warning: could not load %s: %v\n", gatheringFile, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	if err := h.LoadLoot(p.loot); err != nil {
		p.warnf("Warning: could not load %s: %v\n", lootFile, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Save writes all files from the handler under the current region's
// paths. Each Save is atomic (tmp+rename); a failure mid-way leaves previously
// written files intact and aborts the remainder. A no-op when persistence is
// disabled.
func (p *persistPaths) Save(h *handlers.AlbionHandler) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.enabled {
		return nil
	}
	return p.saveLocked(h)
}

func (p *persistPaths) saveLocked(h *handlers.AlbionHandler) error {
	if err := h.SaveDungeonRuns(p.dungeon); err != nil {
		return err
	}
	if err := h.SaveTotalStats(p.stats); err != nil {
		return err
	}
	if err := h.SaveKillDeathLog(p.kdlog); err != nil {
		return err
	}
	if err := h.SaveFameHistory(p.fame); err != nil {
		return err
	}
	if err := h.SaveGathering(p.gather); err != nil {
		return err
	}
	return h.SaveLoot(p.loot)
}

// SwitchRegion transitions persistence to a new region as a single atomic
// operation (under p.mu):
//
//  1. Flush the current state to the OLD region's paths (so no data is lost).
//  2. Reset in-memory state to empty (so a corrupt new-region file cannot leak
//     the old region's data — Load* leaves state untouched on decode error).
//  3. Run the one-time legacy→region migration, which copies any pre-region
//     data into the new region dir on first detection only.
//  4. Resolve the new region's paths.
//  5. Load the new region's state.
//
// A no-op when persistence is disabled or the region is unchanged.
//
// Concurrency note: the capture goroutine may keep updating the handler's
// in-memory state during the switch. Events arriving between the reset (step 2)
// and the load (step 5) are dropped. Region switches are rare (roughly one per
// login), so this microsecond window is an acceptable tradeoff versus the
// complexity of pausing capture.
func (p *persistPaths) SwitchRegion(newRegion string, h *handlers.AlbionHandler) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.enabled || p.region == newRegion {
		return nil
	}

	// 1. Flush the region we are leaving.
	if err := p.saveLocked(h); err != nil {
		return fmt.Errorf("flush %q before switch: %w", p.region, err)
	}

	// 2. Reset so the new region cannot inherit the old one's data on a
	//    corrupt load.
	h.ResetPersistedState()

	// 3. One-time legacy migration. Atomically claimed via an exclusive marker
	//    create, so it runs exactly once across the whole process lifetime:
	//    only the first confirmed region inherits the pre-region data; later
	//    regions start empty.
	if err := storage.MigrateLegacyData(newRegion); err != nil {
		// Non-fatal: a failed migration should not block region switching.
		// The new region simply starts empty.
		p.warnf("Warning: legacy migration to %s skipped: %v\n", newRegion, err)
	}

	// 4. Re-resolve paths for the new region.
	if err := p.reassignLocked(newRegion); err != nil {
		return fmt.Errorf("resolve %q: %w", newRegion, err)
	}

	// 5. Load the new region.
	return p.loadLocked(h)
}

// serverHintOverride reads a user-provided region override from server-hint.txt
// in the storage root. The file is a manual escape hatch for when the server IP
// prefixes change (see serverdetect.Servers): the user writes a region name and
// persistence pins to it, bypassing IP detection entirely.
//
// Accepted (case-insensitive, whitespace-trimmed) values:
//
//	"Americas", "America", "West"      → UserData-AMERICA
//	"Europe", "EU"                     → UserData-EUROPE
//	"Asia", "East"                     → UserData-ASIA
//	"UserData-AMERICA" etc. (DirName)  → matched directly
//
// Returns ServerLocationUnknown (no override) if the file is absent, empty, or
// holds an unrecognized value. A read error is treated as "no override" with a
// warning, since the hint is best-effort.
func serverHintOverride(warn warnFn) serverdetect.ServerLocation {
	root, err := storage.DataDir()
	if err != nil {
		return serverdetect.ServerLocationUnknown
	}
	data, err := os.ReadFile(filepath.Join(root, serverHintFile))
	if err != nil {
		if !os.IsNotExist(err) {
			if warn != nil {
				warn("warning", "Warning: could not read %s: %v\n", serverHintFile, err)
			} else {
				fmt.Printf("Warning: could not read %s: %v\n", serverHintFile, err)
			}
		}
		return serverdetect.ServerLocationUnknown
	}
	loc := parseServerHint(string(data))
	if loc == serverdetect.ServerLocationUnknown && strings.TrimSpace(string(data)) != "" {
		if warn != nil {
			warn("warning", "Warning: unrecognized value %q in %s; expected Americas, Europe, or Asia\n",
				strings.TrimSpace(string(data)), serverHintFile)
		} else {
			fmt.Printf("Warning: unrecognized value %q in %s; expected Americas, Europe, or Asia\n",
				strings.TrimSpace(string(data)), serverHintFile)
		}
	}
	return loc
}

// parseServerHint maps a free-form hint string to a ServerLocation. Returns
// ServerLocationUnknown for empty or unrecognized input.
func parseServerHint(s string) serverdetect.ServerLocation {
	s = strings.TrimSpace(s)
	if s == "" {
		return serverdetect.ServerLocationUnknown
	}
	lower := strings.ToLower(s)

	// Allow the exact DirName forms ("UserData-AMERICA").
	for _, loc := range []serverdetect.ServerLocation{
		serverdetect.ServerLocationAmerica,
		serverdetect.ServerLocationAsia,
		serverdetect.ServerLocationEurope,
	} {
		if lower == strings.ToLower(loc.DirName()) {
			return loc
		}
	}

	switch lower {
	case "americas", "america", "west", "us":
		return serverdetect.ServerLocationAmerica
	case "europe", "eu":
		return serverdetect.ServerLocationEurope
	case "asia", "east":
		return serverdetect.ServerLocationAsia
	}
	return serverdetect.ServerLocationUnknown
}

// rateLimiter decides whether an action should fire now, given that it last
// fired at some recorded time and must be spaced at least Window apart. It uses
// a compare-and-swap on the last-fired timestamp so concurrent triggers cannot
// stack: only the first one within a window wins.
//
// Used by the cluster-change save path: many zone transitions in quick
// succession yield at most one save per Window.
type rateLimiter struct {
	last   atomic.Int64 // unix nanos of the last approved trigger
	window time.Duration
}

// newRateLimiter returns a rateLimiter with the given minimum spacing. A
// brand-new limiter (last == 0) approves the first trigger immediately.
func newRateLimiter(window time.Duration) *rateLimiter {
	return &rateLimiter{window: window}
}

// Allow reports whether the action may fire at now. When it returns true, the
// limiter has also recorded now as the last fire time atomically, so concurrent
// callers racing on the same instant see at most one winner.
func (r *rateLimiter) Allow(now time.Time) bool {
	nowN := now.UnixNano()
	last := r.last.Load()
	if nowN-last < int64(r.window) {
		return false
	}
	return r.last.CompareAndSwap(last, nowN)
}

// periodicSave calls save at each interval until ctx is cancelled. Used to
// bound the data-loss window on crash/kill while a frontend is running. A
// non-nil error from save is surfaced via notify (or fmt.Printf when nil) so
// the user learns mid-session that persistence has degraded.
func periodicSave(ctx context.Context, interval time.Duration, save func() error, notify func(msgType, format string, args ...any)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := save(); err != nil {
				if notify != nil {
					notify("warning", "Warning: periodic save failed: %v\n", err)
				} else {
					fmt.Printf("Warning: periodic save failed: %v\n", err)
				}
			}
		}
	}
}

// watchServerChanges consumes region transitions from changes and re-points
// persistence at the newly active region. A transition to a known region
// triggers SwitchRegion (flush old → reset → migrate → load new); a transition
// back to Unknown (the detector lost confidence after seeing a different
// region) is ignored so paths stay on the last known region rather than
// churning to the shared root. Returns when the service stops and closes the
// changes channel.
//
// notify routes diagnostics to the frontend event log (nil falls back to
// fmt.Printf for tests). The handler is captured once (it lives for the whole
// capture session) so the function depends only on its arguments, making it
// unit-testable without a real Service.
func watchServerChanges(changes <-chan serverdetect.ChangeEvent, h *handlers.AlbionHandler, paths *persistPaths, notify func(msgType, format string, args ...any)) {
	for ev := range changes {
		region := ev.Current.Location
		if !region.IsKnown() {
			continue
		}
		dir := region.DirName()
		if h == nil {
			continue
		}
		if err := paths.SwitchRegion(dir, h); err != nil {
			if notify != nil {
				notify("warning", "Warning: region switch to %s failed: %v\n", dir, err)
			} else {
				fmt.Printf("Warning: region switch to %s failed: %v\n", dir, err)
			}
			continue
		}
		if notify != nil {
			notify("info", "Persistence switched to region %s (%s)\n", region, dir)
		}
	}
}
