package handlers

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// profileParams has the values and types of a profile captured from the game
// on 2026-12-27, under another name.
func profileParams(name string) photon.MapParams {
	return photon.MapParams{
		0:                     int64(763114),
		1:                     name,
		3:                     uint8(0),
		6:                     int64(1_237_259_646),
		7:                     int64(31_399_909_030),
		8:                     float32(5641.267),
		10:                    int32(1),
		11:                    int64(30_840_000),
		12:                    int32(2284),
		13:                    int64(31_140_369_530),
		14:                    int64(129_585_000),
		16:                    int64(14_190_000),
		21:                    int64(82_812_500),
		22:                    int64(242),
		25:                    int32(2),
		27:                    uint8(4),
		events.ParamEventCode: int16(events.EventCharacterStats),
	}
}

func openProfile(h *AlbionHandler, p photon.MapParams) {
	h.OnEvent(byte(events.EventCharacterStats), p)
}

func TestFameProfileFromCapture(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	openProfile(h, profileParams("Hero"))
	want := map[string]FameProfile{"2026-12-27": {
		ReadAt:        fameDay1,
		TotalFame:     3_139_990,
		PvP:           3084,
		PvE:           3_114_036,
		Gathering:     12_958,
		Crafting:      1419,
		Unidentified:  8281,
		Silver:        123_725,
		PlayersKilled: 1,
	}}
	if got := h.fameHistory.snapshot()["Hero"].Profiles; !reflect.DeepEqual(got, want) {
		t.Errorf("profiles = %+v, want %+v", got, want)
	}
	// The profile also starts the history of the total.
	checkFame(t, h, "Hero", 3_139_990, 3_139_990, map[string]FameDay{
		"2026-12-27": {Total: 3_139_990},
	})
	if got := h.GetTotalFame(); got != 0 {
		t.Errorf("fame gained = %d, want 0: a profile is not a gain", got)
	}
}

func TestFameProfileKeepsLastOfEachDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	p := profileParams("Hero")
	openProfile(h, p)
	now = now.Add(time.Hour)
	p[16] = int64(20_000_000)
	p[10] = uint8(3) // small numbers can arrive as bytes
	delete(p, 11)    // a value that was not sent
	openProfile(h, p)
	now = now.AddDate(0, 0, 2)
	p[16] = int64(30_000_000)
	openProfile(h, p)

	got := h.fameHistory.snapshot()["Hero"].Profiles
	if len(got) != 2 {
		t.Fatalf("days with a profile = %d, want 2", len(got))
	}
	first := got["2026-12-27"]
	if first.Crafting != 2000 || first.PlayersKilled != 3 || first.PvP != 0 || !first.ReadAt.Equal(fameDay1.Add(time.Hour)) {
		t.Errorf("first day = %+v, want the second reading", first)
	}
	if last := got["2026-12-29"]; last.Crafting != 3000 {
		t.Errorf("last day = %+v, want crafting 3000", last)
	}
}

// The total in a profile shows what was earned while the app was closed, and
// the next gain counts from it.
func TestFameProfileUpdatesTotal(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 3_100_000, 0)
	h = restart(t, h, "Hero", fameDay1)
	openProfile(h, profileParams("Hero"))
	sendFame(h, 3_140_990, 1000)
	checkFame(t, h, "Hero", 3_100_000, 3_140_990, map[string]FameDay{
		"2026-12-27": {Total: 3_140_990, Gained: 1000, Away: 39_990},
	})
}

func TestFameProfileIgnoresOthers(t *testing.T) {
	cases := map[string]struct {
		local  string
		change func(photon.MapParams)
	}{
		"another player":    {local: "Hero", change: func(p photon.MapParams) { p[1] = "Someone" }},
		"unknown character": {local: "", change: func(photon.MapParams) {}},
		"no names":          {local: "", change: func(p photon.MapParams) { delete(p, 1) }},
		"no total":          {local: "Hero", change: func(p photon.MapParams) { delete(p, 7) }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := fameHandler(tc.local, fameDay1)
			p := profileParams("Hero")
			tc.change(p)
			openProfile(h, p)
			if got := h.fameHistory.snapshot(); len(got) != 0 {
				t.Errorf("history = %+v, want none", got)
			}
		})
	}
	NewAlbionHandler().OnEvent(byte(events.EventCharacterStats), nil) // must not panic
}

