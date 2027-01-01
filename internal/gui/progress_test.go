package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// The same file is read by the frontend tests, so both sides agree on it.
func TestGetProgressMatchesFixture(t *testing.T) {
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	sess := newFakeSession(new([]string))
	sess.charactersErr = errors.New("Asia: cannot read")
	sess.challenge = &gamedata.Challenge{Month: 12, Daily: 1200, Total: 600000}
	sess.factionDaily = []int64{1250, 2500, 5000}
	sess.ranks = map[rankKey]handlers.Rank{
		{handlers.FactionFortSterling, 14007247388}: {Title: "Paladin", Next: "Paragon", NextAt: 2000000},
	}
	sess.standingRanks = map[handlers.PointKind]handlers.Rank{
		handlers.StandingBrecilien: {Title: "Honored", Next: "Esteemed"},
		handlers.StandingDragons:   {Title: "Novice"}, // never seen
	}
	sess.characters = []session.Character{
		{
			Name: "Hero", Server: serverdetect.ServerLocationEurope, Current: true,
			CharacterFame: handlers.CharacterFame{
				StartedAt: at, StartTotal: 1000, UpdatedAt: at, Total: 1900,
				TypesSince: at.AddDate(0, 0, 2),
				ReSpec: &handlers.ReSpecHistory{Since: at, Total: 700, Days: map[string]handlers.ReSpecDay{
					"2026-12-27": {Total: 700, Gained: 50, Silver: 20},
					"2026-12-25": {Total: 900, Gained: 100, Silver: 10},
				}},
				Faction: handlers.FactionFortSterling,
				Points: map[handlers.PointKind]handlers.PointsHistory{
					handlers.FactionFortSterling.Points(): {Since: at, Total: new(int64(1628516601)), Days: map[string]handlers.PointsDay{
						"2026-12-27": {Total: new(int64(1628516601)), Gained: 164202},
					}, Daily: &handlers.DailyPoints{Day: "2026-12-27", Points: 164202, Checked: true}},
					handlers.FactionFortSterling.Standing(): {Since: at, Total: new(int64(14007247388)), Days: map[string]handlers.PointsDay{
						"2026-12-27": {Total: new(int64(14007247388)), Gained: 47289},
					}},
					handlers.FactionLymhurst.Points(): {Since: at, Total: new(int64(175010000))}, // not shown
					handlers.StandingBrecilien: {Since: at, Total: new(int64(13236133323)), Days: map[string]handlers.PointsDay{
						"2026-12-27": {Total: new(int64(13236133323)), Gained: 110000},
					}},
					handlers.StandingSmugglers: {Since: at, Total: new(int64(242428675))}, // no rank known
					handlers.PointsMight: {Since: at, Days: map[string]handlers.PointsDay{
						"2026-12-27": {Gained: 234921}, "2026-12-25": {Gained: 17596},
					}},
					handlers.PointsFavor: {Since: at, Total: new(int64(453317895)), Days: map[string]handlers.PointsDay{
						"2026-12-27": {Total: new(int64(453317895)), Gained: 61900}, "2026-12-25": {Gained: 4636},
					}},
					handlers.PointsInfamy: {Since: at, Total: new(int64(274000000)), Days: map[string]handlers.PointsDay{
						"2026-12-27": {Total: new(int64(274000000)), Gained: -1600000},
					}},
					handlers.PointsChallenge: {
						Since: at, Total: new(int64(6964651)), Days: map[string]handlers.PointsDay{
							"2026-12-27": {Total: new(int64(6964651)), Gained: 6964651},
						},
						Daily: &handlers.DailyPoints{Day: "2026-12-27", Points: 6964651},
					},
				},
				Types: &handlers.FameTypes{PvP: 12, PvE: 1560, Gathering: 23, Crafting: 14, Accounted: 1850},
				Days: map[string]handlers.FameDay{
					"2026-12-27": {
						Total: 1900, Gained: 200, Away: 400, PvE: 60, Gathering: 10, Crafting: 5, Fishing: 30, FishEaten: 15,
						Types: &handlers.FameTypes{PvP: 12, PvE: 1560, Gathering: 23, Crafting: 14, Accounted: 1850},
					},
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
	before := time.Now()
	progress, err := svc.GetProgress()
	if sess.challengeAt.Before(before) || sess.challengeAt.After(time.Now()) {
		t.Errorf("goals asked for %v, want now", sess.challengeAt)
	}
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
	if want := `{"characters":[],"error":"","challenge":null,"faction_daily":[]}`; err != nil || string(got) != want {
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

func TestProgressIsOldestFirst(t *testing.T) {
	c := session.Character{CharacterFame: handlers.CharacterFame{
		Days: map[string]handlers.FameDay{}, Profiles: map[string]handlers.FameProfile{},
		ReSpec: &handlers.ReSpecHistory{Days: map[string]handlers.ReSpecDay{}},
		Points: map[handlers.PointKind]handlers.PointsHistory{handlers.PointsMight: {Days: map[string]handlers.PointsDay{}}},
	}}
	var want []string
	for day := 10; day < 30; day++ { // enough for a random order to show
		date := fmt.Sprintf("2026-12-%d", day)
		want = append(want, date)
		c.Days[date] = handlers.FameDay{}
		c.Profiles[date] = handlers.FameProfile{}
		c.ReSpec.Days[date] = handlers.ReSpecDay{}
		c.Points[handlers.PointsMight].Days[date] = handlers.PointsDay{}
	}
	got := toProgressDTO([]session.Character{c}, nil).Characters[0]
	var days, profiles, reSpec, points []string
	for _, d := range got.Days {
		days = append(days, d.Date)
	}
	for _, p := range got.Profiles {
		profiles = append(profiles, p.Date)
	}
	for _, d := range got.ReSpec.Days {
		reSpec = append(reSpec, d.Date)
	}
	for _, d := range got.Points[handlers.PointsMight].Days {
		points = append(points, d.Date)
	}
	if !slices.Equal(days, want) || !slices.Equal(profiles, want) || !slices.Equal(reSpec, want) || !slices.Equal(points, want) {
		t.Errorf("days = %v, profiles = %v, ReSpec = %v, points = %v; want all %v", days, profiles, reSpec, points, want)
	}
}

func TestProgressTypesWithoutAProfileThatDay(t *testing.T) {
	c := session.Character{CharacterFame: handlers.CharacterFame{
		Total: 900, // below what the types account for
		Types: &handlers.FameTypes{PvE: 1000, Accounted: 1000},
		Days: map[string]handlers.FameDay{
			"2026-12-26": {Total: 800, Gained: 30, PvE: 30},
			"2026-12-27": {Total: 900},
		},
		Profiles: map[string]handlers.FameProfile{"2026-12-27": {PvE: 1000}},
	}}
	got := toProgressDTO([]session.Character{c}, nil).Characters[0]
	if got.Untyped != 0 {
		t.Errorf("untyped = %d, want 0", got.Untyped)
	}
	if d := got.Days[0]; d.Types != nil || d.PvE != 30 {
		t.Errorf("day without a profile = %+v, want 30 PvE and no types", d)
	}
	if d := got.Days[1]; d.Types == nil || d.Types.PvE != 1000 {
		t.Errorf("day with a profile = %+v, want its 1000 PvE", d)
	}
}

// Histories saved before the types were kept have only the profiles.
func TestProgressTypesFromAnOlderHistory(t *testing.T) {
	c := session.Character{CharacterFame: handlers.CharacterFame{
		Total: 1100,
		Days:  map[string]handlers.FameDay{"2026-12-27": {Total: 1100}},
		Profiles: map[string]handlers.FameProfile{
			"2026-12-26": {TotalFame: 900, PvE: 800},
			"2026-12-27": {TotalFame: 1000, PvE: 870},
		},
	}}
	got := toProgressDTO([]session.Character{c}, nil).Characters[0]
	if got.Types == nil || got.Types.PvE != 870 || got.Untyped != 100 {
		t.Errorf("types = %+v, untyped %d; want 870 PvE and 100", got.Types, got.Untyped)
	}
}

// All the Favor may be spent, which is not the same as an unknown total.
func TestProgressTellsZeroPointsFromUnknown(t *testing.T) {
	c := session.Character{CharacterFame: handlers.CharacterFame{Points: map[handlers.PointKind]handlers.PointsHistory{
		handlers.PointsFavor: {Total: new(int64), Days: map[string]handlers.PointsDay{"2026-12-26": {}, "2026-12-27": {Total: new(int64)}}},
	}}}
	favor := toProgressDTO([]session.Character{c}, nil).Characters[0].Points[handlers.PointsFavor]
	if favor.Total == nil || *favor.Total != 0 {
		t.Errorf("total = %v, want 0", favor.Total)
	}
	if days := favor.Days; days[0].Total != nil || days[1].Total == nil || *days[1].Total != 0 {
		t.Errorf("days = %+v, want an unknown total and then 0", days)
	}
}

func TestProgressShowsOnlyTheCurrentFaction(t *testing.T) {
	points := make(map[handlers.PointKind]handlers.PointsHistory)
	cities := map[handlers.Faction]string{
		"martlock": "Martlock", "bridgewatch": "Bridgewatch", "lymhurst": "Lymhurst",
		"fort_sterling": "Fort Sterling", "thetford": "Thetford", "caerleon": "Caerleon",
	}
	for faction, city := range cities {
		points[faction.Points()] = handlers.PointsHistory{Total: new(int64(len(city)) * 10000)}
		points[faction.Standing()] = handlers.PointsHistory{Total: new(int64(len(city)) * 20000)}
	}
	show := func(faction handlers.Faction) CharacterDTO {
		c := session.Character{CharacterFame: handlers.CharacterFame{Faction: faction, Points: points}}
		return toProgressDTO([]session.Character{c}, nil).Characters[0]
	}
	for faction, city := range cities {
		got := show(faction)
		size := float64(len(city))
		if got.Faction != city || len(got.Points) != 2 ||
			*got.Points["faction_points"].Total != size || *got.Points["faction_standing"].Total != 2*size {
			t.Errorf("%s = %q with %+v", faction, got.Faction, got.Points)
		}
	}
	if got := show(""); got.Faction != "" || len(got.Points) != 0 {
		t.Errorf("without a faction = %q with %+v, want none", got.Faction, got.Points)
	}
}

func TestGetProgressWithoutRanks(t *testing.T) {
	sess := newFakeSession(new([]string))
	sess.characters = []session.Character{{Name: "Hero", CharacterFame: handlers.CharacterFame{
		Faction: handlers.FactionThetford,
		Points:  map[handlers.PointKind]handlers.PointsHistory{handlers.FactionThetford.Standing(): {Total: new(int64(5))}},
	}}}
	svc, _, _ := newTestService(t, sess)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if progress, err := svc.GetProgress(); err != nil || progress.Characters[0].Rank != nil {
		t.Errorf("rank = %+v, %v; want none", progress.Characters[0].Rank, err)
	}
}

func TestGetProgressWithoutGoals(t *testing.T) {
	svc, _, _ := newTestService(t, newFakeSession(new([]string)))
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if progress, err := svc.GetProgress(); err != nil || progress.FactionDaily == nil || len(progress.FactionDaily) != 0 {
		t.Errorf("daily rewards = %#v, %v; want an empty list", progress.FactionDaily, err)
	}
	if progress, err := svc.GetProgress(); err != nil || progress.Challenge != nil {
		t.Errorf("goals = %+v, %v; want none", progress.Challenge, err)
	}
}
