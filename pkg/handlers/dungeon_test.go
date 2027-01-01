package handlers

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"

	"github.com/cantalupo555/albion-lens/internal/storage"
)

func TestClassifyDungeonMode(t *testing.T) {
	cases := []struct {
		name string
		want DungeonMode
	}{
		{"GENERAL_SHRINE_COMBAT_BUFF", DungeonModeSolo},
		{"KEEPER_SOLO_BOOKCHEST_STANDARD", DungeonModeSolo},
		{"T4_VETERAN_LOOTCHEST_STANDARD", DungeonModeStandard},
		{"T4_HALLOWEEN_CHEST", DungeonModeStandard},
		{"AVALONIAN_CACHE", DungeonModeAvalon},
		{"CORRUPTED_SHRINE", DungeonModeCorrupted},
		{"HELLGATE_CHEST", DungeonModeHellGate},
		{"HD_SHRINE_WRATH_BUFF", DungeonModeAbyssalDepths},
		{"SOME_UNKNOWN_CHEST", DungeonModeUnknown},
		{"", DungeonModeUnknown},
	}
	for _, tc := range cases {
		got := ClassifyDungeonMode(tc.name)
		if got != tc.want {
			t.Errorf("ClassifyDungeonMode(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestClassifyDungeonFaction(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"KEEPER_SOLO_BOOKCHEST_STANDARD", "Keeper"},
		{"HERETIC_CHEST", "Heretic"},
		{"MORGANA_CHEST", "Morgana"},
		{"UNDEAD_SHRINE", "Undead"},
		{"AVALON_CACHE", "Avalon"},
		{"UNKNOWN_FACTION", ""},
		{"", ""},
	}
	for _, tc := range cases {
		got := ClassifyDungeonFaction(tc.name)
		if got != tc.want {
			t.Errorf("ClassifyDungeonFaction(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestEnterExitDungeonLifecycle(t *testing.T) {
	h := NewAlbionHandler()
	base := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return base }

	// No active run initially
	if h.GetActiveDungeon() != nil {
		t.Fatal("expected nil active run before entry")
	}

	// Enter
	h.EnterDungeon(base)
	active := h.GetActiveDungeon()
	if active == nil {
		t.Fatal("expected active run after EnterDungeon")
	}
	if active.Status != RunStatusActive {
		t.Errorf("expected Status=Active, got %v", active.Status)
	}
	if active.Mode != DungeonModeUnknown {
		t.Errorf("expected Mode=Unknown initially, got %v", active.Mode)
	}
	if active.Tier != -1 {
		t.Errorf("expected Tier=-1 initially, got %d", active.Tier)
	}
	if !active.CloseAt.Equal(base.Add(DungeonCloseTimeout)) {
		t.Errorf("CloseAt: expected %v, got %v", base.Add(DungeonCloseTimeout), active.CloseAt)
	}

	// Exit — deltas should be zero (no stats gained)
	h.stats.addFame(500, h.nowFunc())
	h.stats.addKill(h.nowFunc())
	exitTime := base.Add(2 * time.Minute)
	h.nowFunc = func() time.Time { return exitTime }
	h.ExitDungeon(exitTime)

	active = h.GetActiveDungeon()
	if active != nil {
		t.Fatal("expected nil active run after exit")
	}

	runs := h.GetDungeonRuns()
	if len(runs) != 1 {
		t.Fatalf("expected 1 run in history, got %d", len(runs))
	}
	r := runs[0]
	if r.Status != RunStatusDone {
		t.Errorf("expected Status=Done, got %v", r.Status)
	}
	if r.Fame != 500 {
		t.Errorf("expected Fame delta 500, got %d", r.Fame)
	}
	if r.Kills != 1 {
		t.Errorf("expected Kills delta 1, got %d", r.Kills)
	}
}

func TestEnterDungeonClosesPrevious(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)

	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)

	// Gain some fame during first run
	h.stats.addFame(1000, h.nowFunc())

	// Enter a second dungeon without exiting the first
	t1 := t0.Add(3 * time.Minute)
	h.nowFunc = func() time.Time { return t1 }
	h.EnterDungeon(t1)

	runs := h.GetDungeonRuns()
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(runs))
	}

	// First run should be Done with Fame delta 1000
	if runs[0].Status != RunStatusDone {
		t.Errorf("first run: expected Done, got %v", runs[0].Status)
	}
	if runs[0].Fame != 1000 {
		t.Errorf("first run: expected Fame 1000, got %d", runs[0].Fame)
	}

	// Second run should be Active
	if runs[1].Status != RunStatusActive {
		t.Errorf("second run: expected Active, got %v", runs[1].Status)
	}
	active := h.GetActiveDungeon()
	if active == nil || !active.EnteredAt.Equal(runs[1].EnteredAt) {
		t.Error("active run should be the second run")
	}
}

func TestExitDungeonNoActiveIsNoOp(t *testing.T) {
	h := NewAlbionHandler()
	h.ExitDungeon(time.Now())

	if len(h.GetDungeonRuns()) != 0 {
		t.Error("expected 0 runs when exiting with no active run")
	}
}

func TestUpdateActiveRunMode(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)

	h.UpdateActiveRunMode(DungeonModeSolo)
	if h.GetActiveDungeon().Mode != DungeonModeSolo {
		t.Errorf("expected Mode=Solo, got %v", h.GetActiveDungeon().Mode)
	}

	// Second call with a different mode should NOT overwrite (already classified)
	h.UpdateActiveRunMode(DungeonModeStandard)
	if h.GetActiveDungeon().Mode != DungeonModeSolo {
		t.Errorf("mode should not change after first classification, got %v", h.GetActiveDungeon().Mode)
	}
}

func TestEntranceOfAvalonianDungeonStaysOpen(t *testing.T) {
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	for mode, want := range map[DungeonMode]time.Time{
		DungeonModeSolo: t0.Add(DungeonCloseTimeout), DungeonModeStandard: t0.Add(DungeonCloseTimeout), DungeonModeAvalon: {},
	} {
		h := NewAlbionHandler()
		h.EnterDungeon(t0)
		h.UpdateActiveRunMode(mode)
		if got := h.GetActiveDungeon().CloseAt; !got.Equal(want) {
			t.Errorf("%v closes at %v, want %v", mode, got, want)
		}
	}
}

func TestUpdateActiveRunModeNoActiveRun(t *testing.T) {
	h := NewAlbionHandler()
	h.UpdateActiveRunMode(DungeonModeSolo) // should not panic
}

func TestUpdateActiveRunFaction(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)

	h.UpdateActiveRunFaction("Keeper")
	if h.GetActiveDungeon().Faction != "Keeper" {
		t.Errorf("expected Faction=Keeper, got %q", h.GetActiveDungeon().Faction)
	}

	// Second call with different faction should NOT overwrite
	h.UpdateActiveRunFaction("Heretic")
	if h.GetActiveDungeon().Faction != "Keeper" {
		t.Errorf("faction should not change, got %q", h.GetActiveDungeon().Faction)
	}
}

func TestUpdateActiveRunTierMonotonic(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)

	h.UpdateActiveRunTier(3)
	if h.GetActiveDungeon().Tier != 3 {
		t.Errorf("expected Tier=3, got %d", h.GetActiveDungeon().Tier)
	}

	// Lower tier should be ignored
	h.UpdateActiveRunTier(2)
	if h.GetActiveDungeon().Tier != 3 {
		t.Errorf("tier should not decrease, got %d", h.GetActiveDungeon().Tier)
	}

	// Higher tier should be accepted
	h.UpdateActiveRunTier(5)
	if h.GetActiveDungeon().Tier != 5 {
		t.Errorf("expected Tier=5, got %d", h.GetActiveDungeon().Tier)
	}
}

func TestUpdateActiveRunTierNegative(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Now()
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)
	h.UpdateActiveRunTier(-1)
	if h.GetActiveDungeon().Tier != -1 {
		t.Errorf("negative tier should be ignored, got %d", h.GetActiveDungeon().Tier)
	}
}

func TestDungeonRunDuration(t *testing.T) {
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Minute)

	// Active run: duration = now - entry
	r := &DungeonRun{EnteredAt: t0, Status: RunStatusActive}
	d := r.Duration(t0.Add(2 * time.Minute))
	if d != 2*time.Minute {
		t.Errorf("active duration: expected 2m, got %v", d)
	}

	// Done run: duration = exit - entry
	r2 := &DungeonRun{EnteredAt: t0, ExitedAt: t1, Status: RunStatusDone}
	d2 := r2.Duration(t0.Add(10 * time.Minute))
	if d2 != 5*time.Minute {
		t.Errorf("done duration: expected 5m, got %v", d2)
	}
}

