package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gametest"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// TestManagerHandleSourceDelegatesPreStart verifies the production adapter
// delegates channels, snapshot, debug, and export gating to the real
// session Manager before Start (no capture needed: backend.New builds the
// channels eagerly).
func TestManagerHandleSourceDelegatesPreStart(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mgr := session.New(session.Options{Discovery: true})
	handle := NewManagerHandle(mgr)
	src := handle.Source()
	if src == nil {
		t.Fatal("Source() = nil, want the manager-backed source")
	}
	svc := mgr.Service()
	if src.Events() != svc.Events {
		t.Error("Source.Events() is not the backend events channel")
	}
	if src.Stats() != svc.Stats {
		t.Error("Source.Stats() is not the backend stats channel")
	}
	if src.OnlineStatus() != svc.OnlineStatus {
		t.Error("Source.OnlineStatus() is not the backend online channel")
	}
	if snap := src.Snapshot(); !snap.Discovery {
		t.Error("Snapshot().Discovery = false, want true for a discovery manager")
	}

	handle.SetDebug(true)
	if !svc.IsDebug() {
		t.Error("backend IsDebug = false after SetDebug(true), want true")
	}
	if snap := src.Snapshot(); !snap.Debug {
		t.Error("Snapshot().Debug = false after SetDebug(true), want true (full BuildSnapshot delegation)")
	}
	if snap := src.Snapshot(); snap.Server.Known || snap.Logs == nil || snap.RecentRuns == nil {
		t.Errorf("Snapshot() = %#v, want BuildSnapshot shape (unknown server pre-detect, non-nil slices)", snap)
	}
	handle.SetDebug(false)
	if svc.IsDebug() {
		t.Error("backend IsDebug = true after SetDebug(false), want false (arg must not be hardcoded)")
	}
	if snap := src.Snapshot(); snap.Debug {
		t.Error("Snapshot().Debug = true after SetDebug(false), want false")
	}
	if snap := src.Snapshot(); snap.Server.Name != "Unknown" || snap.Zone.MapType != "Unknown" {
		t.Errorf("Snapshot() Server/Zone = %#v/%#v, want Unknown/Unknown pre-detect", snap.Server, snap.Zone)
	}

	if _, err := handle.ExportDiscoveredEvents("out"); err == nil || !strings.Contains(err.Error(), "handler is not available yet") {
		t.Errorf("Export pre-publish = %v, want handler-unavailable error", err)
	}

	plainMgr := session.New(session.Options{})
	plain := NewManagerHandle(plainMgr)
	if snap := plain.Source().Snapshot(); snap.Discovery {
		t.Error("discovery-off Snapshot().Discovery = true, want false (must not be hardcoded)")
	}
	if err := NewManagerHandle(session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	})).Start(); err == nil {
		t.Error("Start with a nonexistent device = nil error, want the capture failure (Start must delegate)")
	}
	if _, err := plain.ExportDiscoveredEvents("out"); err == nil || !strings.Contains(err.Error(), "discovery mode is not enabled") {
		t.Errorf("Export with discovery off = %v, want discovery-off error", err)
	}

	// A discovery manager whose capture fails to start still publishes its
	// handler pre-capture, so export lands under the requested dir (not cwd).
	dir := t.TempDir()
	disco := NewManagerHandle(session.New(session.Options{
		Discovery:      true,
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	}))
	_ = disco.Start() // capture fails; handler was published before capture
	path, err := disco.ExportDiscoveredEvents(dir)
	if err != nil {
		t.Fatalf("Export after failed start = %v, want success under %s", err, dir)
	}
	rel, relErr := filepath.Rel(dir, path)
	if relErr != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Errorf("export path = %q, want under requested dir %q (rel=%q err=%v)", path, dir, rel, relErr)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("exported file %q: %v, want it written", path, err)
	}
}

// TestNewManagerHandleNil verifies a nil Manager yields a nil handle so
// gui.Service.Start's nil-session guard fires instead of dereferencing a
// nil manager inside the assigned session.
func TestNewManagerHandleNil(t *testing.T) {
	if h := NewManagerHandle(nil); h != nil {
		t.Errorf("NewManagerHandle(nil) = %T, want nil interface", h)
	}
	if h := NewManagerHandle(&session.Manager{}); h != nil {
		t.Errorf("NewManagerHandle(zero Manager) = %T, want nil interface (nil backend service guard)", h)
	}
}

