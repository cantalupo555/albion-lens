package gui

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// fakeSnapshotSource is a test snapshotSource with directly controllable
// accessors (the real backend.Service is the production implementation).
type fakeSnapshotSource struct {
	handler  *handlers.AlbionHandler
	parser   *photon.Stats
	online   bool
	debug    bool
	server   serverdetect.ServerLocation
	zone     handlers.ZoneInfo
	player   string
	gameData backend.GameDataStatus
}

func (f *fakeSnapshotSource) Handler() *handlers.AlbionHandler { return f.handler }
func (f *fakeSnapshotSource) ParserStats() *photon.Stats       { return f.parser }
func (f *fakeSnapshotSource) GameData() backend.GameDataStatus { return f.gameData }
func (f *fakeSnapshotSource) IsOnline() bool                   { return f.online }
func (f *fakeSnapshotSource) IsDebug() bool                    { return f.debug }
func (f *fakeSnapshotSource) CurrentServer() serverdetect.ServerLocation {
	return f.server
}
func (f *fakeSnapshotSource) CurrentZone() handlers.ZoneInfo { return f.zone }
func (f *fakeSnapshotSource) LocalPlayerName() string        { return f.player }

// seedSnapshotHandler builds a handler with seeded fame, one completed
// dungeon run, and one active run.
func seedSnapshotHandler(t *testing.T) *handlers.AlbionHandler {
	t.Helper()
	h := handlers.NewAlbionHandler()
	h.SetLocalPlayer("Tester")
	entered := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	h.EnterDungeon(entered)
	h.UpdateActiveRunMode(handlers.DungeonModeStandard)
	h.UpdateActiveRunFaction("Keeper")
	h.UpdateActiveRunTier(6)
	h.OnEvent(0, photon.MapParams{
		1:                     int64(50_000_000_000),
		2:                     int64(1234 * 10_000),
		events.ParamEventCode: int16(events.EventUpdateFame),
	})
	h.OnEvent(0, photon.MapParams{
		1:                     "Mob",
		2:                     "Tester",
		3:                     true,
		5:                     int64(777 * 10_000),
		events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
	})
	// Distinct nonzero counters inside the completed run, so Respec,
	// RespecSilver, Kills, Deaths and Loot cross-assignment is observable.
	h.OnEvent(0, photon.MapParams{
		2:                     int64(555 * 10_000),
		3:                     int64(111 * 10_000),
		events.ParamEventCode: int16(events.EventUpdateReSpecPoints),
	})
	for _, victim := range []string{"EnemyA", "EnemyB"} {
		h.OnEvent(0, photon.MapParams{
			2:                     victim,
			10:                    "Tester",
			events.ParamEventCode: int16(events.EventDied),
		})
	}
	for _, killer := range []string{"KillerA", "KillerB", "KillerC"} {
		h.OnEvent(0, photon.MapParams{
			2:                     "Tester",
			10:                    killer,
			events.ParamEventCode: int16(events.EventDied),
		})
	}
	takeLoot(h, 4)
	openChest(h)
	h.ExitDungeon(entered.Add(10 * time.Minute))
	h.EnterDungeon(time.Now())
	h.UpdateActiveRunTier(9)
	return h
}

// openChest looks into a chest without taking anything.
func openChest(h *handlers.AlbionHandler) {
	h.OnEvent(0, photon.MapParams{0: int32(5), 3: "KEEPER_SOLO_CHEST_RARE", events.ParamEventCode: int16(events.EventNewLootChest)})
	h.OnEvent(0, photon.MapParams{0: int32(5), 1: byte(7), 13: byte(2), events.ParamEventCode: int16(events.EventUpdateLootChest)})
	h.OnEvent(0, photon.MapParams{0: int32(5), 1: []byte("chest"), 3: []int32{6}, events.ParamEventCode: int16(events.EventAttachItemContainer)})
}

// takeLoot takes everything from a bag, as the player "Tester".
func takeLoot(h *handlers.AlbionHandler, amount int32) {
	send := func(event events.EventCode, params photon.MapParams) {
		params[events.ParamEventCode] = int16(event)
		h.OnEvent(0, params)
	}
	bag := []byte("bag")
	send(events.EventNewLoot, photon.MapParams{0: int32(1), 3: "@MOB"})
	send(events.EventNewSimpleItem, photon.MapParams{0: int32(2), 1: int16(123), 2: amount})
	send(events.EventAttachItemContainer, photon.MapParams{0: int32(1), 1: bag, 3: []int32{2}})
	h.OnRequest(1, photon.MapParams{0: bag, 4: []int32{2}, 5: []int32{amount}, 253: int16(events.OperationInventoryMoveItems)})
	send(events.EventInventoryState, photon.MapParams{0: []int32{0}, 2: bag})
}

