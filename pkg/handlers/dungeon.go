package handlers

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

// DungeonCloseTimeout is how long the entrance stays open for other players after we
// went in. The run itself goes on until we leave.
const DungeonCloseTimeout = 90 * time.Second

// maxDungeonRuns caps the in-memory run history. Older runs are trimmed when
// the cap is exceeded.
const maxDungeonRuns = 500

// inGameMobIndexOffset matches the reference MobsData.InGameMobIndexOffset (16).
// The mob index sent by the server is offset by this amount relative to the
// position in the game's list of mobs.
const inGameMobIndexOffset = 16

// DungeonMode is the kind of a run. The numbers are saved, so new ones go last.
type DungeonMode int

const (
	DungeonModeUnknown DungeonMode = iota
	DungeonModeSolo
	DungeonModeStandard // group / veteran
	DungeonModeAvalon
	DungeonModeCorrupted
	DungeonModeHellGate
	DungeonModeAbyssalDepths
	DungeonModeExpedition
	DungeonModeMists
	DungeonModeMistsDungeon
	DungeonModeAncientLands
	DungeonModeStatic
)

// dungeonModes has the maps that are a run, and the kind of it when the map tells.
var dungeonModes = map[MapType]DungeonMode{
	MapTypeRandomDungeon:    DungeonModeUnknown, // what is in it tells
	MapTypeCorruptedDungeon: DungeonModeCorrupted,
	MapTypeHellGate:         DungeonModeHellGate,
	MapTypeAbyssalDepths:    DungeonModeAbyssalDepths,
	MapTypeExpedition:       DungeonModeExpedition,
	MapTypeMists:            DungeonModeMists,
	MapTypeMistsDungeon:     DungeonModeMistsDungeon,
	MapTypeAncientLands:     DungeonModeAncientLands,
	MapTypeStaticDungeon:    DungeonModeStatic,
}

// HasEntrance tells whether players enter by an entrance in the open world, which may
// close while the run goes on. In the other modes the map itself closes, but for a static
// dungeon, which never does.
func (m DungeonMode) HasEntrance() bool { return m <= DungeonModeAvalon }

// hasFloors tells whether a run goes on in another map of the same type. In the other
// types each map is a run of its own.
func (m MapType) hasFloors() bool {
	return m == MapTypeRandomDungeon || m == MapTypeAbyssalDepths || m == MapTypeExpedition || m == MapTypeStaticDungeon
}

// String returns a short label for the dungeon mode.
func (m DungeonMode) String() string {
	switch m {
	case DungeonModeSolo:
		return "Solo"
	case DungeonModeStandard:
		return "Group"
	case DungeonModeAvalon:
		return "Avalon"
	case DungeonModeCorrupted:
		return "Corrupted"
	case DungeonModeHellGate:
		return "HellGate"
	case DungeonModeAbyssalDepths:
		return "Abyssal"
	case DungeonModeExpedition:
		return "Expedition"
	case DungeonModeMists:
		return "Mists"
	case DungeonModeMistsDungeon:
		return "MistsDungeon"
	case DungeonModeAncientLands:
		return "AncientLands"
	case DungeonModeStatic:
		return "Static"
	default:
		return "Unknown"
	}
}

// RunStatus tracks the lifecycle of a dungeon run.
type RunStatus int

const (
	RunStatusActive RunStatus = iota
	RunStatusDone             // player exited normally
	// RunStatusIncomplete is of a run whose end was not seen, since the app closed
	// first. Runs of older versions have it too: those counted only 90 seconds.
	RunStatusIncomplete
)

// String returns a short label for the run status.
func (s RunStatus) String() string {
	switch s {
	case RunStatusActive:
		return "Active"
	case RunStatusDone:
		return "Done"
	case RunStatusIncomplete:
		return "Incomplete"
	default:
		return "Unknown"
	}
}

