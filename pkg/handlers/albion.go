// Package handlers implements event handlers for Albion Online game events
package handlers

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/items"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// EventCallback is called when a game event is processed
// eventType: "fame", "silver", "loot", "respec", "combat", "info", "death", "kill", "zone", "debug"
// message: formatted message to display
// data: optional structured data (FameEventData, SilverEventData, RespecEventData, ZoneEventData, etc.)
type EventCallback func(eventType, message string, data interface{})

// defaultDeathDedupWindow is how long a (victim, killer) death signature is
// remembered so that redundant copies of the same death (delivered when the local
// player is the killer) are collapsed into a single event. Short enough that two
// legitimate kills this far apart are both counted. Overridable per-handler for
// testing via AlbionHandler.deathDedupWindow.
const defaultDeathDedupWindow = 5 * time.Second

// defaultPruneAge is how long daily/hourly buckets are retained before being
// pruned. Matches the reference's 90-day retention. Overridable per-handler via
// the totalCounters.pruneAge field for testing.
const defaultPruneAge = 90 * 24 * time.Hour

// maxKillDeathLogEntries bounds the persisted kill/death event log. The
// reference (LocalUserData.cs) grows its PlayerKillsDeaths list unboundedly;
// we cap it defensively so the on-disk file stays small and predictable.
const maxKillDeathLogEntries = 1000

// totalCounters holds the seven cumulative long-term counters behind a single
// RWMutex so a snapshot reads all of them consistently (independent atomics
// would allow a snapshot to mix pre- and post-update values). The lock is
// fine-grained: event handlers take a write lock per increment, persistence
// and UI hydration take a read lock for the whole set.
//
// In addition to the running totals, each increment is also attributed to two
// time buckets: daily (keyed "2006-01-02") and hourly (keyed "2006-01-02T15").
// These mirror the reference's DailyValues/HourlyValues and let the UI show
// "fame earned today" alongside the all-time total. Buckets are pruned lazily
// to pruneAge (default 90 days) so the maps stay bounded.
type totalCounters struct {
	mu           sync.RWMutex
	fame         int64
	silver       int64
	respec       int64
	respecSilver int64
	kills        int64
	deaths       int64
	loot         int64
	daily        map[string]StatValues // key: "2006-01-02" (local calendar date)
	hourly       map[string]StatValues // key: "2006-01-02T15" (local calendar hour)
	pruneAge     time.Duration

	// since is the local day the totals began. It is empty before the first
	// gain, and also when a file from before it was saved cannot tell.
	since         string
	sinceUnknown  bool
	lastPruneDate string // last day a prune ran (avoids re-pruning every increment)

	// session counts what was gained since launch. It is never persisted, and
	// apply leaves it alone so loading a region's totals cannot change it.
	session StatValues
}

// StatValues holds the bucketable stat types for a single time bucket (a day
// or an hour). The zero value is a valid empty bucket.
type StatValues struct {
	Fame         int64 `json:"fame"`
	Silver       int64 `json:"silver"`
	Respec       int64 `json:"respec"`
	RespecSilver int64 `json:"respec_silver"`
	Kills        int64 `json:"kills"`
	Deaths       int64 `json:"deaths"`
	Loot         int64 `json:"loot"`
}

// snapshot returns a consistent point-in-time copy of all seven counters plus
// deep copies of the daily/hourly buckets so callers cannot mutate shared
// state. Returned maps are non-nil even when empty.
func (c *totalCounters) snapshot() TotalStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return TotalStats{
		Fame:         c.fame,
		Silver:       c.silver,
		Respec:       c.respec,
		RespecSilver: c.respecSilver,
		Kills:        c.kills,
		Deaths:       c.deaths,
		Loot:         c.loot,
		Daily:        copyStatValuesMap(c.daily),
		Hourly:       copyStatValuesMap(c.hourly),
		Since:        c.since,
	}
}

// total returns the seven counters at one point in time, without the buckets.
func (c *totalCounters) total() StatValues {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.totalLocked()
}

func (c *totalCounters) totalLocked() StatValues {
	return StatValues{
		Fame: c.fame, Silver: c.silver, Respec: c.respec,
		RespecSilver: c.respecSilver, Kills: c.kills,
		Deaths: c.deaths, Loot: c.loot,
	}
}

// current returns the session, today's bucket and the totals under one read
// lock, without copying the Daily/Hourly maps.
func (c *totalCounters) current(now time.Time) CurrentStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return CurrentStats{
		Session: c.session,
		Today:   c.daily[now.Format("2006-01-02")],
		Total:   c.totalLocked(),
		Since:   c.since,
	}
}

// apply overwrites all seven counters and replaces both bucket maps. Used when
// restoring persisted state. nil maps are treated as empty.
func (c *totalCounters) apply(s TotalStats) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fame = s.Fame
	c.silver = s.Silver
	c.respec = s.Respec
	c.respecSilver = s.RespecSilver
	c.kills = s.Kills
	c.deaths = s.Deaths
	c.loot = s.Loot
	c.daily = copyStatValuesMap(s.Daily)
	c.hourly = copyStatValuesMap(s.Hourly)
	if c.daily == nil {
		c.daily = map[string]StatValues{}
	}
	if c.hourly == nil {
		c.hourly = map[string]StatValues{}
	}
	c.since, c.sinceUnknown = s.Since, false
	if c.since == "" {
		c.since, c.sinceUnknown = firstDay(s)
	}
}

// firstDay finds when the totals of an older file began. Old days are pruned,
// so the first one is right only when the days add up to the totals.
func firstDay(s TotalStats) (day string, unknown bool) {
	var sum StatValues
	for date, v := range s.Daily {
		sum.Fame += v.Fame
		sum.Silver += v.Silver
		sum.Respec += v.Respec
		sum.RespecSilver += v.RespecSilver
		sum.Kills += v.Kills
		sum.Deaths += v.Deaths
		sum.Loot += v.Loot
		if day == "" || date < day {
			day = date
		}
	}
	if sum != (StatValues{s.Fame, s.Silver, s.Respec, s.RespecSilver, s.Kills, s.Deaths, s.Loot}) {
		return "", true
	}
	return day, false
}

// begin notes the day of the first gain. Caller must hold c.mu (write).
func (c *totalCounters) begin(t time.Time) {
	if c.since == "" && !c.sinceUnknown {
		c.since = t.Format("2006-01-02")
	}
}

// addDelta applies an arbitrary delta to one numeric field of a StatValues.
// It panics if field is unknown — a programming error, not a runtime path.
// Failing loud is safer than silently dropping a delta, which would let the
// time-bucketed value drift out of sync with the cumulative total.
func (v *StatValues) addDelta(field string, n int64) {
	switch field {
	case "fame":
		v.Fame += n
	case "silver":
		v.Silver += n
	case "respec":
		v.Respec += n
	case "respec_silver":
		v.RespecSilver += n
	default:
		panic("totalCounters: unknown stat field " + field)
	}
}

// bucket records a delta into the session and the daily and hourly buckets for
// time t.
// Caller must hold c.mu (write).
func (c *totalCounters) bucket(t time.Time, field string, n int64) {
	c.session.addDelta(field, n)
	c.begin(t)
	c.maybePruneLocked(t)
	dk := t.Format("2006-01-02")
	d := c.daily[dk]
	d.addDelta(field, n)
	c.daily[dk] = d

	hk := t.Format("2006-01-02T15")
	h := c.hourly[hk]
	h.addDelta(field, n)
	c.hourly[hk] = h
}

// addFame adds n to the cumulative fame total and attributes it to the buckets
// for time t.
func (c *totalCounters) addFame(n int64, t time.Time) {
	c.mu.Lock()
	c.fame += n
	c.bucket(t, "fame", n)
	c.mu.Unlock()
}

func (c *totalCounters) addSilver(n int64, t time.Time) {
	c.mu.Lock()
	c.silver += n
	c.bucket(t, "silver", n)
	c.mu.Unlock()
}

func (c *totalCounters) addRespec(n int64, t time.Time) {
	c.mu.Lock()
	c.respec += n
	c.bucket(t, "respec", n)
	c.mu.Unlock()
}

func (c *totalCounters) addRespecSilver(n int64, t time.Time) {
	c.mu.Lock()
	c.respecSilver += n
	c.bucket(t, "respec_silver", n)
	c.mu.Unlock()
}

// bucketCount adds n to a discrete field (kills/deaths/loot) in
// the session and both buckets. Caller must hold c.mu (write).
func (c *totalCounters) bucketCount(t time.Time, field string, n int64) {
	c.begin(t)
	c.maybePruneLocked(t)
	dk := t.Format("2006-01-02")
	d := c.daily[dk]
	switch field {
	case "kills":
		d.Kills += n
		c.session.Kills += n
	case "deaths":
		d.Deaths += n
		c.session.Deaths += n
	case "loot":
		d.Loot += n
		c.session.Loot += n
	}
	c.daily[dk] = d

	hk := t.Format("2006-01-02T15")
	h := c.hourly[hk]
	switch field {
	case "kills":
		h.Kills += n
	case "deaths":
		h.Deaths += n
	case "loot":
		h.Loot += n
	}
	c.hourly[hk] = h
}

func (c *totalCounters) addKill(t time.Time) {
	c.mu.Lock()
	c.kills++
	c.bucketCount(t, "kills", 1)
	c.mu.Unlock()
}

func (c *totalCounters) addDeath(t time.Time) {
	c.mu.Lock()
	c.deaths++
	c.bucketCount(t, "deaths", 1)
	c.mu.Unlock()
}

func (c *totalCounters) addLoot(amount int64, t time.Time) {
	c.mu.Lock()
	c.loot += amount
	c.bucketCount(t, "loot", amount)
	c.mu.Unlock()
}

