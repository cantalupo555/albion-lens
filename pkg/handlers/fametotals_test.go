package handlers

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func typesOf(t *testing.T, f *fameHistory, name string) FameTypes {
	t.Helper()
	types := f.snapshot()[name].CurrentTypes()
	if types == nil {
		t.Fatalf("no types for %s", name)
	}
	return *types
}

var firstProfile = FameProfile{
	ReadAt: fameDay1, TotalFame: 1000, PvP: 10, PvE: 500, Gathering: 200, Crafting: 90, Unidentified: 50,
}

func TestFameTypesFollowThePlay(t *testing.T) {
	var f fameHistory
	f.recordProfile("Hero", firstProfile)
	at := fameDay1.Add(time.Minute)
	f.record("Hero", 1000, 1150, at)
	f.addType("Hero", at, famePvE, 40)
	f.addType("Hero", at, fameGathering, 30)
	f.addType("Hero", at, fameCrafting, 20)
	f.addType("Hero", at, fameFishing, 10)
	want := FameTypes{PvP: 10, PvE: 540, Gathering: 230, Crafting: 110, Accounted: 1100}
	if got := typesOf(t, &f, "Hero"); got != want {
		t.Errorf("types = %+v, want %+v", got, want)
	}
	c := f.snapshot()["Hero"]
	if d := c.Days[fameDay1.Format("2006-01-02")]; d.Types == nil || *d.Types != want {
		t.Errorf("types of the day = %+v, want %+v", d.Types, want)
	}
	if !c.TypesSince.Equal(at) {
		t.Errorf("typing since %v, want the first gain at %v", c.TypesSince, at)
	}

	// The next day keeps the previous one as it was.
	next := fameDay1.AddDate(0, 0, 1)
	f.record("Hero", 1150, 1200, next)
	f.addType("Hero", next, famePvE, 50)
	after := f.snapshot()["Hero"]
	if d := after.Days[fameDay1.Format("2006-01-02")]; *d.Types != want {
		t.Errorf("the first day changed to %+v", d.Types)
	}
	if d := after.Days[next.Format("2006-01-02")]; d.Types.PvE != 590 {
		t.Errorf("PvE on the next day = %d, want 590", d.Types.PvE)
	}
	if !after.TypesSince.Equal(at) {
		t.Errorf("typing since moved to %v", after.TypesSince)
	}
	if *c.Types != want {
		t.Errorf("a copy given out before changed to %+v", c.Types)
	}
}

// The profile missed the crafting fame of 30 seconds before on 2026-12-27.
func TestFameTypesAndALateProfile(t *testing.T) {
	const day = "2026-12-27"
	for name, tc := range map[string]struct {
		after   time.Duration
		profile int64
		want    int64
	}{
		"missing a recent gain":      {30 * time.Second, 90, 570},
		"just inside the wait":       {profileLag - 1, 90, 570},
		"no longer recent":           {profileLag, 90, 90},
		"complete":                   {30 * time.Second, 570, 570},
		"with more than what we saw": {30 * time.Second, 600, 600},
	} {
		t.Run(name, func(t *testing.T) {
			var f fameHistory
			f.recordProfile("Hero", firstProfile)
			f.record("Hero", 1000, 1480, fameDay1)
			f.addType("Hero", fameDay1, fameCrafting, 480)
			p := firstProfile
			p.ReadAt, p.TotalFame, p.Crafting = fameDay1.Add(tc.after), 1480, tc.profile
			p.PvE = 400 // nothing recent, so the profile decides
			f.recordProfile("Hero", p)
			want := FameTypes{PvP: 10, PvE: 400, Gathering: 200, Crafting: tc.want, Accounted: 1480}
			if got := typesOf(t, &f, "Hero"); got != want {
				t.Errorf("types = %+v, want %+v", got, want)
			}
			if got := *f.snapshot()["Hero"].Days[day].Types; got != want {
				t.Errorf("types of the day = %+v, want %+v", got, want)
			}
			if got := f.snapshot()["Hero"].Profiles[day].Crafting; got != tc.profile {
				t.Errorf("profile kept as %d, want %d as read", got, tc.profile)
			}
		})
	}
}