// DungeonRun is one dungeon, or other content with a map of its own, from entry to exit.
//
// JSON tags pin the on-disk field names so the persisted format is stable and
// additive-only (new fields default to zero when reading old files). The
// unexported snap* fields below are runtime-only (delta computation) and are
// automatically excluded from serialization by encoding/json.
type DungeonRun struct {
	EnteredAt time.Time   `json:"entered_at"`
	ExitedAt  time.Time   `json:"exited_at"` // zero while active
	Mode      DungeonMode `json:"mode"`
	Faction   string      `json:"faction"` // "", Keeper, Heretic, Morgana, Undead, Avalon
	Tier      int         `json:"tier"`    // -1 unknown; 0-7 (mob tier - 1 per reference)
	Level     int         `json:"level"`   // -1 unknown; 0-4
	Status    RunStatus   `json:"status"`
	CloseAt   time.Time   `json:"close_at"` // when the entrance closes, or the map if the mode has no entrance, zero if unknown or never

	// What was gained in the run.
	Fame         int64 `json:"fame"`
	Silver       int64 `json:"silver"` // without that of opened bags, which are loot
	Respec       int64 `json:"respec"`
	RespecSilver int64 `json:"respec_silver"`
	Kills        int   `json:"kills"`
	Deaths       int   `json:"deaths"`
	Loot         int   `json:"loot"`
	// LootValue is the game's estimate for that loot at the time, in ten-thousandths of
	// silver. LootUnvalued are the items it leaves out, since the game told no value.
	LootValue    int64 `json:"loot_value,omitempty"`
	LootUnvalued int64 `json:"loot_unvalued,omitempty"`
	// BlackMarketGain is how much more than in LootValue the items that are worth more on
	// the Black Market would give there.
	BlackMarketGain int64 `json:"black_market_gain,omitempty"`
	// OthersLoot is what the rest of the party took near the player. It is nil in the runs
	// of older versions, which did not count it.
	OthersLoot *RunLoot `json:"others_loot,omitempty"`

	// Points are the gains of each kind, in ten-thousandths as in the points history.
	// Only the kinds that were gained are there.
	Points map[PointKind]int64 `json:"points,omitempty"`

	// Greater and Rarity tell which Mists it was. Rarity is empty when it is not known,
	// and in other content.
	Greater bool   `json:"greater,omitempty"`
	Rarity  string `json:"rarity,omitempty"`
	// Difficulty is the one that the player chose for a Corrupted Dungeon, or Duo or Trio
	// in the Abyssal Depths, empty when it is not known.
	Difficulty string `json:"difficulty,omitempty"`

	// Dungeon is the index of the first map of a static dungeon, empty in other content.
	Dungeon string `json:"dungeon,omitempty"`

	Map string `json:"map,omitempty"` // index of the map with the entrance, if known
	// Floors are the ones the player was on, 0 in the runs of older versions.
	Floors int `json:"floors,omitempty"`
	// Chests are the ones that the player opened, in that order.
	Chests []RunChest `json:"chests,omitempty"`
	Party  int        `json:"party,omitempty"` // most players in the party at once, 1 without one

	// Snapshot of session counters at entry (internal, for delta computation).
	// These unexported fields are NOT serialized; restored runs always have
	// Status != Active, so no delta computation is needed after load.
	snapFame         int64
	floors           map[string]bool // by the index of their map
	modeFromMob      bool            // a chest or shrine knows better
	sawEntry         bool            // EnteredAt is when the player came in, not noticeInside
	tierAt           time.Time       // when a mob last raised the tier
	tierBefore       int             // the tier before that
	snapSilver       int64
	snapRespec       int64
	snapRespecSilver int64
	snapKills        int
	snapDeaths       int
	snapLoot         int
}

// RunLoot adds up what others took in a run, like the loot of the player.
type RunLoot struct {
	Items    int64 `json:"items"`
	Value    int64 `json:"value,omitempty"` // in ten-thousandths of silver
	Unvalued int64 `json:"unvalued,omitempty"`
}