// maybePruneLocked drops bucket keys older than pruneAge. Runs at most once per
// calendar day to avoid scanning the maps on every event. Caller must hold
// c.mu (write).
func (c *totalCounters) maybePruneLocked(now time.Time) {
	today := now.Format("2006-01-02")
	if c.lastPruneDate == today {
		return
	}
	c.lastPruneDate = today
	if c.pruneAge <= 0 {
		return
	}
	cutoff := now.Add(-c.pruneAge).Format("2006-01-02")
	cutoffHour := now.Add(-c.pruneAge).Format("2006-01-02T15")
	for k := range c.daily {
		if k < cutoff {
			delete(c.daily, k)
		}
	}
	for k := range c.hourly {
		if k < cutoffHour {
			delete(c.hourly, k)
		}
	}
}

// copyStatValuesMap returns a shallow copy of m (the StatValues values are not
// further nested, so shallow is a full copy). Returns nil for a nil map so the
// caller can distinguish "unset" from "empty".
func copyStatValuesMap(m map[string]StatValues) map[string]StatValues {
	if m == nil {
		return nil
	}
	out := make(map[string]StatValues, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (c *totalCounters) fameNow() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.fame
}

func (c *totalCounters) silverNow() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.silver
}

func (c *totalCounters) respecNow() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.respec
}

func (c *totalCounters) respecSilverNow() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.respecSilver
}

func (c *totalCounters) killsNow() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return int(c.kills)
}

func (c *totalCounters) deathsNow() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return int(c.deaths)
}

func (c *totalCounters) lootNow() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return int(c.loot)
}

// dailyValueNow returns one numeric field from today's daily bucket, read
// under the read lock. field is one of: fame, silver, respec, respec_silver.
func (c *totalCounters) dailyValueNow(now time.Time, field string) int64 {
	dk := now.Format("2006-01-02")
	c.mu.RLock()
	defer c.mu.RUnlock()
	v := c.daily[dk]
	switch field {
	case "fame":
		return v.Fame
	case "silver":
		return v.Silver
	case "respec":
		return v.Respec
	case "respec_silver":
		return v.RespecSilver
	}
	return 0
}

// AlbionHandler handles Albion Online game events
type AlbionHandler struct {
	debug     atomic.Bool
	discovery atomic.Bool

	// Fame tracking
	totalFame atomic.Int64
	firstFame firstFame
	// The last gain without a type, and the recent events that tell one, by the
	// object of the character. Each waits for its other half.
	openGain     openGain
	fameSignals  map[int64]fameSignal
	lastGrowth   time.Time // when the total last grew
	lastStanding time.Time // when one of the Standings was last gained
	fishEating   fishEating
	// Each capture device has its own goroutine. fameMu keeps an event from
	// being compared with the total of one character or server and counted for
	// another. It is taken before the other locks.
	fameMu sync.Mutex

	// Total fame of each character over time, persisted to disk.
	fameHistory fameHistory

	// What each character gathered, persisted to disk too.
	gathering gatheringHistory
	loot      lootHistory
	// othersLoot has what each character saw others take.
	othersLoot lootHistory
	// looting follows the open bag, under fameMu.
	looting lootTracker
	mists   mistsPortals // under fameMu
	// players tells the guild of who takes loot, under fameMu.
	players knownPlayers
	// party has the local player's user id and the party members, under fameMu.
	party partyRoster
	// damage adds up the fights of the local player and the party, under fameMu.
	damage damageMeter
	// gear has the items that the local player and the party wear, by the same keys as
	// damage.weapons. fameMu protects it.
	gear map[string]outfit
	// itemPower has the average item power of the players of the party, by name. fameMu
	// protects it.
	itemPower map[string]ItemPower
	// damageResetOnMap is outside of the meter, since a server switch replaces that.
	damageResetOnMap atomic.Bool
	// localObject is the number of the local player on the current map, 0 until
	// it is known. fameMu guards it.
	localObject int64
	// seenProfiles has the total fame of the profiles opened while the local player
	// is not known, by name. fameMu guards it.
	seenProfiles map[string]int64
	// askedSpell is the last spell that the player chose, and ownPassive the passive spells
	// of the items where they chose one on this map, by item. fameMu guards them.
	askedSpell askedSpell
	ownPassive map[int64][]int64
	// silverNames has the last pickup of silver while the local player is not known.
	// fameMu guards it.
	silverNames silverNames
	// itemValues has the last estimated value of each item, by its number, in
	// ten-thousandths of silver. fameMu guards it.
	itemValues map[int64]int64
	// savedValues has the last value of each item without a quality in the loot history, by
	// unique name, for the ones that are not in itemValues yet. fameMu guards it.
	savedValues map[string]int64
	// harvestEnds tells the last harvests, the newest first, to count each one
	// once. fameMu guards it.
	harvestEnds [8]int64

	// Cumulative session counters (fame, silver, respec, respecSilver, kills,
	// deaths, loot). Grouped under one RWMutex so snapshots are consistent.
	stats totalCounters

	// Items database
	itemDB atomic.Pointer[items.ItemDatabase]

	// balance is nil until the game told what the local player has.
	balance atomic.Pointer[Balance]

	// silver waits for the event that tells where it came from.
	silver   *waitingSilver
	silverMu sync.Mutex

	// Mob database for dungeon tier classification.
	mobDB atomic.Pointer[MobDatabase]

	// challenges are the goals of each month, nil until the game was read.
	challenges atomic.Pointer[[]gamedata.Challenge]
	// spells have the position that the game refers to, nil until the game was read.
	spells atomic.Pointer[[]gamedata.Spell]
	// ranks are those of the factions, from the installed game too.
	ranks        atomic.Pointer[[]gamedata.Rank]
	factionDaily atomic.Pointer[[]int64]
	standings    atomic.Pointer[map[string][]gamedata.Rank]
	sources      atomic.Pointer[map[string]string]

	// Discovery mode tracking
	discoveredEvents map[int16]*DiscoveredEvent
	discoveryMu      sync.RWMutex

	// Local player identity, auto-detected from the OpJoin response (operation
	// code 2, parameters[2] = Username). Used to filter foreign loot and attribute
	// kills/deaths to the local player. Empty until the first OpJoin is captured.
	localPlayer   string
	localPlayerMu sync.RWMutex

	// Current zone identity, auto-detected from the ChangeCluster response
	// (operation code 41, parameters[0] = cluster string). Used to show which
	// map the player is currently in. Zero-value (MapTypeUnknown, empty
	// ClusterIndex) until the first ChangeCluster is captured.
	currentZone ZoneInfo
	zoneMu      sync.RWMutex

	// Recent death deduplication. When the local player kills someone, the server
	// delivers EventDied redundantly (multiple copies within the same second).
	// We dedup by a (victim, killer) signature within deathDedupWindow.
	recentDeaths     map[string]time.Time
	deathsMu         sync.Mutex
	deathDedupWindow time.Duration
	lastDeathsPurge  time.Time
	nowFunc          func() time.Time

	// Dungeon run tracking. Single active run detected via OpJoin and
	// ChangeCluster transitions (MapType == RandomDungeon). Classification
	// is lazy: mode/faction from shrine/chest events, tier from mob events.
	dungeonMu   sync.Mutex
	dungeonRuns []*DungeonRun
	activeRun   *DungeonRun

	// Kill/death log of the local player's events, persisted to disk. The
	// in-memory slice is bounded to maxKillDeathLogEntries (a ring window
	// that drops the oldest entries when full). Distinct from the cumulative
	// counters above: this preserves the per-event history.
	kdLogMu sync.Mutex
	kdLog   []*KillDeathLogEntry

	// Event callback for frontend integration (TUI, Wails, etc.)
	eventCallback EventCallback

	// clusterChangeCallback is invoked once per confirmed zone transition
	// (ChangeCluster / OpJoin that materially changes the zone). Frontends use
	// it to trigger a rate-limited persistence flush so a crash shortly after a
	// map change loses at most the post-transition progress. Guarded by
	// clusterCbMu because it is set after Start() while the capture goroutine
	// may already be producing transitions.
	clusterCbMu     sync.RWMutex
	clusterChangeCb func()
}

// DiscoveredEvent tracks unknown events in discovery mode
type DiscoveredEvent struct {
	Code       int16                `json:"code"`
	Count      int                  `json:"count"`
	FirstSeen  time.Time            `json:"first_seen"`
	LastSeen   time.Time            `json:"last_seen"`
	SampleData map[byte]interface{} `json:"sample_data"`
	ParamTypes map[byte]string      `json:"param_types"`
}

// NewAlbionHandler creates a new Albion event handler
func NewAlbionHandler() *AlbionHandler {
	return &AlbionHandler{
		discoveredEvents: make(map[int16]*DiscoveredEvent),
		recentDeaths:     make(map[string]time.Time),
		deathDedupWindow: defaultDeathDedupWindow,
		nowFunc:          time.Now,
		othersLoot:       lootHistory{max: maxOthersLoot},
		stats: totalCounters{
			daily:    map[string]StatValues{},
			hourly:   map[string]StatValues{},
			pruneAge: defaultPruneAge,
		},
	}
}

// SetDebug enables or disables debug output
func (h *AlbionHandler) SetDebug(debug bool) {
	h.debug.Store(debug)
}

// SetDiscoveryMode enables discovery mode to log all unknown events
func (h *AlbionHandler) SetDiscoveryMode(discovery bool) {
	h.discovery.Store(discovery)
}

// SetEventCallback sets a callback function for TUI integration
func (h *AlbionHandler) SetEventCallback(callback EventCallback) {
	h.eventCallback = callback
}