// TestBuildSnapshotFromHandler verifies BuildSnapshot maps handler totals,
// today's bucket, runs, and the accessors' status fields without drift.
func TestBuildSnapshotFromHandler(t *testing.T) {
	zone := handlers.ZoneInfo{MapType: handlers.MapTypeRandomDungeon, ClusterIndex: "4000", IslandName: "Test Island", HasDungeonInfo: true}
	src := &fakeSnapshotSource{
		handler:  seedSnapshotHandler(t),
		parser:   &photon.Stats{PacketsReceived: 100, PacketsProcessed: 90, PacketsMalformed: 2, EventsDecoded: 42, EventsDropped: 3, StartTime: time.Now().Add(-2 * time.Minute)},
		online:   true,
		debug:    false,
		server:   serverdetect.ServerLocationEurope,
		zone:     zone,
		player:   "Tester",
		gameData: backend.GameDataStatus{Folder: "/games/albion", Items: 12255},
	}

	snap := BuildSnapshot(src)

	if snap.Player != "Tester" {
		t.Errorf("Player = %q, want Tester", snap.Player)
	}
	if !snap.Online || snap.Debug {
		t.Errorf("Online/Debug = %v/%v, want true/false (swap must fail)", snap.Online, snap.Debug)
	}
	if want := src.handler.UsedEvents(); want == 0 || snap.Parser.EventsUsed != want {
		t.Errorf("EventsUsed = %d, want %d and not zero", snap.Parser.EventsUsed, want)
	}
	snapPair := BuildSnapshot(&fakeSnapshotSource{handler: src.handler, debug: true, player: "Tester"})
	if snapPair.Online || !snapPair.Debug {
		t.Errorf("Online/Debug = %v/%v, want false/true pairwise", snapPair.Online, snapPair.Debug)
	}
	if !snap.Server.Known || snap.Server.Name != "Europe" {
		t.Errorf("Server = %#v, want known Europe", snap.Server)
	}
	if snapPair.GameData != (GameDataDTO{}) {
		t.Errorf("GameData = %+v without a game, want nothing", snapPair.GameData)
	}
	// The game is read before the player is online, and shown at once.
	early := BuildSnapshot(&fakeSnapshotSource{gameData: backend.GameDataStatus{Folder: "/other", Items: 7}})
	if want := (GameDataDTO{Folder: "/other", Items: 7}); early.GameData != want {
		t.Errorf("GameData = %+v before the handler, want %+v", early.GameData, want)
	}
	if want := (GameDataDTO{Folder: "/games/albion", Items: 12255}); snap.GameData != want {
		t.Errorf("GameData = %+v, want %+v", snap.GameData, want)
	}
	if snap.Zone.ClusterIndex != "4000" || snap.Zone.Display != zone.DisplayString() || snap.Zone.MapType != "Random Dungeon" || snap.Zone.IslandName != "Test Island" || !snap.Zone.HasDungeonInfo {
		t.Errorf("Zone = %#v, want cluster 4000, display %q, island and dungeon-info", snap.Zone, zone.DisplayString())
	}
	if snap.Totals.Fame != 1234 {
		t.Errorf("Totals.Fame = %d, want seeded 1234", snap.Totals.Fame)
	}
	if snap.Today.Fame != 1234 {
		t.Errorf("Today.Fame = %d, want seeded daily 1234", snap.Today.Fame)
	}
	if snap.Session != snap.Today || snap.Session.Fame == 0 {
		t.Errorf("Session = %#v, want the gains seeded today %#v", snap.Session, snap.Today)
	}
	if snap.Parser.PacketsReceived != 100 || snap.Parser.PacketsProcessed != 90 || snap.Parser.PacketsMalformed != 2 || snap.Parser.EventsDecoded != 42 || snap.Parser.EventsDropped != 3 {
		t.Errorf("Parser = %#v, want seeded counters", snap.Parser)
	}
	if snap.Parser.UptimeSeconds <= 0 {
		t.Errorf("Parser.UptimeSeconds = %d, want > 0", snap.Parser.UptimeSeconds)
	}
	if snap.Parser.PacketsPerSecond <= 0 {
		t.Errorf("Parser.PacketsPerSecond = %v, want > 0 for the seeded parser", snap.Parser.PacketsPerSecond)
	}
	if snap.ActiveDungeon == nil {
		t.Fatal("ActiveDungeon = nil, want the active seeded run")
	}
	if snap.ActiveDungeon.Status != "Active" {
		t.Errorf("ActiveDungeon.Status = %q, want Active", snap.ActiveDungeon.Status)
	}
	if snap.ActiveDungeon.Tier != 9 || snap.ActiveDungeon.Deaths != 0 {
		t.Errorf("ActiveDungeon Tier/Deaths = %d/%d, want 9/0 distinct from completed run Tier/Deaths 6/3", snap.ActiveDungeon.Tier, snap.ActiveDungeon.Deaths)
	}
	if len(snap.RecentRuns) != 1 {
		t.Fatalf("RecentRuns = %d entries, want 1 completed run (active run excluded)", len(snap.RecentRuns))
	}
	run := snap.RecentRuns[0]
	if run.Status != "Done" {
		t.Errorf("RecentRuns[0].Status = %q, want Done", run.Status)
	}
	if run.Fame != 1234 {
		t.Errorf("RecentRuns[0].Fame = %d, want the 1234 fame seeded inside the run", run.Fame)
	}
	wantEntered := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	if run.Tier != 6 || run.Level != -1 {
		t.Errorf("RecentRuns[0] Tier/Level = %d/%d, want 6/-1 (level unknown sentinel; Tier distinct from seeded Deaths=3)", run.Tier, run.Level)
	}
	if run.Mode != "Group" || run.Faction != "Keeper" {
		t.Errorf("RecentRuns[0] Mode/Faction = %q/%q, want Group/Keeper", run.Mode, run.Faction)
	}
	if run.Silver != 777 || run.RespecSilver != 111 {
		t.Errorf("RecentRuns[0] Silver/RespecSilver = %d/%d, want 777/111 (swap must fail)", run.Silver, run.RespecSilver)
	}
	if run.Respec != 555 || run.Kills != 2 || run.Deaths != 3 || run.Loot != 4 {
		t.Errorf("RecentRuns[0] Respec/Kills/Deaths/Loot = %d/%d/%d/%d, want 555/2/3/4 distinct seeded counters (cross-assignment must fail)", run.Respec, run.Kills, run.Deaths, run.Loot)
	}
	if !run.CloseAt.Equal(wantEntered.Add(handlers.DungeonCloseTimeout)) {
		t.Errorf("RecentRuns[0].CloseAt = %v, want entered+close-timeout", run.CloseAt)
	}
	if !run.EnteredAt.Equal(wantEntered) || !run.ExitedAt.Equal(wantEntered.Add(10*time.Minute)) {
		t.Errorf("RecentRuns[0] window = %v..%v, want %v..%v", run.EnteredAt, run.ExitedAt, wantEntered, wantEntered.Add(10*time.Minute))
	}
	if snap.Logs == nil {
		t.Error("Logs = nil, want empty non-nil slice")
	}
}

// TestBuildSnapshotOfflineUnknownZero verifies the false/unknown wire
// state: an offline source with an unknown server and no dungeon info
// maps all three flags to false (hardcoding any true would misreport).
func TestBuildSnapshotOfflineUnknownZero(t *testing.T) {
	snap := BuildSnapshot(&fakeSnapshotSource{})
	if snap.Online {
		t.Error("Online = true, want false for an offline source")
	}
	if snap.Server.Known {
		t.Errorf("Server.Known = true, want false for unknown server (%#v)", snap.Server)
	}
	if snap.Zone.HasDungeonInfo {
		t.Errorf("Zone.HasDungeonInfo = true, want false without dungeon info (%#v)", snap.Zone)
	}
}

// TestBuildSnapshotNilGuards verifies nil service/source fields yield a
// zero snapshot with non-nil slices instead of panicking.
func TestBuildSnapshotNilGuards(t *testing.T) {
	for name, src := range map[string]snapshotSource{
		"nil source":  nil,
		"empty fake":  &fakeSnapshotSource{},
		"handleronly": &fakeSnapshotSource{handler: handlers.NewAlbionHandler()},
	} {
		t.Run(name, func(t *testing.T) {
			snap := BuildSnapshot(src)
			if snap.RecentRuns == nil {
				t.Error("RecentRuns = nil, want empty non-nil slice")
			}
			if snap.PlaySessions == nil {
				t.Error("PlaySessions = nil, want empty non-nil slice")
			}
			if snap.Logs == nil {
				t.Error("Logs = nil, want empty non-nil slice")
			}
			if snap.DebugFilter == nil {
				t.Error("DebugFilter = nil, want empty non-nil slice")
			}
			if snap.ActiveDungeon != nil {
				t.Errorf("ActiveDungeon = %#v, want nil", snap.ActiveDungeon)
			}
		})
	}
}

