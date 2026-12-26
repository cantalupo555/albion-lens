package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/items"
)

const (
	formattedItems = `[{"Index": "1501", "UniqueName": "T5_ARTEFACT_2H_KNUCKLES_HELL"}]`
	groupedItems   = `{"items": {"simpleitem": [{"@uniquename": "T4_BAG"}]}}`
)

func writeGameData(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// withItemList gives the service a valid item list, so that Start does not send
// the warning about item names.
func withItemList(t *testing.T) Option {
	t.Helper()
	dir := t.TempDir()
	writeGameData(t, filepath.Join(dir, "formatted", "items.json"), formattedItems)
	return WithItemDatabasePath(dir)
}

// inEmptyFolder moves the test to a folder with no dump in any default place.
// It returns the folder two levels up and the home folder.
func inEmptyFolder(t *testing.T) (root, home string) {
	t.Helper()
	root, home = t.TempDir(), t.TempDir()
	work := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Setenv("HOME", home)
	return root, home
}

// The item database is global, so each case looks for an item no other loads.
func TestLoadItemDatabaseFindsFormattedList(t *testing.T) {
	load := func(t *testing.T, dump, index, unique, want string) {
		t.Helper()
		writeGameData(t, filepath.Join(dump, "formatted", "items.json"),
			fmt.Sprintf(`[{"Index": %q, "UniqueName": %q}]`, index, unique))
		if err := New().loadItemDatabase(handlers.NewAlbionHandler()); err != nil {
			t.Fatal(err)
		}
		id, err := strconv.Atoi(index)
		if err != nil {
			t.Fatal(err)
		}
		if got := items.GetDatabase().GetItemName(id); got != want {
			t.Errorf("item %d = %q, want %q", id, got, want)
		}
	}
	t.Run("skips a nearer dump without the list", func(t *testing.T) {
		root, _ := inEmptyFolder(t)
		writeGameData(t, filepath.Join(root, "a", "ao-bin-dumps", "items.json"), groupedItems)
		load(t, filepath.Join(root, "ao-bin-dumps"), "7", "T6_CAPE", "T6 Cape")
	})
	t.Run("home folder", func(t *testing.T) {
		_, home := inEmptyFolder(t)
		load(t, filepath.Join(home, "Documents", "albion", "ao-bin-dumps"), "8", "T7_CAPE", "T7 Cape")
	})
}

func TestStartWarnsWhenItemsCannotLoad(t *testing.T) {
	for name, tc := range map[string]struct {
		file, content string
		warns         bool
	}{
		"no dump at all":        {"", "", true},
		"only the grouped list": {"items.json", groupedItems, true},
		"formatted list":        {"formatted/items.json", formattedItems, false},
	} {
		t.Run(name, func(t *testing.T) {
			inEmptyFolder(t)
			s := New()
			if tc.file != "" {
				dir := t.TempDir()
				writeGameData(t, filepath.Join(dir, tc.file), tc.content)
				s = New(WithItemDatabasePath(dir))
			}
			s.captureStarter = func() error { return nil }
			if err := s.Start(); err != nil {
				t.Fatal(err)
			}
			s.Stop()

			warned := false
			for event := range s.Events {
				if event.Type == EventTypeWarning && strings.Contains(event.Message, "item numbers") {
					warned = true
				}
			}
			if warned != tc.warns {
				t.Errorf("warned = %v, want %v", warned, tc.warns)
			}
		})
	}
}

// A broken mobs.json returns an error only when it is the one being read.
func TestLoadMobDatabaseUsesGivenFolder(t *testing.T) {
	dir := t.TempDir()
	writeGameData(t, filepath.Join(dir, "mobs.json"), "broken")
	if err := New(WithItemDatabasePath(dir)).loadMobDatabase(handlers.NewAlbionHandler()); err == nil {
		t.Error("mobs.json of the given folder was not read")
	}
}

func TestLoadMobDatabaseSearchesDefaultFolders(t *testing.T) {
	root, _ := inEmptyFolder(t)
	writeGameData(t, filepath.Join(root, "a", "ao-bin-dumps", "mobs.json"), "broken")
	if err := New().loadMobDatabase(handlers.NewAlbionHandler()); err == nil {
		t.Error("mobs.json of the default folder was not read")
	}
}