// SetClusterChangeCallback registers a function invoked on each confirmed zone
// transition (a ChangeCluster or OpJoin that materially changes the map). The
// callback runs on the capture goroutine, so it must be non-blocking; callers
// typically dispatch persistence work to a separate goroutine with a rate
// limit. Passing nil clears the callback.
func (h *AlbionHandler) SetClusterChangeCallback(fn func()) {
	h.clusterCbMu.Lock()
	h.clusterChangeCb = fn
	h.clusterCbMu.Unlock()
}

// SetLocalPlayer records the local player's name, auto-detected from the OpJoin
// response. An empty argument is ignored. Another character has its own total
// fame, so a change also resets the fame-dedup baseline: a lower total would
// be rejected by the monotonic guard in handleUpdateFame.
func (h *AlbionHandler) SetLocalPlayer(name string) {
	h.setLocalIdentity(name, "")
}

// setLocalIdentity records the local player's name and, when the game sends it,
// their user id. An empty name keeps the current name; an empty user id drops
// the old party on a character change.
func (h *AlbionHandler) setLocalIdentity(name, guid string) {
	if name == "" && guid == "" {
		return
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	characterChanged := false
	if name != "" {
		h.localPlayerMu.Lock()
		old := h.localPlayer
		changed := old != name
		h.localPlayer = name
		h.localPlayerMu.Unlock()
		if changed {
			h.seenProfiles = nil
			if old != "" {
				characterChanged = true
				h.damage.reset(h.nowFunc())
				delete(h.damage.weapons, localFighter)
			}
			h.balance.Store(nil)
			h.resetFameBaselineLocked()
		}
	}
	h.party.setLocal(guid, characterChanged)
	if characterChanged {
		delete(h.gear, localFighter)
	}
	h.forgetGear()
}

// GetLocalPlayer returns the local player's name, or "" while it is not known: the
// tool was started in the middle of a map, and neither the next OpJoin response nor
// the silver, the fame or a new party told it yet (see identify.go).
func (h *AlbionHandler) GetLocalPlayer() string {
	h.localPlayerMu.RLock()
	defer h.localPlayerMu.RUnlock()
	return h.localPlayer
}

// GetCurrentZone returns the current zone identity, or a zero-value ZoneInfo
// (MapTypeUnknown, empty ClusterIndex) if the ChangeCluster response has not
// been received yet (same "unknown until detected" semantics as GetLocalPlayer).
func (h *AlbionHandler) GetCurrentZone() ZoneInfo {
	h.zoneMu.RLock()
	defer h.zoneMu.RUnlock()
	return h.currentZone
}

// handleChangeCluster parses the ChangeCluster response and forwards it to
// processZoneTransition. ChangeCluster fires for open-world cluster changes
// (city, overworld, island). Dungeon entries are primarily detected via OpJoin.
func (h *AlbionHandler) handleChangeCluster(params photon.Params) {
	zone := parseChangeClusterResponse(params)
	// It can be sent again after the Join response of the same map.
	if zone.ClusterIndex != h.GetCurrentZone().ClusterIndex {
		h.forgetLocalObject()
	}
	h.processZoneTransition(zone)
}

// processZoneTransition updates the current zone state, detects dungeon
// entry/exit, and emits a zone event. Called from both ChangeCluster and Join
// handlers so that dungeon detection works regardless of which operation the
// server sends. Duplicate transitions (same map type, cluster index, and
// island name) are suppressed. Empty fields on the incoming ZoneInfo are
// merged from the previous zone so that a partial update (e.g. OpJoin, which
// only carries ClusterIndex and MapType) does not clobber richer data already
// set by ChangeCluster (IslandName, MainClusterIndex, HasDungeonInfo).
func (h *AlbionHandler) processZoneTransition(newZone ZoneInfo) {
	h.zoneMu.RLock()
	prev := h.currentZone
	h.zoneMu.RUnlock()

	// Merge: preserve non-zero fields from prev when the incoming zone
	// leaves them empty (OpJoin sends a partial ZoneInfo).
	if newZone.IslandName == "" {
		newZone.IslandName = prev.IslandName
	}
	if newZone.MainClusterIndex == "" {
		newZone.MainClusterIndex = prev.MainClusterIndex
	}
	if !newZone.HasDungeonInfo {
		newZone.HasDungeonInfo = prev.HasDungeonInfo
	}

	// Dedup: the server may resend the same response or deliver the same
	// transition via both Join and ChangeCluster. Skip if nothing materially
	// changed. HasDungeonInfo is excluded — it's metadata that may differ
	// between Join (always false) and ChangeCluster (may be true) for the
	// same zone, and doesn't warrant a duplicate event.
	if newZone.MapType == prev.MapType &&
		newZone.ClusterIndex == prev.ClusterIndex &&
		newZone.IslandName == prev.IslandName &&
		newZone.MainClusterIndex == prev.MainClusterIndex {
		// Silently update HasDungeonInfo if the new zone has it but the
		// stored one doesn't (ChangeCluster arriving after OpJoin).
		if newZone.HasDungeonInfo && !prev.HasDungeonInfo {
			h.zoneMu.Lock()
			h.currentZone.HasDungeonInfo = true
			h.zoneMu.Unlock()
		}
		return
	}

	h.zoneMu.Lock()
	h.currentZone = newZone
	h.zoneMu.Unlock()

	// Follow the runs. Join and ChangeCluster for the same map do not both get here.
	now := h.nowFunc()
	mode, isRun := dungeonModes[newZone.MapType]
	switch {
	case !isRun:
		h.ExitDungeon(now)
	case newZone.MapType == prev.MapType && newZone.MapType.hasFloors():
		h.enterFloor(newZone.ClusterIndex)
	default:
		h.enterDungeon(now, mode, cmp.Or(newZone.Source, prev.ClusterIndex), newZone.ClusterIndex)
	}

	h.notifyEvent("zone", "", &ZoneEventData{
		MapType:      newZone.MapType,
		Display:      newZone.DisplayString(),
		IslandName:   newZone.IslandName,
		ClusterIndex: newZone.ClusterIndex,
		Previous:     prev.MapType,
	})

	// Notify the cluster-change hook. Fires only on a confirmed material
	// transition — the dedup skip above returns before reaching here. The
	// callback must be non-blocking; callers rate-limit and dispatch I/O.
	h.clusterCbMu.RLock()
	cb := h.clusterChangeCb
	h.clusterCbMu.RUnlock()
	if cb != nil {
		cb()
	}
}

// notifyEvent calls the event callback if set
func (h *AlbionHandler) notifyEvent(eventType, message string, data interface{}) {
	if h.eventCallback != nil {
		h.eventCallback(eventType, message, data)
	}
}

// debugNotify emits a debug event only when debug mode is enabled. Used for
// diagnostic signals (identity capture, kill routing, override decisions) that
// should not pollute the normal event log.
func (h *AlbionHandler) debugNotify(message string, data interface{}) {
	if h.debug.Load() {
		h.notifyEvent("debug", message, data)
	}
}

// FameEventData contains fame-specific event data
type FameEventData struct {
	Gained  int64 // Fame gained in this event
	Total   int64 // Total fame pool reported by the server after this event
	AllTime int64 // Cumulative fame gained across all launches (long-term total)
	Daily   int64 // Fame gained today (current calendar day)
}

// SilverEventData contains silver-specific event data
type SilverEventData struct {
	Amount     int64  // Silver amount in this event
	Total      int64  // Cumulative silver gained across all launches (long-term total)
	LootedBy   string // Player who looted
	LootedFrom string // Source of the silver; empty when unknown
	Counted    bool   // Whether this amount was added to the long-term total
	Daily      int64  // Silver gained today (current calendar day)
}

// LootEventData contains loot-specific event data
type LootEventData struct {
	LootedBy   string // Player who looted
	ItemName   string // Name of the item
	UniqueName string // Name the game's files use, such as T4_BAG@1; empty when unknown
	Quantity   int32  // Quantity of the item
	LootedFrom string // Source of the loot
}

// KillEventData contains kill-specific event data
type KillEventData struct {
	TotalKills int // Cumulative kills across all launches (long-term total)
}

// DeathEventData contains death-specific event data
type DeathEventData struct {
	Victim      string // Player who died
	Killer      string // Player who killed
	TotalDeaths int    // Cumulative deaths across all launches (long-term total)
}

// KillDeathType discriminates a kill/death log entry. It is a string type so
// the on-disk JSON stays human-readable ("kill"/"death"), while the named
// constants prevent typo-prone bare strings at the call sites.
type KillDeathType string

const (
	KillTypeKill  KillDeathType = "kill"
	KillTypeDeath KillDeathType = "death"
)

// KillDeathLogEntry is a single persisted kill/death event of the local player
// in the kill/death log (the reference's PlayerKillsDeaths.json equivalent).
//
// Only events involving the local player are recorded — a kill when the local
// player is the killer, a death when the local player is the victim — mirroring
// the reference, which fetches the local user's /deaths, /topkills and
// /solokills. Nearby deaths (neither party is the local player) are not logged.
//
// The log is additive to the cumulative counters in session-stats.json: it
// preserves per-event history (who/when/where) without replacing the totals.
type KillDeathLogEntry struct {
	Type      KillDeathType `json:"type"`
	Timestamp time.Time     `json:"timestamp"`
	Victim    string        `json:"victim"`
	Killer    string        `json:"killer"`
	Local     string        `json:"local,omitempty"` // local player name at the time
	Zone      string        `json:"zone,omitempty"`  // zone display string at the time
}

// RespecEventData contains respec-specific event data
type RespecEventData struct {
	Gained      int64 // Credits gained in this event
	PaidSilver  int64 // Silver paid for auto-respec in this event
	Total       int64 // Cumulative credits gained across all launches (long-term total)
	TotalSilver int64 // Cumulative silver spent on auto-respec across all launches
	Daily       int64 // Credits gained today (current calendar day)
}

// ZoneEventData contains zone-transition event data emitted on ChangeCluster.
type ZoneEventData struct {
	MapType      MapType // The map type entered
	Display      string  // Human-friendly label (ZoneInfo.DisplayString())
	IslandName   string  // Island name (non-empty only on islands)
	ClusterIndex string  // Raw cluster string from param[0]
	Previous     MapType // The zone the player left (MapTypeUnknown on first transition)
}

// GetTotalKills returns the cumulative number of kills across all launches.
func (h *AlbionHandler) GetTotalKills() int {
	return h.stats.killsNow()
}

// GetTotalDeaths returns the cumulative number of deaths across all launches.
func (h *AlbionHandler) GetTotalDeaths() int {
	return h.stats.deathsNow()
}

// KillDeathLog returns a copy of the persisted kill/death event log of the
// local player, oldest-first. The slice is a deep copy and safe to retain.
// Returns nil/empty when nothing has been logged yet.
func (h *AlbionHandler) KillDeathLog() []KillDeathLogEntry {
	h.kdLogMu.Lock()
	defer h.kdLogMu.Unlock()
	out := make([]KillDeathLogEntry, len(h.kdLog))
	for i, e := range h.kdLog {
		out[i] = *e
	}
	return out
}

// appendKillDeath appends a kill/death event to the in-memory log, trimming
// the oldest entries when it exceeds maxKillDeathLogEntries (keeps the newest).
func (h *AlbionHandler) appendKillDeath(e KillDeathLogEntry) {
	h.kdLogMu.Lock()
	h.kdLog = append(h.kdLog, &e)
	if len(h.kdLog) > maxKillDeathLogEntries {
		h.kdLog = h.kdLog[len(h.kdLog)-maxKillDeathLogEntries:]
	}
	h.kdLogMu.Unlock()
}

// GetTotalLoot returns the cumulative number of loot items across all launches.
func (h *AlbionHandler) GetTotalLoot() int {
	return h.stats.lootNow()
}

// LoadGameData uses the items, mobs, zones, challenge goals and ranks of the
// installed game. It may run while events are being handled.
func (h *AlbionHandler) LoadGameData(data *gamedata.Data) {
	db := items.GetDatabase()
	db.LoadGame(data.Items)
	h.itemDB.Store(db)

	mobs := &MobDatabase{mobs: make([]mobEntry, len(data.Mobs)), health: data.MobHealth, loaded: true}
	for i, mob := range data.Mobs {
		mobs.mobs[i] = mobEntry{UniqueName: mob.UniqueName, Tier: mob.Tier, Health: mob.Health}
	}
	h.mobDB.Store(mobs)

	useGameZones(data.Zones)
	h.challenges.Store(&data.Challenges)
	h.spells.Store(&data.Spells)
	h.ranks.Store(&data.Ranks)
	h.factionDaily.Store(&data.FactionDaily)
	h.standings.Store(&data.Standings)
	h.sources.Store(&data.Sources)
}

// Challenge returns the goals of the challenge that is on at now. It reports
// false when the installed game did not tell them.
func (h *AlbionHandler) Challenge(now time.Time) (gamedata.Challenge, bool) {
	if challenges := h.challenges.Load(); challenges != nil {
		for _, c := range *challenges {
			if c.Month == int(now.UTC().Month()) {
				return c, true
			}
		}
	}
	return gamedata.Challenge{}, false
}

// resolveOperationCode extracts the actual operation code from param[253].
// The Photon header has only one byte for it, and the game has more than 255
// operations: cut to a byte, 553 would pass for a change of map (41).
func resolveOperationCode(headerCode byte, parameters photon.Params) int {
	if parameters == nil {
		return int(headerCode)
	}
	if code, ok := parameters.GetAny(events.ParamOperationCode); ok {
		switch code.(type) {
		case byte, int, int16, int32, int64:
			return int(toInt64(code))
		}
	}
	return int(headerCode)
}

// OnRequest handles operation requests (client -> server)
func (h *AlbionHandler) OnRequest(operationCode byte, parameters photon.Params) {
	// Requests are not logged to avoid polluting TUI output
	switch resolveOperationCode(operationCode, parameters) {
	case events.OperationGetPartyMemberCluster:
		h.handleMemberCluster(parameters)
	case events.OperationChangeEquipmentSpell:
		h.handleChangeSpell(parameters)
	case events.OperationInventoryMoveItem:
		h.handleMoveItem(parameters)
	case events.OperationInventoryMoveItems:
		h.handleMoveItems(parameters)
	}
}

// OnResponse handles operation responses (server -> client)
func (h *AlbionHandler) OnResponse(operationCode byte, returnCode int16, debugMessage string, parameters photon.Params) {
	// Albion embeds the real operation code in param[253], not the Photon header byte.
	switch resolveOperationCode(operationCode, parameters) {
	case events.OperationJoin:
		// Read before the map change forgets the objects.
		worn, gearKnown := h.equipment(numbers(parameters, 52))
		h.forgetLocalObject()

		// The Join response carries the local player's identity:
		// parameters[2] is the Username (character name) and parameters[1] the
		// 16-byte user id (other sizes are ignored).
		if name := getString(parameters, 2); name != "" {
			h.debugNotify("local player detected from OpJoin", name)
			h.setLocalIdentity(name, getGUID(parameters, 1))
			h.handleJoinReSpec(name, parameters)
			h.handleJoinPoints(name, parameters)
			h.updateBalance(parameters, 33, 34)
		} else {
			h.debugNotify("OpJoin response had no player name", nil)
		}

		// The Join response also carries the map identity in param[8]
		// (MapIndex). This is the primary signal for dungeon entry/exit —
		// the reference project (JoinResponseHandler) calls AddDungeon from
		// here, not from ChangeCluster. param[65]=SourceClusterIndex,
		// param[64]=exit position.
		if mapIndex := getString(parameters, 8); mapIndex != "" {
			h.processZoneTransition(ZoneInfo{
				ClusterIndex: mapIndex,
				MapType:      ParseMapType(mapIndex),
				Source:       getString(parameters, 65),
			})
		}
		if getString(parameters, 2) != "" {
			h.fameMu.Lock()
			h.setLocalObject(parameters)
			h.damage.setWeapon(localFighter, worn.items[:])
			h.ownPassive = nil
			if gearKnown {
				h.setGear(localFighter, worn)
			}
			h.fameMu.Unlock()
		}

		// Debug: surface the full OpJoin map identity for live confirmation.
		if h.debug.Load() {
			sourceCluster := getString(parameters, 65)
			posX, posY, hasPos := getFloatPair(parameters, 64)
			if sourceCluster != "" || hasPos {
				pos := "?"
				if hasPos {
					pos = fmt.Sprintf("(%.0f,%.0f)", posX, posY)
				}
				h.debugNotify(fmt.Sprintf("OpJoin source=%q pos=%s", sourceCluster, pos), nil)
			}
		}

	case events.OperationGetPersonalSeasonTrackerData:
		h.handleChallengeTotals(returnCode, parameters)

	case events.OperationGetCharacterEquipment:
		h.handleInspect(parameters)

	case events.OperationFactionCampaign:
		h.handleFactionCampaign(returnCode, parameters)

	case events.OperationChangeCluster:
		h.handleChangeCluster(parameters)
	}
}

// OnEvent handles incoming game events
func (h *AlbionHandler) OnEvent(eventCode byte, parameters photon.Params) {
	// Get actual event code from parameter 252 if available
	actualEventCode := events.EventCode(eventCode)
	if parameters != nil {
		if code, ok := parameters.GetAny(events.ParamEventCode); ok {
			switch v := code.(type) {
			case int16:
				actualEventCode = events.EventCode(v)
			case int32:
				actualEventCode = events.EventCode(v)
			case int64:
				actualEventCode = events.EventCode(v)
			}
		}
	}

	h.identifyBySilver(actualEventCode, parameters)
	h.handleFameSignal(actualEventCode, parameters)
	h.handleFishStack(actualEventCode, parameters)
	h.handleSilverSource(actualEventCode, parameters)
	h.handleCombat(actualEventCode, parameters)

	handled := false

	switch actualEventCode {
	case events.EventUpdateFame:
		h.handleUpdateFame(parameters)
		handled = true

	case events.EventNewSimpleItem:
		h.handleItemValue(parameters)
		h.handleItemStack(parameters, false)

	case events.EventNewFurnitureItem, events.EventNewJournalItem:
		h.handleItemStack(parameters, false)

	case events.EventNewEquipmentItem:
		h.handleItemStack(parameters, true)

	case events.EventAttachItemContainer:
		h.handleOpenContainer(parameters)

	case events.EventDetachItemContainer:
		h.handleCloseContainer(parameters)

	case events.EventInventoryState:
		h.handleContainerState(parameters)

	case events.EventInventoryPutItem:
		h.handlePutItem(parameters)

	case events.EventInventoryDeleteItem:
		h.handleDeleteItem(parameters)

	case events.EventHarvestFinished:
		h.handleHarvest(parameters)
		handled = true

	case events.EventCharacterStats:
		h.handleCharacterStats(parameters)
		handled = true

	case events.EventUpdateMoney:
		h.updateBalance(parameters, 1, 2)
		handled = true

	case events.EventHealthUpdate:
		handled = true

	case events.EventNewCharacter:
		h.handleNewCharacter(parameters)
		handled = true

	case events.EventPartyJoined:
		h.handlePartyJoined(parameters)
		handled = true

	case events.EventPartyDisbanded:
		h.handlePartyDisbanded()
		handled = true

	case events.EventPartyPlayerJoined:
		h.handlePartyPlayerJoined(parameters)
		handled = true

	case events.EventPartyPlayerLeft:
		h.handlePartyPlayerLeft(parameters)
		handled = true

	case events.EventPartySetRoleFlag:
		h.handlePartyRole(parameters)
		handled = true

	case events.EventPartyFinderUpdate:
		h.handleFinderUpdate(parameters)
		handled = true

	case events.EventPartyFinderEquipmentSnapshot:
		h.handleFinderEquipment(parameters)
		handled = true

	case events.EventPartyOnClusterPartyJoined:
		h.handlePartyOnClusterPartyJoined(parameters)
		handled = true

	case events.EventOtherGrabbedLoot:
		h.handleOtherGrabbedLoot(parameters)
		handled = true

	case events.EventNewLoot:
		h.handleLootSource(parameters)
		handled = true

	case events.EventKilledPlayer:
		h.handleKilledPlayer(parameters)
		handled = true

	case events.EventDied:
		h.handleDied(parameters)
		handled = true

	case events.EventUpdateReSpecPoints:
		h.handleUpdateReSpecPoints(parameters)

	case events.EventMightAndFavorReceivedEvent:
		h.handleMightAndFavor(parameters)
		handled = true

	case events.EventUpdateCurrency:
		h.handleUpdateCurrency(parameters)
		handled = true

	case events.EventUpdateFactionStanding:
		h.handleUpdateFactionStanding(parameters)
		handled = true

	case events.EventUpdateStanding:
		h.handleUpdateStanding(parameters)
		handled = true

	case events.EventNewRandomDungeonExit:
		h.handleDungeonExit(parameters)
		handled = true

	case events.EventMistsPlayerJoinedInfo:
		h.handleMistsJoined(parameters)
		handled = true

	case events.EventPersonalSeasonPointsGained:
		h.handleChallengePoints(parameters)
		handled = true

	case events.EventNewShrine:
		h.handleNewShrine(parameters)
		handled = true

	case events.EventNewLootChest:
		h.handleChestSource(parameters)
		h.handleNewLootChest(parameters)
		handled = true

	case events.EventUpdateLootChest:
		h.handleUpdateLootChest(parameters)
		handled = true

	case events.EventPartyLootItems:
		h.handlePartyLootItems(parameters)
		handled = true

	case events.EventPartyLootItemTypesRemoved:
		h.handlePartyLootItemTypesRemoved(parameters)
		handled = true

	case events.EventNewMob:
		h.handleNewMob(parameters)
		handled = true

	case events.EventSimpleFeedback:
		// Debug-only: capture params to confirm whether this is the dungeon
		// "closed" notification. The reference defines it but does not handle it.
		if h.debug.Load() {
			h.debugNotify(fmt.Sprintf("SimpleFeedback %s", dumpParams(parameters)), nil)
		}
		handled = true

	default:
		if h.debug.Load() {
			// Pass "debug" type and the raw event code as data.
			// The TUI applies interactive filtering (high-frequency events are
			// hidden by default but toggleable); see internal/tui debug filter.
			h.notifyEvent("debug", "", actualEventCode)
		}
	}

	// Discovery mode: track all events (including handled ones for completeness)
	if h.discovery.Load() {
		h.trackDiscoveredEvent(int16(actualEventCode), parameters, handled)
	}
}

// maxSampledParams caps how many distinct parameters discovery stores per
// event code, bounding sample memory on crafted wide tables.
const maxSampledParams = 64

// trackDiscoveredEvent records event details in discovery mode.
func (h *AlbionHandler) trackDiscoveredEvent(code int16, params photon.Params, handled bool) {
	h.discoveryMu.Lock()
	event, exists := h.discoveredEvents[code]
	if !exists {
		event = &DiscoveredEvent{
			Code:       code,
			Count:      0,
			FirstSeen:  time.Now(),
			SampleData: make(map[byte]interface{}),
			ParamTypes: make(map[byte]string),
		}
		h.discoveredEvents[code] = event
	}

	event.Count++
	event.LastSeen = time.Now()
	var known [256]bool
	knownCount := len(event.ParamTypes)
	for key := range event.ParamTypes {
		known[key] = true
	}
	h.discoveryMu.Unlock()

	// Store sample data and types (only first stored occurrence or if new
	// params appear). Decoding happens outside discoveryMu so lazy
	// materialization does not serialize concurrent event handling;
	// candidates are stored under a second short lock with a recheck, so
	// under concurrency the first sample to store wins. A single RangeWhere
	// pass decodes only unknown IDs, and only as many distinct ones as the
	// sample cap still has room for. For parser-supplied Parameters the
	// values are decoded out of the packet buffer, so SampleData does not
	// alias it; MapParams values are stored as supplied. Params may be nil
	// when a frontend reports an event without decoded parameters; the
	// event is counted.
	if params == nil {
		return
	}
	if knownCount >= maxSampledParams {
		return
	}
	var candidates map[byte]interface{} // allocated on the first unknown ID
	params.RangeWhere(func(id byte) bool {
		if known[id] {
			return false
		}
		// A repeated ID replaces its candidate, matching GetAny's
		// last-match rule, so it needs no extra room.
		_, repeated := candidates[id]
		return repeated || knownCount+len(candidates) < maxSampledParams
	}, func(id byte, value any) {
		if candidates == nil {
			candidates = make(map[byte]interface{})
		}
		candidates[id] = value
	})
	if len(candidates) == 0 {
		return
	}

	h.discoveryMu.Lock()
	defer h.discoveryMu.Unlock()
	for key, val := range candidates {
		if _, exists := event.ParamTypes[key]; exists {
			continue
		}
		if len(event.ParamTypes) >= maxSampledParams {
			continue
		}
		event.ParamTypes[key] = fmt.Sprintf("%T", val)
		event.SampleData[key] = val
	}
}

// GetDiscoveredEvents returns all discovered events
func (h *AlbionHandler) GetDiscoveredEvents() map[int16]*DiscoveredEvent {
	h.discoveryMu.RLock()
	defer h.discoveryMu.RUnlock()

	// Return a copy
	result := make(map[int16]*DiscoveredEvent)
	for k, v := range h.discoveredEvents {
		result[k] = v
	}
	return result
}

// SaveDiscoveredEvents saves discovered events to a JSON file
func (h *AlbionHandler) SaveDiscoveredEvents(filename string) error {
	h.discoveryMu.RLock()
	defer h.discoveryMu.RUnlock()

	// Create output directory if it doesn't exist
	dir := filepath.Dir(filename)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	// Convert to a serializable format
	output := make(map[string]*DiscoveredEvent)
	for code, event := range h.discoveredEvents {
		output[fmt.Sprintf("%d", code)] = event
	}

	data, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filename, data, 0644)
}