// TestManagerHandleStopDelegatesToRunningManager verifies Stop() reaches
// the session Manager (backend stop), skipping when loopback capture is
// unavailable in the environment.
func TestManagerHandleStopDelegatesToRunningManager(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mgr := session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("lo")},
	})
	handle := NewManagerHandle(mgr)
	if handle == nil {
		t.Fatal("NewManagerHandle(lo manager) = nil, want handle")
	}
	if err := handle.Start(); err != nil {
		t.Skipf("loopback capture unavailable in this environment: %v", err)
	}
	handle.Stop()
	if mgr.Service().IsRunning() {
		t.Error("backend still running after handle.Stop(), want Stop delegated to Manager")
	}
	if err := handle.Start(); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("Start after Stop = %v, want already-stopped error", err)
	}
}

// TestManagerHandlePlaySessions verifies the production adapter exposes the
// Manager's play sessions, bounded, and forwards the manual start.
func TestManagerHandlePlaySessions(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	start := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	for _, region := range []string{"UserData-AMERICA", "UserData-EUROPE"} {
		stored := make([]session.PlaySession, 300)
		for i := range stored {
			at := start.Add(time.Duration(i) * time.Hour)
			stored[i] = session.PlaySession{StartedAt: at, EndedAt: at.Add(time.Minute)}
		}
		path, err := storage.DataFileFor(region, storage.PlaySessionsFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.Save(path, stored); err != nil {
			t.Fatal(err)
		}
	}
	handle := NewManagerHandle(session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	}))
	_ = handle.Start() // the history loads before the capture fails
	got := handle.Source().Snapshot().PlaySessions
	if len(got) != 500 {
		t.Fatalf("PlaySessions = %d, want the newest 500 of 600", len(got))
	}
	if want := start.Add(299 * time.Hour); !got[0].StartedAt.Equal(want) {
		t.Errorf("newest = %v, want %v", got[0].StartedAt, want)
	}
	if err := handle.StartPlaySession(); err == nil || !strings.Contains(err.Error(), "capture is not running") {
		t.Errorf("StartPlaySession = %v, want the Manager's not-running error", err)
	}
}

func TestManagerHandleChoosesTheGameFolder(t *testing.T) {
	gametest.Isolate(t)
	game := t.TempDir()
	gametest.Write(t, game, nil)
	handle := NewManagerHandle(session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	}))
	if _, ok := handle.Challenge(time.Now()); ok {
		t.Error("goals before the start")
	}
	if _, ok := handle.FactionRank(handlers.FactionFortSterling, 0); ok {
		t.Error("a rank before the start")
	}
	if _, ok := handle.StandingRank(handlers.StandingBrecilien, 0); ok {
		t.Error("a rank of Brecilien before the start")
	}
	if got := handle.FactionDaily(); got != nil {
		t.Errorf("daily rewards before the start = %v", got)
	}
	if got := handle.GameFolder(); got != "" {
		t.Errorf("folder before the start = %q", got)
	}
	_ = handle.Start() // the capture fails, after the handler is ready
	if err := handle.ChooseGameFolder(t.TempDir()); err == nil {
		t.Error("a folder without the game gave no error")
	}
	if err := handle.ChooseGameFolder(game); err != nil {
		t.Fatal(err)
	}
	if got := handle.GameFolder(); got != game {
		t.Errorf("folder = %q, want %q", got, game)
	}
	january := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	if got, ok := handle.Challenge(january); !ok || got.Daily != 1200 || got.Total != 600000 {
		t.Errorf("challenge = %+v", got)
	}
	if got, ok := handle.Challenge(january.AddDate(0, 2, 0)); ok {
		t.Errorf("goals of a month without any = %+v", got)
	}
	if got, ok := handle.FactionRank(handlers.FactionFortSterling, 14007247388); !ok || got.Title != "Paladin" || got.Next != "Paragon" {
		t.Errorf("rank = %+v", got)
	}
	if got, ok := handle.StandingRank(handlers.StandingBrecilien, 0); !ok || got.Title != "Neutral" || got.Next != "Accepted" {
		t.Errorf("rank of Brecilien = %+v", got)
	}
	if got, ok := handle.StandingRank(handlers.StandingBrecilien, 500000000); !ok || got.Title != "Accepted" {
		t.Errorf("next rank of Brecilien = %+v", got)
	}
	if got, ok := handle.StandingRank(handlers.StandingDragons, 499999999); !ok || got.Title != "Novice" {
		t.Errorf("rank of the dragons = %+v", got)
	}
	if got := handle.FactionDaily(); !slices.Equal(got, []int64{1250, 2500, 5000}) {
		t.Errorf("daily rewards = %v", got)
	}
	if got := handle.Source().Snapshot().GameData; got.Folder != game || got.Items == 0 {
		t.Errorf("got %+v", got)
	}
}

