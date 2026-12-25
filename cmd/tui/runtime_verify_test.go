package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/tui/components"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// TestEventToBucketToPanel is an integration check that the full runtime
// path works end to end: a game event populates today's daily bucket, and the
// stats panel (filled as the TUI does) renders it as a gain of this session,
// of today, and in the saved total, each with its own value. The per-package unit tests cover each
// layer in isolation; this guards the wiring between them.
func TestEventToBucketToPanel(t *testing.T) {
	h := handlers.NewAlbionHandler()
	h.SetLocalPlayer("Hero")

	// Saved before this launch, so the three sections differ.
	now := time.Now()
	day := now.Format("2006-01-02")
	path := filepath.Join(t.TempDir(), "session-stats.json")
	saved := `{"version":2,"fame":5000,"daily":{"` + day + `":{"fame":300}}}`
	if err := os.WriteFile(path, []byte(saved), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}

	// Feed a fame event (EventUpdateFame, FixPoint): gained 1000.
	h.OnEvent(0, photon.MapParams{
		1:                     int64(50000000000), // total fame (FixPoint)
		2:                     int64(10000000),    // gained 1000 (FixPoint)
		events.ParamEventCode: int16(events.EventUpdateFame),
	})

	// The fame must land in today's daily bucket.
	if today := h.TotalSnapshot().Daily[day]; today.Fame != 1300 {
		t.Fatalf("today bucket fame = %d, want 1300", today.Fame)
	}

	// Fill the panel as the TUI does, then render.
	rest := components.NewStatsPanel().
		SetStats(h.CurrentStats(now)).
		SetSize(40, 30).
		View()
	for _, want := range []string{"This Session", "+1000", "─ today ─", "+1300", "─ total ─", "+6000"} {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("panel is missing %q, or it is out of order, in\n%s", want, rest)
		}
		rest = after
	}
}

// TestTotalStatsPersistenceLifecycle exercises the on-disk lifecycle the TUI
// orchestrates (main.go): a v1 file (pre-bucketing) loads with empty buckets,
// cumulative values survive a save->reload round-trip, and a corrupt file
// errors instead of crashing. Guards the real persistence path the unit tests
// touch only in pieces.
func TestTotalStatsPersistenceLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-stats.json")

	// 1. A v1 file (no daily/hourly) must load with empty buckets, cumulative
	//    intact — the upgrade path for existing users.
	v1 := `{"version":1,"fame":100,"silver":200,"respec":30,"respec_silver":8,"kills":1,"deaths":0,"loot":2,"saved_at":"2026-06-29T00:00:00Z"}`
	if err := os.WriteFile(path, []byte(v1), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	h := handlers.NewAlbionHandler()
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats v1: %v", err)
	}
	if h.GetTotalFame() != 100 || h.GetTotalSilver() != 200 || h.GetTotalKills() != 1 {
		t.Errorf("v1 load: Fame=%d Silver=%d Kills=%d, want 100/200/1",
			h.GetTotalFame(), h.GetTotalSilver(), h.GetTotalKills())
	}
	snap := h.TotalSnapshot()
	if len(snap.Daily) != 0 || len(snap.Hourly) != 0 {
		t.Errorf("v1 load should yield empty buckets, got daily=%d hourly=%d",
			len(snap.Daily), len(snap.Hourly))
	}

	// 2. Save (now v2) and reload — cumulative values must round-trip.
	out := filepath.Join(dir, "out.json")
	if err := h.SaveTotalStats(out); err != nil {
		t.Fatalf("SaveTotalStats: %v", err)
	}
	fresh := handlers.NewAlbionHandler()
	if err := fresh.LoadTotalStats(out); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if fresh.GetTotalFame() != 100 || fresh.GetTotalSilver() != 200 {
		t.Errorf("round-trip: Fame=%d Silver=%d, want 100/200",
			fresh.GetTotalFame(), fresh.GetTotalSilver())
	}

	// 3. A corrupt file must error and not crash the app.
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := handlers.NewAlbionHandler().LoadTotalStats(bad); err == nil {
		t.Error("expected error loading corrupt file, got nil")
	}
}

// TestKillDeathLogPersistenceLifecycle exercises the on-disk lifecycle the TUI
// orchestrates (main.go) for the kill/death log: a kill event lands in the
// in-memory log, survives a save->reload round-trip, and a corrupt file errors
// instead of crashing. Guards the persistence path the handler unit tests touch
// only in pieces.
func TestKillDeathLogPersistenceLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kill-death-log.json")

	before := time.Now()
	h := handlers.NewAlbionHandler()
	h.SetLocalPlayer("Hero")

	// 1. A kill event must land in the in-memory log.
	h.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Enemy",
		10: "Hero",
	})
	want := h.KillDeathLog()
	if len(want) != 1 {
		t.Fatalf("expected 1 in-memory entry, got %d", len(want))
	}
	if want[0].Type != handlers.KillTypeKill || want[0].Victim != "Enemy" {
		t.Errorf("entry = %+v, want kill Victim=Enemy", want[0])
	}

	// 2. Save and reload — the entry must round-trip intact.
	if err := h.SaveKillDeathLog(path); err != nil {
		t.Fatalf("SaveKillDeathLog: %v", err)
	}
	fresh := handlers.NewAlbionHandler()
	if err := fresh.LoadKillDeathLog(path); err != nil {
		t.Fatalf("LoadKillDeathLog: %v", err)
	}
	got := fresh.KillDeathLog()
	if len(got) != 1 {
		t.Fatalf("expected 1 entry after reload, got %d", len(got))
	}
	if got[0].Type != handlers.KillTypeKill || got[0].Victim != "Enemy" || got[0].Killer != "Hero" {
		t.Errorf("reloaded entry = %+v, want kill Victim=Enemy Killer=Hero", got[0])
	}
	if got[0].Timestamp.Before(before) || got[0].Timestamp.After(time.Now().Add(time.Second)) {
		t.Errorf("reloaded Timestamp = %v, want ~%v", got[0].Timestamp, before)
	}

	// 3. A corrupt file must error and not crash the app.
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := handlers.NewAlbionHandler().LoadKillDeathLog(bad); err == nil {
		t.Error("expected error loading corrupt kill/death log, got nil")
	}
}