// SaveDungeonRuns persists the dungeon run history to path as JSON. The active run
// is written as incomplete, so that it is not lost if the app closes first. The
// snapshot is copied under the dungeon lock and the (potentially slow) atomic
// write happens without holding it, so dungeon tracking is not blocked on I/O.
func (h *AlbionHandler) SaveDungeonRuns(path string) error {
	h.dungeonMu.Lock()
	toSave := make([]*DungeonRun, 0, len(h.dungeonRuns))
	for _, r := range h.dungeonRuns {
		cp := *r
		if r == h.activeRun {
			cp = h.activeWithGainsLocked()
			cp.ExitedAt, cp.Status = h.nowFunc(), RunStatusIncomplete
		}
		toSave = append(toSave, &cp)
	}
	h.dungeonMu.Unlock()

	return storage.Save(path, toSave)
}

// LoadDungeonRuns replaces the in-memory run history with the runs decoded from
// path. Runs are sorted oldest-first by EnteredAt and trimmed to
// maxDungeonRuns. A missing file is treated as an empty history (first run); a
// corrupt file is returned as err and leaves the current history unchanged. The
// active run is always reset to nil after a load.
func (h *AlbionHandler) LoadDungeonRuns(path string) error {
	runs, err := storage.Load[[]*DungeonRun](path)
	if err != nil {
		return err
	}
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].EnteredAt.Before(runs[j].EnteredAt)
	})
	if len(runs) > maxDungeonRuns {
		runs = runs[len(runs)-maxDungeonRuns:]
	}

	h.dungeonMu.Lock()
	h.dungeonRuns = runs
	h.activeRun = nil
	h.dungeonMu.Unlock()
	return nil
}