// Duration returns the effective run duration. For active runs this is
// time-since-entry; for completed runs it's exit-minus-entry.
func (r *DungeonRun) Duration(now time.Time) time.Duration {
	end := r.ExitedAt
	if end.IsZero() {
		end = now
	}
	return end.Sub(r.EnteredAt)
}

// --- Classification helpers (Phase 2a/2b) ---

// ClassifyDungeonMode determines the dungeon mode from a shrine or loot chest
// uniqueName. Mirrors DungeonData.GetDungeonMode from the reference project.
func ClassifyDungeonMode(uniqueName string) DungeonMode {
	upper := strings.ToUpper(uniqueName)
	switch {
	case strings.Contains(upper, "GENERAL_SHRINE_COMBAT_BUFF"):
		return DungeonModeSolo
	case strings.Contains(upper, "_SOLO_"):
		return DungeonModeSolo
	case strings.Contains(upper, "_VETERAN_"), strings.Contains(upper, "_HALLOWEEN"):
		return DungeonModeStandard
	case strings.Contains(upper, "AVALON"):
		return DungeonModeAvalon
	case strings.Contains(upper, "CORRUPTED"):
		return DungeonModeCorrupted
	case strings.Contains(upper, "HELL_"), strings.Contains(upper, "HELLGATE"):
		return DungeonModeHellGate
	case strings.Contains(upper, "HD_SHRINE_WRATH_BUFF"):
		return DungeonModeAbyssalDepths
	}
	return DungeonModeUnknown
}

// ClassifyDungeonFaction determines the dungeon faction from a shrine, loot
// chest, or mob uniqueName. Mirrors DungeonData.GetFaction from the reference.
func ClassifyDungeonFaction(uniqueName string) string {
	upper := strings.ToUpper(uniqueName)
	switch {
	case strings.Contains(upper, "KEEPER"):
		return "Keeper"
	case strings.Contains(upper, "HERETIC"):
		return "Heretic"
	case strings.Contains(upper, "MORGANA"):
		return "Morgana"
	case strings.Contains(upper, "UNDEAD"):
		return "Undead"
	case strings.Contains(upper, "AVALON"):
		return "Avalon"
	}
	return ""
}

// --- Mob database (Phase 2b) ---

// mobEntry holds the fields needed for tier classification.
type mobEntry struct {
	UniqueName string
	Tier       int
	Health     int
}

// MobDatabase maps server mob indices to mob data for tier classification.
// The index is the position in the game's list + InGameMobIndexOffset.
type MobDatabase struct {
	mobs   []mobEntry
	health gamedata.MobHealth
	loaded bool
}

// randomDungeonMob returns a common mob of random dungeons by its server index. The
// others, such as bosses and what they summon, do not follow the same rules.
func (db *MobDatabase) randomDungeonMob(mobIndex int) (mobEntry, bool) {
	if db == nil {
		return mobEntry{}, false
	}
	i := mobIndex - inGameMobIndexOffset
	if i < 0 || i >= len(db.mobs) || !isReliableRandomDungeonTierMob(db.mobs[i]) {
		return mobEntry{}, false
	}
	return db.mobs[i], true
}

// RandomDungeonLevel returns the level of a random dungeon from the health of one of
// its mobs, or -1 when it does not tell. The game multiplies the health in its files by
// the level of the dungeon and by the danger of the map outside.
func (db *MobDatabase) RandomDungeonLevel(mobIndex int, maxHealth int64) int {
	mob, ok := db.randomDungeonMob(mobIndex)
	if !ok {
		return -1
	}
	found := -1
	for level, byLevel := range db.health.Levels {
		for _, byZone := range db.health.Zones {
			if math.Abs(float64(mob.Health)*byLevel*byZone-float64(maxHealth)) > 1 { // cut to a whole number
				continue
			}
			if found >= 0 && found != level {
				return -1 // too little health to tell them apart
			}
			found = level
		}
	}
	return found
}