func TestFameProfileSurvivesRestart(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	openProfile(h, profileParams("Hero"))
	want := h.fameHistory.snapshot()["Hero"].Profiles["2026-12-27"]

	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	next := fameHandler("Hero", fameDay1)
	if err := next.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	got := next.fameHistory.snapshot()["Hero"].Profiles["2026-12-27"]
	if !got.ReadAt.Equal(want.ReadAt) {
		t.Errorf("read at %v, want %v", got.ReadAt, want.ReadAt)
	}
	got.ReadAt = want.ReadAt // the zone name differs after a load
	if got != want {
		t.Errorf("profile after a restart = %+v, want %+v", got, want)
	}

	// A snapshot shares nothing with the history.
	next.fameHistory.snapshot()["Hero"].Profiles["2026-12-27"] = FameProfile{}
	if next.fameHistory.snapshot()["Hero"].Profiles["2026-12-27"].TotalFame == 0 {
		t.Error("changing a snapshot changed the history")
	}
}

func TestFameProfileWithLowerTotalIsIgnored(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 1000)
	openProfile(h, profileParams("Hero")) // 3,139,990 in total
	if got := h.fameHistory.snapshot()["Hero"]; got.Total != 5_000_000 || len(got.Profiles) != 0 {
		t.Errorf("history = %+v, want the total kept and no profile", got)
	}
}

// A server switch replaces the history while the capture runs. A profile must
// not end up in a history that did not get its total.
func TestFameProfileDuringServerSwitch(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	p := profileParams("Hero")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20_000 {
			openProfile(h, p)
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		c := h.fameHistory.snapshot()["Hero"]
		for day, profile := range c.Profiles {
			if profile.TotalFame > c.Total {
				t.Fatalf("%s: profile with %d fame in a history of %d", day, profile.TotalFame, c.Total)
			}
		}
		h.fameHistory.replace(map[string]CharacterFame{"Hero": {StartTotal: 1, Total: 1}})
	}
}

// The session counts what fame events show. A profile adds nothing to it, so
// growth that a profile saw first is still counted by the next event, once.
func TestFameProfileLeavesSessionGainsAlone(t *testing.T) {
	tests := map[string]struct {
		total, gained, want int64
	}{
		"total only, later":      {total: 3_140_990, want: 1000 + 40_990},
		"with a gain, later":     {total: 3_140_990, gained: 1000, want: 1000 + 40_990},
		"same total as profile":  {total: 3_139_990, gained: 105, want: 1000 + 39_990},
		"same total, total only": {total: 3_139_990, want: 1000 + 39_990},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			h := fameHandler("Hero", fameDay1)
			sendFame(h, 3_100_000, 1000)
			p := profileParams("Hero")
			p[7] = int64(3_139_990 * 10000)
			openProfile(h, p)
			if got := h.GetTotalFame(); got != 1000 {
				t.Errorf("fame gained after the profile = %d, want 1000", got)
			}
			sendFame(h, tc.total, tc.gained)
			if got := h.GetTotalFame(); got != tc.want {
				t.Errorf("fame gained = %d, want %d", got, tc.want)
			}
		})
	}
}

// The names in the file are fixed: files of earlier versions must keep loading.
func TestFameProfileFileFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fame-history.json")
	const file = `{"version": 1, "characters": {"Hero": {
		"started_at": "2026-12-26T10:00:00Z", "start_total": 90,
		"updated_at": "2026-12-27T10:00:00Z", "total": 100,
		"days": {"2026-12-27": {"total": 100, "gained": 7, "away": 3}},
		"profiles": {"2026-12-27": {
			"read_at": "2026-12-27T10:00:00Z", "total_fame": 100, "pvp": 1, "pve": 2,
			"gathering": 3, "crafting": 4, "unidentified": 5, "silver": 6, "players_killed": 7
		}}
	}}}`
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	h := fameHandler("Hero", fameDay1)
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	want := CharacterFame{
		StartedAt: at.AddDate(0, 0, -1), StartTotal: 90, UpdatedAt: at, Total: 100,
		Days: map[string]FameDay{"2026-12-27": {Total: 100, Gained: 7, Away: 3}},
		Profiles: map[string]FameProfile{"2026-12-27": {
			ReadAt: at, TotalFame: 100, PvP: 1, PvE: 2, Gathering: 3, Crafting: 4,
			Unidentified: 5, Silver: 6, PlayersKilled: 7,
		}},
	}
	if got := h.fameHistory.snapshot()["Hero"]; !reflect.DeepEqual(got, want) {
		t.Errorf("history = %+v, want %+v", got, want)
	}
}