// TestConvertEventPayloads verifies every production payload kind converts
// to its DTO with a Go-formatted display message (mirroring the TUI).
func TestConvertEventPayloads(t *testing.T) {
	ts := time.Date(2026, 12, 6, 15, 4, 5, 0, time.UTC)

	cases := []struct {
		name       string
		event      backend.GameEvent
		wantMsg    string
		wantSubstr string
		check      func(t *testing.T, d *EventDataDTO)
	}{
		{
			name:    "fame formats like the TUI",
			event:   backend.GameEvent{Type: "fame", Timestamp: ts, Data: &handlers.FameEventData{Gained: 1234, Total: 50_000_000_000, AllTime: 1234, Daily: 1234}},
			wantMsg: "⭐ FAME: +1234 | Pool: 50000000000 | Total: 1234",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Fame == nil || d.Fame.Gained != 1234 || d.Fame.Total != 50_000_000_000 || d.Fame.AllTime != 1234 || d.Fame.Daily != 1234 {
					t.Errorf("Data.Fame = %#v, want seeded fame payload", d)
				}
			},
		},
		{
			name:    "silver formats like the TUI",
			event:   backend.GameEvent{Type: "silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 500, Total: 9999, Daily: 500, LootedBy: "Tester", LootedFrom: "Mob", Counted: true}},
			wantMsg: "💰 Tester looted silver (500) from Mob | Total: 9999",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Silver == nil || d.Silver.Amount != 500 || d.Silver.Total != 9999 || d.Silver.Daily != 500 || !d.Silver.Counted || d.Silver.LootedBy != "Tester" || d.Silver.LootedFrom != "Mob" {
					t.Errorf("Data.Silver = %#v, want seeded silver payload", d)
				}
			},
		},
		{
			name:    "silver without a source",
			event:   backend.GameEvent{Type: "silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 42, Total: 9000, LootedBy: "Tester"}},
			wantMsg: "💰 Tester looted silver (42) | Total: 9000",
			check:   func(*testing.T, *EventDataDTO) {},
		},
		{
			name:    "silver uncounted keeps amount and total",
			event:   backend.GameEvent{Type: "silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 42, Total: 9000, LootedBy: "Tester", LootedFrom: "Mob", Counted: false}},
			wantMsg: "💰 Tester looted silver (42) from Mob | Total: 9000",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Silver == nil || d.Silver.Amount != 42 || d.Silver.Total != 9000 || d.Silver.Counted {
					t.Errorf("Data.Silver = %#v, want uncounted silver payload", d)
				}
			},
		},
		{
			name:    "respec with silver cost formats like the TUI",
			event:   backend.GameEvent{Type: "respec", Timestamp: ts, Data: &handlers.RespecEventData{Gained: 100, PaidSilver: 250, Total: 1000, TotalSilver: 250, Daily: 100}},
			wantMsg: "🏆 RESPEC: +100 credits | Silver cost: -250 | Total: 1000",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Respec == nil || d.Respec.Gained != 100 || d.Respec.PaidSilver != 250 || d.Respec.Total != 1000 || d.Respec.TotalSilver != 250 || d.Respec.Daily != 100 {
					t.Errorf("Data.Respec = %#v, want seeded respec payload", d)
				}
			},
		},
		{
			name:    "respec without silver cost omits the cost",
			event:   backend.GameEvent{Type: "respec", Timestamp: ts, Data: &handlers.RespecEventData{Gained: 100, Total: 1000, Daily: 250}},
			wantMsg: "🏆 RESPEC: +100 credits | Total: 1000",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Respec == nil || d.Respec.Gained != 100 || d.Respec.PaidSilver != 0 || d.Respec.Total != 1000 || d.Respec.TotalSilver != 0 || d.Respec.Daily != 250 {
					t.Errorf("Data.Respec = %#v, want seeded free-respec payload", d)
				}
			},
		},
		{
			name:    "loot carries item and quantity",
			event:   backend.GameEvent{Type: "loot", Timestamp: ts, Data: &handlers.LootEventData{ItemName: "Adept's Bag", UniqueName: "T4_BAG", Quantity: 3, LootedBy: "Tester", LootedFrom: "Mob"}},
			wantMsg: "🎒 Adept's Bag x3 looted by Tester from Mob",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Loot == nil || d.Loot.Quantity != 3 || d.Loot.ItemName != "Adept's Bag" || d.Loot.UniqueName != "T4_BAG" || d.Loot.LootedBy != "Tester" || d.Loot.LootedFrom != "Mob" {
					t.Errorf("Data.Loot = %#v, want seeded loot payload", d)
				}
			},
		},
		{
			name:    "kill carries the cumulative total",
			event:   backend.GameEvent{Type: "kill", Timestamp: ts, Data: &handlers.KillEventData{TotalKills: 7}},
			wantMsg: "⚔️ Kill recorded (total kills: 7)",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Kill == nil || d.Kill.TotalKills != 7 {
					t.Errorf("Data.Kill = %#v, want seeded kill payload", d)
				}
			},
		},
		{
			name:    "death names victim and killer",
			event:   backend.GameEvent{Type: "death", Timestamp: ts, Data: &handlers.DeathEventData{Victim: "Tester", Killer: "Ganker", TotalDeaths: 3}},
			wantMsg: "💀 Tester killed by Ganker (total deaths: 3)",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Death == nil || d.Death.Victim != "Tester" || d.Death.Killer != "Ganker" || d.Death.TotalDeaths != 3 {
					t.Errorf("Data.Death = %#v, want seeded death payload", d)
				}
			},
		},
		{
			name:    "death without killer omits the by-phrase",
			event:   backend.GameEvent{Type: "death", Timestamp: ts, Data: &handlers.DeathEventData{Victim: "Tester", TotalDeaths: 3}},
			wantMsg: "💀 Tester died! (total deaths: 3)",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Death == nil || d.Death.Victim != "Tester" || d.Death.Killer != "" || d.Death.TotalDeaths != 3 {
					t.Errorf("Data.Death = %#v, want seeded empty-killer payload", d)
				}
			},
		},
		{
			name:    "zone uses the handler display label",
			event:   backend.GameEvent{Type: "zone", Timestamp: ts, Data: &handlers.ZoneEventData{MapType: handlers.MapTypeRandomDungeon, Display: "Random Dungeon", IslandName: "Isle", ClusterIndex: "4000", Previous: handlers.MapTypeMists}},
			wantMsg: "Random Dungeon",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Zone == nil || d.Zone.ClusterIndex != "4000" || d.Zone.MapType != "Random Dungeon" || d.Zone.Display != "Random Dungeon" || d.Zone.IslandName != "Isle" || d.Zone.Previous != "Mists" {
					t.Errorf("Data.Zone = %#v, want seeded zone payload", d)
				}
			},
		},
		{
			name:    "zone without display synthesizes typed island label",
			event:   backend.GameEvent{Type: "zone", Timestamp: ts, Data: &handlers.ZoneEventData{MapType: handlers.MapTypeRandomDungeon, IslandName: "Isle", ClusterIndex: "4000"}},
			wantMsg: "Random Dungeon — Isle",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Zone == nil || d.Zone.Display != "" || d.Zone.IslandName != "Isle" || d.Zone.ClusterIndex != "4000" {
					t.Errorf("Data.Zone = %#v, want fallback zone payload (empty Display, island/cluster kept)", d)
				}
			},
		},
		{
			name:    "zone without display synthesizes unknown cluster label",
			event:   backend.GameEvent{Type: "zone", Timestamp: ts, Data: &handlers.ZoneEventData{MapType: handlers.MapTypeUnknown, ClusterIndex: "4000"}},
			wantMsg: "4000",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.Zone == nil || d.Zone.Display != "" || d.Zone.ClusterIndex != "4000" {
					t.Errorf("Data.Zone = %#v, want fallback zone payload (empty Display, cluster kept)", d)
				}
			},
		},
		{
			name:    "backend message passes through untouched",
			event:   backend.GameEvent{Type: "info", Message: "Workers ready", Timestamp: ts},
			wantMsg: "Workers ready",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for message-only events", d)
				}
			},
		},
		{
			name:    "preset message wins over formatting",
			event:   backend.GameEvent{Type: "fame", Message: "custom", Timestamp: ts, Data: &handlers.FameEventData{Gained: 5, Total: 5, AllTime: 5, Daily: 5}},
			wantMsg: "custom",
		},
		{
			name:    "preset message wins for silver",
			event:   backend.GameEvent{Type: "silver", Message: "custom silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 5, Total: 5, LootedBy: "Tester", LootedFrom: "Mob"}},
			wantMsg: "custom silver",
		},
		{
			name:    "preset message wins for respec",
			event:   backend.GameEvent{Type: "respec", Message: "custom respec", Timestamp: ts, Data: &handlers.RespecEventData{Gained: 5, Total: 5}},
			wantMsg: "custom respec",
		},
		{
			name:    "preset message wins for loot",
			event:   backend.GameEvent{Type: "loot", Message: "custom loot", Timestamp: ts, Data: &handlers.LootEventData{ItemName: "Bag", Quantity: 1}},
			wantMsg: "custom loot",
		},
		{
			name:    "preset message wins for kill",
			event:   backend.GameEvent{Type: "kill", Message: "custom kill", Timestamp: ts, Data: &handlers.KillEventData{TotalKills: 9}},
			wantMsg: "custom kill",
		},
		{
			name:    "preset message wins for death",
			event:   backend.GameEvent{Type: "death", Message: "custom death", Timestamp: ts, Data: &handlers.DeathEventData{Victim: "Tester", Killer: "Ganker"}},
			wantMsg: "custom death",
		},
		{
			name:    "preset message wins for zone",
			event:   backend.GameEvent{Type: "zone", Message: "custom zone", Timestamp: ts, Data: &handlers.ZoneEventData{MapType: handlers.MapTypeRandomDungeon, Display: "Random Dungeon"}},
			wantMsg: "custom zone",
		},
		{
			name:    "debug string payload becomes DebugName",
			event:   backend.GameEvent{Type: "debug", Message: "local player detected from OpJoin", Timestamp: ts, Data: "Tester"},
			wantMsg: "local player detected from OpJoin",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.DebugName != "Tester" {
					t.Errorf("Data = %#v, want DebugName Tester", d)
				}
			},
		},
		{
			name:    "debug EventCode payload becomes DebugCode",
			event:   backend.GameEvent{Type: "debug", Message: "unknown", Timestamp: ts, Data: events.EventCode(231)},
			wantMsg: "unknown",
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.DebugCode == nil || *d.DebugCode != 231 {
					t.Errorf("Data = %#v, want DebugCode 231", d)
				}
			},
		},
		{
			name:    "debug EventCode without message synthesizes label",
			event:   backend.GameEvent{Type: "debug", Timestamp: ts, Data: events.EventCode(231)},
			wantMsg: fmt.Sprintf("🔍 %v (%d)", events.EventCode(231), 231),
			check: func(t *testing.T, d *EventDataDTO) {
				if d == nil || d.DebugCode == nil || *d.DebugCode != 231 {
					t.Errorf("Data = %#v, want DebugCode 231", d)
				}
			},
		},
		{
			name:    "typed-nil fame payload yields nil data",
			event:   backend.GameEvent{Type: "fame", Message: "preset nil", Timestamp: ts, Data: (*handlers.FameEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil fame payload", d)
				}
			},
		},
		{
			name:    "typed-nil silver payload yields nil data",
			event:   backend.GameEvent{Type: "silver", Message: "preset nil", Timestamp: ts, Data: (*handlers.SilverEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil silver payload", d)
				}
			},
		},
		{
			name:    "typed-nil loot payload yields nil data",
			event:   backend.GameEvent{Type: "loot", Message: "preset nil", Timestamp: ts, Data: (*handlers.LootEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil loot payload", d)
				}
			},
		},
		{
			name:    "typed-nil kill payload yields nil data",
			event:   backend.GameEvent{Type: "kill", Message: "preset nil", Timestamp: ts, Data: (*handlers.KillEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil kill payload", d)
				}
			},
		},
		{
			name:    "typed-nil death payload yields nil data",
			event:   backend.GameEvent{Type: "death", Message: "preset nil", Timestamp: ts, Data: (*handlers.DeathEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil death payload", d)
				}
			},
		},
		{
			name:    "typed-nil respec payload yields nil data",
			event:   backend.GameEvent{Type: "respec", Message: "preset nil", Timestamp: ts, Data: (*handlers.RespecEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil respec payload", d)
				}
			},
		},
		{
			name:    "typed-nil zone payload yields nil data",
			event:   backend.GameEvent{Type: "zone", Message: "preset nil", Timestamp: ts, Data: (*handlers.ZoneEventData)(nil)},
			wantMsg: "preset nil",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for typed-nil zone payload", d)
				}
			},
		},
		{
			name:    "unknown payload yields nil data",
			event:   backend.GameEvent{Type: "info", Message: "mystery", Timestamp: ts, Data: struct{ X int }{X: 1}},
			wantMsg: "mystery",
			check: func(t *testing.T, d *EventDataDTO) {
				if d != nil {
					t.Errorf("Data = %#v, want nil for unknown payloads", d)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ConvertEvent(tc.event)
			if got.Type != string(tc.event.Type) {
				t.Errorf("Type = %q, want %q", got.Type, tc.event.Type)
			}
			if !got.Timestamp.Equal(tc.event.Timestamp) {
				t.Errorf("Timestamp = %v, want %v", got.Timestamp, tc.event.Timestamp)
			}
			if tc.wantMsg != "" && got.Message != tc.wantMsg {
				t.Errorf("Message = %q, want %q", got.Message, tc.wantMsg)
			}
			if tc.wantSubstr != "" && !strings.Contains(got.Message, tc.wantSubstr) {
				t.Errorf("Message = %q, want substring %q", got.Message, tc.wantSubstr)
			}
			if tc.check != nil {
				tc.check(t, got.Data)
			}
		})
	}
}