// RandomDungeonMode returns the kind of random dungeon that a mob is of. Those of the
// group ones are named VETERAN, and those of the solo ones have no such mark.
func (db *MobDatabase) RandomDungeonMode(mobIndex int) DungeonMode {
	mob, ok := db.randomDungeonMob(mobIndex)
	if !ok {
		return DungeonModeUnknown
	}
	name := strings.ToUpper(mob.UniqueName)
	switch faction := ClassifyDungeonFaction(name); {
	case faction == "Avalon":
		return DungeonModeAvalon
	case strings.Contains(name, "_VETERAN"):
		return DungeonModeStandard
	case faction == "" || strings.Contains(name, "_ELITE"):
		return DungeonModeUnknown
	}
	return DungeonModeSolo
}

// GetRandomDungeonMobTier looks up a mob by server index and returns its
// dungeon tier (mob.Tier - 1) if the mob is a reliable RD tier indicator.
// Returns -1 when the mob is not a reliable indicator or the index is out of
// range. Mirrors MobsData.GetRandomDungeonMobTierByIndex.
func (db *MobDatabase) GetRandomDungeonMobTier(mobIndex int) int {
	if mob, ok := db.randomDungeonMob(mobIndex); ok && db.loaded {
		return mob.Tier - 1
	}
	return -1
}

// RandomDungeonFaction returns the faction of a mob of random dungeons by its server
// index, and nothing for the mobs that have none there or are of another place.
func (db *MobDatabase) RandomDungeonFaction(mobIndex int) string {
	if db == nil {
		return ""
	}
	i := mobIndex - inGameMobIndexOffset
	if i < 0 || i >= len(db.mobs) || !strings.Contains(strings.ToUpper(db.mobs[i].UniqueName), "_MOB_RD_") {
		return ""
	}
	return ClassifyDungeonFaction(db.mobs[i].UniqueName)
}

// MistsMob tells whether a mob only lives in the Mists, and the tier of the map, or -1
// when it does not tell. In the recordings all enemies of a map have one tier, unlike its
// animals. The wisps that lead there are on the other maps.
func (db *MobDatabase) MistsMob(mobIndex int) (mists bool, tier int) {
	if db == nil {
		return false, -1
	}
	i := mobIndex - inGameMobIndexOffset
	if i < 0 || i >= len(db.mobs) {
		return false, -1
	}
	name := db.mobs[i].UniqueName
	if strings.Contains(name, "_ROAMING_MISTS_") || strings.Contains(name, "_CAMP_MISTS_") {
		return true, db.mobs[i].Tier - 1
	}
	return strings.Contains(name, "_MISTS_") && !strings.Contains(name, "_PORTAL_WISP"), -1
}

// AncientLandsMob tells whether a mob only lives in the Ancient Lands. In the recordings all
// the enemies there are such ones, but for what they summon.
func (db *MobDatabase) AncientLandsMob(mobIndex int) bool {
	return db.nameHas(mobIndex, "_MOB_DA_")
}

// AbyssalDepthsGroup tells for which size of group the Abyssal Depths of a mob are, Duo or
// Trio, or nothing for the mobs of other places. Who enters alone is in one of them too.
func (db *MobDatabase) AbyssalDepthsGroup(mobIndex int) string {
	switch {
	case !db.nameHas(mobIndex, "_MOB_HD_"):
		return ""
	case db.nameHas(mobIndex, "_TRIO"):
		return "Trio"
	}
	return "Duo"
}

func (db *MobDatabase) nameHas(mobIndex int, part string) bool {
	if db == nil {
		return false
	}
	i := mobIndex - inGameMobIndexOffset
	return i >= 0 && i < len(db.mobs) && strings.Contains(db.mobs[i].UniqueName, part)
}