// SaveKillDeathLog persists the kill/death event log to path as JSON. The log
// is copied under the lock and the (potentially slow) atomic write happens
// without holding it, so event handling is not blocked on I/O — same shape as
// SaveDungeonRuns. Atomicity (tmp + rename) and crash-recovery are provided by
// storage.Save / storage.Load.
func (h *AlbionHandler) SaveKillDeathLog(path string) error {
	h.kdLogMu.Lock()
	toSave := make([]*KillDeathLogEntry, len(h.kdLog))
	for i, e := range h.kdLog {
		cp := *e
		toSave[i] = &cp
	}
	h.kdLogMu.Unlock()

	return storage.Save(path, toSave)
}

// LoadKillDeathLog replaces the in-memory kill/death log with the entries
// decoded from path. Entries are sorted oldest-first by Timestamp and trimmed
// to maxKillDeathLogEntries (newest kept). The sort is stable so entries that
// share a timestamp (e.g. near-simultaneous kills) keep their on-disk order.
// A missing file is treated as an empty log (first run); a corrupt file is
// returned as err and leaves the current log unchanged — same contract as
// LoadDungeonRuns / LoadTotalStats.
func (h *AlbionHandler) LoadKillDeathLog(path string) error {
	entries, err := storage.Load[[]*KillDeathLogEntry](path)
	if err != nil {
		return err
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Timestamp.Before(entries[j].Timestamp)
	})
	if len(entries) > maxKillDeathLogEntries {
		entries = entries[len(entries)-maxKillDeathLogEntries:]
	}

	h.kdLogMu.Lock()
	h.kdLog = entries
	h.kdLogMu.Unlock()
	return nil
}

