package session

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

func writeFameHistory(t *testing.T, root, region, content string) {
	t.Helper()
	dir := filepath.Join(root, "albion-lens", region)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fameHistoryFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func describe(all []Character) []string {
	var out []string
	for _, c := range all {
		s := c.Name + " " + c.Server.String()
		if c.Current {
			s += " current"
		}
		out = append(out, s)
	}
	return out
}

func TestCharactersOfAllServers(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	writeFameHistory(t, root, "UserData-EUROPE", `{"characters": {
		"Old":  {"updated_at": "2026-01-01T00:00:00Z", "total": 5},
		"Hero": {"updated_at": "2026-12-01T00:00:00Z", "total": 7}}}`)
	writeFameHistory(t, root, "UserData-AMERICA", `{"characters": {
		"Alt":  {"updated_at": "2026-12-20T00:00:00Z", "total": 9},
		"Hero": {"updated_at": "2026-02-01T00:00:00Z", "total": 1}}}`)
	// Hero was copied to a server from here; Lost never was.
	writeFameHistory(t, root, "", `{"characters": {
		"Hero": {"updated_at": "2026-12-25T00:00:00Z", "total": 7},
		"Lost": {"updated_at": "2025-01-01T00:00:00Z", "total": 3}}}`)

	h := handlers.NewAlbionHandler()
	paths := newPersistPaths("", nil)
	if err := paths.Load(h); err != nil {
		t.Fatal(err)
	}
	check := func(want ...string) []Character {
		t.Helper()
		all, err := paths.characters(h)
		if err != nil {
			t.Fatal(err)
		}
		if got := describe(all); !slices.Equal(got, want) {
			t.Errorf("characters = %q, want %q", got, want)
		}
		return all
	}

	// The game is closed: no server and no character are known.
	check("Alt Americas", "Hero Europe", "Hero Americas", "Old Europe", "Lost Unknown")
	if _, err := os.Stat(filepath.Join(root, "albion-lens", "UserData-ASIA")); err == nil {
		t.Error("reading created a directory for a server never visited")
	}

	// Playing: the active server comes from memory, with the current character.
	paths.region = "UserData-EUROPE"
	if err := h.LoadFameHistory(filepath.Join(root, "albion-lens", "UserData-EUROPE", fameHistoryFile)); err != nil {
		t.Fatal(err)
	}
	h.SetLocalPlayer("Old")
	writeFameHistory(t, root, "UserData-EUROPE", `{}`) // must not be read
	all := check("Old Europe current", "Alt Americas", "Hero Europe", "Hero Americas", "Lost Unknown")
	if all[0].Total != 5 {
		t.Errorf("total = %d, want 5", all[0].Total)
	}
}

func TestCharactersReportsUnreadableFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	writeFameHistory(t, root, "UserData-EUROPE", `{bad`)
	writeFameHistory(t, root, "UserData-AMERICA", `{bad`)
	writeFameHistory(t, root, "UserData-ASIA", `{"characters": {"Hero": {"total": 7}}}`)
	all, err := newPersistPaths("", nil).characters(handlers.NewAlbionHandler())
	if err == nil || !strings.Contains(err.Error(), "Europe") || !strings.Contains(err.Error(), "Americas") {
		t.Errorf("error = %v, want one that names Europe and Americas", err)
	}
	if got := describe(all); !slices.Equal(got, []string{"Hero Asia"}) {
		t.Errorf("characters = %q, want the readable server", got)
	}
	data, _ := os.ReadFile(filepath.Join(root, "albion-lens", "UserData-EUROPE", fameHistoryFile))
	if string(data) != "{bad" {
		t.Errorf("reading changed the file to %q", data)
	}
}