// isReliableRandomDungeonTierMob mirrors MobsData.IsReliableRandomDungeonTierMob.
func isReliableRandomDungeonTierMob(mob mobEntry) bool {
	if mob.Tier < 1 || mob.Tier > 8 || mob.UniqueName == "" {
		return false
	}
	upper := strings.ToUpper(mob.UniqueName)
	if !strings.Contains(upper, "_MOB_RD_") {
		return false
	}
	return !strings.Contains(upper, "_BOSS") &&
		!strings.Contains(upper, "_MINIBOSS") &&
		!strings.Contains(upper, "_SUMMON") &&
		!strings.Contains(upper, "_UNATTACKABLE") &&
		!strings.Contains(upper, "_TRAP")
}

// --- Dungeon run lifecycle (Phase 1) ---

// EnterDungeon starts a new dungeon run. If a run is already active, it is
// closed (deltas computed, Status=Done) before the new run is created.
// Session counters are snapshotted for per-run delta attribution.
func (h *AlbionHandler) EnterDungeon(now time.Time) {
	h.enterDungeon(now, DungeonModeUnknown, "", "first")
}

// corruptedDifficulties are the names that the game shows, by the kinds of map in its
// corrupteddungeons.bin.
var corruptedDifficulties = map[string]string{
	"CORRUPTED_DUNGEON_BEGINNER":     "Hunter",
	"CORRUPTED_DUNGEON_INTERMEDIATE": "Stalker",
	"CORRUPTED_DUNGEON_PRO":          "Slayer",
}

// setDifficulty keeps the kind and the tier of a Corrupted Dungeon, which the game tells
// with its map, before the entry.
func (h *AlbionHandler) setDifficulty(kind string, tier int64) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil {
		return
	}
	if name := corruptedDifficulties[kind]; name != "" {
		r.Difficulty = name
	}
	if tier >= 1 && tier <= 8 {
		r.Tier = int(tier) - 1
	}
}

// noticeInside starts a run when the app was opened inside a dungeon of that type. The game
// only tells the map on the way in, but inside some types it sends messages that were
// never seen elsewhere. What came before the first one is not in the run.
func (h *AlbionHandler) noticeInside(mapType MapType) {
	if h.GetCurrentZone() == (ZoneInfo{}) {
		h.processZoneTransition(ZoneInfo{MapType: mapType})
	}
}

// noticedEntry is how long after noticeInside the map can still be that of the same entry.
const noticedEntry = 5 * time.Second

// adoptRun tells whether the run that noticeInside started is the one of a new map. On
// the way in, some of the messages come just before the one with the map. Later, the map
// is another one.
func (h *AlbionHandler) adoptRun(now time.Time) bool {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil || now.Sub(r.EnteredAt) >= noticedEntry {
		return false
	}
	r.sawEntry = true
	r.closeEntrance()
	return true
}

// nameFirstFloor gives its map to the floor on which noticeInside started the run, once the
// player leaves it, so that coming back does not count it again. The current one is counted
// too, as adoptRun does not when the player left at once.
func (h *AlbionHandler) nameFirstFloor(before, current string) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if r := h.activeRun; r != nil && r.floors[""] && ParseMapType(before).hasFloors() {
		delete(r.floors, "")
		r.floors[before], r.floors[current] = true, true
		r.Floors = len(r.floors)
	}
}

// mapAhead is how long before the entry of a map its mobs can come. In the recordings it
// was up to 5 ms, and none comes while the map loads.
const mapAhead = 100 * time.Millisecond

type mobAhead struct {
	index  int
	health int64
	seen   time.Time
}

// readMobsAhead gives a new run the mobs that came just before its map.
func (h *AlbionHandler) readMobsAhead(now time.Time) {
	h.dungeonMu.Lock()
	mobs := h.mobsAhead
	h.mobsAhead = nil
	h.dungeonMu.Unlock()
	for _, m := range mobs {
		if now.Sub(m.seen) < mapAhead {
			h.readMob(m.index, m.health)
		}
	}
}