func TestIsReliableRandomDungeonTierMob(t *testing.T) {
	cases := []struct {
		mob  mobEntry
		want bool
	}{
		{mobEntry{UniqueName: "T4_MOB_RD_UNDEAD_SOLDIER", Tier: 4}, true},
		{mobEntry{UniqueName: "T6_MOB_RD_KEEPER_MAGE", Tier: 6}, true},
		{mobEntry{UniqueName: "T4_MOB_RD_UNDEAD_BOSS", Tier: 4}, false},
		{mobEntry{UniqueName: "T4_MOB_RD_KEEPER_MINIBOSS", Tier: 4}, false},
		{mobEntry{UniqueName: "T4_MOB_RD_SUMMON", Tier: 4}, false},
		{mobEntry{UniqueName: "T4_MOB_RD_TRAP", Tier: 4}, false},
		{mobEntry{UniqueName: "T4_MOB_NOTRD_SOLDIER", Tier: 4}, false},
		{mobEntry{UniqueName: "", Tier: 4}, false},
		{mobEntry{UniqueName: "T0_MOB_RD_X", Tier: 0}, false},
		{mobEntry{UniqueName: "T9_MOB_RD_X", Tier: 9}, false},
	}
	for _, tc := range cases {
		got := isReliableRandomDungeonTierMob(tc.mob)
		if got != tc.want {
			t.Errorf("isReliable(%+v) = %v, want %v", tc.mob, got, tc.want)
		}
	}
}

func TestMobDatabaseGetRandomDungeonMobTier(t *testing.T) {
	// Build a minimal in-memory database
	db := &MobDatabase{
		mobs: []mobEntry{
			// index 16 (offset) → dataIndex 0
			{UniqueName: "T4_MOB_RD_UNDEAD_SOLDIER", Tier: 4},
			// index 17 → dataIndex 1
			{UniqueName: "T4_MOB_RD_UNDEAD_BOSS", Tier: 4},
			// index 18 → dataIndex 2
			{UniqueName: "T6_MOB_RD_KEEPER_MAGE", Tier: 6},
			// index 19 → dataIndex 3
			{UniqueName: "T4_MOB_NOTRD_X", Tier: 4},
		},
		loaded: true,
	}

	// Valid RD mob: tier 4 → returns 3 (tier - 1)
	if tier := db.GetRandomDungeonMobTier(inGameMobIndexOffset + 0); tier != 3 {
		t.Errorf("index 16: expected tier 3, got %d", tier)
	}

	// Boss: not reliable → -1
	if tier := db.GetRandomDungeonMobTier(inGameMobIndexOffset + 1); tier != -1 {
		t.Errorf("boss: expected -1, got %d", tier)
	}

	// Valid RD mob tier 6 → returns 5
	if tier := db.GetRandomDungeonMobTier(inGameMobIndexOffset + 2); tier != 5 {
		t.Errorf("index 18: expected tier 5, got %d", tier)
	}

	// Non-RD mob → -1
	if tier := db.GetRandomDungeonMobTier(inGameMobIndexOffset + 3); tier != -1 {
		t.Errorf("non-RD: expected -1, got %d", tier)
	}

	// Out of range → -1
	if tier := db.GetRandomDungeonMobTier(inGameMobIndexOffset + 100); tier != -1 {
		t.Errorf("out-of-range: expected -1, got %d", tier)
	}

	// Negative index → -1
	if tier := db.GetRandomDungeonMobTier(0); tier != -1 {
		t.Errorf("zero index: expected -1, got %d", tier)
	}
}

func TestMobDatabaseNilSafe(t *testing.T) {
	var db *MobDatabase
	if tier := db.GetRandomDungeonMobTier(100); tier != -1 {
		t.Errorf("nil db: expected -1, got %d", tier)
	}
}

func TestDungeonModeString(t *testing.T) {
	cases := []struct {
		mode DungeonMode
		want string
	}{
		{DungeonModeSolo, "Solo"},
		{DungeonModeStandard, "Group"},
		{DungeonModeAvalon, "Avalon"},
		{DungeonModeCorrupted, "Corrupted"},
		{DungeonModeHellGate, "HellGate"},
		{DungeonModeAbyssalDepths, "Abyssal"},
		{DungeonModeStatic, "Static"},
		{DungeonModeUnknown, "Unknown"},
	}
	for _, tc := range cases {
		if got := tc.mode.String(); got != tc.want {
			t.Errorf("%v.String() = %q, want %q", tc.mode, got, tc.want)
		}
	}
}

func TestRunStatusString(t *testing.T) {
	cases := []struct {
		status RunStatus
		want   string
	}{
		{RunStatusActive, "Active"},
		{RunStatusDone, "Done"},
		{RunStatusIncomplete, "Incomplete"},
	}
	for _, tc := range cases {
		if got := tc.status.String(); got != tc.want {
			t.Errorf("%v.String() = %q, want %q", tc.status, got, tc.want)
		}
	}
}

func TestGetDungeonRunsReturnsCopy(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)

	runs := h.GetDungeonRuns()
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}

	// Mutate the returned slice — original should be unaffected
	runs[0] = nil
	runs2 := h.GetDungeonRuns()
	if runs2[0] == nil {
		t.Error("GetDungeonRuns should return a copy, not the original slice")
	}
}

// The entrance closes after 90 seconds, and the run goes on until the player leaves.
func TestDungeonCountsUntilTheExit(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	now := t0
	h.nowFunc = func() time.Time { return now }
	enter := func(cluster string) {
		h.handleChangeCluster(photon.MapParams{0: cluster})
	}
	h.stats.addFame(1000, now) // before the run
	enter("@RANDOMDUNGEON@11111111-1111-1111-1111-111111111111")
	h.stats.addFame(10, now)

	now = t0.Add(30 * time.Minute)
	h.stats.addFame(200, now)
	h.stats.addSilver(50, now)
	h.stats.addRespec(7, now)
	h.stats.addKill(now)
	recent, active := h.RecentDungeonRuns(5)
	if len(recent) != 0 || active == nil {
		t.Fatalf("recent = %+v, active = %+v, want only the active run", recent, active)
	}
	for name, r := range map[string]*DungeonRun{"recent": active, "active": h.GetActiveDungeon(), "all": h.GetDungeonRuns()[0]} {
		if r.Status != RunStatusActive || r.Fame != 210 || r.Silver != 50 || r.Respec != 7 || r.Kills != 1 {
			t.Errorf("%s = %+v, want what was gained so far", name, r)
		}
	}

	enter("@RANDOMDUNGEON@22222222-2222-2222-2222-222222222222") // the next floor
	h.stats.addFame(3, now)
	now = t0.Add(time.Hour)
	enter("4000")
	h.stats.addFame(5000, now) // after the run
	runs := h.GetDungeonRuns()
	if len(runs) != 1 {
		t.Fatalf("%d runs, want the floors in one", len(runs))
	}
	if r := runs[0]; r.Status != RunStatusDone || r.Fame != 213 || r.Duration(now) != time.Hour {
		t.Errorf("run = %+v, want all of the hour", r)
	}
}

func TestGetActiveDungeonReturnsCopy(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)

	a1 := h.GetActiveDungeon()
	a2 := h.GetActiveDungeon()
	if a1 == nil || a2 == nil {
		t.Fatal("expected non-nil active runs")
	}
	// Each call must return a distinct copy (different pointers)
	if a1 == a2 {
		t.Error("GetActiveDungeon should return a new copy each call, not the same pointer")
	}
	// But same field values
	if !a1.EnteredAt.Equal(a2.EnteredAt) {
		t.Error("copies should have same EnteredAt")
	}
}

