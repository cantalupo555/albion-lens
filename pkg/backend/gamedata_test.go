package backend

import (
	"os"
	"path/filepath"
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

// The nearest dump has no formatted list, so the search must go on to the next.
func TestLoadItemDatabaseFindsFormattedList(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Setenv("HOME", t.TempDir())
	writeGameData(t, filepath.Join(root, "a", "ao-bin-dumps", "items.json"), groupedItems)
	writeGameData(t, filepath.Join(root, "ao-bin-dumps", "formatted", "items.json"),
		`[{"Index": "7", "UniqueName": "T6_CAPE"}]`) // no other test loads this item: the database is global

	if err := New().loadItemDatabase(handlers.NewAlbionHandler()); err != nil {
		t.Fatal(err)
	}
	if got, want := items.GetDatabase().GetItemName(7), "T6 Cape"; got != want {
		t.Errorf("item 7 = %q, want %q", got, want)
	}
}

func TestStartWarnsWhenItemsCannotLoad(t *testing.T) {
	for name, tc := range map[string]struct {
		file, content string
		warns         bool
	}{
		"only the grouped list": {"items.json", groupedItems, true},
		"formatted list":        {"formatted/items.json", formattedItems, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeGameData(t, filepath.Join(dir, tc.file), tc.content)
			s := New(WithItemDatabasePath(dir))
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