// fillEntrance tells the active run where its entrance is when the app did not see that
// map, as when it was opened there. The run before had the same one when it led straight
// to this, as one Mists can lead to others.
func (h *AlbionHandler) fillEntrance(entrance, current string) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil || entrance == current || ParseMapType(entrance) == MapTypeStaticDungeon { // which may be the floor before
		return
	}
	r.Map = cmp.Or(r.Map, entrance)
	if n := len(h.dungeonRuns); n > 1 {
		if before := h.dungeonRuns[n-2]; before.ExitedAt.Equal(r.EnteredAt) {
			before.Map = cmp.Or(before.Map, entrance)
		}
	}
}

// staticDungeonFaction returns the enemies of a static dungeon by the index of its map.
func staticDungeonFaction(index string) string {
	code, _, _ := strings.Cut(strings.TrimPrefix(strings.ToUpper(index), staticDungeonPrefix), "-")
	return map[string]string{"KPR": "Keeper", "HER": "Heretic", "MOR": "Morgana", "UND": "Undead"}[code]
}

// enterDungeon also tells the map that has the entrance and that of the first floor.
func (h *AlbionHandler) enterDungeon(now time.Time, mode DungeonMode, entrance, floor string) {
	h.fameMu.Lock() // the party must not change before the run can follow it
	defer h.fameMu.Unlock()
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()

	if r := h.activeRun; r != nil {
		if now.Sub(r.tierAt) < mapAhead { // it is that of the new map
			r.Tier = r.tierBefore
		}
		h.closeActiveRunLocked(now, RunStatusDone)
	}

	// Snapshot the session counters once, consistently, so the per-run delta
	// computed on exit is coherent (no mix of pre/post-update values).
	snap := h.stats.total()
	run := &DungeonRun{
		EnteredAt:        now,
		Tier:             -1,
		Level:            -1,
		Status:           RunStatusActive,
		Map:              entrance,
		Floors:           1,
		floors:           map[string]bool{floor: true},
		Party:            h.partySize(),
		OthersLoot:       &RunLoot{},
		snapFame:         snap.Fame,
		snapSilver:       snap.Silver,
		snapRespec:       snap.Respec,
		snapRespecSilver: snap.RespecSilver,
		snapKills:        int(snap.Kills),
		snapDeaths:       int(snap.Deaths),
		snapLoot:         int(snap.Loot),
	}
	run.sawEntry = floor != ""
	run.setMode(mode)
	if mode == DungeonModeStatic {
		run.Dungeon = floor
		run.Faction = staticDungeonFaction(floor)
		if zone, ok := findCluster(floor); ok && zone.Tier != "" {
			run.Tier = int(zone.Tier[0] - '1')
		}
	}
	h.activeRun = run
	h.dungeonRuns = append(h.dungeonRuns, run)

	// Trim oldest runs when the cap is exceeded.
	if len(h.dungeonRuns) > maxDungeonRuns {
		h.dungeonRuns = h.dungeonRuns[len(h.dungeonRuns)-maxDungeonRuns:]
	}
}

// ExitDungeon closes the active dungeon run and computes stat deltas.
// No-op when there is no active run.
func (h *AlbionHandler) ExitDungeon(now time.Time) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()

	if h.activeRun == nil {
		return
	}
	h.closeActiveRunLocked(now, RunStatusDone)
}

// closeActiveRunLocked finalizes the active run. Caller must hold dungeonMu.
func (h *AlbionHandler) closeActiveRunLocked(now time.Time, status RunStatus) {
	r := h.activeRun
	if r == nil {
		return
	}
	*r = h.activeWithGainsLocked()
	r.ExitedAt = now
	r.Status = status
	h.activeRun = nil
}