func TestSaveLoadDungeonRunsRoundTrip(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)
	h.setDifficulty("CORRUPTED_DUNGEON_BEGINNER", 5)
	h.stats.addFame(500, h.nowFunc())
	h.stats.addKill(h.nowFunc())
	h.stats.addKill(h.nowFunc())
	exit := t0.Add(2 * time.Minute)
	h.nowFunc = func() time.Time { return exit }
	h.ExitDungeon(exit)

	// Second completed run with a different stat.
	t1 := t0.Add(10 * time.Minute)
	h.nowFunc = func() time.Time { return t1 }
	h.EnterDungeon(t1)
	h.stats.addSilver(300, h.nowFunc())
	t2 := t1.Add(5 * time.Minute)
	h.nowFunc = func() time.Time { return t2 }
	h.ExitDungeon(t2)

	path := filepath.Join(t.TempDir(), "dungeon-runs.json")
	if err := h.SaveDungeonRuns(path); err != nil {
		t.Fatalf("SaveDungeonRuns: %v", err)
	}

	fresh := NewAlbionHandler()
	if err := fresh.LoadDungeonRuns(path); err != nil {
		t.Fatalf("LoadDungeonRuns: %v", err)
	}
	got := fresh.GetDungeonRuns()
	if len(got) != 2 {
		t.Fatalf("expected 2 runs after load, got %d", len(got))
	}
	if got[0].Fame != 500 || got[0].Kills != 2 || got[0].Status != RunStatusDone {
		t.Errorf("run0 = %+v, want Fame=500 Kills=2 Status=Done", got[0])
	}
	if got[0].Difficulty != "Hunter" || got[0].Tier != 4 {
		t.Errorf("run0 = %q of tier %d, want Hunter of 4", got[0].Difficulty, got[0].Tier)
	}
	if !got[0].EnteredAt.Equal(t0) {
		t.Errorf("run0 EnteredAt = %v, want %v", got[0].EnteredAt, t0)
	}
	if got[1].Silver != 300 || got[1].Status != RunStatusDone {
		t.Errorf("run1 = %+v, want Silver=300 Status=Done", got[1])
	}
	// Unexported snapshot fields are not persisted.
	if got[0].snapFame != 0 {
		t.Errorf("run0 snapFame should be zero after load (not persisted), got %d", got[0].snapFame)
	}
}

// The app can close in the middle of a run.
func TestSaveDungeonRunsKeepsTheActiveRun(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	now := t0
	h.nowFunc = func() time.Time { return now }
	h.EnterDungeon(t0)
	path := filepath.Join(t.TempDir(), "dungeon-runs.json")
	saved := func() []*DungeonRun {
		t.Helper()
		if err := h.SaveDungeonRuns(path); err != nil {
			t.Fatalf("SaveDungeonRuns: %v", err)
		}
		fresh := NewAlbionHandler()
		if err := fresh.LoadDungeonRuns(path); err != nil {
			t.Fatalf("LoadDungeonRuns: %v", err)
		}
		return fresh.GetDungeonRuns()
	}

	now = t0.Add(20 * time.Minute)
	h.stats.addFame(500, now)
	if got := saved(); len(got) != 1 || got[0].Status != RunStatusIncomplete || got[0].Fame != 500 || !got[0].ExitedAt.Equal(now) {
		t.Fatalf("saved = %+v, want the run so far", got)
	}
	if active := h.GetActiveDungeon(); active == nil || !active.ExitedAt.IsZero() {
		t.Errorf("active = %+v, want the run to go on after a save", active)
	}
	now = t0.Add(40 * time.Minute)
	h.stats.addFame(1, now)
	h.ExitDungeon(now)
	if got := saved(); len(got) != 1 || got[0].Status != RunStatusDone || got[0].Fame != 501 || !got[0].ExitedAt.Equal(now) {
		t.Errorf("saved = %+v, want the whole run once", got)
	}
}

func TestLoadDungeonRunsMissingFileIsEmptyNoError(t *testing.T) {
	h := NewAlbionHandler()
	path := filepath.Join(t.TempDir(), "nope.json")
	if err := h.LoadDungeonRuns(path); err != nil {
		t.Errorf("LoadDungeonRuns missing file: %v", err)
	}
	if got := h.GetDungeonRuns(); len(got) != 0 {
		t.Errorf("expected empty history, got %d runs", len(got))
	}
}

func TestLoadDungeonRunsCorruptFileReturnsError(t *testing.T) {
	h := NewAlbionHandler()
	// Seed an existing history that must survive a corrupt load.
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)
	h.ExitDungeon(t0.Add(time.Minute))

	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not valid"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := h.LoadDungeonRuns(path); err == nil {
		t.Fatal("expected error loading corrupt file, got nil")
	}
	if got := h.GetDungeonRuns(); len(got) != 1 {
		t.Errorf("corrupt load should leave existing history intact; got %d runs", len(got))
	}
}

func TestLoadDungeonRunsRespectsCapAndSorts(t *testing.T) {
	// Persist more than the cap, in reverse order, directly to disk so we can
	// verify Load trims to the newest and re-sorts oldest-first.
	total := maxDungeonRuns + 50
	runs := make([]*DungeonRun, 0, total)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < total; i++ {
		runs = append(runs, &DungeonRun{
			EnteredAt: base.Add(time.Duration(i) * time.Minute),
			Status:    RunStatusDone,
			Fame:      int64(i),
		})
	}
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}

	path := filepath.Join(t.TempDir(), "many.json")
	if err := storage.Save(path, runs); err != nil {
		t.Fatalf("Save: %v", err)
	}

	h := NewAlbionHandler()
	if err := h.LoadDungeonRuns(path); err != nil {
		t.Fatalf("LoadDungeonRuns: %v", err)
	}
	got := h.GetDungeonRuns()
	if len(got) != maxDungeonRuns {
		t.Fatalf("expected %d runs after cap, got %d", maxDungeonRuns, len(got))
	}
	// Oldest surviving run is index (total - cap) = 50.
	wantFirst := int64(total - maxDungeonRuns)
	if got[0].Fame != wantFirst {
		t.Errorf("first run Fame = %d, want %d (oldest after trim)", got[0].Fame, wantFirst)
	}
	if !got[0].EnteredAt.Before(got[len(got)-1].EnteredAt) {
		t.Errorf("runs should be ordered oldest-first after load")
	}
}

func TestDungeonRunsSnapshotIsDefensiveCopy(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.EnterDungeon(t0)
	h.ExitDungeon(t0.Add(time.Minute))

	snap := h.DungeonRunsSnapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 run, got %d", len(snap))
	}

	// Mutate the returned slice and its element; the handler's internal state
	// must be insulated.
	snap[0].Fame = 999999
	snap[0].Mode = DungeonModeCorrupted
	snap = append(snap, &DungeonRun{EnteredAt: t0.Add(time.Hour)})

	again := h.DungeonRunsSnapshot()
	if len(again) != 1 {
		t.Errorf("internal history changed after mutating snapshot: got %d runs", len(again))
	}
	if again[0].Fame == 999999 || again[0].Mode == DungeonModeCorrupted {
		t.Errorf("internal run mutated via snapshot: %+v", again[0])
	}
}

// TestRecentDungeonRunsLimitsExcludesActive verifies the tail limit, order,
// and active exclusion of the narrow accessor.
func TestRecentDungeonRunsLimitsExcludesActive(t *testing.T) {
	h := NewAlbionHandler()
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i := range 6 {
		entered := base.Add(time.Duration(i) * time.Hour)
		h.EnterDungeon(entered)
		h.ExitDungeon(entered.Add(10 * time.Minute))
	}
	activeEntered := base.Add(6 * time.Hour)
	h.EnterDungeon(activeEntered)

	recent, active := h.RecentDungeonRuns(5)
	if len(recent) != 5 {
		t.Fatalf("recent = %d runs, want the 5-run tail limit", len(recent))
	}
	if active == nil || active.Status != RunStatusActive {
		t.Fatalf("active = %+v, want the active run", active)
	}
	if !active.EnteredAt.Equal(activeEntered) {
		t.Errorf("active.EnteredAt = %v, want %v (a zero DungeonRun must fail here)", active.EnteredAt, activeEntered)
	}
	if wantClose := activeEntered.Add(DungeonCloseTimeout); !active.CloseAt.Equal(wantClose) {
		t.Errorf("active.CloseAt = %v, want %v", active.CloseAt, wantClose)
	}
	wantFirst := base.Add(time.Hour)
	if !recent[0].EnteredAt.Equal(wantFirst) {
		t.Errorf("recent[0] entered %v, want %v (run #2; run #1 fell off the limit)", recent[0].EnteredAt, wantFirst)
	}
	for i, r := range recent {
		wantEntered := base.Add(time.Duration(i+1) * time.Hour)
		if !r.EnteredAt.Equal(wantEntered) {
			t.Errorf("recent[%d] entered %v, want %v (full oldest-first order)", i, r.EnteredAt, wantEntered)
		}
	}
	active.Fame = 999999
	if _, again := h.RecentDungeonRuns(5); again == nil || again.Fame == 999999 {
		t.Errorf("active after mutating the returned copy = %+v, want handler state untouched (defensive copy)", again)
	}
	if got := h.GetActiveDungeon(); got == nil || got.Fame == 999999 {
		t.Errorf("GetActiveDungeon after copy mutation = %+v, want handler state untouched", got)
	}
	for _, r := range recent {
		if r.Status == RunStatusActive {
			t.Error("active run leaked into recent")
		}
	}

	one, _ := h.RecentDungeonRuns(1)
	if len(one) != 1 || !one[0].EnteredAt.Equal(base.Add(5*time.Hour)) {
		t.Errorf("limit 1 recent = %+v, want only the newest completed run (entered %v)", one, base.Add(5*time.Hour))
	}

	empty, active2 := h.RecentDungeonRuns(0)
	if empty == nil || len(empty) != 0 {
		t.Errorf("limit 0 recent = %#v, want non-nil empty slice", empty)
	}
	if active2 == nil {
		t.Error("limit 0 active = nil, want the active run still computed")
	}
}