// ResetPersistedState clears all in-memory state that is persisted to disk:
// dungeon runs, the kill/death log, the fame history, what was gathered, and the
// cumulative stats counters (with their daily/hourly buckets). The active dungeon run and
// the party roster are dropped too, since they are runtime-only and belong to the
// region being left.
//
// The fame-dedup baseline (totalFame) is also reset: it tracks the last
// server-reported total fame and is not persisted, so leaving the old region's
// value would cause the new region's first (lower) fame events to be rejected
// by the monotonic guard in handleUpdateFame.
//
// Used when switching the active server region: save the current region, reset,
// then load the new region. Resetting before the load guarantees that a corrupt
// new-region file (which Load* leaves untouched on error) cannot leak the
// previous region's data into the new one.
func (h *AlbionHandler) ResetPersistedState() {
	h.dungeonMu.Lock()
	h.dungeonRuns = nil
	h.activeRun = nil
	h.dungeonMu.Unlock()

	h.kdLogMu.Lock()
	h.kdLog = nil
	h.kdLogMu.Unlock()

	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.fameHistory.replace(nil)
	h.gathering.replace(nil, h.nowFunc())
	h.loot.replace(nil, h.nowFunc())
	h.othersLoot.replace(nil, h.nowFunc())
	clear(h.itemValues) // each server has its own market
	clear(h.savedValues)
	h.localObject = 0
	h.looting = lootTracker{}
	h.mists = mistsPortals{}
	h.players = knownPlayers{}
	h.party = partyRoster{}
	h.damage = damageMeter{}

	h.stats.apply(TotalStats{
		Daily:  map[string]StatValues{},
		Hourly: map[string]StatValues{},
	})

	// Reset the fame-dedup baseline so the new region's events are not
	// rejected by the "totalFame must not decrease" guard.
	h.resetFameBaselineLocked()
}

// resetFameBaselineLocked forgets the last total. Caller must hold h.fameMu.
func (h *AlbionHandler) resetFameBaselineLocked() {
	h.totalFame.Store(0) // the next event starts a new firstFame
	h.openGain = openGain{}
	clear(h.fameSignals)
	h.lastGrowth, h.lastStanding = time.Time{}, time.Time{}
	// The stacks stay: the bag may be sent before the character is named.
	h.fishEating.meal, h.fishEating.rest = fishMeal{}, 0
}

// GetTotalFame returns the cumulative fame gained across all launches.
func (h *AlbionHandler) GetTotalFame() int64 {
	return h.stats.fameNow()
}

// GetTotalSilver returns the cumulative silver looted across all launches.
func (h *AlbionHandler) GetTotalSilver() int64 {
	return h.stats.silverNow()
}

// GetTotalRespec returns the cumulative combat fame credits gained across all launches.
func (h *AlbionHandler) GetTotalRespec() int64 {
	return h.stats.respecNow()
}

// GetTotalRespecSilver returns the cumulative silver spent on auto-respec across all launches.
func (h *AlbionHandler) GetTotalRespecSilver() int64 {
	return h.stats.respecSilverNow()
}

// TotalStats is a point-in-time snapshot of the cumulative long-term counters
// and their time-bucketed breakdowns, used to hydrate the UI on startup. The
// scalar fields are absolute totals read atomically; Daily and Hourly are
// deep-copied so callers cannot mutate shared state.
type TotalStats struct {
	Fame         int64
	Silver       int64
	Respec       int64
	RespecSilver int64
	Kills        int64
	Deaths       int64
	Loot         int64
	Daily        map[string]StatValues // key: "2006-01-02"
	Hourly       map[string]StatValues // key: "2006-01-02T15"
	Since        string                // local day of the first gain; empty when unknown
}

// TotalSnapshot returns the current cumulative long-term counters. Safe to
// call concurrently with event processing.
func (h *AlbionHandler) TotalSnapshot() TotalStats {
	return h.readTotalStats()
}

// CurrentStats is what a frontend shows, taken at a single moment: a gain is
// in all three values or in none.
type CurrentStats struct {
	// Session is what was gained since launch, across every server region
	// visited. It is never persisted, and restoring or resetting persisted
	// state does not change it.
	Session StatValues
	// Today is the current day's bucket, zero when the day has none.
	Today StatValues
	// Total is the cumulative long-term total.
	Total StatValues
	// Since is the local day Total began, "2006-01-02". Empty when unknown.
	Since string
}

// CurrentStats returns the stats to display. TotalSnapshot remains the
// full-copy API for persistence. now should use the same location convention
// as bucket writes (production: local on both sides).
func (h *AlbionHandler) CurrentStats(now time.Time) CurrentStats {
	return h.stats.current(now)
}

// readTotalStats is the single source of truth for reading the seven
// cumulative counters into a consistent TotalStats snapshot.
func (h *AlbionHandler) readTotalStats() TotalStats {
	return h.stats.snapshot()
}

// applyTotalStats is the single source of truth for writing the seven
// cumulative counters from a TotalStats (the inverse of readTotalStats).
func (h *AlbionHandler) applyTotalStats(s TotalStats) {
	h.stats.apply(s)
}

// totalStatsFile is the on-disk JSON representation of TotalStats. The
// Version field tracks additive schema migrations; missing fields in an old
// file default to zero (scalars) or empty (maps) via encoding/json.
//
// Version history:
//   - 1: cumulative scalar counters only.
//   - 2: added Daily and Hourly time-bucketed maps (#112).
//
// NOTE: the on-disk filename stays "session-stats.json" (see cmd/tui/main.go)
// so existing files written by earlier versions keep loading. Only the Go
// type/identifier was renamed (session* → total*) when daily/hourly bucketing
// landed (#112).
type totalStatsFile struct {
	Version      int                   `json:"version"`
	Fame         int64                 `json:"fame"`
	Silver       int64                 `json:"silver"`
	Respec       int64                 `json:"respec"`
	RespecSilver int64                 `json:"respec_silver"`
	Kills        int64                 `json:"kills"`
	Deaths       int64                 `json:"deaths"`
	Loot         int64                 `json:"loot"`
	Daily        map[string]StatValues `json:"daily,omitempty"`
	Hourly       map[string]StatValues `json:"hourly,omitempty"`
	Since        string                `json:"since,omitempty"`
	SavedAt      time.Time             `json:"saved_at"`
}

// totalStatsVersion is the current on-disk schema version for total stats.
const totalStatsVersion = 2

// SaveTotalStats persists the cumulative long-term counters and their
// daily/hourly buckets to path as JSON using an atomic write (tmp + rename).
func (h *AlbionHandler) SaveTotalStats(path string) error {
	s := h.readTotalStats()
	f := totalStatsFile{
		Version:      totalStatsVersion,
		Fame:         s.Fame,
		Silver:       s.Silver,
		Respec:       s.Respec,
		RespecSilver: s.RespecSilver,
		Kills:        s.Kills,
		Deaths:       s.Deaths,
		Loot:         s.Loot,
		Daily:        s.Daily,
		Hourly:       s.Hourly,
		Since:        s.Since,
		SavedAt:      h.nowFunc(),
	}
	return storage.Save(path, f)
}

// LoadTotalStats restores the cumulative long-term counters and buckets from
// path. A missing file leaves counters at zero (first run). A corrupt file is
// returned as err and leaves the counters unchanged. The schema is additive:
// a v1 file (no daily/hourly) loads with empty buckets, and unknown fields in
// a newer file default to zero/empty.
func (h *AlbionHandler) LoadTotalStats(path string) error {
	f, err := storage.Load[totalStatsFile](path)
	if err != nil {
		return err
	}
	h.applyTotalStats(TotalStats{
		Fame:         f.Fame,
		Silver:       f.Silver,
		Respec:       f.Respec,
		RespecSilver: f.RespecSilver,
		Kills:        f.Kills,
		Deaths:       f.Deaths,
		Loot:         f.Loot,
		Daily:        f.Daily,
		Hourly:       f.Hourly,
		Since:        f.Since,
	})
	return nil
}

// firstFameWindow is how long events with the first total still belong to it.
// The gains of one craft arrive together; the repeat the game sends of a
// refining run came about 250 ms later.
const firstFameWindow = 100 * time.Millisecond

// firstFame is the first gain after the fame baseline was unset. There is no
// earlier total to compare with, so it relies on the gains the game reports.
type firstFame struct {
	before int64 // total without the gains seen so far, in FixPoint
	least  int64 // total saved by an earlier run, which before cannot go under
	at     time.Time
}

// handleUpdateFame handles fame events: [1] is the total fame and [2] the gain,
// both in FixPoint. Some events carry only the total.
//
// The gain is how much the total grew since the last event, because the
// reported one is not reliable: a craft with several qualities sends one event
// per quality, all with the final total, a refining run may be sent twice, and
// eating a fish reports a gain that is not part of the total.
func (h *AlbionHandler) handleUpdateFame(params photon.Params) {
	if params == nil {
		return
	}
	total := getInt64(params, 1)
	// A total under 100 fame is an event with a similar structure but another
	// purpose.
	if total < 1000000 {
		return
	}
	reported := reportedFame(params)
	// A tome of insight gives fame to the equipped items: [7] is the tome, and the
	// total stays.
	hasTome, grown := number(params, 7) > 0, reported
	if hasTome {
		grown = 0
	}

	now := h.nowFunc()
	h.fameMu.Lock()
	h.identifyByFame(max(0, total-grown) / 10000)
	from, to := h.followFameLocked(total, grown, now)
	// Both are cut to whole fame before the subtraction, so fractions of a
	// gain add up instead of being lost.
	gained := to/10000 - from/10000
	// The chat shows the fame of a tome, so it counts for the session and the run, but
	// not for the history of the character, which follows the total.
	tome := hasTome && to == from && total == h.totalFame.Load()
	if tome {
		gained = reported / 10000
	}
	if to > from { // the event is about this character
		h.lastGrowth = now
		h.setLocalObject(params)
	} else if !tome {
		h.mealFameLocked(total, reported, now)
		h.objectiveFameLocked(total, reported, now)
	}
	if gained <= 0 {
		h.fameMu.Unlock()
		return
	}
	h.stats.addFame(gained, now)
	if !tome {
		h.typeGainLocked(params, total, gained, now)
	}
	// Read before another device can add its own gain.
	data := &FameEventData{
		Gained:  gained,
		Total:   total / 10000,
		AllTime: h.stats.fameNow(),
		Daily:   h.stats.dailyValueNow(now, "fame"),
	}
	h.fameMu.Unlock()
	h.notifyEvent("fame", "", data)
}