// Each type is kept for its own recent gain, and only for that.
func TestFameTypesEachWaitsForItsOwnGain(t *testing.T) {
	low := firstProfile
	low.ReadAt, low.TotalFame = fameDay1.Add(30*time.Second), 1040
	low.PvE, low.Gathering, low.Crafting = 1, 2, 3
	for kind, want := range map[fameType]FameTypes{
		famePvE:       {PvP: 10, PvE: 540, Gathering: 2, Crafting: 3, Accounted: 1040},
		fameGathering: {PvP: 10, PvE: 1, Gathering: 240, Crafting: 3, Accounted: 1040},
		fameCrafting:  {PvP: 10, PvE: 1, Gathering: 2, Crafting: 130, Accounted: 1040},
	} {
		var f fameHistory
		f.recordProfile("Hero", firstProfile)
		f.record("Hero", 1000, 1040, fameDay1)
		f.addType("Hero", fameDay1, kind, 40)
		f.recordProfile("Hero", low)
		if got := typesOf(t, &f, "Hero"); got != want {
			t.Errorf("type %d: types = %+v, want %+v", kind, got, want)
		}
	}
}

func TestFameHistoryCopyHasItsOwnTypes(t *testing.T) {
	var f fameHistory
	f.recordProfile("Hero", firstProfile)
	c := f.snapshot()["Hero"]
	c.Types.PvE, c.Days["2026-12-27"].Types.PvE = 1, 2
	after := f.snapshot()["Hero"]
	if a, b := after.Types.PvE, after.Days["2026-12-27"].Types.PvE; a != 500 || b != 500 {
		t.Errorf("a change to the copy reached the history: %d and %d", a, b)
	}
}

