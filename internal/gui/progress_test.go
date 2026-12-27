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
	sess := &fakeSession{
		charactersErr: errors.New("Asia: cannot read"),
		characters: []session.Character{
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
		},
	}
	svc := NewService(ServiceOptions{NewSession: func(func(string, string)) SessionHandle { return sess }})
	if _, err := svc.GetProgress(); err == nil {
		t.Error("no error before the session exists")
	}
	svc.session = sess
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