func TestRecentDungeonRunsReturnsCopies(t *testing.T) {
	h := NewAlbionHandler()
	entered := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	h.EnterDungeon(entered)
	h.ExitDungeon(entered.Add(5 * time.Minute))
	recent, _ := h.RecentDungeonRuns(5)
	recent[0].Fame = 123456 // mutating the copy must not reach handler state
	if again, _ := h.RecentDungeonRuns(5); len(again) != 1 || again[0].Fame == 123456 {
		t.Errorf("recent after copy mutation = %+v, want handler state untouched", again)
	}
}

// TestRecentDungeonRunsEvenLengthOrder verifies oldest-first ordering for
// an even number of completed runs (inner reversal pairs included).
func TestRecentDungeonRunsEvenLengthOrder(t *testing.T) {
	h := NewAlbionHandler()
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i := range 4 {
		entered := base.Add(time.Duration(i) * time.Hour)
		h.EnterDungeon(entered)
		h.ExitDungeon(entered.Add(10 * time.Minute))
	}
	recent, _ := h.RecentDungeonRuns(5)
	if len(recent) != 4 {
		t.Fatalf("recent = %d runs, want 4 completed runs", len(recent))
	}
	for i, r := range recent {
		want := base.Add(time.Duration(i) * time.Hour)
		if !r.EnteredAt.Equal(want) {
			t.Errorf("recent[%d] entered %v, want %v (oldest-first, even length)", i, r.EnteredAt, want)
		}
	}
}

func TestDungeonFactionFromMobs(t *testing.T) {
	h := NewAlbionHandler()
	mob := func(position int) {
		sendEvent(h, events.EventNewMob, photon.MapParams{0: int32(1), 1: int16(position + inGameMobIndexOffset)})
	}
	faction := func() string { return h.GetActiveDungeon().Faction }
	enterFrom(h, "@RANDOMDUNGEON@a", "")
	mob(1) // without the files of the game
	h.LoadGameData(&gamedata.Data{Mobs: []gamedata.Mob{
		{UniqueName: "T4_MOB_KEEPER_OUTSIDE", Tier: 4},
		{UniqueName: "T4_MOB_RD_MORGANA_BOSS", Tier: 4},
		{UniqueName: "T4_MOB_RD_STATUE", Tier: 4},
		{UniqueName: "T4_MOB_RD_UNDEAD", Tier: 4},
	}})
	for _, position := range []int{-inGameMobIndexOffset + 1, 0, 2, 4} {
		if mob(position); faction() != "" {
			t.Errorf("mob %d gives the faction %q", position, faction())
		}
	}
	mob(1)
	mob(3)
	if faction() != "Morgana" {
		t.Errorf("faction = %q, want the first one seen", faction())
	}
}

func enterFrom(h *AlbionHandler, cluster, source string) {
	params := photon.MapParams{0: gatherer, 2: "Hero", 8: cluster}
	if source != "" {
		params[65] = source
	}
	h.OnResponse(events.OperationJoin, 0, "", params)
}

func TestDungeonPoints(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	fight := func() {
		sendPoints(h, int32(419000), int32(100000), nil)
		sendChallenge(h, int32(750000))
		sendEvent(h, events.EventUpdateCurrency, photon.MapParams{2: byte(3), 3: int32(164202), 9: int64(9000000)})
		sendEvent(h, events.EventUpdateFactionStanding, photon.MapParams{0: byte(4), 1: int32(47289), 3: int64(9000000)})
	}
	each := func(n int64) map[PointKind]int64 {
		return map[PointKind]int64{
			PointsMight: 419000 * n, PointsFavor: 100000 * n, PointsChallenge: 750000 * n,
			FactionFortSterling.Points(): 164202 * n, FactionFortSterling.Standing(): 47289 * n,
		}
	}
	fight() // before it
	enterFrom(h, "@RANDOMDUNGEON@a", "")
	sendEvent(h, events.EventUpdateCurrency, photon.MapParams{2: byte(3), 3: int32(-5000), 9: int64(1)}) // spent
	sendPoints(h, int32(0), int32(0), nil)
	if got := h.GetActiveDungeon().Points; len(got) != 0 {
		t.Errorf("points before the first fight = %v", got)
	}
	fight()
	early := h.GetActiveDungeon()
	fight()
	if !maps.Equal(early.Points, each(1)) {
		t.Errorf("points of a copy = %v, want %v", early.Points, each(1))
	}
	enterFrom(h, "3205", "")
	fight() // after it
	if got := h.GetDungeonRuns()[0].Points; !maps.Equal(got, each(2)) {
		t.Errorf("points = %v, want %v", got, each(2))
	}
	path := filepath.Join(t.TempDir(), "runs.json")
	if err := h.SaveDungeonRuns(path); err != nil {
		t.Fatal(err)
	}
	loaded := NewAlbionHandler()
	if err := loaded.LoadDungeonRuns(path); err != nil {
		t.Fatal(err)
	}
	if got := loaded.GetDungeonRuns()[0]; !maps.Equal(got.Points, each(2)) || got.Map != "3205" || got.Party != 1 {
		t.Errorf("loaded run = %+v", got)
	}
}

func TestDungeonEntranceMap(t *testing.T) {
	for _, tt := range []struct{ before, source, want string }{
		{"3205", "", "3205"},
		{"3205", "4000", "4000"}, // the game knows better
		{"", "4000", "4000"},     // the app was opened on that map
		{"", "", ""},
	} {
		h := NewAlbionHandler()
		if tt.before != "" {
			enterFrom(h, tt.before, "")
		}
		enterFrom(h, "@RANDOMDUNGEON@a", tt.source)
		enterFrom(h, "@RANDOMDUNGEON@b", "@RANDOMDUNGEON@a") // another floor
		if got := h.GetActiveDungeon().Floors; got != 2 {
			t.Errorf("%d floors after the second one", got)
		}
		enterFrom(h, "@RANDOMDUNGEON@a", "@RANDOMDUNGEON@b") // back to the first one
		if got := h.GetActiveDungeon().Floors; got != 2 {
			t.Errorf("%d floors, want 2", got)
		}
		if got := h.GetActiveDungeon().Map; got != tt.want {
			t.Errorf("from %q with the source %q = %q, want %q", tt.before, tt.source, got, tt.want)
		}
	}
}

func TestDungeonPartySize(t *testing.T) {
	h := NewAlbionHandler()
	joinLocal(h, "Hero", testGUID(1))
	check := func(when string, want int) {
		t.Helper()
		if got := h.GetActiveDungeon().Party; got != want {
			t.Errorf("%s = %d, want %d", when, got, want)
		}
	}
	h.EnterDungeon(fameDay1)
	check("alone", 1)
	h.ExitDungeon(fameDay1)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(testGUID(1), testGUID(2)), 9: []string{"Hero", "B"}})
	h.EnterDungeon(fameDay1)
	check("in a party from the start", 2)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: testGUID(3), 2: "C"})
	check("one more", 3)
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(testGUID(4))})
	check("one more on the map", 4)
	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
	check("after the party ended", 4)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(testGUID(1), testGUID(9)), 9: []string{"Hero", "I"}})
	check("a smaller party", 4)
	five := guidList(testGUID(1), testGUID(5), testGUID(6), testGUID(7), testGUID(8))
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: five, 9: []string{"Hero", "E", "F", "G", "H"}})
	check("another party", 5)
	h.ExitDungeon(fameDay1)
	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})

	h.EnterDungeon(fameDay1)
	h.OnRequest(byte(events.OperationGetPartyMemberCluster&0xff), photon.MapParams{0: "B", events.ParamOperationCode: int16(events.OperationGetPartyMemberCluster)})
	check("the game asks about a member", 2)
	sendEvent(h, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: testGUID(1), 4: "Hero", 5: []string{"Hero", "B", "C"}})
	check("the party finder", 3)
}

