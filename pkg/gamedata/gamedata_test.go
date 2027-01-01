package gamedata

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gametest"
	"github.com/cantalupo555/albion-lens/internal/storage"
)

// install makes a game under root, in the layout of the Linux client, and
// returns its data folder.
func install(t *testing.T, root string) string {
	t.Helper()
	root = realPath(t, root)
	folder := filepath.Join(root, "game_x64", "Albion-Online_Data", "StreamingAssets", "GameData")
	gametest.Write(t, folder, nil)
	return folder
}

// realPath is folder as Find returns it: the temporary folder of macOS is a link.
func realPath(t *testing.T, folder string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// installedIn replaces the usual folders.
func installedIn(t *testing.T, folders ...string) {
	t.Helper()
	original := installFolders
	installFolders = func() []string { return folders }
	t.Cleanup(func() { installFolders = original })
}

func TestLoadReadsTheGame(t *testing.T) {
	gametest.Isolate(t)
	data, err := Load(install(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	want := &Data{
		Items: []Item{
			{1, "UNIQUE_HIDEOUT", "Hideout Kit", ""},
			{2, "T4_BAG", "Adept's Bag", "bags/bags"},
			{3, "T4_BAG@1", "Adept's Bag", "bags/bags"},
			{4, "T4_BAG@2", "Adept's Bag", "bags/bags"},
			{5, "T4_PLANKS_LEVEL1@1", "Pine & Planks", "crafting/refinedresources/planks"},
			{6, "T8_JOURNAL_FISHING", "", ""},
			{7, "QUESTITEM_MAP", "Map (Lvl. 3) - North", ""},
			{8, "T4_ARTEFACT_BOW", "Carved Bone", ""},
			{9, "T5_NAMELESS_THING", "", "weapons/bow"},
			{10, "T8_JOURNAL_FISHING_EMPTY", "", "crafting/nameless"},
			{11, "T8_JOURNAL_FISHING_FULL", "Journal (Full)", "crafting/nameless"},
		},
		Mobs:      []Mob{{"T5_MOB_KEEPER", 5, 0}, {"T4_MOB_RD_UNDEAD", 4, 994}},
		MobHealth: MobHealth{Levels: []float64{1, 1.25, 1.5}, Zones: []float64{1, 1.125}},
		Zones: []Zone{
			{"3005", "Caerleon Market", "7", "CTY", "PLAYERCITY"},
			{"9999", "New Peak", "6", "ROY", "OPENPVP_RED"},
			{"9998", "New Forest", "5", "OUT", "OPENPVP_BLACK_1"},
			{"9997", "Calm Forest", "5", "ROY", "OPENPVP_YELLOW"},
			{"TNL-001", "Renamed Road", "", "", "TUNNEL"},
			{"NEW-MIST", "New Mist", "", "", "MISTS"},
			{"5100", "Brecilien Weald", "6", "MIS", "OPENPVP_RED"},
			{"NEW-EXP", "New Expedition", "", "", "EXPEDITION"},
		},
		Spells: []Spell{
			{"DUNGEON_01", ""}, {"DUNGEON_02", ""}, {"MISTS_01", ""}, {"ZONE_Q2", ""},
			{"WHIRLWIND", "Whirlwind"}, {"WHIRLWIND", "Whirlwind"}, {"PASSIVE_SWORD", "Strong"}, {"NAMELESS", ""},
		},
		Challenges: []Challenge{{1, 1200, 600000}, {12, 1000, 500000}},
		Ranks: []Rank{
			{0, map[string]string{"Mountain": "Footman / Footwoman", "Caerleon": "Thug"}},
			{1400000, map[string]string{"Mountain": "Paladin"}},
			{2000000, map[string]string{"Mountain": "Paragon"}},
		},
		FactionDaily: []int64{1250, 2500, 5000},
		Standings: map[string][]Rank{
			"mistcity": {{0, map[string]string{"mistcity": "Neutral"}}, {50000, map[string]string{"mistcity": "Accepted"}}},
			"dragons":  {{0, map[string]string{"dragons": "Novice"}}, {50000, map[string]string{}}},
		},
		Sources: map[string]string{
			"@MOB_T5_MOB_KEEPER": "Keeper", "@MOB_UNDEAD": "Undead Archer", "KEEPER_SOLO_CHEST_STANDARD": "Common Chest",
		},
		PremiumGold: 3750,
		Categories: []Category{
			{"bags", "Bags", nil},
			{"crafting", "Crafting", []Category{{"crafting/refinedresources", "Refined", nil}}},
		},
	}
	if !reflect.DeepEqual(data, want) {
		t.Errorf("got  %+v\nwant %+v", data, want)
	}
}

func TestLoadReusesTheCacheUntilTheGameChanges(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	first, err := Load(folder)
	if err != nil {
		t.Fatal(err)
	}

	// Same sizes and times, so only the cache can still have the data.
	path := filepath.Join(folder, mobsFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, info.Size()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if again, err := Load(folder); err != nil || !reflect.DeepEqual(again, first) {
		t.Errorf("the cache was not used: %v", err)
	}

	if err := os.WriteFile(path, make([]byte, info.Size()+8), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(folder); err == nil {
		t.Error("a file with another size was not read again")
	}
	if err := os.WriteFile(path, make([]byte, info.Size()), 0o644); err != nil {
		t.Fatal(err)
	}
	later := info.ModTime().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(folder); err == nil {
		t.Error("the changed game was not read again")
	}

	other := t.TempDir()
	gametest.Write(t, other, map[string]string{"mobs": `<Mobs><Mob uniquename="NEW" tier="8" /></Mobs>`})
	if data, err := Load(other); err != nil || !slices.Equal(data.Mobs, []Mob{{"NEW", 8, 0}}) {
		t.Errorf("another folder: %+v, %v", data, err)
	}
}

// Two installations may have files of the same size and time.
func TestLoadTellsFoldersApart(t *testing.T) {
	gametest.Isolate(t)
	first, second := t.TempDir(), t.TempDir()
	gametest.Write(t, first, map[string]string{"mobs": `<Mobs><Mob uniquename="AB" tier="1" /></Mobs>`})
	gametest.Write(t, second, map[string]string{"mobs": `<Mobs><Mob uniquename="CD" tier="1" /></Mobs>`})
	moment := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, folder := range []string{first, second} {
		for _, name := range append([]string{challengesFile}, dataFiles...) {
			if err := os.Chtimes(filepath.Join(folder, name), moment, moment); err != nil {
				t.Fatal(err)
			}
		}
	}
	for folder, want := range map[string]string{first: "AB", second: "CD"} {
		if data, err := Load(folder); err != nil || data.Mobs[0].UniqueName != want {
			t.Errorf("got %+v, %v; want %s", data, err, want)
		}
	}
}

func TestLoadIgnoresABrokenCache(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	path, err := cacheFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := Load(folder); err != nil || len(data.Items) != 11 {
		t.Errorf("got %+v, %v", data, err)
	}
}

func TestLoadLeavesTheGameUntouched(t *testing.T) {
	gametest.Isolate(t)
	root := t.TempDir()
	list := func() (files []string) {
		_ = filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path) // the entry may have an outdated time on Windows
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, path+info.ModTime().String())
			return nil
		})
		return files
	}
	folder := install(t, root)
	before := list()
	if _, _, err := Choose(root); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(folder); err != nil {
		t.Fatal(err)
	}
	if after := list(); !slices.Equal(before, after) {
		t.Errorf("before %v\nafter  %v", before, after)
	}
}

// The goals of the challenge are not worth losing the rest of the game for.
func TestLoadWithoutChallenges(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	path := filepath.Join(folder, challengesFile)
	write := func(content string) {
		other := t.TempDir() // the rest of the game must stay as it was
		gametest.Write(t, other, map[string]string{"personalseasons": content})
		if err := os.Rename(filepath.Join(other, challengesFile), path); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(){
		"missing":     func() { _ = os.Remove(path) },
		"unreadable":  func() { _ = os.WriteFile(path, []byte("0123456789"), 0o644) },
		"cut":         func() { write(`<personalseasons><personalseason activemonth="1">`) },
		"other names": func() { write(`<personalseasons><rewardtrigger psp="5" /></personalseasons>`) },
	} {
		change()
		data, err := Load(folder)
		if err != nil || len(data.Items) == 0 || len(data.Challenges) != 0 {
			t.Errorf("%s: %+v, %v", name, data, err)
		}
	}
	write(gametest.Challenges) // as after an update of the game
	if data, err := Load(folder); err != nil || len(data.Challenges) != 2 {
		t.Errorf("the new file was not read: %+v, %v", data, err)
	}
	write(strings.Replace(gametest.Challenges, `psp="1200"`, `psp="1300"`, 1)) // of the same size
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if data, err := Load(folder); err != nil || data.Challenges[0].Daily != 1300 {
		t.Errorf("the change was not noticed: %+v, %v", data, err)
	}
}

func TestLoadWithoutRanks(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	path := filepath.Join(folder, factionsFile)
	write := func(content string) {
		other := t.TempDir() // the rest of the game must stay as it was
		gametest.Write(t, other, map[string]string{"factionwarfare": content})
		if err := os.Rename(filepath.Join(other, factionsFile), path); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(){
		"missing": func() { _ = os.Remove(path) },
		"cut":     func() { write(`<factionwarfare><factionstanding><rank minstanding="0">`) },
		"other names": func() {
			write(`<factionwarfare><factionstanding><byfaction faction="Mountain" /></factionstanding></factionwarfare>`)
		},
	} {
		change()
		data, err := Load(folder)
		if err != nil || len(data.Items) == 0 || len(data.Challenges) == 0 || len(data.Ranks) != 0 || len(data.FactionDaily) != 0 {
			t.Errorf("%s: %+v, %v", name, data, err)
		}
	}
	write(gametest.Factions) // as after an update of the game
	if data, err := Load(folder); err != nil || len(data.Ranks) != 3 || len(data.FactionDaily) != 3 {
		t.Errorf("the new file was not read: %+v, %v", data, err)
	}
}

func TestLoadWithoutPremiumPrice(t *testing.T) {
	gametest.Isolate(t)
	for name, settings := range map[string]string{
		"cut":          `<gamedata><PremiumPackage days="30" goldcost="3750" />`,
		"none":         `<gamedata><PremiumPackage days="90" goldcost="10500" /></gamedata>`,
		"text":         `<gamedata><PremiumPackage days="30" goldcost="much" /></gamedata>`,
		"negative":     `<gamedata><PremiumPackage days="30" goldcost="-1" /></gamedata>`,
		"over 32 bits": `<gamedata><PremiumPackage days="30" goldcost="3000000000" /></gamedata>`,
		"too much":     `<gamedata><PremiumPackage days="30" goldcost="99999999999999999999" /></gamedata>`,
	} {
		folder := t.TempDir()
		gametest.Write(t, folder, map[string]string{"gamedata": settings})
		if data, err := Load(folder); err != nil || len(data.Items) == 0 || data.PremiumGold != 0 {
			t.Errorf("%s: %d gold, %v", name, data.PremiumGold, err)
		}
	}
	folder := t.TempDir()
	gametest.Write(t, folder, map[string]string{"gamedata": `<gamedata><PremiumPackage days="30" goldcost="3750" /><PremiumPackage days="30" goldcost="" /></gamedata>`})
	if data, err := Load(folder); err != nil || data.PremiumGold != 3750 {
		t.Errorf("a broken package hides the good one: %+v, %v", data, err)
	}
}

func TestLoadWithoutMobHealth(t *testing.T) {
	gametest.Isolate(t)
	load := func(changes map[string]string) *Data {
		t.Helper()
		folder := t.TempDir()
		gametest.Write(t, folder, changes)
		data, err := Load(folder)
		if err != nil || len(data.Mobs) == 0 {
			t.Fatalf("%v: %+v, %v", changes, data, err)
		}
		return data
	}
	for _, changes := range []map[string]string{
		{"randomdungeons": "<randomdungeons"},
		{"randomdungeons": "<randomdungeons />"},
		{"randomdungeons": strings.Replace(gametest.Dungeons, "DUNGEON_01", "UNKNOWN", 1)},
		{"randomdungeons": strings.Replace(gametest.Dungeons, `level="2"`, `level="4"`, 1)},
		{"gamedata": "<gamedata"},
		{"gamedata": strings.Replace(gametest.Settings, "ZONE_Q2", "UNKNOWN", 1)},
		{"gamedata": "<gamedata />"},
		{"spells": strings.TrimSuffix(gametest.Spells, "</spells>")},
	} {
		data := load(changes)
		if broken := changes["spells"] != ""; (len(data.Spells) == 0) != broken {
			t.Errorf("%v: %d spells", changes, len(data.Spells))
		}
		if len(data.MobHealth.Levels) != 0 || len(data.MobHealth.Zones) != 0 {
			t.Errorf("%v: %+v", changes, data.MobHealth)
		}
	}
	folder := t.TempDir()
	gametest.Write(t, folder, nil)
	last, err := Load(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, update := range []struct{ file, name, content, old, changed string }{
		{dungeonsFile, "randomdungeons", gametest.Dungeons, `mobmodifier="DUNGEON_02"`, `mobmodifier="MISTS_01"`},
		{settingsFile, "gamedata", gametest.Settings, `mobbuff="ZONE_Q2"`, `mobbuff="DUNGEON_01"`},
		{spellsFile, "spells", gametest.Spells, `"0.25"`, `"0.375"`},
	} {
		content := strings.Replace(update.content, update.old, update.changed, 1)
		content = strings.Replace(content, "?>", "?><!-- for another size -->", 1)
		other := t.TempDir() // the rest of the game must stay as it was
		gametest.Write(t, other, map[string]string{update.name: content})
		if err := os.Rename(filepath.Join(other, update.file), filepath.Join(folder, update.file)); err != nil {
			t.Fatal(err)
		}
		data, err := Load(folder)
		if err != nil || len(data.MobHealth.Levels) == 0 || reflect.DeepEqual(data.MobHealth, last.MobHealth) {
			t.Errorf("after an update of %s: %+v, %v", update.file, data.MobHealth, err)
		}
		last = data
	}
}

func TestLoadWithoutStandings(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	path := filepath.Join(folder, standingsFile)
	write := func(content string) {
		other := t.TempDir() // the rest of the game must stay as it was
		gametest.Write(t, other, map[string]string{"standings": content})
		if err := os.Rename(filepath.Join(other, standingsFile), path); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(){
		"missing": func() { _ = os.Remove(path) },
		"cut":     func() { write(`<standings><standing type="mistcity"><rank minstanding="0" title="@MISTCITY_1">`) },
	} {
		change()
		data, err := Load(folder)
		if err != nil || len(data.Items) == 0 || len(data.Ranks) != 3 || len(data.Standings) != 0 {
			t.Errorf("%s: %+v, %v", name, data, err)
		}
	}
	write(gametest.Standings) // as after an update of the game
	if data, err := Load(folder); err != nil || len(data.Standings) != 2 {
		t.Errorf("the new file was not read: %+v, %v", data, err)
	}
}

func TestLoadWithoutChests(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	path := filepath.Join(folder, chestsFile)
	write := func(content string) {
		other := t.TempDir() // the rest of the game must stay as it was
		gametest.Write(t, other, map[string]string{"lootchests": content})
		if err := os.Rename(filepath.Join(other, chestsFile), path); err != nil {
			t.Fatal(err)
		}
	}
	for name, change := range map[string]func(){
		"missing": func() { _ = os.Remove(path) },
		"cut": func() {
			write(`<LootChests><LootChest uniquename="KEEPER_SOLO_CHEST_STANDARD" namelocatag="@LOOTCHEST_NAME_STANDARD">`)
		},
	} {
		change()
		data, err := Load(folder)
		if err != nil || len(data.Items) == 0 || len(data.Sources) != 2 {
			t.Errorf("%s: %+v, %v; want only the mobs", name, data, err)
		}
	}
	write(gametest.Chests) // as after an update of the game
	if data, err := Load(folder); err != nil || len(data.Sources) != 3 {
		t.Errorf("the new file was not read: %+v, %v", data, err)
	}
}

func TestLoadErrors(t *testing.T) {
	for name, changes := range map[string]map[string]string{
		"no items":  {"items": "<items />"},
		"no mobs":   {"mobs": "<Mobs />"},
		"no zones":  {"cluster/world": `<world><cluster id="1" /></world>`},
		"cut items": {"items": `<items><simpleitem uniquename="T4_BAG">`},
	} {
		t.Run(name, func(t *testing.T) {
			gametest.Isolate(t)
			folder := t.TempDir()
			gametest.Write(t, folder, changes)
			for range 2 { // a failure must not be stored
				if data, err := Load(folder); err == nil {
					t.Errorf("no error, got %+v", data)
				}
			}
		})
	}
	for name, content := range map[string]string{"not encrypted": "0123456789abcdef", "cut": "0123456789a", "empty": ""} {
		t.Run(name, func(t *testing.T) {
			gametest.Isolate(t)
			folder := install(t, t.TempDir())
			if err := os.WriteFile(filepath.Join(folder, itemsFile), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(folder); err == nil {
				t.Error("no error")
			}
		})
	}
	t.Run("missing file", func(t *testing.T) {
		gametest.Isolate(t)
		folder := install(t, t.TempDir())
		if err := os.Remove(filepath.Join(folder, worldFile)); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(folder); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestFind(t *testing.T) {
	for name, layout := range map[string]string{
		"the data folder": ".",
		"Linux client":    "game_x64/Albion-Online_Data/StreamingAssets/GameData",
		"macOS client":    "game/Albion-Online.app/Contents/Resources/Data/StreamingAssets/GameData",
	} {
		t.Run(name, func(t *testing.T) {
			root := realPath(t, t.TempDir())
			want := filepath.Join(root, filepath.FromSlash(layout))
			gametest.Write(t, want, nil)
			if got, ok := Find(root); !ok || got != want {
				t.Errorf("got %q, %v; want %q", got, ok, want)
			}
		})
	}

	deepest := realPath(t, t.TempDir())
	want := filepath.Join(deepest, "1", "2", "3", "4", "5", "6", "7", "GameData")
	gametest.Write(t, want, nil)
	// A branch as deep, seen first, must not end the search.
	if err := os.MkdirAll(filepath.Join(deepest, "0", "2", "3", "4", "5", "6", "7", "8", "9"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(deepest); !ok || got != want {
		t.Errorf("at the depth limit: %q, %v", got, ok)
	}

	empty := t.TempDir()
	if err := os.MkdirAll(filepath.Join(empty, "GameData"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := t.TempDir()
	gametest.Write(t, filepath.Join(deep, "1", "2", "3", "4", "5", "6", "7", "8", "GameData"), nil)
	for name, folder := range map[string]string{
		"no path": "", "missing": filepath.Join(empty, "none"), "GameData without files": empty, "too deep": deep,
	} {
		if got, ok := Find(folder); ok {
			t.Errorf("%s: found %q", name, got)
		}
	}
}

func TestLoadInstalled(t *testing.T) {
	gametest.Isolate(t)
	first, second := t.TempDir(), t.TempDir()
	installedIn(t, filepath.Join(first, "none"), first, second)
	if _, _, err := LoadInstalled(); !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
	usual := install(t, second)
	if _, folder, err := LoadInstalled(); err != nil || folder != usual {
		t.Errorf("got %q, %v; want %q", folder, err, usual)
	}

	if _, _, err := Choose(t.TempDir()); !errors.Is(err, ErrNotFound) {
		t.Errorf("a folder without the game: %v", err)
	}
	if _, folder, err := LoadInstalled(); err != nil || folder != usual {
		t.Errorf("a refused choice was remembered: %q, %v", folder, err)
	}

	elsewhere := t.TempDir()
	chosen := install(t, elsewhere)
	if _, folder, err := Choose(elsewhere); err != nil || folder != chosen {
		t.Errorf("Choose = %q, %v; want %q", folder, err, chosen)
	}
	if _, folder, err := LoadInstalled(); err != nil || folder != chosen {
		t.Errorf("the choice was not remembered: %q, %v", folder, err)
	}
	if err := os.RemoveAll(filepath.Join(elsewhere, "game_x64")); err != nil {
		t.Fatal(err)
	}
	if _, folder, err := LoadInstalled(); err != nil || folder != usual {
		t.Errorf("after the chosen game was removed: %q, %v", folder, err)
	}
}

func TestSteamGames(t *testing.T) {
	steam := t.TempDir()
	game := func(library string) string { return filepath.Join(library, "steamapps", "common", "Albion Online") }
	if got := steamGames(steam); !slices.Equal(got, []string{game(steam)}) {
		t.Errorf("without a list: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(steam, "steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}
	list := `"libraryfolders" { "0" { "path"		"/mnt/games" "label" "" } "1" { "path"		"D:\\Steam Library" } }`
	if err := os.WriteFile(filepath.Join(steam, "steamapps", "libraryfolders.vdf"), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := steamGames(steam), []string{game(steam), game("/mnt/games"), game(`D:\Steam Library`)}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLoadInstalledSkipsAnUnreadableGame(t *testing.T) {
	gametest.Isolate(t)
	partial, whole := t.TempDir(), t.TempDir()
	if err := os.Remove(filepath.Join(install(t, partial), worldFile)); err != nil {
		t.Fatal(err)
	}
	installedIn(t, partial, whole)
	if _, _, err := LoadInstalled(); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("only a partial game: error = %v", err)
	}
	want := install(t, whole)
	if data, folder, err := LoadInstalled(); err != nil || data == nil || folder != want {
		t.Errorf("got %q, %v; want %q", folder, err, want)
	}
}

func TestFindFollowsALink(t *testing.T) {
	game := t.TempDir()
	gametest.Write(t, filepath.Join(game, "game", "GameData"), nil) // below the link
	link := filepath.Join(t.TempDir(), "Albion Online")
	if err := os.Symlink(game, link); err != nil {
		t.Skip("links are not available:", err)
	}
	if got, ok := Find(link); !ok || !hasData(got) {
		t.Errorf("got %q, %v", got, ok)
	}
}

func TestFindGivesUpOnHugeFolders(t *testing.T) {
	original := maxFolders
	maxFolders = 3
	t.Cleanup(func() { maxFolders = original })
	root := t.TempDir()
	gametest.Write(t, filepath.Join(root, "1", "GameData"), nil)
	if _, ok := Find(root); !ok {
		t.Error("not found within the limit")
	}
	gametest.Write(t, filepath.Join(root, "0", "a", "b"), nil)
	if got, ok := Find(root); ok {
		t.Errorf("found %q after the limit", got)
	}
}

// The real list. The folders of the game's own installers were read from them on
// 2026-12-26 (Windows installed; Linux and macOS from their code), and Steam uses
// the same folder name on every system.
func TestDefaultFolders(t *testing.T) {
	const steamGame = "steamapps/common/Albion Online"
	places := map[string][]string{
		"linux": {
			".local/share/Steam/" + steamGame,
			".steam/steam/" + steamGame,
			"snap/steam/common/.local/share/Steam/" + steamGame,
			".var/app/com.valvesoftware.Steam/.local/share/Steam/" + steamGame,
			"albiononline",
			"AlbionOnline",
			"Games/albiononline",
			"/opt/albiononline",
			"/usr/local/games/albiononline",
		},
		"darwin": {
			"Library/Application Support/Sandbox Interactive GmbH/Albion Online Launcher/game",
			"Library/Application Support/Steam/" + steamGame,
			"/Applications/Albion-Online.app",
			"Applications/Albion-Online.app",
		},
		"windows": {"AlbionOnline", "Programs/AlbionOnline"},
	}[runtime.GOOS]
	if places == nil {
		t.Skip("the game does not run here")
	}
	gametest.Isolate(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ProgramFiles", filepath.Join(home, "Programs"))
	folders := defaultFolders()
	for _, place := range places {
		folder := filepath.FromSlash(place)
		if !strings.HasPrefix(place, "/") {
			folder = filepath.Join(home, folder)
		}
		if !slices.Contains(folders, folder) {
			t.Errorf("%q is not in %q", folder, folders)
		}
	}
}

func TestFindSkipsAFolderNamedLikeTheItems(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "GameData", itemsFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(root); ok {
		t.Errorf("found %q", got)
	}
}

func TestFolderKey(t *testing.T) {
	gametest.Isolate(t)
	folder := t.TempDir()
	other := folder + string(filepath.Separator)
	if folderKey(folder) != folderKey(other) {
		t.Errorf("%q and %q are not the same", folder, other)
	}
	if same := folderKey("Games") == folderKey("games"); same != (runtime.GOOS == "windows") {
		t.Errorf("case is ignored = %v", same)
	}
}

func TestHomesIncludeWhoRanSudo(t *testing.T) {
	person, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	gametest.Isolate(t)
	if slices.Contains(homes(), person.HomeDir) {
		t.Fatal("the home is not isolated")
	}
	t.Setenv("SUDO_USER", person.Username)
	if got := homes(); !slices.Contains(got, person.HomeDir) {
		t.Errorf("homes = %q, want %q in it", got, person.HomeDir)
	}
}

func TestChooseReportsWhatCannotBeRemembered(t *testing.T) {
	gametest.Isolate(t)
	game := t.TempDir()
	want := install(t, game)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	original := choiceFile
	t.Cleanup(func() { choiceFile = original })
	for name, fake := range map[string]func() (string, error){
		"no folder":  func() (string, error) { return "", errors.New("no folder") },
		"unwritable": func() (string, error) { return filepath.Join(file, "choice.json"), nil },
	} {
		choiceFile = fake
		if data, folder, err := Choose(game); err == nil || data == nil || folder != want {
			t.Errorf("%s: got %q, %v; want the data and an error", name, folder, err)
		}
	}
}

func TestLoadWorksWithoutACache(t *testing.T) {
	gametest.Isolate(t)
	t.Chdir(t.TempDir())
	original := cacheFile
	t.Cleanup(func() { cacheFile = original })
	cacheFile = func() (string, error) { return "", errors.New("no cache folder") }
	if data, err := Load(install(t, t.TempDir())); err != nil || len(data.Items) != 11 {
		t.Errorf("got %+v, %v", data, err)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Errorf("left %v, %v", files, err)
	}
}

func TestWithoutRepeats(t *testing.T) {
	folder, other := t.TempDir(), t.TempDir()
	got := withoutRepeats([]string{folder, other, folder + string(filepath.Separator), folder})
	if !slices.Equal(got, []string{folder, other}) {
		t.Errorf("got %q", got)
	}
}

func TestFindFollowsALinkedDataFolder(t *testing.T) {
	elsewhere, root := t.TempDir(), realPath(t, t.TempDir())
	gametest.Write(t, elsewhere, nil)
	link := filepath.Join(root, "game", "GameData")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Skip(err) // Windows may not allow it
	}
	if got, ok := Find(root); !ok || got != link {
		t.Errorf("got %q, %v; want %q", got, ok, link)
	}
}

func TestLoadIgnoresACacheOfAnotherVersion(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	files, err := stampFiles(folder)
	if err != nil {
		t.Fatal(err)
	}
	path, err := cacheFile()
	if err != nil {
		t.Fatal(err)
	}
	// Version 2 had no goals of the challenge, 3 no ranks,
	// 4 no daily rewards of the factions, 5 no other standings, 6 no sources of
	// loot, 8 no spells, 9 no price of Premium, and 10 no categories.
	for _, version := range []int{2, 3, 4, 5, 6, 8, 9, 10, cacheVersion - 1, cacheVersion + 1} {
		if err := storage.Save(path, cache{Version: version, Folder: folder, Files: files}); err != nil {
			t.Fatal(err)
		}
		if data, err := Load(folder); err != nil || len(data.Items) != 11 || len(data.Spells) == 0 || len(data.Categories) != 2 || data.PremiumGold != 3750 {
			t.Errorf("version %d: got %+v, %v", version, data, err)
		}
	}
}

func TestLoadNoticesAChangeInEachFile(t *testing.T) {
	gametest.Isolate(t)
	folder := install(t, t.TempDir())
	if _, err := Load(folder); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{itemsFile, mobsFile, localizationFile, worldFile} {
		path := filepath.Join(folder, name)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		change := func(content []byte, moment time.Time) {
			if err := os.WriteFile(path, content, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, moment, moment); err != nil {
				t.Fatal(err)
			}
		}
		change(make([]byte, len(content)), info.ModTime().Add(time.Minute))
		if _, err := Load(folder); err == nil {
			t.Errorf("%s: the changed file was not read again", name)
		}
		change(content, info.ModTime())
		if _, err := Load(folder); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFolderKeyFollowsLinks(t *testing.T) {
	folder := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skip("links are not available:", err)
	}
	if got := withoutRepeats([]string{folder, link}); !slices.Equal(got, []string{folder}) {
		t.Errorf("got %q", got)
	}
}

// The real files are much larger than the buffer that decrypts them.
func TestLoadReadsALargeFile(t *testing.T) {
	gametest.Isolate(t)
	folder := t.TempDir()
	var want []Mob
	var mobs strings.Builder
	for i := range 2000 {
		name := fmt.Sprintf("%x", sha256.Sum256([]byte{byte(i), byte(i >> 8)})) // hard to compress
		want = append(want, Mob{name, i%8 + 1, 0})
		fmt.Fprintf(&mobs, `<Mob uniquename="%s" tier="%d" />`, name, i%8+1)
	}
	gametest.Write(t, folder, map[string]string{"mobs": "<Mobs>" + mobs.String() + "</Mobs>"})
	if info, err := os.Stat(filepath.Join(folder, mobsFile)); err != nil || info.Size() < 3*4096 {
		t.Fatalf("the file is too small for this test: %v, %v", info, err)
	}
	if data, err := Load(folder); err != nil || !slices.Equal(data.Mobs, want) {
		t.Errorf("the mobs differ: %v", err)
	}
}

func TestLoadWorksWhenTheCacheCannotBeSaved(t *testing.T) {
	gametest.Isolate(t)
	path, err := cacheFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if data, err := Load(install(t, t.TempDir())); err != nil || len(data.Items) != 11 {
		t.Errorf("got %+v, %v", data, err)
	}
}