// reportedFame returns the gain a fame event reports, in FixPoint. The value in
// [2] is without two bonuses: premium adds half of it when [5] is set, and [10]
// is the fame from an insight satchel. StatisticsAnalysis reads them this way;
// we have no recording of a premium character yet.
func reportedFame(params photon.Params) int64 {
	gain, _ := params.GetAny(2)
	reported := max(0, toInt64(gain))
	if getBool(params, 5) {
		reported += reported / 2
	}
	satchel, _ := params.GetAny(10)
	return reported + max(0, toInt64(satchel))
}

// followFameLocked moves the baseline to total and records it in the history. It
// returns the fame values between which the character gained, equal when the
// event brings nothing new. Caller must hold h.fameMu.
func (h *AlbionHandler) followFameLocked(total, reported int64, now time.Time) (from, to int64) {
	prev := h.totalFame.Load()
	before := max(0, total-reported)
	player := h.GetLocalPlayer()
	switch {
	case prev == 0:
		// The gain cannot be more than the growth since the saved total.
		saved := h.fameHistory.total(player)
		if total/10000 < saved {
			return total, total // not this character's
		}
		before = max(before, saved*10000)
		h.totalFame.Store(total)
		h.firstFame = firstFame{before: before, least: saved * 10000}
		if reported > 0 {
			h.firstFame.at = now
		}
		h.fameHistory.record(player, before/10000, total/10000, now)
		return before, total
	case total > prev: // a lower total is not this character's
		h.totalFame.Store(total)
		h.firstFame = firstFame{}
		h.fameHistory.record(player, before/10000, total/10000, now)
		return prev, total
	case total == prev && !h.firstFame.at.IsZero() && now.Sub(h.firstFame.at) < firstFameWindow:
		// Another gain of the first total.
		to = h.firstFame.before
		from = max(h.firstFame.least, to-reported)
		h.firstFame.before = from
		h.fameHistory.extendFirst(player, to/10000-from/10000)
		return from, to
	}
	return total, total
}

