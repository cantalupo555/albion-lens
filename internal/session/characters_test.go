package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	writeFameHistory(t, root, "UserData-ASIA", `{"characters": {"Hero": {"total": 7}}}`)
	all, err := newPersistPaths("", nil).characters(handlers.NewAlbionHandler())
	if err == nil || !strings.Contains(err.Error(), "Europe") {
		t.Errorf("error = %v, want one that names Europe", err)
	}
	if got := describe(all); !slices.Equal(got, []string{"Hero Asia"}) {
		t.Errorf("characters = %q, want the readable server", got)
	}
	data, _ := os.ReadFile(filepath.Join(root, "albion-lens", "UserData-EUROPE", fameHistoryFile))
	if string(data) != "{bad" {
		t.Errorf("reading changed the file to %q", data)
	}
}

func TestManagerCharacters(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	m := New(Options{})
	if all, err := m.Characters(); len(all) != 0 || err != nil {
		t.Errorf("before Start = %v, %v; want nothing", all, err)
	}
	writeFameHistory(t, root, "UserData-ASIA", `{"characters": {"Hero": {"total": 7}}}`)
	m.startService = func() error {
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
}