func TestDungeonLevelAndKindFromMobs(t *testing.T) {
	h := NewAlbionHandler()
	const solo, veteran, avalon, boss, summon, statue, elite, small, tiny, outside = 0, 1, 2, 3, 4, 5, 6, 7, 8, 9
	h.LoadGameData(&gamedata.Data{
		Mobs: []gamedata.Mob{
			solo:    {UniqueName: "T5_MOB_RD_MORGANA_SOLDIER", Tier: 5, Health: 994},
			veteran: {UniqueName: "T5_MOB_RD_MORGANA_SOLDIER_VETERAN", Tier: 5, Health: 994},
			avalon:  {UniqueName: "T5_MOB_RD_AVALON_GUARD", Tier: 5, Health: 994},
			boss:    {UniqueName: "T5_MOB_RD_MORGANA_BOSS", Tier: 5, Health: 994},
			summon:  {UniqueName: "T5_MOB_RD_MORGANA_IMP_SUMMON", Tier: 5, Health: 994},
			statue:  {UniqueName: "T5_MOB_RD_STATUE", Tier: 5},
			elite:   {UniqueName: "T5_MOB_RD_KEEPER_ELITE", Tier: 5},
			small:   {UniqueName: "T5_MOB_RD_MORGANA_BAT", Tier: 5, Health: 38},
			tiny:    {UniqueName: "T5_MOB_RD_MORGANA_RAT", Tier: 5, Health: 12},
			outside: {UniqueName: "T5_MOB_ROAMING_MORGANA", Tier: 5, Health: 994},
		},
		// As in the game.
		MobHealth: gamedata.MobHealth{Levels: []float64{1, 1.16, 1.36, 1.58, 1.84}, Zones: []float64{1, 1.05, 1.1, 1.15, 1.2, 1.25}},
	})
	sendEvent(h, events.EventNewMob, photon.MapParams{1: int16(solo + inGameMobIndexOffset), 14: int64(994)}) // outside
	type seen struct {
		mob    int
		health int64
	}
	const unknown, group = DungeonModeUnknown, DungeonModeStandard
	for _, tt := range []struct {
		name  string
		mobs  []seen
		mode  DungeonMode
		level int
	}{
		{"nothing", nil, unknown, -1},
		{"level 0", []seen{{solo, 994}}, DungeonModeSolo, 0},
		{"level 0 of a dangerous map", []seen{{solo, 1143}}, DungeonModeSolo, 0},
		{"level 1", []seen{{solo, 1153}}, DungeonModeSolo, 1},
		{"level 2 of a dangerous map", []seen{{solo, 1622}}, DungeonModeSolo, 2},
		{"level 4", []seen{{solo, 1828}}, DungeonModeSolo, 4},
		{"unknown health", []seen{{solo, 1300}, {solo, 992}, {solo, 996}}, DungeonModeSolo, -1},
		{"cut to a whole number", []seen{{solo, 995}}, DungeonModeSolo, 0},
		{"the first level stays", []seen{{solo, 994}, {solo, 1153}}, DungeonModeSolo, 0},
		{"too small to tell", []seen{{small, 44}}, DungeonModeSolo, -1},
		{"another one tells", []seen{{small, 44}, {solo, 1153}}, DungeonModeSolo, 1},
		{"one level on two maps", []seen{{tiny, 27}}, DungeonModeSolo, 4},
		{"others", []seen{{boss, 994}, {summon, 994}, {outside, 994}, {statue, 1}, {elite, 1}}, unknown, -1},
		{"group", []seen{{veteran, 1351}}, group, 2},
		{"group after a mob without a mark", []seen{{solo, 994}, {veteran, 994}, {solo, 994}}, group, 0},
		{"a mob that does not tell after one that does", []seen{{solo, 994}, {statue, 1}, {elite, 1}}, DungeonModeSolo, 0},
		{"Avalonian", []seen{{avalon, 994}}, DungeonModeAvalon, 0},
	} {
		now := fameDay1
		h.EnterDungeon(now)
		for _, m := range tt.mobs {
			sendEvent(h, events.EventNewMob, photon.MapParams{1: int16(m.mob + inGameMobIndexOffset), 14: m.health})
		}
		got := h.GetActiveDungeon()
		if got.Mode != tt.mode || got.Level != tt.level {
			t.Errorf("%s = %v, level %d, want %v, %d", tt.name, got.Mode, got.Level, tt.mode, tt.level)
		}
		if closes := !got.CloseAt.IsZero(); closes == (tt.mode == DungeonModeAvalon) {
			t.Errorf("%s: the entrance closes at %v", tt.name, got.CloseAt)
		}
	}

	h.EnterDungeon(fameDay1)
	sendEvent(h, events.EventNewMob, photon.MapParams{1: int16(small + inGameMobIndexOffset), 14: byte(87)}) // as the game sends a low number
	if got := h.GetActiveDungeon().Level; got != 4 {
		t.Errorf("level from little health = %d", got)
	}

	// A chest knows better than a mob, and a mob does not change what it told.
	h.UpdateActiveRunMode(DungeonModeSolo)
	if got := h.GetActiveDungeon(); got.Mode != DungeonModeSolo || !got.CloseAt.Equal(fameDay1.Add(DungeonCloseTimeout)) {
		t.Errorf("after a chest = %v, closes at %v", got.Mode, got.CloseAt)
	}
	sendEvent(h, events.EventNewMob, photon.MapParams{1: int16(veteran + inGameMobIndexOffset), 14: int64(994)})
	if got := h.GetActiveDungeon().Mode; got != DungeonModeSolo {
		t.Errorf("a mob after the chest = %v", got)
	}
}

// The dungeon is fixed, so the files of the game tell its name and tier. On the way in and
// out, both messages of a recording tell the map, and the second one where the player was.
func TestStaticDungeon(t *testing.T) {
	t.Cleanup(func() { gameZones.Store(nil) })
	const dungeon, below = "DNG-KPR-01-MAIN-01", "DNG-KPR-01-SUB-02"
	now := fameDay1
	h := gatheringHandler(&now)
	h.currentZone = ZoneInfo{}
	useGameZones([]gamedata.Zone{
		{Index: dungeon, Name: "Deepwood Enclave", Tier: "5", Area: "ROY", Type: "DUNGEON_YELLOW"},
		{Index: "4213", Name: "Cairn Camain", Tier: "5", Area: "ROY", Type: "OPENPVP_YELLOW"},
	})
	enter := func(index, last string) {
		now = now.Add(time.Minute)
		h.handleChangeCluster(photon.MapParams{0: index})
		now = now.Add(5 * time.Second)
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: index, 66: last})
	}
	enter(dungeon, "4213") // the first map that the app sees
	want := DungeonRun{Mode: DungeonModeStatic, Dungeon: dungeon, Map: "4213", Faction: "Keeper", Tier: 4, Level: -1, Floors: 1}
	check := func(when string, r *DungeonRun) {
		t.Helper()
		if r == nil || r.Mode != want.Mode || r.Dungeon != want.Dungeon || r.Map != want.Map || r.Faction != want.Faction ||
			r.Tier != want.Tier || r.Level != want.Level || r.Floors != want.Floors || !r.CloseAt.IsZero() {
			t.Errorf("%s: %+v, want %+v", when, r, want)
		}
	}
	check("inside", h.GetActiveDungeon())
	if got := h.GetCurrentZone().DisplayString(); got != "Deepwood Enclave · T5 · Yellow" {
		t.Errorf("the zone is %q", got)
	}
	h.stats.addFame(100, now)
	enter(below, dungeon)
	want.Floors = 2
	check("below", h.GetActiveDungeon())
	if got := h.GetCurrentZone().DisplayString(); got != "Static Dungeon" {
		t.Errorf("a zone that is not in the files is %q", got)
	}
	enter("4213", below)
	if runs := h.GetDungeonRuns(); h.GetActiveDungeon() != nil || len(runs) != 1 || runs[0].Status != RunStatusDone || runs[0].Fame != 100 {
		t.Errorf("after the exit: %+v", runs)
	}
	enter(below, "4213")
	want = DungeonRun{Mode: DungeonModeStatic, Dungeon: below, Map: "4213", Faction: "Keeper", Tier: -1, Level: -1, Floors: 1}
	check("again", h.GetActiveDungeon())

	h.ResetPersistedState()
	h.currentZone = ZoneInfo{}
	enter(below, dungeon) // the app saw neither the first floor nor the entrance
	want.Map = ""
	check("opened inside", h.GetActiveDungeon())

	for index, faction := range map[string]string{
		"DNG-HER-01-MAIN-01": "Heretic", "DNG-MOR-01-SUB-031": "Morgana", "DNG-UND-02-MAIN-01": "Undead", "DNG-NEW-01-MAIN-01": "", "DNG-": "",
	} {
		if got := staticDungeonFaction(index); got != faction {
			t.Errorf("%s has %q enemies, want %q", index, got, faction)
		}
	}
}