var updateSnapshotFixture = flag.Bool("update", false, "update testdata/snapshot.json golden fixture")

// literalSnapshot is the deterministic wire-shape fixture shared with the
// frontend wire test. Times and counters are fixed literals.
func literalSnapshot() Snapshot {
	entered := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	return Snapshot{
		Version:     "0.12.0",
		Player:      "Tester",
		Online:      true,
		Debug:       false,
		Server:      ServerDTO{Name: "Europe", Known: true},
		Zone:        ZoneDTO{Display: "Sunken Catacombs", MapType: "Random Dungeon", ClusterIndex: "4000"},
		GameData:    GameDataDTO{Folder: "/games/albion", Items: 12255},
		Session:     StatValuesDTO{Fame: 321, Silver: 432, Respec: 54, RespecSilver: 65, Kills: 6, Deaths: 8, Loot: 9},
		Totals:      StatValuesDTO{Fame: 1234, Silver: 9999, Respec: 100, RespecSilver: 250, Kills: 7, Deaths: 3, Loot: 2},
		TotalsSince: "2026-12-27",
		Today:       StatValuesDTO{Fame: 555, Silver: 500, Respec: 66, RespecSilver: 77, Kills: 1, Deaths: 0, Loot: 1},
		Balance:     &BalanceDTO{Silver: 3973621, Gold: 150},
		Dollars:     &DollarsDTO{PremiumUSD: 14.95, PremiumSilver: 37076250, GoldPrice: 9887, SeenAt: "2027-01-01T04:37:08Z"},
		Party:       []PartyMemberDTO{{Name: "Hero", Self: true}, {Name: "Ann"}},
		Parser: ParserDTO{
			PacketsReceived: 100, PacketsProcessed: 90, PacketsMalformed: 2,
			EventsDecoded: 42, EventsUsed: 12, EventsDropped: 3, PacketsPerSecond: 1.5, UptimeSeconds: 120,
		},
		ActiveDungeon: &DungeonRunDTO{
			EnteredAt: entered.Add(time.Hour), Mode: "Solo", Status: "Active", Tier: 5, Level: 2,
			Fame: 50, Silver: 10, Respec: 21, RespecSilver: 22, Deaths: 23, Loot: 24, LootValue: 25, LootUnvalued: 26, BlackMarketGain: 35,
			PartyLoot: &RunLootDTO{Items: 32, Value: 33, Unvalued: 34},
			Greater:   true, Rarity: "Epic",
			Map: "Skysand Ridge · T5 · Yellow", Floors: 29, Party: 27, Chests: []ChestCountDTO{{ChestKindDTO: ChestKindDTO{Name: "Rare Chest", Rarity: "Rare", Boss: true}, Count: 31}}, Points: []RunPointsDTO{{Name: "Might", Gained: 28.5}},
		},
		RecentRuns: []DungeonRunDTO{{
			EnteredAt: entered, ExitedAt: entered.Add(10 * time.Minute),
			Mode: "Solo", Status: "Done", Tier: 3, Level: -1,
			Fame: 4321, Silver: 610, Respec: 12, RespecSilver: 34, Kills: 6, Deaths: 5, Loot: 7, LootValue: 8, LootUnvalued: 9, BlackMarketGain: 10,
			Points: []RunPointsDTO{}, Chests: []ChestCountDTO{},
		}},
		PlaySessions: []PlaySessionDTO{{
			StartedAt: entered, EndedAt: entered.Add(2 * time.Hour), Active: true, Server: "Europe",
			StatValuesDTO: StatValuesDTO{Fame: 8000, Silver: 900, Respec: 11, RespecSilver: 13, Kills: 4, Deaths: 1, Loot: 14},
		}},
		Logs: []LogDTO{{Level: "warning", Message: "could not load persisted state: corrupt", Timestamp: entered}},
		DebugFilter: []DebugCodeDTO{
			{Code: 1, Name: "Leave", Count: 42, Hidden: true},
			{Code: 231, Name: "PartyDisbanded", Count: 7, Hidden: false},
		},
	}
}

