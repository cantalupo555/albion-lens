package gamedata

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gametest"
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
			{1, "UNIQUE_HIDEOUT", "Hideout Kit"},
			{2, "T4_BAG", "Adept's Bag"},
			{3, "T4_BAG@1", "Adept's Bag"},
			{4, "T4_BAG@2", "Adept's Bag"},
			{5, "T4_PLANKS_LEVEL1@1", "Pine & Planks"},
			{6, "T8_JOURNAL_FISHING", ""},
			{7, "QUESTITEM_MAP", "Map (Lvl. 3) - North"},
			{8, "T4_ARTEFACT_BOW", "Carved Bone"},
			{9, "T5_NAMELESS_THING", ""},
			{10, "T8_JOURNAL_FISHING_EMPTY", ""},
			{11, "T8_JOURNAL_FISHING_FULL", "Journal (Full)"},
		},
		Mobs: []Mob{{"T5_MOB_KEEPER", 5}, {"T4_MOB_RD_UNDEAD", 4}},
		Zones: []Zone{
			{"3005", "Caerleon Market", "7", "CTY", "PLAYERCITY"},
			{"9999", "New Peak", "6", "ROY", "OPENPVP_RED"},
			{"9998", "New Forest", "5", "OUT", "OPENPVP_BLACK_1"},
			{"TNL-001", "Renamed Road", "", "", "TUNNEL"},
			{"NEW-MIST", "New Mist", "", "", "MISTS"},
			{"NEW-EXP", "New Expedition", "", "", "EXPEDITION"},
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

	later := info.ModTime().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(folder); err == nil {
		t.Error("the changed game was not read again")
	}

	other := t.TempDir()
	gametest.Write(t, other, map[string]string{"mobs": `<Mobs><Mob uniquename="NEW" tier="8" /></Mobs>`})
	if data, err := Load(other); err != nil || !slices.Equal(data.Mobs, []Mob{{"NEW", 8}}) {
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
		for _, name := range dataFiles {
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
	install(t, game)
	link := filepath.Join(t.TempDir(), "Albion Online")
	if err := os.Symlink(game, link); err != nil {
		t.Skip("links are not available:", err)
	}
	if got, ok := Find(link); !ok || !hasData(got) {
		t.Errorf("got %q, %v", got, ok)
	}
}