func TestManagerHandleListsCharacters(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	for region, content := range map[string]string{
		"UserData-ASIA":   `{"characters": {"Hero": {"total": 7}}}`,
		"UserData-EUROPE": `{bad`,
		"":                `{bad`, // for the warning below
	} {
		dir := filepath.Join(root, "albion-lens", region)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "fame-history.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "gathering.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if region == "UserData-ASIA" {
			content = `{"characters": {"Hero": [{"item": "T4_RUNE", "amount": 3}]}}`
		}
		if err := os.WriteFile(filepath.Join(dir, "loot.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var handle SessionHandle
	var got []session.Character
	var loot []session.CharacterLoot
	var err, gatheringErr, lootErr error
	var name, source string
	handle = NewManagerHandle(session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
		Notify: func(_, message string) {
			// Sent once the handler is ready, before the capture fails.
			if strings.Contains(message, "could not load persisted state") {
				got, err = handle.Characters()
				_, gatheringErr = handle.Gathering()
				loot, lootErr = handle.Loot()
				handle.(managerHandle).mgr.Service().Handler().LoadGameData(&gamedata.Data{
					Sources: map[string]string{"@MOB": "Keeper"},
				})
				source = handle.SourceName("@MOB")
				name = handle.ItemName("T5_ROCK")
			}
		},
	}))
	if name := handle.ItemName("T5_ROCK"); name != "T5_ROCK" {
		t.Errorf("name before Start = %q", name)
	}
	if name := handle.SourceName("@MOB"); name != "@MOB" {
		t.Errorf("source before Start = %q", name)
	}
	if at, ok := handle.LastPlaySession(); ok {
		t.Errorf("last play session = %v, want none", at)
	}
	_ = handle.Start()
	if gatheringErr == nil || name == "" {
		t.Errorf("gathering: %v, item name %q; want an error and a name", gatheringErr, name)
	}
	if lootErr == nil || !strings.Contains(lootErr.Error(), "Europe") {
		t.Errorf("loot error = %v, want one that names Europe", lootErr)
	}
	if len(loot) != 1 || loot[0].Name != "Hero" || len(loot[0].Records) != 1 || loot[0].Records[0].Amount != 3 {
		t.Errorf("loot = %+v, want the one of Hero", loot)
	}
	if source != "Keeper" {
		t.Errorf("source = %q", source)
	}
	if len(got) != 1 || got[0].Name != "Hero" || got[0].Total != 7 {
		t.Errorf("characters = %+v, want Hero with 7", got)
	}
	if err == nil || !strings.Contains(err.Error(), "Europe") {
		t.Errorf("error = %v, want one that names Europe", err)
	}
}

func TestManagerHandlePartyUnknown(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mgr := session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	})
	handle := NewManagerHandle(mgr)
	if handle.PartyUnknown() {
		t.Error("a party without a handler")
	}
	_ = handle.Start() // capture fails, but the handler is there
	hero := bytes.Repeat([]byte{1}, 16)
	h := mgr.Service().Handler()
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int64(7), 1: hero, 2: "Hero"})
	if handle.PartyUnknown() {
		t.Error("a party before the game told of one")
	}
	h.OnEvent(byte(events.EventPartyOnClusterPartyJoined), photon.MapParams{
		0: hero, events.ParamEventCode: int16(events.EventPartyOnClusterPartyJoined),
	})
	if !handle.PartyUnknown() {
		t.Error("the map told of a party, whose members are not known")
	}
}