// toInt64 converts an interface{} to int64
func toInt64(val interface{}) int64 {
	switch v := val.(type) {
	case int64:
		return v
	case int32:
		return int64(v)
	case int16:
		return int64(v)
	case int:
		return int64(v)
	case uint8:
		return int64(v)
	case float32:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}

// handleOtherGrabbedLoot handles when another player loots something
func (h *AlbionHandler) handleOtherGrabbedLoot(params photon.Params) {
	// Parameter 1: Looted from
	lootedFrom := getString(params, 1)

	// Parameter 2: Looted by
	lootedBy := getString(params, 2)

	// Parameter 3: Is silver
	isSilver := getBool(params, 3)

	if isSilver {
		// Decode key 5 once: the int64 read is the silver amount; the
		// redundant int32 quantity read would re-decode the same blob.
		silverAmountRaw := getInt64(params, 5)
		// Silver also uses FixPoint format (divide by 10000)
		silverAmount := int64(math.Floor(float64(silverAmountRaw) / 10000.0))

		// Only silver looted by the local player counts toward the session total.
		// The event is still notified (so other players' loot stays visible in the
		// log), but it is excluded from the running total when looted by someone
		// else. Before the local player is known (local == ""), nothing is
		// counted to avoid inflating the session with other players' loot.
		local := h.GetLocalPlayer()
		counted := local != "" && lootedBy == local
		if counted {
			h.stats.addSilver(silverAmount, h.nowFunc())
		}
		// Message formatting is now handled by the frontend (TUI)
		// We just pass the raw data
		h.notifySilver(&SilverEventData{
			Amount:     silverAmount,
			Total:      h.stats.silverNow(),
			LootedBy:   lootedBy,
			LootedFrom: lootedFrom,
			Counted:    counted,
			Daily:      h.stats.dailyValueNow(h.nowFunc(), "silver"),
		}, number(params, 0))
	} else {
		// Parameter 4: Item ID; Parameter 5: Quantity (item path only).
		itemID, quantity := int32(number(params, 4)), int32(number(params, 5))

		// Try to get item name from database
		itemName, uniqueName := fmt.Sprintf("Item#%d", itemID), ""
		if db := h.itemDB.Load(); db != nil && db.IsLoaded() {
			itemName = db.GetItemName(itemID)
			if item, ok := db.GetByID(int(itemID)); ok {
				uniqueName = item.UniqueName
			}
		}

		// This is what others take. The items of the player do not come here, and
		// takeLocked counts them.
		h.addOthersLoot(int64(itemID), int64(quantity), lootedFrom, lootedBy)
		// Message formatting is now handled by the frontend (TUI)
		h.notifyEvent("loot", "", &LootEventData{
			LootedBy:   lootedBy,
			ItemName:   itemName,
			UniqueName: uniqueName,
			Quantity:   quantity,
			LootedFrom: lootedFrom,
		})
	}
}

// handleKilledPlayer handles player kill events.
//
// EventKilledPlayer (163) is only ever delivered to the local player when they are
// the killer, and it carries no victim identifier. When the local player kills
// someone, the server delivers it redundantly alongside EventDied. Because it has
// no distinguishable payload, it cannot be deduped per-kill.
//
// Kill counting is therefore owned by handleDied (EventDied carries both victim and
// killer names, so distinct kills are distinguishable and can be deduped correctly).
// This handler is intentionally a no-op.
func (h *AlbionHandler) handleKilledPlayer(params photon.Params) {
	// No-op: see method comment. Kills are counted via EventDied. Emit a debug
	// signal so the receipt of this event stays traceable in debug mode.
	h.debugNotify("EventKilledPlayer received (counted via EventDied)", nil)
}

// isDuplicateDeath reports whether the given death signature was already seen
// within deathDedupWindow. Otherwise it records the signature and returns false.
// Expired entries are purged at most once per dedup window (lazy cleanup) to
// avoid O(n) iteration on every call during high-frequency combat (e.g., ZvZ).
func (h *AlbionHandler) isDuplicateDeath(key string) bool {
	now := h.nowFunc()

	h.deathsMu.Lock()
	defer h.deathsMu.Unlock()

	if now.Sub(h.lastDeathsPurge) >= h.deathDedupWindow {
		cutoff := now.Add(-h.deathDedupWindow)
		for k, t := range h.recentDeaths {
			if t.Before(cutoff) {
				delete(h.recentDeaths, k)
			}
		}
		h.lastDeathsPurge = now
	}

	if _, ok := h.recentDeaths[key]; ok {
		return true
	}
	h.recentDeaths[key] = now
	return false
}

// handleDied handles death events.
//
// EventDied (164) is a world broadcast delivered once when other players die, but
// delivered redundantly (multiple copies within the same second) when the local
// player is the killer. We dedup by a (victim, killer) signature so each death is
// processed exactly once.
//
// This handler is the single source of truth for both kills and deaths:
//   - a kill is counted when the local player is the killer;
//   - a death is counted when the local player is the victim.
func (h *AlbionHandler) handleDied(params photon.Params) {
	victim := getString(params, 2)
	killer := getString(params, 10)

	local := h.GetLocalPlayer()
	now := h.nowFunc()

	// Dedup redundant copies of the same death. The server delivers EventDied
	// multiple times when the local player is the killer. Only apply dedup in
	// that case — for other deaths each EventDied is a distinct event, and
	// applying dedup before the local player is known would consume the dedup
	// window and permanently lose a legitimate kill.
	if local != "" && killer == local {
		key := victim + "\x00" + killer // use raw victim name (before "Someone" default)
		if h.isDuplicateDeath(key) {
			return
		}
	}

	// Default display name for anonymous victims
	if victim == "" {
		victim = "Someone"
	}

	isLocalKill := local != "" && killer == local
	isLocalDeath := local != "" && victim == local

	// Resolve the zone display string only when this event will be logged
	// (local player is the killer or the victim). Nearby deaths take neither
	// branch, so they never pay for DisplayString. A self-kill (which hits
	// both branches) resolves it exactly once.
	var zone string
	if isLocalKill || isLocalDeath {
		zone = h.GetCurrentZone().DisplayString()
	}

	// Count a kill when the local player is the killer.
	if isLocalKill {
		h.stats.addKill(now)
		h.notifyEvent("kill", "", &KillEventData{
			TotalKills: h.stats.killsNow(),
		})
		// Append the kill to the persisted log. Only events involving the
		// local player are logged (mirrors the reference), so this is the
		// sole capture point for kills.
		h.appendKillDeath(KillDeathLogEntry{
			Type:      KillTypeKill,
			Timestamp: now,
			Victim:    victim,
			Killer:    local,
			Local:     local,
			Zone:      zone,
		})
	}

	// Count a death only when the local player is the victim.
	if isLocalDeath {
		h.stats.addDeath(now)
		// Append the local player's death to the persisted log. Note: a
		// self-kill (suicide, where killer == victim == local) lands in the
		// log as both a kill and a death entry — matches the reference,
		// which would receive the same event from both /topkills and /deaths.
		h.appendKillDeath(KillDeathLogEntry{
			Type:      KillTypeDeath,
			Timestamp: now,
			Victim:    victim,
			Killer:    killer,
			Local:     local,
			Zone:      zone,
		})
	}

	// Emit a death event for the local player's death or for nearby deaths
	// (neither party is the local player). Skip when the local player is the
	// killer — the kill event already covers it and avoids a duplicate entry.
	if !isLocalKill {
		h.notifyEvent("death", "", &DeathEventData{
			Victim:      victim,
			Killer:      killer,
			TotalDeaths: h.stats.deathsNow(),
		})
	}
}

// handleUpdateReSpecPoints handles combat fame credit (respec) gain events
// Event #84: server sends credits gained and silver paid for auto-respec
func (h *AlbionHandler) handleUpdateReSpecPoints(params photon.Params) {
	gainedReSpec := getInt64(params, 2)
	if gainedReSpec <= 0 {
		return
	}

	paidSilver := getInt64(params, 3)

	gainedVal := int64(math.Floor(float64(gainedReSpec) / 10000.0))
	silverVal := int64(math.Floor(float64(paidSilver) / 10000.0))
	if total, ok := reSpecTotal(params, 0); ok {
		// From the total, so that the fractions of many gains are not lost.
		gainedVal = total/10000 - (total-gainedReSpec)/10000
		h.fameMu.Lock() // a server switch must not happen halfway
		h.fameHistory.recordReSpec(h.GetLocalPlayer(), total/10000, gainedVal, silverVal, h.nowFunc())
		h.fameMu.Unlock()
	}

	h.stats.addRespec(gainedVal, h.nowFunc())
	// Respect can be free (premium, or when the credit pool incurs no silver
	// cost), so paidSilver is frequently zero. Skip the lock + bucket write in
	// that case — adding zero would be a no-op but still acquire the write lock.
	if silverVal > 0 {
		h.stats.addRespecSilver(silverVal, h.nowFunc())
	}

	h.notifyEvent("respec", "", &RespecEventData{
		Gained:      gainedVal,
		PaidSilver:  silverVal,
		Total:       h.stats.respecNow(),
		TotalSilver: h.stats.respecSilverNow(),
		Daily:       h.stats.dailyValueNow(h.nowFunc(), "respec"),
	})
}

// classifyRunFromUniqueName extracts mode and faction from a shrine/chest
// uniqueName and updates the active run lazily. Shared by shrine and chest
// handlers since both follow the same classification path.
func (h *AlbionHandler) classifyRunFromUniqueName(uniqueName string) {
	if uniqueName == "" {
		return
	}
	mode := ClassifyDungeonMode(uniqueName)
	faction := ClassifyDungeonFaction(uniqueName)
	if mode != DungeonModeUnknown {
		h.UpdateActiveRunMode(mode)
	}
	if faction != "" {
		h.UpdateActiveRunFaction(faction)
	}
}

// handleNewShrine handles EventNewShrine (code 396). The shrine uniqueName
// (param[3]) is used for lazy dungeon mode classification.
func (h *AlbionHandler) handleNewShrine(params photon.Params) {
	uniqueName := getString(params, 3)
	if h.debug.Load() {
		h.debugNotify(fmt.Sprintf("NewShrine uniqueName=%q", uniqueName), nil)
	}
	h.classifyRunFromUniqueName(uniqueName)
}

// handleNewLootChest handles EventNewLootChest (code 392). The chest uniqueName
// (param[3]) is used for lazy dungeon mode + faction classification.
func (h *AlbionHandler) handleNewLootChest(params photon.Params) {
	uniqueName := getString(params, 3)
	if h.debug.Load() {
		h.debugNotify(fmt.Sprintf("NewLootChest uniqueName=%q", uniqueName), nil)
	}
	h.classifyRunFromUniqueName(uniqueName)
}

// handleNewMob handles EventNewMob (code 123). The mob index (param[1]) is used
// for the tier and the faction of the dungeon, via the mob database.
func (h *AlbionHandler) handleNewMob(params photon.Params) {
	mobIndex := int(getInt32(params, 1))
	if mobIndex == 0 {
		return
	}
	h.handleWisp(params)
	mobs := h.mobDB.Load()
	tier := mobs.GetRandomDungeonMobTier(mobIndex)
	if h.debug.Load() {
		h.debugNotify(fmt.Sprintf("NewMob index=%d tier=%d", mobIndex, tier), nil)
	}
	if tier >= 0 {
		h.UpdateActiveRunTier(tier)
	}
	h.updateFromMob(mobs.RandomDungeonMode(mobIndex), mobs.RandomDungeonLevel(mobIndex, number(params, 14)))
	if faction := mobs.RandomDungeonFaction(mobIndex); faction != "" {
		h.UpdateActiveRunFaction(faction)
	}
}

// Helper functions to extract typed values from parameters
func getInt64(params photon.Params, key byte) int64 {
	if params == nil {
		return 0
	}
	if val, ok := params.GetAny(key); ok {
		switch v := val.(type) {
		case int64:
			return v
		case int32:
			return int64(v)
		case int16:
			return int64(v)
		case int:
			return int64(v)
		}
	}
	return 0
}

func getInt32(params photon.Params, key byte) int32 {
	if params == nil {
		return 0
	}
	if val, ok := params.GetAny(key); ok {
		switch v := val.(type) {
		case int32:
			return v
		case int64:
			return int32(v)
		case int16:
			return int32(v)
		case int:
			return int32(v)
		}
	}
	return 0
}

func getString(params photon.Params, key byte) string {
	if params == nil {
		return ""
	}
	if val, ok := params.GetAny(key); ok {
		if str, ok := val.(string); ok {
			return str
		}
	}
	return ""
}

func getBool(params photon.Params, key byte) bool {
	if params == nil {
		return false
	}
	if val, ok := params.GetAny(key); ok {
		if b, ok := val.(bool); ok {
			return b
		}
	}
	return false
}

// hasParam reports whether key is present in params. For the built-in
// implementations it answers without decoding the value, so presence-only
// checks (e.g. zone dungeon info) do not pay a full materialization.
func hasParam(params photon.Params, key byte) bool {
	if params == nil {
		return false
	}
	var list photon.Parameters
	switch p := params.(type) {
	case *photon.Parameters:
		if p == nil {
			return false
		}
		list = *p
	case photon.Parameters:
		list = p
	case photon.MapParams:
		_, ok := p[key]
		return ok
	default:
		_, ok := params.GetAny(key)
		return ok
	}
	for _, param := range list {
		if param.ID == key {
			return true
		}
	}
	return false
}

// getFloatPair extracts a 2-element numeric array (X, Y) from params.GetAny(key).
// Handles the array encodings the photon decoder may produce for a world
// position: []interface{}, []float32, []float64, []int, []int32, []int64.
// Returns ok=false when the key is missing, not an array, or has fewer than 2
// elements. Mirrors the reference ParseWorldPosition acceptance policy.
func getFloatPair(params photon.Params, key byte) (x, y float64, ok bool) {
	if params == nil {
		return 0, 0, false
	}
	val, found := params.GetAny(key)
	if !found {
		return 0, 0, false
	}

	switch arr := val.(type) {
	case []interface{}:
		if len(arr) < 2 {
			return 0, 0, false
		}
		x, okX := toFloat(arr[0])
		y, okY := toFloat(arr[1])
		return x, y, okX && okY
	case []float32:
		if len(arr) < 2 {
			return 0, 0, false
		}
		return float64(arr[0]), float64(arr[1]), true
	case []float64:
		if len(arr) < 2 {
			return 0, 0, false
		}
		return arr[0], arr[1], true
	case []int:
		if len(arr) < 2 {
			return 0, 0, false
		}
		return float64(arr[0]), float64(arr[1]), true
	case []int32:
		if len(arr) < 2 {
			return 0, 0, false
		}
		return float64(arr[0]), float64(arr[1]), true
	case []int64:
		if len(arr) < 2 {
			return 0, 0, false
		}
		return float64(arr[0]), float64(arr[1]), true
	}
	return 0, 0, false
}

// toFloat coerces a numeric interface{} value to float64.
func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// floats reads one number with fractions, or a list of them.
func floats(params photon.Params, key byte) []float64 {
	if params == nil {
		return nil
	}
	v, _ := params.GetAny(key)
	var out []float64
	add := func(v interface{}) {
		n, _ := toFloat(v) // 0 keeps the place of what is not a number
		out = append(out, n)
	}
	switch v := v.(type) {
	case []float32:
		for _, n := range v {
			add(n)
		}
	case []float64:
		return slices.Clone(v)
	case []interface{}:
		for _, n := range v {
			add(n)
		}
	case float32, float64:
		add(v)
	}
	return out
}

// dumpParams renders a parameter table as a compact, key-sorted string for debug
// logging. Byte slices and large arrays are truncated to keep output readable.
func dumpParams(params photon.Params) string {
	if params == nil {
		return "{}"
	}
	// Single pass: collect the last value per ID (matching GetAny's
	// last-match rule for duplicate IDs) instead of scanning the table
	// once per key.
	values := make(map[byte]interface{})
	params.Range(func(id byte, value any) {
		values[id] = value
	})
	keys := make([]byte, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		s := fmt.Sprintf("%v", values[k])
		if len(s) > 40 {
			s = s[:37] + "..."
		}
		parts = append(parts, fmt.Sprintf("[%d]=%s", k, s))
	}
	return "{" + strings.Join(parts, " ") + "}"
}
