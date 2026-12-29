package gui

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

const lootLogHeader = "timestamp_utc;looted_by__alliance;looted_by__guild;looted_by__name;item_id;item_name;quantity;" +
	"looted_from__alliance;looted_from__guild;looted_from__name\n"

func TestLootLog(t *testing.T) {
	at := time.Date(2026, 12, 28, 23, 5, 6, 7_800_000, time.FixedZone("", 3600))
	got := lootLog([]handlers.Loot{
		{
			By: "Rival", ByGuild: "Wolves", ByAlliance: "ABC", Item: "T4_BAG",
			From: "Ally", FromGuild: "Bears", FromAlliance: "XYZ", First: at, Last: at.Add(time.Minute), Amount: 1200,
		},
		{By: "Loner", Item: "T5;ROCK", From: "@MOB\r\nX", First: at, Amount: 1},
		{Party: true, Item: "T4_RUNE", From: "CHEST", First: at, Amount: 2},
	}, func(unique string) string { return "name of " + unique })
	want := lootLogHeader +
		"2026-12-28T22:05:06.007Z;ABC;Wolves;Rival;T4_BAG;name of T4_BAG;1200;XYZ;Bears;Ally\n" +
		"2026-12-28T22:05:06.007Z;;;Loner;T5 ROCK;name of T5 ROCK;1;;;@MOB  X\n" +
		"2026-12-28T22:05:06.007Z;;;@PARTY;T4_RUNE;name of T4_RUNE;2;;;CHEST\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestExportOthersLoot(t *testing.T) {
	now := time.Now()
	take := func(by string, at time.Time) handlers.Loot {
		return handlers.Loot{By: by, Item: "T4_RUNE", From: "@MOB", First: at, Last: at, Amount: 1}
	}
	sess := newFakeSession(new([]string))
	sess.lastPlay = now.Add(-time.Nanosecond)
	sess.loot = []session.CharacterLoot{
		{Name: "Hero", Server: serverdetect.ServerLocationEurope, Others: []handlers.Loot{take("Elsewhere", now)}},
		{
			Name: "Hero", Server: serverdetect.ServerLocationAsia, Records: []handlers.Loot{take("", now)},
			// Not in order, as after the clock was set back.
			Others: []handlers.Loot{take("Now", now), take("Old", now.AddDate(0, 0, -40)), take("Recent", now.AddDate(0, 0, -20))},
		},
	}
	sess.lootErr = errors.New("another server cannot be read")
	path := filepath.Join(t.TempDir(), "loot.txt")
	var asked []string
	picked, pickErr := path, error(nil)
	svc := NewService(ServiceOptions{
		NewSession:  func(func(string, string)) SessionHandle { return sess },
		Emitter:     &fakeEmitter{},
		PickNewFile: func(name string) (string, error) { asked = append(asked, name); return picked, pickErr },
	})
	if _, err := svc.ExportOthersLoot("Hero", "Asia", "all"); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()

	for period, want := range map[string]string{
		"session": "Now", "today": "Now", "week": "Now", "month": "Recent Now", "all": "Old Recent Now",
	} {
		got, err := svc.ExportOthersLoot("Hero", "Asia", period)
		if err != nil || got != path {
			t.Fatalf("%s: %q, %v", period, got, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		var by []string
		for _, line := range lines[1:] {
			by = append(by, strings.Split(line, ";")[3])
		}
		if strings.Join(by, " ") != want || !strings.Contains(lines[1], ";T4_RUNE;item T4_RUNE;1;") {
			t.Errorf("%s = %s, want %s", period, data, want)
		}
	}
	if !regexp.MustCompile(`^loot-events-\d{4}(-\d\d){5}\.txt$`).MatchString(asked[0]) {
		t.Errorf("suggested %q", asked[0])
	}

	asked = nil
	for _, args := range [][3]string{{"Nobody", "Asia", "all"}, {"Hero", "Americas", "all"}, {"Hero", "Asia", "year"}} {
		if got, err := svc.ExportOthersLoot(args[0], args[1], args[2]); err == nil || got != "" {
			t.Errorf("%v = %q, %v; want an error", args, got, err)
		} else if args[2] == "all" && !errors.Is(err, sess.lootErr) {
			t.Errorf("%v = %v, without why the loot was not read", args, err)
		}
	}
	if len(asked) > 0 {
		t.Error("asked for a file with nothing to put in it")
	}

	picked = ""
	if got, err := svc.ExportOthersLoot("Hero", "Asia", "all"); got != "" || err != nil {
		t.Errorf("given up = %q, %v", got, err)
	}
	pickErr = errors.New("no dialog")
	if _, err := svc.ExportOthersLoot("Hero", "Asia", "all"); !errors.Is(err, pickErr) {
		t.Errorf("error = %v, want %v", err, pickErr)
	}
	picked, pickErr = filepath.Join(path, "not a folder"), nil
	if got, err := svc.ExportOthersLoot("Hero", "Asia", "all"); got != "" || err == nil {
		t.Errorf("a file that cannot be written = %q, %v", got, err)
	}

	sess.lastPlay, picked, asked = time.Time{}, path, nil
	if got, err := svc.ExportOthersLoot("Hero", "Asia", "session"); got != "" || err == nil || len(asked) > 0 {
		t.Errorf("without a play session = %q, %v, asked %q", got, err, asked)
	}
}

func TestReplaceFile(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "loot.txt")
	for _, content := range []string{"a long first export", "second"} {
		if err := replaceFile(path, content); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); string(got) != content || err != nil {
			t.Errorf("file = %q, %v; want %q", got, err, content)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		// Windows has no such permissions.
		if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != 0o644 {
			t.Errorf("mode = %o, want 644 as for the other files", mode)
		}
	}
	// Another name of the first file shows whether it was written over in place.
	other := filepath.Join(folder, "other.txt")
	if err := os.Link(path, other); err != nil {
		t.Skip(err)
	}
	if err := replaceFile(path, "third"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(other); string(got) != "second" {
		t.Errorf("the old file was changed to %q", got)
	}
	// A folder cannot be replaced, and nothing is left behind.
	if err := replaceFile(folder, "x"); err == nil {
		t.Error("no error")
	}
	for _, in := range []string{folder, filepath.Dir(folder)} {
		if left, _ := filepath.Glob(filepath.Join(in, ".*.tmp")); len(left) > 0 {
			t.Errorf("left %v", left)
		}
	}
}

func TestExportOthersLootWithoutADialog(t *testing.T) {
	sess := newFakeSession(new([]string))
	sess.loot = []session.CharacterLoot{{Name: "Hero", Server: serverdetect.ServerLocationAsia, Others: []handlers.Loot{{By: "Rival"}}}}
	svc, _, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if _, err := svc.ExportOthersLoot("Hero", "Asia", "all"); err == nil {
		t.Error("no error")
	}
}