// activeWithGainsLocked returns a copy of the active run with what was gained in it so
// far. Caller must hold dungeonMu and have an active run.
func (h *AlbionHandler) activeWithGainsLocked() DungeonRun {
	r := *h.activeRun
	// One consistent snapshot, so every gain is of the same point in time.
	cur := h.stats.total()
	r.Fame = cur.Fame - r.snapFame
	r.Silver = cur.Silver - r.snapSilver
	r.Respec = cur.Respec - r.snapRespec
	r.RespecSilver = cur.RespecSilver - r.snapRespecSilver
	r.Kills = int(cur.Kills) - r.snapKills
	r.Deaths = int(cur.Deaths) - r.snapDeaths
	r.Loot = int(cur.Loot) - r.snapLoot
	others := *r.OthersLoot
	r.OthersLoot = &others
	r.Points = maps.Clone(r.Points)
	r.Chests = slices.Clone(r.Chests)
	for i := range r.Chests {
		r.Chests[i].Items = slices.Clone(r.Chests[i].Items)
	}
	return r
}

// countLoot counts what the player took, in all and in the active run. Both change under
// the lock that the runs are read with, so a run never has items without their value.
// chest is the key of the chest that the item came from, empty for a bag.
func (h *AlbionHandler) countLoot(chest string, item RunItem, now time.Time) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	h.stats.addLoot(item.Amount, now)
	if h.activeRun == nil {
		return
	}
	h.activeRun.LootValue += item.Value
	if item.Value == 0 {
		h.activeRun.LootUnvalued += item.Amount
	} else {
		h.activeRun.BlackMarketGain += max(0, item.BlackMarket-item.Value)
	}
	if i := h.activeRun.findChest(chest); i >= 0 {
		h.activeRun.Chests[i].add(item)
	}
}

// countOthersLoot counts what someone else of the party took in the active run. value is
// of all, 0 when it is not known.
func (h *AlbionHandler) countOthersLoot(amount, value int64) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if h.activeRun == nil {
		return
	}
	l := h.activeRun.OthersLoot
	l.Items += amount
	l.Value += value
	if value == 0 {
		l.Unvalued += amount
	}
}

// countRunPoints adds a gain of points to the active run.
func (h *AlbionHandler) countRunPoints(kind PointKind, gained int64) {
	if gained > 0 {
		h.changeRunPoints(kind, gained)
	}
}

// changeRunPoints is like countRunPoints, for points that can also be lost.
func (h *AlbionHandler) changeRunPoints(kind PointKind, change int64) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if h.activeRun == nil || change == 0 {
		return
	}
	if h.activeRun.Points == nil {
		h.activeRun.Points = make(map[PointKind]int64)
	}
	h.activeRun.Points[kind] += change
}

// enterFloor counts another floor of the active run, unless the player was on it before.
func (h *AlbionHandler) enterFloor(floor string) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if h.activeRun != nil {
		h.activeRun.floors[floor] = true
		h.activeRun.Floors = len(h.activeRun.floors)
	}
}

// partyChanged keeps the largest party of the active run. The caller holds fameMu.
func (h *AlbionHandler) partyChanged() {
	size := h.partySize()
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if h.activeRun != nil {
		h.activeRun.Party = max(h.activeRun.Party, size)
	}
}

// UpdateActiveRunMode sets the mode on the active run if it is currently
// Unknown, or was only told by a mob. Thread-safe.
func (h *AlbionHandler) UpdateActiveRunMode(mode DungeonMode) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r != nil && (r.Mode == DungeonModeUnknown || r.modeFromMob) && mode != DungeonModeUnknown {
		r.setMode(mode)
		r.modeFromMob = false
	}
}

func (r *DungeonRun) setMode(mode DungeonMode) {
	r.Mode = mode
	r.CloseAt = time.Time{}
	r.closeEntrance()
}

// closeEntrance sets when the entrance closes, which only the time of the entry tells.
func (r *DungeonRun) closeEntrance() {
	if r.sawEntry && r.Mode.HasEntrance() && r.Mode != DungeonModeAvalon { // whose entrance does not close
		r.CloseAt = r.EnteredAt.Add(DungeonCloseTimeout)
	}
}

