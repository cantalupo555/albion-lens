package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cantalupo555/albion-lens/internal/gametest"
	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// withGame gives the service a valid game, so that Start does not send the
// warning about item names.
func withGame(t *testing.T) Option {
	t.Helper()
	gametest.Isolate(t)
	folder := t.TempDir()
	gametest.Write(t, folder, nil)
	return WithGameFolder(folder)
}

// startQuiet starts s without capturing and returns its load warning, if any.
func startQuiet(t *testing.T, s *Service) string {
	t.Helper()
	s.captureStarter = func() error { return nil }
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	for {
		select {
		case event := <-s.Events:
			if event.Type == EventTypeWarning && strings.Contains(event.Message, "numbers instead of names") {
				return event.Message
			}
		default:
			return ""
		}
	}
}

func TestGameFolder(t *testing.T) {
	gametest.Isolate(t)
	game, err := filepath.EvalSymlinks(t.TempDir()) // a link on macOS
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(game, "game_x64", "GameData")
	gametest.Write(t, folder, nil)
	s := New(WithGameFolder(game))
	if warning := startQuiet(t, s); warning != "" {
		t.Error(warning)
	}
	if got, want := s.GameData(), (GameDataStatus{Folder: folder, Items: 11}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestBrokenGameIsReported(t *testing.T) {
	gametest.Isolate(t)
	game := t.TempDir()
	gametest.Write(t, game, map[string]string{"mobs": "<Mobs />"})
	s := New(WithGameFolder(game))
	if warning := startQuiet(t, s); !strings.Contains(warning, "no mobs") {
		t.Errorf("warning = %q", warning)
	}
	if got := s.GameData(); got != (GameDataStatus{}) {
		t.Errorf("got %+v, want nothing", got)
	}
}

// The chosen folder is used at once, and by the next start only when it looks
// for the installed game.
func TestChooseGameFolder(t *testing.T) {
	gametest.Isolate(t)
	game := t.TempDir()
	gametest.Write(t, game, nil)

	first := New()
	if err := first.ChooseGameFolder(game); err == nil {
		t.Error("no error before Start")
	}
	if startQuiet(t, first) == "" {
		t.Error("no warning without any game data")
	}
	if err := first.ChooseGameFolder(t.TempDir()); err == nil || first.GameData().Folder != "" {
		t.Errorf("a folder without the game: %v, %+v", err, first.GameData())
	}
	if err := first.ChooseGameFolder(game); err != nil || first.GameData().Folder != game {
		t.Errorf("got %v, %+v", err, first.GameData())
	}
	if err := first.ChooseGameFolder(t.TempDir()); err == nil || first.GameData() != (GameDataStatus{Folder: game, Items: 11}) {
		t.Errorf("a refused folder replaced the data in use: %v, %+v", err, first.GameData())
	}

	next := New(WithInstalledGame())
	if warning := startQuiet(t, next); warning != "" || next.GameData().Folder != game {
		t.Errorf("next start: %q, %+v", warning, next.GameData())
	}
	other := New()
	if startQuiet(t, other) == "" {
		t.Error("the installed game was used without being asked for")
	}
}

func TestFolderWithoutTheGameIsReported(t *testing.T) {
	gametest.Isolate(t)
	folder := t.TempDir()
	s := New(WithGameFolder(folder), WithInstalledGame())
	if warning := startQuiet(t, s); !strings.Contains(warning, "not found in "+folder) || !strings.Contains(warning, "-items") {
		t.Errorf("warning = %q", warning)
	}
}

func TestChooseGameFolderUsesWhatItCannotRemember(t *testing.T) {
	gametest.Isolate(t)
	game, err := filepath.EvalSymlinks(t.TempDir()) // a link on macOS
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(game, "game", "GameData")
	gametest.Write(t, folder, nil)
	choice, err := storage.DataFile("game-folder.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(choice, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := New()
	startQuiet(t, s)
	if err := s.ChooseGameFolder(game); err == nil {
		t.Error("no error, though the choice was not saved")
	}
	if got, want := s.GameData(), (GameDataStatus{Folder: folder, Items: 11}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestChooseGameFolderReplacesTheData(t *testing.T) {
	gametest.Isolate(t)
	first, second := t.TempDir(), t.TempDir()
	gametest.Write(t, first, nil)
	gametest.Write(t, second, map[string]string{
		"items":         `<items><simpleitem uniquename="T4_ONLY" /></items>`,
		"cluster/world": `<world><clusters><cluster id="8888" file="8888_WRL_FR_AUTO_T4_KPR_ROY.cluster.xml" displayname="Only Here" type="SAFEAREA" /></clusters></world>`,
	})
	s := New(WithGameFolder(first))
	startQuiet(t, s)
	if err := s.ChooseGameFolder(second); err != nil {
		t.Fatal(err)
	}
	if got, want := s.GameData(), (GameDataStatus{Folder: second, Items: 1}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := handlers.ClusterName("8888"); got != "Only Here" {
		t.Errorf("zone = %q", got)
	}
}