func TestRunsByMap(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	visit := func(cluster, from string) {
		now = now.Add(time.Minute)
		enterFrom(h, cluster, from)
	}
	for _, tt := range []struct {
		name, kind string
		mode       DungeonMode
		floors     bool // another map of the type goes on with the run
		closes     bool
	}{
		{"Unknown", "RANDOMDUNGEON", DungeonModeUnknown, true, true},
		{"Abyssal", "HELLDUNGEON", DungeonModeAbyssalDepths, true, false},
		{"Expedition", "EXPEDITION", DungeonModeExpedition, true, false},
		{"Corrupted", "CORRUPTEDDUNGEON", DungeonModeCorrupted, false, false},
		{"HellGate", "HELLCLUSTER", DungeonModeHellGate, false, false},
		{"Mists", "MISTS", DungeonModeMists, false, false},
		{"MistsDungeon", "MISTSDUNGEON", DungeonModeMistsDungeon, false, false},
		{"AncientLands", "DRAGONAREA", DungeonModeAncientLands, false, false},
	} {
		first, second := "@"+tt.kind+"@a", "@"+tt.kind+"@b"
		before := len(h.GetDungeonRuns())
		visit(first, "3205")
		run := h.GetActiveDungeon()
		if run == nil || run.Mode != tt.mode || run.Mode.String() != tt.name || run.Map != "3205" || run.CloseAt.IsZero() == tt.closes {
			t.Errorf("%s = %+v", tt.name, run)
			continue
		}
		visit(second, first)
		want, floors := 2, 1
		if tt.floors {
			want, floors = 1, 2
		}
		runs := h.GetDungeonRuns()[before:]
		if len(runs) != want || runs[len(runs)-1].Floors != floors || runs[len(runs)-1].Status != RunStatusActive {
			t.Errorf("%s: %d runs after another map, %d floors", tt.name, len(runs), runs[len(runs)-1].Floors)
		}
		visit("3205", second)
		if h.GetActiveDungeon() != nil {
			t.Errorf("%s goes on outside", tt.name)
		}
		for i, r := range h.GetDungeonRuns()[before:] {
			if r.Status != RunStatusDone || r.Duration(now) != time.Duration(3-want)*time.Minute {
				t.Errorf("%s: run %d is %v after %v", tt.name, i, r.Status, r.Duration(now))
			}
		}
	}

	// From one type to another, without the open world in between.
	before := len(h.GetDungeonRuns())
	visit("@MISTS@a", "3205")
	visit("@MISTSDUNGEON@a", "@MISTS@a")
	visit("@MISTS@a", "@MISTSDUNGEON@a")
	visit("@ISLAND@a", "")
	runs := h.GetDungeonRuns()[before:]
	if len(runs) != 3 || runs[0].Mode != DungeonModeMists || runs[1].Mode != DungeonModeMistsDungeon || runs[2].Mode != DungeonModeMists ||
		runs[1].Map != "@MISTS@a" || h.GetActiveDungeon() != nil {
		t.Errorf("runs = %+v", runs)
	}
}

// What is in a run does not change the kind that its map told.
func TestRunKindFromTheMapStays(t *testing.T) {
	now := fameDay1
	for kind, want := range map[string]struct {
		mode    DungeonMode
		faction string
	}{
		"HELLDUNGEON": {DungeonModeAbyssalDepths, "Keeper"},
		"MISTS":       {DungeonModeMists, ""},
		"DRAGONAREA":  {DungeonModeAncientLands, ""},
	} {
		h := gatheringHandler(&now)
		h.LoadGameData(&gamedata.Data{Mobs: []gamedata.Mob{{UniqueName: "T5_MOB_RD_KEEPER_AXE", Tier: 5}}})
		enterFrom(h, "@"+kind+"@a", "3205")
		sendEvent(h, events.EventNewMob, photon.MapParams{1: int16(inGameMobIndexOffset)})
		seeChest(h, 5, "KEEPER_SOLO_CHEST_STANDARD")
		if r := h.GetActiveDungeon(); r.Mode != want.mode || r.Faction != want.faction || !r.CloseAt.IsZero() {
			t.Errorf("%s = %v of %q, closes at %v", kind, r.Mode, r.Faction, r.CloseAt)
		}
	}
}

// The values are those of a recording. By the files of the game the map begins to close
// at 40 minutes, and closes at 45.
func TestAncientLandsClosingTime(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	joined := func(params photon.MapParams) time.Time {
		sendEvent(h, events.EventDragonAreaPlayerJoinedInfo, params)
		if r := h.GetActiveDungeon(); r != nil {
			return r.CloseAt
		}
		return time.Time{}
	}
	info := photon.MapParams{0: int32(1), 2: int32(4), 4: int64(639343785253956404), 5: int64(639343782253956404)}
	joined(info) // without a run
	enterFrom(h, "@DRAGONAREA@a", "4213")
	if got := joined(photon.MapParams{0: int32(1)}); got != (time.Time{}) { // the interface needs it in UTC
		t.Errorf("closes at %v without a time", got)
	}
	want := time.Date(2027, 1, 1, 5, 35, 25, 395640400, time.UTC)
	if got := joined(info); !got.Equal(want) {
		t.Errorf("closes at %v, want %v", got, want)
	}
	enterFrom(h, "@DRAGONAREA@b", "4213")
	if got := h.GetActiveDungeon().CloseAt; !got.IsZero() {
		t.Errorf("the next map closes at %v", got)
	}
	enterFrom(h, "@MISTS@a", "4213")
	if got := joined(info); !got.IsZero() {
		t.Errorf("a late message of the Ancient Lands closes the Mists at %v", got)
	}
}

// The first enemies come just before the map.
func TestAbyssalDepthsGroup(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	h.mobDB.Store(&MobDatabase{loaded: true, mobs: []mobEntry{{UniqueName: "T6_MOB_HD_DEMON_SORCERER_TRIO", Tier: 6}}})
	see := func() { sendEvent(h, events.EventNewMob, photon.MapParams{1: int32(inGameMobIndexOffset)}) }
	enterFrom(h, "4000", "4001")
	see() // without a run
	enterFrom(h, "@HELLDUNGEON@a", "4000")
	if r := h.GetActiveDungeon(); r.Difficulty != "Trio" {
		t.Errorf("the group is %q", r.Difficulty)
	}
	now = now.Add(time.Hour)
	enterFrom(h, "@MISTS@a", "4213")
	see()
	if r := h.GetActiveDungeon(); r.Difficulty != "" {
		t.Errorf("the Mists are %q", r.Difficulty)
	}
}

func TestAbyssalDepthsClosingTime(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	joined := func(params photon.MapParams) time.Time {
		sendEvent(h, events.EventHellDungeonsPlayerJoinedInfo, params)
		if r := h.GetActiveDungeon(); r != nil {
			return r.CloseAt
		}
		return time.Time{}
	}
	info := photon.MapParams{0: int64(639344193101154873), 1: int64(639344190101154873), 2: int64(639344191901154873)}
	joined(info) // without a run
	enterFrom(h, "@HELLDUNGEON@a", "4000")
	if got := joined(photon.MapParams{}); got != (time.Time{}) {
		t.Errorf("closes at %v without a time", got)
	}
	want := time.Date(2027, 1, 1, 16, 55, 10, 115487300, time.UTC)
	if got := joined(info); !got.Equal(want) {
		t.Errorf("closes at %v, want %v", got, want)
	}
	enterFrom(h, "@HELLDUNGEON@b", "@HELLDUNGEON@a")
	info[0] = int64(639344193101154873 + 600_000_000)
	if got := joined(info); !got.Equal(want.Add(time.Minute)) || len(h.GetDungeonRuns()) != 1 {
		t.Errorf("the next floor closes at %v, in %d runs", got, len(h.GetDungeonRuns()))
	}
	enterFrom(h, "@MISTS@a", "4213")
	if got := joined(info); !got.IsZero() {
		t.Errorf("a late message of the Abyssal Depths closes the Mists at %v", got)
	}
}

// A Corrupted Dungeon tells its map before the entry, and only the entry tells the last
// map. The values are those of a recording, with the app opened next to the entrance.
func TestRunEntranceWithoutItsMap(t *testing.T) {
	h := NewAlbionHandler()
	change := func(cluster string) {
		h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: cluster, 2: ""})
	}
	join := func(cluster, last string) string {
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: cluster, 66: last})
		if r := h.GetActiveDungeon(); r != nil {
			return r.Map
		}
		return ""
	}
	const corrupted = "@CORRUPTEDDUNGEON@a"
	change(corrupted)
	if got := join(corrupted, corrupted); got != "" {
		t.Errorf("the run has its entrance in itself: %q", got)
	}
	if got := join(corrupted, "4213"); got != "4213" {
		t.Errorf("entrance in %q, want 4213", got)
	}
	if got := join(corrupted, "4000"); got != "4213" {
		t.Errorf("a known entrance became %q", got)
	}
	if got := join("4213", "4213"); got != "" || len(h.GetDungeonRuns()) != 1 {
		t.Errorf("outside: %q, %d runs", got, len(h.GetDungeonRuns()))
	}
}