// TestSnapshotWireFixture guards the Go↔TS wire shape against drift:
// marshaling the literal snapshot must match the committed golden file.
func TestSnapshotWireFixture(t *testing.T) {
	data, err := json.MarshalIndent(literalSnapshot(), "", "  ")
	if err != nil {
		t.Fatalf("marshal literal snapshot: %v", err)
	}
	path := filepath.Join("testdata", "snapshot.json")
	if *updateSnapshotFixture {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden fixture: %v (run with -update to create)", err)
	}
	// Compare against the golden as checked out and against a CRLF variant
	// of it: Windows checkouts without .gitattributes deliver CRLF endings
	// while the marshal emits LF, so normalization must accept both shapes
	// on every platform (not only under CI checkout conversion).
	lf := bytes.ReplaceAll(golden, []byte("\r\n"), []byte("\n"))
	crlf := bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
	for name, variant := range map[string][]byte{"as checked out": golden, "CRLF variant": crlf} {
		want := bytes.ReplaceAll(variant, []byte("\r\n"), []byte("\n"))
		if !bytes.Equal(want, append(data, '\n')) {
			t.Errorf("snapshot wire fixture mismatch (%s)\ngot:\n%s\nwant:\n%s", name, data, want)
		}
	}

	// Marshal single-true permutations to pin the two boolean tags.
	for _, tc := range []struct {
		name          string
		snap          Snapshot
		online, debug bool
	}{
		{"only online", Snapshot{Player: "T", Online: true}, true, false},
		{"only debug", Snapshot{Player: "T", Debug: true}, false, true},
	} {
		raw, err := json.Marshal(tc.snap)
		if err != nil {
			t.Fatalf("%s: marshal: %v", tc.name, err)
		}
		var tags map[string]json.RawMessage
		if err := json.Unmarshal(raw, &tags); err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.name, err)
		}
		for key, want := range map[string]bool{"online": tc.online, "debug": tc.debug} {
			if got := string(tags[key]) == "true"; got != want {
				t.Errorf("%s: %s tag = %s, want %v (tag swap between the boolean fields)", tc.name, key, tags[key], want)
			}
		}
	}
}

// TestAPIMethodNamesMatchFrontendClient guards the hand-written Call.ByName
// client against Go service renames: every gui.Service.<Method> literal in
// api.ts must exist as an exported method on Service.
func TestAPIMethodNamesMatchFrontendClient(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "cmd", "gui", "frontend", "src", "api.ts"))
	if err != nil {
		t.Fatalf("read frontend api client: %v", err)
	}
	src := string(data)
	svcType := reflect.TypeOf(&Service{})
	for _, name := range []string{"GetSnapshot", "SetDebug", "SetDebugHidden"} {
		if _, ok := svcType.MethodByName(name); !ok {
			t.Errorf("gui.Service has no method %s", name)
		}
		needle := `"github.com/cantalupo555/albion-lens/internal/gui.Service.` + name + `"`
		if !strings.Contains(src, needle) {
			t.Errorf("api.ts does not call %s via Call.ByName", needle)
		}
	}
	for _, ev := range []string{EventNameSnapshot, EventNameEvents, EventNameLog} {
		if !strings.Contains(src, `"`+ev+`"`) {
			t.Errorf("api.ts does not subscribe to %q via Events.On", ev)
		}
	}
	// Each literal must live inside its own subscription function, so
	// swapping two EventName* values in service.go crosses the snapshot
	// and events channels loudly instead of staying green.
	subs := []struct{ fn, ev string }{
		{"onSnapshot", EventNameSnapshot},
		{"onEvents", EventNameEvents},
		{"onLog", EventNameLog},
	}
	for _, sub := range subs {
		fnHead := "function " + sub.fn + "("
		start := strings.Index(src, fnHead)
		if start < 0 {
			t.Errorf("api.ts has no %s subscription function", sub.fn)
			continue
		}
		body := src[start:]
		if next := strings.Index(body[len(fnHead):], "\nexport function"); next >= 0 {
			body = body[:len(fnHead)+next]
		}
		if !strings.Contains(body, `"`+sub.ev+`"`) {
			t.Errorf("%s does not subscribe to %q inside its own body", sub.fn, sub.ev)
		}
	}
}

// TestBuildSnapshotDistinctTotalsAndToday verifies totals and today's
// bucket map field-by-field with distinct sentinels (a Totals/Today swap
// or any cross-assignment goes red), plus zone island/dungeon-info and
// parser PPS mapping.
func TestBuildSnapshotDistinctTotalsAndToday(t *testing.T) {
	h := handlers.NewAlbionHandler()
	today := time.Now().Format("2006-01-02")
	contents := fmt.Sprintf(`{"version":2,"fame":9999,"silver":8888,"respec":777,"respec_silver":666,"kills":55,"deaths":44,"loot":33,"daily":{"%s":{"fame":1111,"silver":2222,"respec":333,"respec_silver":444,"kills":5,"deaths":4,"loot":3}},"since":"2026-12-05","saved_at":"2026-12-06T15:04:05Z"}`, today)
	path := filepath.Join(t.TempDir(), "stats.json")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write totals file: %v", err)
	}
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}

	zone := handlers.ZoneInfo{
		MapType:        handlers.MapTypeRandomDungeon,
		ClusterIndex:   "4000",
		IslandName:     "Test Island",
		HasDungeonInfo: true,
	}
	src := &fakeSnapshotSource{
		handler: h,
		parser:  &photon.Stats{PacketsReceived: 240, StartTime: time.Now().Add(-2 * time.Minute)},
		zone:    zone,
		player:  "Tester",
	}
	snap := BuildSnapshot(src)

	wantTotals := StatValuesDTO{Fame: 9999, Silver: 8888, Respec: 777, RespecSilver: 666, Kills: 55, Deaths: 44, Loot: 33}
	if snap.Totals != wantTotals {
		t.Errorf("Totals = %#v, want %#v", snap.Totals, wantTotals)
	}
	if snap.TotalsSince != "2026-12-05" {
		t.Errorf("TotalsSince = %q", snap.TotalsSince)
	}
	wantToday := StatValuesDTO{Fame: 1111, Silver: 2222, Respec: 333, RespecSilver: 444, Kills: 5, Deaths: 4, Loot: 3}
	if snap.Today != wantToday {
		t.Errorf("Today = %#v, want %#v", snap.Today, wantToday)
	}
	if snap.Session != (StatValuesDTO{}) {
		t.Errorf("Session = %#v, want zero after only loading persisted totals", snap.Session)
	}
	if snap.Zone.MapType != "Random Dungeon" || snap.Zone.IslandName != "Test Island" || !snap.Zone.HasDungeonInfo {
		t.Errorf("Zone = %#v, want Random Dungeon / Test Island / HasDungeonInfo", snap.Zone)
	}
	if snap.Zone.Display != zone.DisplayString() {
		t.Errorf("Zone.Display = %q, want DisplayString() %q (MapType.String() must fail)", snap.Zone.Display, zone.DisplayString())
	}
	if snap.Parser.PacketsPerSecond <= 1.5 || snap.Parser.PacketsPerSecond >= 2.5 {
		t.Errorf("Parser.PacketsPerSecond = %v, want ~2.0 for 240 packets over ~120s", snap.Parser.PacketsPerSecond)
	}
	if snap.Parser.UptimeSeconds < 100 || snap.Parser.UptimeSeconds > 140 {
		t.Errorf("Parser.UptimeSeconds = %d, want ~120 for the seeded start time", snap.Parser.UptimeSeconds)
	}
	if snap.Server.Known {
		t.Errorf("Server.Known = true, want false for the zero-value server (HasDungeonInfo=true must not leak into Known)")
	}
	snapKnown := BuildSnapshot(&fakeSnapshotSource{handler: h, server: serverdetect.ServerLocationEurope, player: "Tester"})
	if !snapKnown.Server.Known || snapKnown.Online {
		t.Errorf("known-server offline snapshot = Known %v / Online %v, want true/false (Known must not follow IsOnline)", snapKnown.Server.Known, snapKnown.Online)
	}
}