func TestManagerHandleFighters(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mgr := session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	})
	handle := NewManagerHandle(mgr)
	handle.ResetFighters() // must not panic without a handler
	handle.SetDamageResetOnMap(true)
	if handle.DamageSetup().MidMap {
		t.Error("asks for a setup without a handler")
	}
	if got := handle.Fighters(); len(got) != 0 {
		t.Errorf("fighters without a handler = %+v", got)
	}
	if got := handle.PartyGear(); len(got) != 0 {
		t.Errorf("party without a handler = %+v", got)
	}
	_ = handle.Start() // capture fails, but the handler is there
	h := mgr.Service().Handler()
	setup := func(step string, want handlers.DamageSetup) {
		t.Helper()
		if got := handle.DamageSetup(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: setup = %+v, want %+v", step, got, want)
		}
	}
	setup("start", handlers.DamageSetup{MidMap: true})
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int64(7), 2: "Hero"})
	setup("own number", handlers.DamageSetup{MidMap: true, Self: true})
	h.OnEvent(byte(events.EventPartyJoined), photon.MapParams{
		8: bytes.Repeat([]byte{2}, 16), 9: []string{"Ally"},
		events.ParamEventCode: int16(events.EventPartyJoined),
	})
	if got := handle.PartyGear(); len(got) != 2 || got[1].Name != "Ally" {
		t.Errorf("party = %+v, want Hero and Ally", got)
	}
	setup("party", handlers.DamageSetup{MidMap: true, Self: true, Party: true, Waiting: []string{"Ally"}})
	h.OnEvent(byte(events.EventHealthUpdate), photon.MapParams{
		0: int64(9), 2: float32(-100), 3: float32(500), 6: int64(7),
		events.ParamEventCode: int16(events.EventHealthUpdate),
	})
	if got := handle.Fighters(); len(got) != 2 || got[0].Name != "Hero" || got[0].Damage != 100 || got[1].Name != "Ally" {
		t.Errorf("fighters = %+v, want 100 damage of Hero, and Ally", got)
	}
	handle.ResetFighters()
	if got := handle.Fighters(); len(got) != 2 || got[0].Damage != 0 {
		t.Errorf("fighters after a reset = %+v", got)
	}
	hit := func() {
		h.OnEvent(byte(events.EventHealthUpdate), photon.MapParams{
			0: int64(9), 2: float32(-100), 3: float32(500), 6: int64(7),
			events.ParamEventCode: int16(events.EventHealthUpdate),
		})
	}
	for _, perMap := range []bool{true, false} { // the first was chosen before the start
		if !perMap {
			handle.SetDamageResetOnMap(false)
		}
		hit()
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int64(7), 2: "Hero"})
		if got := handle.Fighters()[0].Damage; (got == 0) != perMap {
			t.Errorf("per map %v: %d damage after a map change", perMap, got)
		}
	}
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int64(7), 1: bytes.Repeat([]byte{1}, 16), 2: "Hero"})
	setup("map load", handlers.DamageSetup{})
}

func TestManagerHandleRunChests(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	mgr := session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	})
	handle := NewManagerHandle(mgr)
	entered := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	if got := handle.RunChests(entered); got != nil {
		t.Errorf("chests without a handler = %+v", got)
	}
	_ = handle.Start() // capture fails, but the handler is there
	h := mgr.Service().Handler()
	h.EnterDungeon(entered)
	openChest(h)
	for _, step := range []string{"active", "finished"} {
		if got := handle.RunChests(entered); len(got) != 1 || got[0].Name != "KEEPER_SOLO_CHEST_RARE" {
			t.Errorf("%s: chests = %+v", step, got)
		}
		h.ExitDungeon(entered.Add(time.Minute))
	}
	if got := handle.RunChests(entered.Add(time.Second)); len(got) != 0 {
		t.Errorf("chests of no run = %+v", got)
	}
}