// The names in the file cannot change: a saved history would lose the values.
func TestFameTypesFileFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fame-history.json")
	const file = `{"version":1,"characters":{"Hero":{"total":1040,
		"types":{"pvp":1,"pve":2,"gathering":3,"crafting":4,"accounted":5},
		"types_since":"2026-12-27T20:00:00Z",
		"typed_at":{"pve":"2026-12-27T20:01:00Z","gathering":"2026-12-27T20:02:00Z","crafting":"2026-12-27T20:03:00Z"},
		"days":{"2026-12-27":{"total":1040,"gained":40,"pve":6,"gathering":7,"crafting":8,"fishing":9,"fish_eaten":10,
			"types":{"pvp":11,"pve":12,"gathering":13,"crafting":14,"accounted":15}}}}}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadFameHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	c := saved["Hero"]
	if want := (FameTypes{1, 2, 3, 4, 5}); c.Types == nil || *c.Types != want {
		t.Errorf("types = %+v, want %+v", c.Types, want)
	}
	if want := time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC); !c.TypesSince.Equal(want) {
		t.Errorf("types since %v, want %v", c.TypesSince, want)
	}
	since := c.TypesSince
	if want := (TypedAt{since.Add(time.Minute), since.Add(2 * time.Minute), since.Add(3 * time.Minute)}); c.TypedAt != want {
		t.Errorf("typed at %+v, want %+v", c.TypedAt, want)
	}
	d := c.Days["2026-12-27"]
	if want := (FameTypes{11, 12, 13, 14, 15}); d.Types == nil || *d.Types != want {
		t.Errorf("types of the day = %+v, want %+v", d.Types, want)
	}
	if want := (FameDay{Total: 1040, Gained: 40, PvE: 6, Gathering: 7, Crafting: 8, Fishing: 9, FishEaten: 10}); withoutTypes(d) != want {
		t.Errorf("day = %+v, want %+v", d, want)
	}
}

// A gain of one character or server says nothing about another.
func TestFameTypesRecentGainOfAnother(t *testing.T) {
	var f fameHistory
	f.recordProfile("Alt", firstProfile)
	f.recordProfile("Hero", firstProfile)
	f.record("Hero", 1000, 1010, fameDay1)
	f.addType("Hero", fameDay1, famePvE, 10)
	lower := firstProfile
	lower.PvE = 300
	f.recordProfile("Alt", lower)
	if got := typesOf(t, &f, "Alt").PvE; got != 300 {
		t.Errorf("PvE of the other character = %d, want 300", got)
	}

	f.replace(map[string]CharacterFame{"Hero": {Total: 1000, Profiles: map[string]FameProfile{"2026-12-26": firstProfile}}})
	f.recordProfile("Hero", lower)
	if got := typesOf(t, &f, "Hero").PvE; got != 300 {
		t.Errorf("PvE on the other server = %d, want 300", got)
	}
}

func TestFameTypesWithoutAProfile(t *testing.T) {
	var f fameHistory
	f.record("Hero", 1000, 1100, fameDay1)
	f.addType("Hero", fameDay1, famePvE, 100)
	c := f.snapshot()["Hero"]
	if d := c.Days["2026-12-27"]; c.CurrentTypes() != nil || d.Types != nil || d.PvE != 100 {
		t.Errorf("types = %+v, day %+v; want none and 100 PvE", c.Types, d)
	}
}

// A history written before the split was kept starts from its last profile.
func TestFameTypesFromAnOlderHistory(t *testing.T) {
	older := firstProfile
	older.PvE = 100
	f := fameHistory{characters: map[string]CharacterFame{"Hero": {
		Total: 1000, Days: map[string]FameDay{},
		Profiles: map[string]FameProfile{"2026-12-25": older, "2026-12-26": firstProfile, "2026-12-24": older},
	}}}
	if got := typesOf(t, &f, "Hero").PvE; got != 500 {
		t.Errorf("PvE = %d, want the 500 of the last profile", got)
	}
	f.record("Hero", 1000, 1040, fameDay1)
	f.addType("Hero", fameDay1, famePvE, 40)
	if got := typesOf(t, &f, "Hero"); got.PvE != 540 || got.Accounted != 1040 {
		t.Errorf("types = %+v, want 540 PvE of 1040", got)
	}
}

func TestFameTypesAreSaved(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	h.fameHistory.recordProfile("Hero", firstProfile)
	h.fameHistory.record("Hero", 1000, 1040, fameDay1)
	h.fameHistory.addType("Hero", fameDay1, famePvE, 40)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadFameHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	c := saved["Hero"]
	want := FameTypes{PvP: 10, PvE: 540, Gathering: 200, Crafting: 90, Accounted: 1040}
	if c.Types == nil || *c.Types != want || !c.TypesSince.Equal(fameDay1) || *c.Days["2026-12-27"].Types != want {
		t.Errorf("saved = %+v", c)
	}
}

// Nothing tells whether the first profile has the last gains, but a type cannot
// have less than what was seen.
func TestFameTypesAndALateFirstProfile(t *testing.T) {
	for name, tc := range map[string]struct{ profile, want int64 }{
		"less than what was seen": {90, 500},
		"more than what was seen": {600, 600},
	} {
		var f fameHistory
		f.record("Hero", 900, 920, fameDay1.AddDate(0, 0, -1))
		f.addType("Hero", fameDay1.AddDate(0, 0, -1), fameCrafting, 20)
		f.record("Hero", 920, 1400, fameDay1)
		f.addType("Hero", fameDay1, fameCrafting, 480)
		p := firstProfile
		p.ReadAt, p.TotalFame, p.Crafting = fameDay1.Add(30*time.Second), 1400, tc.profile
		f.recordProfile("Hero", p)
		want := FameTypes{PvP: 10, PvE: 500, Gathering: 200, Crafting: tc.want, Accounted: 1400}
		if got := typesOf(t, &f, "Hero"); got != want {
			t.Errorf("%s: types = %+v, want %+v", name, got, want)
		}
	}
}

func TestFameTypesAndALateProfileAfterARestart(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	h.fameHistory.recordProfile("Hero", firstProfile)
	h.fameHistory.record("Hero", 1000, 1120, fameDay1)
	h.fameHistory.addType("Hero", fameDay1, famePvE, 40)
	h.fameHistory.addType("Hero", fameDay1, fameGathering, 40)
	h.fameHistory.addType("Hero", fameDay1, fameCrafting, 40)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	after := fameHandler("Hero", fameDay1)
	if err := after.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	late := firstProfile
	late.ReadAt, late.TotalFame = fameDay1.Add(30*time.Second), 1120
	after.fameHistory.recordProfile("Hero", late)
	want := FameTypes{PvP: 10, PvE: 540, Gathering: 240, Crafting: 130, Accounted: 1120}
	if got := typesOf(t, &after.fameHistory, "Hero"); got != want {
		t.Errorf("types = %+v, want %+v", got, want)
	}
}