// TestBuildSnapshotRecentRunsCoversRetention verifies the snapshot
// carries the full retained run history (handler cap 500): completed
// runs oldest-first, the active run only in ActiveDungeon, a 501-run
// seed keeps the newest 500, and DebugFilter starts empty non-nil.
func TestBuildSnapshotRecentRunsCoversRetention(t *testing.T) {
	h := handlers.NewAlbionHandler()
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i := range 6 {
		entered := base.Add(time.Duration(i) * time.Hour)
		h.EnterDungeon(entered)
		h.ExitDungeon(entered.Add(10 * time.Minute))
	}
	h.EnterDungeon(time.Now()) // active: exposed separately, never in RecentRuns

	snap := BuildSnapshot(&fakeSnapshotSource{handler: h})
	if len(snap.RecentRuns) != 6 {
		t.Fatalf("RecentRuns = %d entries, want all 6 completed runs (retention, not last-5)", len(snap.RecentRuns))
	}
	if !snap.RecentRuns[0].EnteredAt.Equal(base) || !snap.RecentRuns[5].EnteredAt.Equal(base.Add(5*time.Hour)) {
		t.Errorf("RecentRuns bounds = %v..%v, want oldest-first retention window", snap.RecentRuns[0].EnteredAt, snap.RecentRuns[5].EnteredAt)
	}
	if snap.ActiveDungeon == nil {
		t.Fatal("ActiveDungeon = nil, want the active run")
	}
	if snap.DebugFilter == nil || len(snap.DebugFilter) != 0 {
		t.Errorf("DebugFilter = %#v, want empty non-nil from BuildSnapshot", snap.DebugFilter)
	}

	h2 := handlers.NewAlbionHandler()
	for i := range 501 {
		entered := base.Add(time.Duration(i) * time.Hour)
		h2.EnterDungeon(entered)
		h2.ExitDungeon(entered.Add(10 * time.Minute))
	}
	snap2 := BuildSnapshot(&fakeSnapshotSource{handler: h2})
	if len(snap2.RecentRuns) != 500 {
		t.Fatalf("RecentRuns at retention bound = %d, want 500", len(snap2.RecentRuns))
	}
	if !snap2.RecentRuns[0].EnteredAt.Equal(base.Add(time.Hour)) {
		t.Errorf("oldest retained run = %v, want the second seeded run (first fell off the 500 cap)", snap2.RecentRuns[0].EnteredAt)
	}
}