func TestCharactersWithTheSameName(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	const same = `{"characters": {
		"Hero": {"updated_at": "2026-12-01T00:00:00Z"},
		"Bob":  {"updated_at": "2026-12-01T00:00:00Z"},
		"Cid":  {"updated_at": "2026-12-01T00:00:00Z"},
		"Ann":  {"updated_at": "2026-12-01T00:00:00Z"}}}`
	writeFameHistory(t, root, "UserData-EUROPE", same)
	h := handlers.NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	paths := newPersistPaths("", nil)
	check := func(want ...string) {
		t.Helper()
		all, err := paths.characters(h)
		if err != nil {
			t.Fatal(err)
		}
		if got := describe(all); !slices.Equal(got, want) {
			t.Errorf("characters = %q, want %q", got, want)
		}
	}

	// Playing on another server: the one here is not the current character.
	check("Ann Europe", "Bob Europe", "Cid Europe", "Hero Europe")

	// The server is not known yet: the character being played still shows.
	file := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(file, []byte(`{"characters": {"Hero": {"updated_at": "2026-12-02T00:00:00Z"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.LoadFameHistory(file); err != nil {
		t.Fatal(err)
	}
	check("Hero Unknown current", "Ann Europe", "Bob Europe", "Cid Europe", "Hero Europe")

	// Without a data directory only the memory counts.
	paths.enabled = false
	check("Hero Unknown current")
}

func TestManagerCharacters(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	m := New(Options{})
	if all, err := m.Gathering(); len(all) != 0 || err != nil {
		t.Errorf("gathering before Start = %v, %v; want nothing", all, err)
	}
	if all, err := m.Loot(); len(all) != 0 || err != nil {
		t.Errorf("loot before Start = %v, %v; want nothing", all, err)
	}
	if all, err := m.Characters(); len(all) != 0 || err != nil {
		t.Errorf("before Start = %v, %v; want nothing", all, err)
	}
	writeFameHistory(t, root, "UserData-ASIA", `{"characters": {"Hero": {"total": 7}}}`)
	loot := filepath.Join(root, "albion-lens", "UserData-ASIA", lootFile)
	if err := os.WriteFile(loot, []byte(`{"characters": {"Hero": [{"item": "T4_RUNE", "amount": 3}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m.startService = func() error {
		// The files are ready before the handler is.
		if all, err := m.Characters(); len(all) != 0 || err != nil {
			t.Errorf("while starting = %v, %v; want nothing", all, err)
		}
		if all, err := m.Loot(); len(all) != 0 || err != nil {
			t.Errorf("loot while starting = %v, %v; want nothing", all, err)
		}
		_ = m.Service().Start() // may fail without capture rights; the handler is what matters
		return nil
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	all, err := m.Characters()
	if err != nil {
		t.Fatal(err)
	}
	if got := describe(all); !slices.Equal(got, []string{"Hero Asia"}) {
		t.Errorf("characters = %q, want the stored one", got)
	}
	if all, err := m.Gathering(); len(all) != 0 || err != nil {
		t.Errorf("gathering = %v, %v; want nothing", all, err)
	}
	if all, err := m.Loot(); err != nil || len(all) != 1 || all[0].Name != "Hero" || len(all[0].Records) != 1 || all[0].Records[0].Amount != 3 {
		t.Errorf("loot = %+v, %v; want the stored one", all, err)
	}
}

func TestCharactersWithoutADataDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	paths := newPersistPaths("", nil)
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", file) // no directory can be created in it
	_, err := paths.characters(handlers.NewAlbionHandler())
	for _, server := range []string{"Europe", "Americas", "Asia"} {
		if err == nil || !strings.Contains(err.Error(), server) {
			t.Errorf("error = %v, want one that names %s", err, server)
		}
	}
}

// A switch in the middle would show the characters of one server in another.
func TestCharactersDuringServerSwitch(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	writeFameHistory(t, root, "UserData-EUROPE", `{"characters": {"Euro": {"total": 1}}}`)
	writeFameHistory(t, root, "UserData-ASIA", `{"characters": {"Asian": {"total": 1}}}`)
	h := handlers.NewAlbionHandler()
	paths := newPersistPaths("UserData-EUROPE", nil)
	if err := paths.Load(h); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 40 {
			if err := paths.SwitchRegion([]string{"UserData-ASIA", "UserData-EUROPE"}[i%2], h); err != nil {
				t.Error(err)
			}
		}
	}()
	want := []string{"Asian Asia", "Euro Europe"}
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		all, err := paths.characters(h)
		if got := describe(all); err != nil || !slices.Equal(got, want) {
			t.Fatalf("characters = %q, %v; want %q", got, err, want)
		}
	}
}

func TestLootOfAllServers(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	write := func(region, content string) {
		t.Helper()
		writeFameHistory(t, root, region, "{}")
		if err := os.WriteFile(filepath.Join(root, "albion-lens", region, lootFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("UserData-EUROPE", `{"characters": {
		"Hero":  [{"item": "T4_RUNE", "last": "2026-12-01T00:00:00Z"}, {"item": "T4_RUNE", "last": "2026-12-20T00:00:00Z"}],
		"Ann":   [{"item": "T4_RUNE", "last": "2026-12-20T00:00:00Z"}],
		"Empty": []}}`)
	write("UserData-AMERICA", `{"characters": {"Alt": [{"item": "T4_SOUL", "last": "2026-12-10T00:00:00Z"}]},
		"others": {
			"Alt":     [{"by": "Rival", "item": "T4_RUNE", "last": "2026-12-09T00:00:00Z"}],
			"Watcher": [{"by": "Rival", "item": "T4_RUNE", "last": "2026-12-15T00:00:00Z"}]}}`)
	write("UserData-ASIA", "{bad")

	h := handlers.NewAlbionHandler()
	paths := newPersistPaths("", nil)
	check := func(want ...string) {
		t.Helper()
		all, err := paths.lootOf(h)
		if err == nil || !strings.Contains(err.Error(), "Asia") {
			t.Errorf("error = %v, want one that names Asia", err)
		}
		var got []string
		for _, c := range all {
			who := describe([]Character{{Name: c.Name, Server: c.Server, Current: c.Current}})[0]
			got = append(got, fmt.Sprintf("%s %d+%d", who, len(c.Records), len(c.Others)))
		}
		if !slices.Equal(got, want) {
			t.Errorf("characters = %q, want %q", got, want)
		}
	}
	paths.region = "nowhere" // the game is closed
	check("Ann Europe 1+0", "Hero Europe 2+0", "Watcher Americas 0+1", "Alt Americas 1+1")

	paths.region = "UserData-AMERICA"
	if err := h.LoadLoot(filepath.Join(root, "albion-lens", "UserData-AMERICA", lootFile)); err != nil {
		t.Fatal(err)
	}
	h.SetLocalPlayer("Alt")
	write("UserData-AMERICA", "{}") // must not be read
	check("Alt Americas current 1+1", "Ann Europe 1+0", "Hero Europe 2+0", "Watcher Americas 0+1")
}

func TestGatheringOfAllServers(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	write := func(region, content string) {
		t.Helper()
		writeFameHistory(t, root, region, "{}")
		if err := os.WriteFile(filepath.Join(root, "albion-lens", region, gatheringFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const hero = `{"characters": {
		"Hero":  [{"item": "T5_ROCK", "last": "2026-12-01T00:00:00Z"}, {"item": "T5_ROCK", "last": "2026-12-20T00:00:00Z"}],
		"Ann":   [{"item": "T5_ROCK", "last": "2026-12-20T00:00:00Z"}],
		"Empty": []}}`
	write("", hero) // from before the server was known
	write("UserData-EUROPE", hero)
	write("UserData-AMERICA", `{"characters": {"Alt": [{"item": "T4_ORE", "last": "2026-12-10T00:00:00Z"}]}}`)
	write("UserData-ASIA", "{bad")

	h := handlers.NewAlbionHandler()
	paths := newPersistPaths("", nil)
	check := func(want ...string) {
		t.Helper()
		all, err := paths.gathering(h)
		if err == nil || !strings.Contains(err.Error(), "Asia") {
			t.Errorf("error = %v, want one that names Asia", err)
		}
		var got []string
		for _, c := range all {
			got = append(got, describe([]Character{{Name: c.Name, Server: c.Server, Current: c.Current}})...)
		}
		if !slices.Equal(got, want) {
			t.Errorf("characters = %q, want %q", got, want)
		}
	}
	paths.region = "nowhere" // the game is closed
	check("Ann Europe", "Hero Europe", "Alt Americas")

	paths.region = "UserData-AMERICA"
	if err := h.LoadGathering(filepath.Join(root, "albion-lens", "UserData-AMERICA", gatheringFile)); err != nil {
		t.Fatal(err)
	}
	h.SetLocalPlayer("Alt")
	write("UserData-AMERICA", "{}") // must not be read
	check("Alt Americas current", "Ann Europe", "Hero Europe")
}

func TestLootOrderOfCharacters(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	writeFameHistory(t, root, "UserData-EUROPE", "{}")
	content := `{"characters": {
		"Both":   [{"item": "T4_RUNE", "last": "2026-12-01T00:00:00Z"}],
		"Middle": [{"item": "T4_RUNE", "last": "2026-12-10T00:00:00Z"}],
		"Mixed":  [{"item": "T4_RUNE", "last": "2026-12-15T00:00:00Z"}, {"item": "T4_SOUL", "last": "2026-12-02T00:00:00Z"}]},
		"others": {"Both": [{"by": "Rival", "item": "T4_RUNE", "last": "2026-12-20T00:00:00Z"}]}}`
	if err := os.WriteFile(filepath.Join(root, "albion-lens", "UserData-EUROPE", lootFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := newPersistPaths("", nil)
	paths.region = "nowhere" // the game is closed
	all, err := paths.lootOf(handlers.NewAlbionHandler())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range all {
		got = append(got, c.Name)
	}
	if want := []string{"Both", "Mixed", "Middle"}; !slices.Equal(got, want) {
		t.Errorf("characters = %q, want %q", got, want)
	}
}

// What someone unknown of the party took has no name, and may be all that there is.
func TestJoinLootKeepsTheParty(t *testing.T) {
	others := []handlers.Loot{{Party: true, Item: "A"}, {By: "Ann", Item: "B"}, {Party: true, Item: "C"}}
	all := joinLoot(
		map[string][]handlers.Loot{"Hero": {{Item: "D"}}},
		map[string][]handlers.Loot{"Hero": others, "Alt": others[:1]},
	)
	if got := all["Hero"]; len(got.Records) != 1 || !slices.Equal(got.Others, others) {
		t.Errorf("Hero = %+v, want the own item and %+v", got, others)
	}
	if got := all["Alt"]; len(got.Records) != 0 || !slices.Equal(got.Others, others[:1]) {
		t.Errorf("Alt = %+v, want only %+v", got, others[:1])
	}
}

func TestJoinLootEstimatesValues(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	loot := func(item string, d int, amount, value int64) handlers.Loot {
		return handlers.Loot{Item: item, First: day(d), Amount: amount, Value: value}
	}
	axe := loot("AXE", 10, 1, 900)
	axe.Quality = 2
	good := loot("SOUL", 10, 1, 0)
	good.Quality = 1
	all := joinLoot(
		map[string][]handlers.Loot{
			"Hero": {loot("RUNE", 1, 2, 200), loot("RUNE", 20, 3, 900), axe, loot("SOUL", 10, 1, 50), loot("#7", 1, 1, 80)},
			"Alt":  {loot("RUNE", 12, 1, 0), loot("TIE", 9, 1, 40)},
		},
		map[string][]handlers.Loot{
			"Hero": {loot("RUNE", 9, 5, 0), loot("RUNE", 12, 4, 0), loot("RUNE", 21, 1, 777), loot("AXE", 10, 1, 0), good, loot("#7", 1, 1, 0), loot("ORE", 1, 1, 0), loot("TIE", 10, 2, 0), loot("TIE", 15, 1, 0), loot("RUNE", 30, 1, 0), loot("SAME", 5, 1, 0), loot("FALL", 2, 1, 0)},
			"Else": {loot("TIE", 11, 1, 30), loot("RUNE", 1, 0, 60), loot("TIE", 19, 1, 35), loot("SAME", 5, 1, 9), loot("SAME", 5, 1, 8), loot("FALL", 20, 1, 10), loot("FALL", 10, 1, 50), loot("FALL", 1, 1, 90)},
		},
	)
	values := func(records []handlers.Loot) (got []int64) {
		for _, l := range records {
			got = append(got, l.Value)
		}
		return got
	}
	for _, tt := range []struct {
		what      string
		got, want []int64
	}{
		{"what Hero took", values(all["Hero"].Records), []int64{200, 900, 900, 50, 80}},
		{"what others took near Hero", values(all["Hero"].Others), []int64{5 * 100, 4 * 300, 777, 0, 0, 0, 0, 2 * 30, 30, 777, 8, 90}},
		{"what Alt took", values(all["Alt"].Records), []int64{300, 40}},
		{"what others took near Else", values(all["Else"].Others), []int64{30, 60, 35, 9, 8, 10, 50, 90}},
	} {
		if !slices.Equal(tt.got, tt.want) {
			t.Errorf("%s: values = %v, want %v", tt.what, tt.got, tt.want)
		}
	}
}