// updateFromMob takes what a mob in sight tells about the active run. The first one
// decides, but a mob without a mark must not hide a kind that others are named after.
func (h *AlbionHandler) updateFromMob(mode DungeonMode, level int) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil {
		return
	}
	if r.Level < 0 {
		r.Level = level
	}
	if mode != DungeonModeUnknown && (r.Mode == DungeonModeUnknown || r.modeFromMob && r.Mode == DungeonModeSolo) {
		r.setMode(mode)
		r.modeFromMob = true
	}
}

// UpdateActiveRunFaction sets the faction on the active run if it is currently
// empty and the mode has enemies of one faction, unlike the Mists and Ancient Lands.
// Thread-safe.
func (h *AlbionHandler) UpdateActiveRunFaction(faction string) {
	if faction == "" {
		return
	}
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	r := h.activeRun
	if r == nil || r.Faction != "" || r.Mode == DungeonModeMists || r.Mode == DungeonModeAncientLands {
		return
	}
	r.Faction = faction
}

// UpdateActiveRunTier sets the tier on the active run. The tier is
// monotonically increasing: a lower or equal value is ignored. Thread-safe.
func (h *AlbionHandler) UpdateActiveRunTier(tier int) {
	if tier < 0 {
		return
	}
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if r := h.activeRun; r != nil && tier > r.Tier {
		if now := h.nowFunc(); now.Sub(r.tierAt) >= mapAhead {
			r.tierAt, r.tierBefore = now, r.Tier
		}
		r.Tier = tier
	}
}

// GetActiveDungeon returns a snapshot of the active dungeon run, or nil if
// the player is not in a dungeon. The returned pointer is to a copy — callers may
// freely read all fields without holding the handler lock.
func (h *AlbionHandler) GetActiveDungeon() *DungeonRun {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	if h.activeRun == nil {
		return nil
	}
	run := h.activeWithGainsLocked()
	return &run
}

// copyDungeonRunsLocked returns defensive copies of all recorded runs. Caller
// must hold dungeonMu.
func (h *AlbionHandler) copyDungeonRunsLocked() []*DungeonRun {
	result := make([]*DungeonRun, len(h.dungeonRuns))
	for i, r := range h.dungeonRuns {
		cp := *r
		if r == h.activeRun {
			cp = h.activeWithGainsLocked()
		}
		result[i] = &cp
	}
	return result
}

// GetDungeonRuns returns snapshots of all recorded dungeon runs (oldest first).
// Each pointer is to a copy — callers may freely read, reorder, or retain the
// slice without holding the handler lock.
func (h *AlbionHandler) GetDungeonRuns() []*DungeonRun {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	return h.copyDungeonRunsLocked()
}

// RecentDungeonRuns returns defensive copies of the last limit completed
// runs (oldest first) and the active run, under a single lock acquisition.
// Only runs with Status == RunStatusActive are excluded from recent.
// Copies cover only the returned tail. recent is never nil: limit <= 0
// yields an empty slice while active is still computed. active is a copy
// or nil when no dungeon is active (mirroring GetActiveDungeon).
func (h *AlbionHandler) RecentDungeonRuns(limit int) (recent []DungeonRun, active *DungeonRun) {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()

	recent = []DungeonRun{}
	if limit > 0 {
		for i := len(h.dungeonRuns) - 1; i >= 0 && len(recent) < limit; i-- {
			if h.dungeonRuns[i].Status == RunStatusActive {
				continue
			}
			recent = append(recent, *h.dungeonRuns[i])
		}
		for l, r := 0, len(recent)-1; l < r; l, r = l+1, r-1 {
			recent[l], recent[r] = recent[r], recent[l]
		}
	}
	if h.activeRun != nil {
		cp := h.activeWithGainsLocked()
		active = &cp
	}
	return recent, active
}

// DungeonRunsSnapshot returns a defensive copy of the recorded run history
// (oldest first) for inspection by tests or the UI without holding the handler
// lock.
func (h *AlbionHandler) DungeonRunsSnapshot() []*DungeonRun {
	h.dungeonMu.Lock()
	defer h.dungeonMu.Unlock()
	return h.copyDungeonRunsLocked()
}