func TestOpenedInsideADungeon(t *testing.T) {
	for code, want := range map[events.EventCode]struct {
		mode DungeonMode
		zone string
	}{
		events.EventCorruptedDungeonUpdate:      {DungeonModeCorrupted, "Corrupted Dungeon"},
		events.EventCorruptedDungeonStatus:      {DungeonModeCorrupted, "Corrupted Dungeon"},
		events.EventCorruptedDungeonInfamy:      {DungeonModeCorrupted, "Corrupted Dungeon"},
		events.EventUpdateDragonEnergy:          {DungeonModeAncientLands, "Ancient Lands"},
		events.EventNewDragonAreaExit:           {DungeonModeAncientLands, "Ancient Lands"},
		events.EventExpeditionQuestProgressInfo: {DungeonModeExpedition, "Expedition"},
		events.EventNewExpeditionCheckPoint:     {DungeonModeExpedition, "Expedition"},
	} {
		h := NewAlbionHandler()
		for range 2 { // it comes again and again
			sendEvent(h, code, photon.MapParams{1: byte(11)})
		}
		r := h.GetActiveDungeon()
		if r == nil || r.Mode != want.mode || r.Map != "" || len(h.GetDungeonRuns()) != 1 {
			t.Fatalf("%v: run %+v of %d", code, r, len(h.GetDungeonRuns()))
		}
		if got := h.GetCurrentZone().DisplayString(); got != want.zone {
			t.Errorf("zone = %q, want %q", got, want.zone)
		}
		enterFrom(h, "4213", "")
		if h.GetActiveDungeon() != nil || h.GetDungeonRuns()[0].Status != RunStatusDone {
			t.Errorf("%v: still inside after the exit", code)
		}
		sendEvent(h, code, photon.MapParams{1: byte(11)}) // a late one
		if h.GetActiveDungeon() != nil {
			t.Errorf("%v: a run on a known map", code)
		}
	}
}

// In the recordings these enemies are only seen in Random Dungeons, in the Mists or in the
// Ancient Lands or the Abyssal Depths, unlike what they summon, the wisps and the animals of the Roads.
func TestOpenedInsideByAnEnemy(t *testing.T) {
	mobs := []mobEntry{
		{UniqueName: "T5_MOB_RD_KEEPER_ELEMENTAL", Tier: 5, Health: 273},
		{UniqueName: "T5_MOB_RD_KEEPER_WISP_VETERAN", Tier: 5, Health: 1005},
		{UniqueName: "T8_MOB_RD_AVALON_MINION_ELITE", Tier: 8, Health: 9956},
		{UniqueName: "T6_MOB_ROAMING_MISTS_UNDEAD_GHOUL", Tier: 6},
		{UniqueName: "T5_MOB_CAMP_MISTS_MORGANA_SOLDIER", Tier: 5},
		{UniqueName: "T1_MOB_HIDE_MISTS_WOLPERTINGER", Tier: 1},
		{UniqueName: "T6_MOB_DA_KEEPER_FANATIC_BEAR", Tier: 6},
		{UniqueName: "T6_MOB_HD_DEMON_SORCERER_DUO", Tier: 6},
		{UniqueName: "T6_MOB_HD_DEMON_SORCERER_TRIO", Tier: 6},
	}
	wants := []DungeonRun{
		{Mode: DungeonModeSolo, Tier: 4, Faction: "Keeper"},
		{Mode: DungeonModeStandard, Tier: 4, Faction: "Keeper"},
		{Mode: DungeonModeAvalon, Tier: 7, Faction: "Avalon"},
		{Mode: DungeonModeMists, Tier: 5},
		{Mode: DungeonModeMists, Tier: 4},
		{Mode: DungeonModeMists, Tier: -1},
		{Mode: DungeonModeAncientLands, Tier: -1},
		{Mode: DungeonModeAbyssalDepths, Tier: -1, Difficulty: "Duo"},
		{Mode: DungeonModeAbyssalDepths, Tier: -1, Difficulty: "Trio"},
	}
	others := []mobEntry{
		{UniqueName: "T6_MOB_RD_KEEPER_PEBBLE_SUMMON", Tier: 6, Health: 885},
		{UniqueName: "T5_MOB_KEEPER_ELEMENTAL", Tier: 5, Health: 273},
		{UniqueName: "T4_MOB_UNIQUE_MISTS_PORTAL_WISP_DUO", Tier: 4},
		{UniqueName: "T6_MOB_CRITTER_HIDE_MISTCOUGAR", Tier: 6},
	}
	start := func() (*AlbionHandler, func(mob int)) {
		h := NewAlbionHandler()
		h.mobDB.Store(&MobDatabase{loaded: true, mobs: append(slices.Clone(mobs), others...)})
		return h, func(mob int) {
			sendEvent(h, events.EventNewMob, photon.MapParams{1: int32(inGameMobIndexOffset + mob)})
		}
	}
	for mob, want := range wants {
		h, see := start()
		see(mob)
		see(mob)
		r := h.GetActiveDungeon()
		if r == nil || r.Mode != want.Mode || r.Tier != want.Tier || r.Faction != want.Faction || r.Difficulty != want.Difficulty || len(h.GetDungeonRuns()) != 1 {
			t.Fatalf("%s: run = %+v of %d, want %+v", mobs[mob].UniqueName, r, len(h.GetDungeonRuns()), want)
		}
		if !r.CloseAt.IsZero() {
			t.Errorf("%s: closes at %v without an entry", mobs[mob].UniqueName, r.CloseAt)
		}
		if want.Mode.HasEntrance() {
			enterFrom(h, "@RANDOMDUNGEON@b", "@RANDOMDUNGEON@a")
			if r := h.GetActiveDungeon(); r.CloseAt.IsZero() != (want.Mode == DungeonModeAvalon) { // the enemy was just ahead of the map
				t.Errorf("%s: closes at %v after the entry", mobs[mob].UniqueName, r.CloseAt)
			}
			if r := h.GetActiveDungeon(); r == nil || len(h.GetDungeonRuns()) != 1 {
				t.Errorf("another floor is another run: %+v of %d", r, len(h.GetDungeonRuns()))
			}
		}
		enterFrom(h, "4213", "")
		see(mob)
		if h.GetActiveDungeon() != nil || len(h.GetDungeonRuns()) != 1 {
			t.Error("a run on a known map")
		}
	}
	h, see := start()
	for i := range others {
		see(len(mobs) + i)
	}
	see(len(mobs) + len(others)) // not in the files
	see(1 - inGameMobIndexOffset)
	if r := h.GetActiveDungeon(); r != nil {
		t.Errorf("run = %+v without an enemy of its own", r)
	}
}

// The health of an enemy tells the level, also when it comes just before its map.
func TestLevelFromAnEnemyAheadOfTheMap(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	h.mobDB.Store(&MobDatabase{loaded: true, mobs: []mobEntry{{UniqueName: "T5_MOB_RD_KEEPER_ELEMENTAL", Tier: 5, Health: 1000}},
		health: gamedata.MobHealth{Levels: []float64{1, 1.5}, Zones: []float64{1}}})
	sendEvent(h, events.EventNewMob, photon.MapParams{1: int32(inGameMobIndexOffset), 14: float32(1500)})
	now = now.Add(time.Millisecond)
	enterFrom(h, "@RANDOMDUNGEON@a", "4213")
	if r := h.GetActiveDungeon(); r == nil || r.Level != 1 || r.Tier != 4 {
		t.Errorf("run = %+v, want T5.1", r)
	}
}

func TestMobBeforeTheGameData(t *testing.T) {
	h := NewAlbionHandler()
	h.mobDB.Store(nil)
	sendEvent(h, events.EventNewMob, photon.MapParams{1: int32(inGameMobIndexOffset)})
	if r := h.GetActiveDungeon(); r != nil {
		t.Errorf("run = %+v without the files of the game", r)
	}
}