// TestConvertEventWireTags guards the EventDataDTO JSON tags on the wire:
// payload field renames must fail marshal assertions, not just struct
// assertions.
func TestConvertEventWireTags(t *testing.T) {
	ts := time.Date(2026, 12, 6, 15, 4, 5, 0, time.UTC)
	cases := []struct {
		name  string
		event backend.GameEvent
		kind  string
		want  map[string]any
	}{
		{"fame", backend.GameEvent{Type: "fame", Timestamp: ts, Data: &handlers.FameEventData{Gained: 1234, Total: 50_000_000_000, AllTime: 1234, Daily: 1234}},
			"fame", map[string]any{"gained": float64(1234), "total": float64(50_000_000_000), "all_time": float64(1234), "daily": float64(1234)}},
		{"silver", backend.GameEvent{Type: "silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 500, Total: 9999, Daily: 500, Counted: true, LootedBy: "Tester", LootedFrom: "Mob"}},
			"silver", map[string]any{"amount": float64(500), "total": float64(9999), "daily": float64(500), "looted_by": "Tester", "looted_from": "Mob", "counted": true}},
		{"loot", backend.GameEvent{Type: "loot", Timestamp: ts, Data: &handlers.LootEventData{ItemName: "Adept's Bag", UniqueName: "T4_BAG", Quantity: 3, LootedBy: "Tester", LootedFrom: "Mob"}},
			"loot", map[string]any{"item_name": "Adept's Bag", "unique_name": "T4_BAG", "quantity": float64(3), "looted_by": "Tester", "looted_from": "Mob"}},
		{"kill", backend.GameEvent{Type: "kill", Timestamp: ts, Data: &handlers.KillEventData{TotalKills: 7}},
			"kill", map[string]any{"total_kills": float64(7)}},
		{"death", backend.GameEvent{Type: "death", Timestamp: ts, Data: &handlers.DeathEventData{Victim: "Tester", Killer: "Ganker", TotalDeaths: 3}},
			"death", map[string]any{"victim": "Tester", "killer": "Ganker", "total_deaths": float64(3)}},
		{"respec", backend.GameEvent{Type: "respec", Timestamp: ts, Data: &handlers.RespecEventData{Gained: 100, PaidSilver: 250, Total: 1000, TotalSilver: 250, Daily: 100}},
			"respec", map[string]any{"gained": float64(100), "paid_silver": float64(250), "total_silver": float64(250)}},
		{"zone", backend.GameEvent{Type: "zone", Timestamp: ts, Data: &handlers.ZoneEventData{MapType: handlers.MapTypeRandomDungeon, Display: "Random Dungeon", ClusterIndex: "4000"}},
			"zone", map[string]any{"cluster_index": "4000", "map_type": "Random Dungeon"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(ConvertEvent(tc.event))
			if err != nil {
				t.Fatalf("marshal event: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("unmarshal event: %v", err)
			}
			dataObj, ok := decoded["data"].(map[string]any)
			if !ok {
				t.Fatalf("marshaled event %s has no data object", raw)
			}
			kindObj, ok := dataObj[tc.kind].(map[string]any)
			if !ok {
				t.Fatalf("marshaled event %s has no %q kind object", raw, tc.kind)
			}
			for key, want := range tc.want {
				if kindObj[key] != want {
					t.Errorf("%s wire key %q = %v, want %v (full: %s)", tc.name, key, kindObj[key], want, raw)
				}
			}
		})
	}

	snapData, err := json.Marshal(literalSnapshot())
	if err != nil {
		t.Fatalf("marshal literal snapshot: %v", err)
	}
	if !strings.Contains(string(snapData), `"active_dungeon"`) || !strings.Contains(string(snapData), `"status":"Active"`) {
		t.Errorf("marshaled literal snapshot %s does not carry a present active_dungeon", snapData)
	}

	// Nil ActiveDungeon must be omitted entirely (omitempty), matching the
	// optional TS field — never serialized as null.
	nilData, err := json.Marshal(BuildSnapshot(nil))
	if err != nil {
		t.Fatalf("marshal nil snapshot: %v", err)
	}
	if strings.Contains(string(nilData), "active_dungeon") {
		t.Errorf("nil snapshot marshals active_dungeon key: %s", nilData)
	}
	// debug_code wire key carries the numeric code for EventCode payloads.
	debugRaw, err := json.Marshal(ConvertEvent(backend.GameEvent{Type: "debug", Timestamp: ts, Data: events.EventCode(231)}))
	if err != nil {
		t.Fatalf("marshal debug event: %v", err)
	}
	var debugDecoded map[string]any
	if err := json.Unmarshal(debugRaw, &debugDecoded); err != nil {
		t.Fatalf("unmarshal debug event: %v", err)
	}
	if dataObj, ok := debugDecoded["data"].(map[string]any); !ok || dataObj["debug_code"] != float64(231) {
		t.Errorf("debug event wire data = %v, want debug_code 231", debugDecoded["data"])
	}

	// Nil-Data events must omit the data key entirely (omitempty), never
	// serialize as "data":null — the TS EventDTO.data field is optional.
	nilRaw, err := json.Marshal(ConvertEvent(backend.GameEvent{Type: "info", Message: "hi", Timestamp: ts}))
	if err != nil {
		t.Fatalf("marshal nil-data event: %v", err)
	}
	if strings.Contains(string(nilRaw), `"data"`) {
		t.Errorf("nil-data event marshaled with data key: %s, want omitted", nilRaw)
	}
}

// TestBuildSnapshotNilHandlerPopulatesRest verifies a nil handler still
// populates player/status/server/zone/parser from the other accessors
// (the handler-nil early return must not discard them).
func TestBuildSnapshotNilHandlerPopulatesRest(t *testing.T) {
	zone := handlers.ZoneInfo{MapType: handlers.MapTypeRandomDungeon, ClusterIndex: "4000", IslandName: "Isle", HasDungeonInfo: true}
	src := &fakeSnapshotSource{
		parser: &photon.Stats{
			PacketsReceived: 100, PacketsProcessed: 90, PacketsMalformed: 2,
			EventsDecoded: 42, EventsDropped: 3, StartTime: time.Now().Add(-2 * time.Minute),
		},
		online: true, debug: true,
		server: serverdetect.ServerLocationEurope,
		zone:   zone,
		player: "Tester",
	}
	snap := BuildSnapshot(src)
	if snap.Player != "Tester" || !snap.Online || !snap.Debug {
		t.Errorf("status fields = %q/%v/%v, want Tester/true/true", snap.Player, snap.Online, snap.Debug)
	}
	if !snap.Server.Known || snap.Server.Name != "Europe" {
		t.Errorf("Server = %#v, want known Europe", snap.Server)
	}
	if snap.Zone.Display != zone.DisplayString() || snap.Zone.IslandName != "Isle" || !snap.Zone.HasDungeonInfo {
		t.Errorf("Zone = %#v, want populated from the accessor zone", snap.Zone)
	}
	if snap.Parser.PacketsReceived != 100 || snap.Parser.EventsDecoded != 42 || snap.Parser.EventsDropped != 3 {
		t.Errorf("Parser = %#v, want seeded counters despite nil handler", snap.Parser)
	}
	if snap.Totals.Fame != 0 || snap.ActiveDungeon != nil {
		t.Errorf("handler-derived fields = %#v/%#v, want zero/nil", snap.Totals, snap.ActiveDungeon)
	}
}

// eventFixtureEvents builds one converted event per payload kind for the
// cross-language event golden fixture.
func eventFixtureEvents() []EventDTO {
	ts := time.Date(2026, 12, 6, 15, 4, 5, 0, time.UTC)
	return []EventDTO{
		ConvertEvent(backend.GameEvent{Type: "fame", Timestamp: ts, Data: &handlers.FameEventData{Gained: 1234, Total: 50_000_000_000, AllTime: 987_654, Daily: 4321}}),
		ConvertEvent(backend.GameEvent{Type: "silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 500, Total: 9999, Daily: 125, Counted: true, LootedBy: "Tester", LootedFrom: "Mob"}}),
		ConvertEvent(backend.GameEvent{Type: "loot", Timestamp: ts, Data: &handlers.LootEventData{ItemName: "Adept's Bag", UniqueName: "T4_BAG", Quantity: 3, LootedBy: "Tester", LootedFrom: "Mob"}}),
		ConvertEvent(backend.GameEvent{Type: "kill", Timestamp: ts, Data: &handlers.KillEventData{TotalKills: 7}}),
		ConvertEvent(backend.GameEvent{Type: "death", Timestamp: ts, Data: &handlers.DeathEventData{Victim: "Tester", Killer: "Ganker", TotalDeaths: 3}}),
		ConvertEvent(backend.GameEvent{Type: "respec", Timestamp: ts, Data: &handlers.RespecEventData{Gained: 100, PaidSilver: 250, Total: 1000, TotalSilver: 750, Daily: 25}}),
		ConvertEvent(backend.GameEvent{Type: "zone", Timestamp: ts, Data: &handlers.ZoneEventData{MapType: handlers.MapTypeRandomDungeon, Display: "Sunken Catacombs", IslandName: "Isle", ClusterIndex: "4000", Previous: handlers.MapTypeMists}}),
		ConvertEvent(backend.GameEvent{Type: "debug", Message: "local player detected", Timestamp: ts, Data: "Tester"}),
		ConvertEvent(backend.GameEvent{Type: "debug", Timestamp: ts, Data: events.EventCode(231)}),
		ConvertEvent(backend.GameEvent{Type: "info", Message: "plain-info", Timestamp: ts}),
		ConvertEvent(backend.GameEvent{Type: "silver", Timestamp: ts, Data: &handlers.SilverEventData{Amount: 321, Total: 9999, Daily: 123, Counted: false, LootedBy: "Other", LootedFrom: "Mob"}}),
		ConvertEvent(backend.GameEvent{Type: "debug", Timestamp: ts, Data: events.EventCode(0)}),
	}
}

// TestEventWireFixture guards every EventDataDTO kind's JSON tags on the
// wire against the committed golden shared with the frontend wire test.
func TestEventWireFixture(t *testing.T) {
	data, err := json.MarshalIndent(eventFixtureEvents(), "", "  ")
	if err != nil {
		t.Fatalf("marshal event fixture: %v", err)
	}
	path := filepath.Join("testdata", "event.json")
	if *updateSnapshotFixture {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read event golden fixture: %v (run with -update to create)", err)
	}
	lf := bytes.ReplaceAll(golden, []byte("\r\n"), []byte("\n"))
	crlf := bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
	for name, variant := range map[string][]byte{"as checked out": golden, "CRLF variant": crlf} {
		want := bytes.ReplaceAll(variant, []byte("\r\n"), []byte("\n"))
		if !bytes.Equal(want, append(data, '\n')) {
			t.Errorf("event wire fixture mismatch (%s)\ngot:\n%s\nwant:\n%s", name, data, want)
		}
	}
}

func TestToPlaySessionDTOs(t *testing.T) {
	start := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	got := toPlaySessionDTOs([]session.PlaySessionInfo{
		{
			PlaySession: session.PlaySession{
				StartedAt: start, EndedAt: start.Add(time.Hour),
				StatValues: handlers.StatValues{Fame: 1, Silver: 2, Respec: 3, RespecSilver: 4, Kills: 5, Deaths: 6, Loot: 7},
			},
			Server: serverdetect.ServerLocationAsia,
			Active: true,
		},
		{},
	})
	want := []PlaySessionDTO{
		{
			StartedAt: start, EndedAt: start.Add(time.Hour), Active: true, Server: "Asia",
			StatValuesDTO: StatValuesDTO{Fame: 1, Silver: 2, Respec: 3, RespecSilver: 4, Kills: 5, Deaths: 6, Loot: 7},
		},
		{Server: "Unknown"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DTOs = %+v, want %+v", got, want)
	}
}

func TestToPlaySessionDTOsIsNeverNil(t *testing.T) {
	if got := toPlaySessionDTOs(nil); got == nil || len(got) != 0 {
		t.Errorf("DTOs of nil = %#v, want an empty non-nil slice", got)
	}
}

func TestBuildSnapshotBalance(t *testing.T) {
	h := handlers.NewAlbionHandler()
	src := &fakeSnapshotSource{handler: h}
	if got := BuildSnapshot(src).Balance; got != nil {
		t.Errorf("balance = %+v before the game told, want none", got)
	}
	h.OnEvent(81, photon.MapParams{1: int64(39736212646), 2: int32(1500000)})
	if got := BuildSnapshot(src).Balance; got == nil || *got != (BalanceDTO{Silver: 3973621, Gold: 150}) {
		t.Errorf("balance = %+v", got)
	}
}

func TestBuildSnapshotParty(t *testing.T) {
	h := handlers.NewAlbionHandler()
	src := &fakeSnapshotSource{handler: h}
	if got := BuildSnapshot(src).Party; got == nil || len(got) != 0 {
		t.Errorf("party = %#v without one, want an empty list", got)
	}
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{1: []byte("hero567890123456"), 2: "Hero"})
	h.OnEvent(1, photon.MapParams{252: int16(events.EventPartyPlayerJoined), 1: []byte("ann4567890123456"), 2: "Ann"})
	if got, want := BuildSnapshot(src).Party, []PartyMemberDTO{{Name: "Hero", Self: true}, {Name: "Ann"}}; !slices.Equal(got, want) {
		t.Errorf("party = %+v, want %+v", got, want)
	}
}

func TestDungeonBlackMarketGain(t *testing.T) {
	run := handlers.DungeonRun{Loot: 1, LootValue: 500000, BlackMarketGain: 305199}
	if got := toDungeonRunDTO(run, nil).BlackMarketGain; got != 30 {
		t.Errorf("gain = %d, want 30", got)
	}
}

func TestDungeonLootValue(t *testing.T) {
	for _, tt := range []struct {
		run  handlers.DungeonRun
		want [2]int64
	}{
		{handlers.DungeonRun{Loot: 5, LootValue: 449999, LootUnvalued: 2}, [2]int64{44, 2}}, // cut, as the game does
		{handlers.DungeonRun{Loot: 5, LootValue: 9999}, [2]int64{0, 0}},                     // less than one silver is still a value
		{handlers.DungeonRun{Loot: 5, LootUnvalued: 5}, [2]int64{0, 5}},
		{handlers.DungeonRun{Loot: 5}, [2]int64{0, 5}}, // saved by an older version
		{handlers.DungeonRun{}, [2]int64{0, 0}},
	} {
		run, want := tt.run, tt.want
		got := toDungeonRunDTO(run, nil)
		if got.Loot != run.Loot || [2]int64{got.LootValue, got.LootUnvalued} != want {
			t.Errorf("%d items = %d silver, %d without a value, want %v", got.Loot, got.LootValue, got.LootUnvalued, want)
		}
	}
}

func TestDungeonRunTellsWhichMists(t *testing.T) {
	for _, run := range []handlers.DungeonRun{{}, {Greater: true}, {Rarity: "Epic"}, {Greater: true, Rarity: "Rare"}, {Difficulty: "Hunter"}} {
		if got := toDungeonRunDTO(run, nil); got.Greater != run.Greater || got.Rarity != run.Rarity || got.Difficulty != run.Difficulty {
			t.Errorf("got %+v of %+v", got, run)
		}
	}
}

func TestDungeonRunDTODetails(t *testing.T) {
	h := handlers.NewAlbionHandler()
	t.Cleanup(func() { h.LoadGameData(&gamedata.Data{}) }) // the maps are of the whole package
	h.LoadGameData(&gamedata.Data{Zones: []gamedata.Zone{
		{Index: "3205", Name: "Skysand Ridge", Tier: "5", Area: "OUT"}, {Index: "DNG-KPR-01-MAIN-01", Name: "Deepwood Enclave", Tier: "5", Type: "DUNGEON_YELLOW"},
	}})
	for index, want := range map[string]string{"DNG-KPR-01-MAIN-01": "Deepwood Enclave", "DNG-NEW-01-MAIN-01": "", "": ""} {
		if got := toDungeonRunDTO(handlers.DungeonRun{Dungeon: index}, nil).Dungeon; got != want {
			t.Errorf("the dungeon %q is called %q, want %q", index, got, want)
		}
	}
	got := toDungeonRunDTO(handlers.DungeonRun{Map: "3205", Floors: 2, Party: 3, Points: map[handlers.PointKind]int64{
		handlers.FactionFortSterling.Standing(): 47289, handlers.FactionFortSterling.Points(): 164202,
		handlers.FactionThetford.Points(): 20000, handlers.FactionBridgewatch.Points(): 10000, handlers.FactionMartlock.Points(): 30000,
		handlers.PointsChallenge: 750000, handlers.PointsInfamy: -940000, handlers.PointsFavor: 100000, handlers.PointsMight: 419000,
		handlers.StandingBrecilien: 4676800, handlers.StandingSmugglers: 10000, handlers.StandingAntiquarian: 20000, handlers.StandingDragons: 30000,
	}}, nil)
	want := []RunPointsDTO{{"Might", 41.9}, {"Favor", 10}, {"Challenge Points", 75}, {"Infamy", -94},
		{"Brecilien Standing", 467.68}, {"Smuggler Standing", 1}, {"Antiquarian Standing", 2}, {"Draconic Insight", 3},
		{"Bridgewatch Points", 1}, {"Fort Sterling Points", 16.4202}, {"Fort Sterling Standing", 4.7289},
		{"Martlock Points", 3}, {"Thetford Points", 2}}
	if !slices.Equal(got.Points, want) {
		t.Errorf("points = %v, want %v", got.Points, want)
	}
	if got.Map != "Skysand Ridge · T5 · Black" || got.Floors != 2 || got.Party != 3 {
		t.Errorf("map %q, %d floors, party of %d", got.Map, got.Floors, got.Party)
	}
	if got := toDungeonRunDTO(handlers.DungeonRun{Map: "@MISTS@06a1a448-166d-4022-a4b1-ae3cc7ba1144"}, nil).Map; got == "" || strings.Contains(got, "@") {
		t.Errorf("a map made for the visit is shown as %q", got)
	}
	if got := toDungeonRunDTO(handlers.DungeonRun{}, nil); got.Map != "" || got.Points == nil || len(got.Points) != 0 || got.Chests == nil || len(got.Chests) != 0 {
		t.Errorf("an old run has map %q and points %v", got.Map, got.Points)
	}
}

func TestDungeonPartyLoot(t *testing.T) {
	run := handlers.DungeonRun{Loot: 5, LootValue: 15_000, LootUnvalued: 1}
	if got := toDungeonRunDTO(run, nil).PartyLoot; got != nil {
		t.Errorf("a run of an older version = %+v", got)
	}
	run.OthersLoot = &handlers.RunLoot{Items: 7, Value: 25_000, Unvalued: 2}
	// Added up before the fractions are cut.
	if got := toDungeonRunDTO(run, nil).PartyLoot; got == nil || *got != (RunLootDTO{Items: 12, Value: 4, Unvalued: 3}) {
		t.Errorf("party loot = %+v", got)
	}
}
