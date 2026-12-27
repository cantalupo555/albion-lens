package gui

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// The same file is read by the frontend tests, so both sides agree on it.
func TestGetProgressMatchesFixture(t *testing.T) {
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	sess := newFakeSession(new([]string))
	sess.charactersErr = errors.New("Asia: cannot read")
	sess.characters = []session.Character{
		{
			Name: "Hero", Server: serverdetect.ServerLocationEurope, Current: true,
			CharacterFame: handlers.CharacterFame{
				StartedAt: at, StartTotal: 1000, UpdatedAt: at, Total: 1900,
				Days: map[string]handlers.FameDay{
					"2026-12-27": {Total: 1900, Gained: 200, Away: 400},
					"2026-12-25": {Total: 1300, Gained: 300},
				},
				Profiles: map[string]handlers.FameProfile{
					"2026-12-27": {ReadAt: at.AddDate(0, 0, 2), PvP: 12, PvE: 1500, Gathering: 13, Crafting: 14, PlayersKilled: 2},
					"2026-12-25": {ReadAt: at, PvP: 10, PvE: 1200, Gathering: 13, Crafting: 4, PlayersKilled: 1},
				},
			},
		},
		{Name: "Alt", Server: serverdetect.ServerLocationAmerica},
	}
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetProgress(); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	progress, err := svc.GetProgress()
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(progress, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/progress.json")
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	// Git checks the file out with CRLF on Windows.
	if strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) != string(got) {
		t.Errorf("progress = %s\nwant %s", got, want)
	}
}

func TestGetProgressWithoutHistory(t *testing.T) {
	got, err := json.Marshal(toProgressDTO(nil, nil))
	if want := `{"characters":[],"error":""}`; err != nil || string(got) != want {
		t.Errorf("progress = %s, %v; want %s", got, err, want)
	}
}

// The frontend can call while the session starts. Needs the race detector.
func TestGetProgressDuringStart(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			_, _ = svc.GetProgress()
		}
	}()
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	<-done
	svc.Stop()
}