// The times and the maps are those of a recording: the app was opened inside the first
// Mists, and the enemies of the second came 1 ms before its map.
func TestMistsFromTheMists(t *testing.T) {
	now := fameDay1
	h := NewAlbionHandler()
	h.nowFunc = func() time.Time { return now }
	h.mobDB.Store(&MobDatabase{loaded: true, mobs: []mobEntry{
		{UniqueName: "T5_MOB_CAMP_MISTS_MORGANA_SOLDIER", Tier: 5},
		{UniqueName: "T6_MOB_ROAMING_MISTS_MORGANA_CULTIST", Tier: 6},
		{UniqueName: "T7_MOB_ROAMING_MISTS_MORGANA_CULTIST", Tier: 7},
		{UniqueName: "T1_MOB_HIDE_MISTS_WOLPERTINGER", Tier: 1},
	}})
	see := func(mob int) {
		sendEvent(h, events.EventNewMob, photon.MapParams{1: int32(inGameMobIndexOffset + mob)})
	}
	join := func(cluster, last string) {
		now = now.Add(time.Millisecond)
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: cluster, 65: last, 66: last})
	}
	check := func(when string, want ...DungeonRun) {
		t.Helper()
		runs := h.GetDungeonRuns()
		if len(runs) != len(want) {
			t.Fatalf("%s: %d runs, want %d", when, len(runs), len(want))
		}
		for i, r := range runs {
			if r.Mode != DungeonModeMists || r.Map != want[i].Map || r.Tier != want[i].Tier {
				t.Errorf("%s: run %d is %v of tier %d from %q, want %d from %q", when, i, r.Mode, r.Tier, r.Map, want[i].Tier, want[i].Map)
			}
		}
	}
	see(0)
	now = now.Add(8 * time.Minute)
	check("opened inside", DungeonRun{Tier: 4})
	see(1)
	see(2)
	join("@MISTS@b", "4213")
	check("the second", DungeonRun{Tier: 4, Map: "4213"}, DungeonRun{Tier: 6, Map: "4213"})
	now = now.Add(time.Minute)
	see(3) // an animal
	join("@MISTS@c", "4213")
	check("the third", DungeonRun{Tier: 4, Map: "4213"}, DungeonRun{Tier: 6, Map: "4213"}, DungeonRun{Tier: -1, Map: "4213"})
	see(1)
	now = now.Add(mapAhead - time.Millisecond)
	join("@MISTS@d", "4213") // these were seen on the map before
	now = now.Add(time.Minute)
	join("4000", "4000")
	now = now.Add(time.Minute)
	join("@MISTS@e", "4000") // the one before did not lead here
	runs := h.GetDungeonRuns()
	if r := runs[2]; r.Tier != 5 {
		t.Errorf("the third lost its tier: %d", r.Tier)
	}
	if r := runs[3]; r.Tier != -1 || r.Map != "4213" {
		t.Errorf("the fourth has the tier %d from %q", r.Tier, r.Map)
	}

	h.ResetPersistedState()
	h.currentZone = ZoneInfo{}
	for range 50 {
		now = now.Add(mapAhead)
		see(0)
	}
	if len(h.mobsAhead) != 1 {
		t.Errorf("%d mobs are kept", len(h.mobsAhead))
	}
	for _, cluster := range []string{"5000", "@MISTS@f"} { // out to another map, and in again
		now = now.Add(time.Minute)
		join(cluster, "5000")
	}
	check("another visit", DungeonRun{Tier: 4}, DungeonRun{Tier: -1, Map: "5000"})
}

// In a recording the exit of the Ancient Lands came 2 ms before their map. The app was
// opened next to the entrance, so it knew no map.
func TestNoticedOnTheWayIn(t *testing.T) {
	for _, tt := range []struct {
		code         events.EventCode
		kind, source string
		after        time.Duration
		runs, floors int
		first        string
	}{
		{events.EventNewDragonAreaExit, "DRAGONAREA", "4213", 2 * time.Millisecond, 1, 1, ""},
		{events.EventNewDragonAreaExit, "DRAGONAREA", "4213", 5 * time.Second, 2, 1, ""}, // another one
		{events.EventNewExpeditionCheckPoint, "EXPEDITION", "4213", 2 * time.Millisecond, 1, 1, "@EXPEDITION@a"},
		// Opened inside, and now on the next floor.
		{events.EventNewExpeditionCheckPoint, "EXPEDITION", "@EXPEDITION@z", 5 * time.Second, 1, 2, "@EXPEDITION@z"},
		{events.EventNewExpeditionCheckPoint, "EXPEDITION", "@EXPEDITION@z", 2 * time.Millisecond, 1, 2, "@EXPEDITION@z"},
		// Another type is never the same entry.
		{events.EventNewDragonAreaExit, "EXPEDITION", "4213", 2 * time.Millisecond, 2, 1, "@EXPEDITION@a"},
	} {
		now := fameDay1
		h := NewAlbionHandler()
		h.nowFunc = func() time.Time { return now }
		sendEvent(h, tt.code, photon.MapParams{})
		now = now.Add(tt.after)
		join := photon.MapParams{0: gatherer, 2: "Hero", 8: "@" + tt.kind + "@a", 65: tt.source, 66: "4213"}
		h.OnResponse(events.OperationJoin, 0, "", join)
		r := h.GetActiveDungeon()
		if r == nil || len(h.GetDungeonRuns()) != tt.runs || r.Mode != dungeonModes[ParseMapType("@"+tt.kind+"@a")] || r.Floors != tt.floors || r.Map != "4213" {
			t.Errorf("%s after %v: %+v of %d runs", tt.kind, tt.after, r, len(h.GetDungeonRuns()))
		}
		if tt.first == "" {
			continue // each map is a run of its own
		}
		for _, way := range [][2]string{{"@EXPEDITION@b", "@EXPEDITION@a"}, {tt.first, "@EXPEDITION@b"}} {
			enterFrom(h, way[0], way[1]) // one more floor, and back to the first
			if got := h.GetActiveDungeon().Floors; got != tt.floors+1 {
				t.Errorf("%s after %v: %d floors on %s", tt.kind, tt.after, got, way[0])
			}
		}
	}
}

// The recording has a Hunter one, and the others are from the files of the game.
func TestCorruptedDifficulty(t *testing.T) {
	h := NewAlbionHandler()
	change := func(cluster, kind string, tier any) *DungeonRun {
		h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: cluster, 1: "CORRUPT-001", 2: "", 4: kind, 5: tier})
		return h.GetActiveDungeon()
	}
	for i, tt := range []struct {
		kind string
		sent any
		want string
		tier int
	}{
		{"CORRUPTED_DUNGEON_BEGINNER", byte(5), "Hunter", 4},
		{"CORRUPTED_DUNGEON_INTERMEDIATE", byte(6), "Stalker", 5},
		{"CORRUPTED_DUNGEON_PRO", byte(8), "Slayer", 7},
		{"CORRUPTED_DUNGEON_NEW", byte(1), "", 0},
		{"CORRUPTED_DUNGEON_NEW", byte(9), "", -1},
		{"", nil, "", -1},
	} {
		cluster := "@CORRUPTEDDUNGEON@" + string(rune('a'+i))
		if r := change(cluster, tt.kind, tt.sent); r.Difficulty != tt.want || r.Tier != tt.tier {
			t.Errorf("%s = %q of tier %d, want %q of %d", tt.kind, r.Difficulty, r.Tier, tt.want, tt.tier)
		}
		enterFrom(h, cluster, "")
		if r := h.GetActiveDungeon(); r.Difficulty != tt.want || r.Tier != tt.tier {
			t.Errorf("%s after the entry = %q of tier %d", tt.kind, r.Difficulty, r.Tier)
		}
	}
	if r := change("@HELLDUNGEON@a", "CORRUPTED_DUNGEON_PRO", byte(8)); r.Difficulty != "" || r.Tier != -1 {
		t.Errorf("another kind has the difficulty %q of tier %d", r.Difficulty, r.Tier)
	}
}

// The values are those of a recording.
func TestMistsClosingTime(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	joined := func(params photon.MapParams) time.Time {
		sendEvent(h, events.EventMistsPlayerJoinedInfo, params)
		if r := h.GetActiveDungeon(); r != nil {
			return r.CloseAt
		}
		return time.Time{}
	}
	info := photon.MapParams{0: int32(2585), 1: int64(639342648435903990), 5: int64(639342657010390792)}
	joined(info) // without a run
	enterFrom(h, "@MISTS@a", "4000")
	if got := joined(photon.MapParams{0: int32(2585)}); got != (time.Time{}) { // the interface needs it in UTC
		t.Errorf("closes at %v without a time", got)
	}
	want := time.Date(2026, 12, 30, 22, 15, 1, 39079200, time.UTC)
	if got := joined(info); !got.Equal(want) {
		t.Errorf("closes at %v, want %v", got, want)
	}
	enterFrom(h, "@MISTS@b", "@MISTS@a")
	if got := h.GetActiveDungeon().CloseAt; !got.IsZero() {
		t.Errorf("the next map closes at %v", got)
	}
	enterFrom(h, "@MISTSDUNGEON@a", "@MISTS@b")
	if got := joined(info); !got.IsZero() {
		t.Errorf("a late message of the Mists closes the Abbey at %v", got)
	}
	enterFrom(h, "@RANDOMDUNGEON@a", "@MISTS@b")
	if got := joined(info); !got.Equal(now.Add(DungeonCloseTimeout)) {
		t.Errorf("the entrance closes at %v", got)
	}
}
