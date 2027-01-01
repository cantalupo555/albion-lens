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
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// The page's tests read the same file.
func TestGatheringMatchesFixture(t *testing.T) {
	// The fixture has UTC times, and the days are local.
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()

	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC) }
	characters := []session.CharacterGathering{
		{Name: "Hero", Server: serverdetect.ServerLocationEurope, Current: true, Records: []handlers.Gathering{
			// Out of order, as after the clock was set back.
			{Item: "T5_ROCK", Map: "4000", First: at(28, 0, 0), Last: at(28, 0, 6), Harvests: 3, Amount: 9, Bonus: 3, Premium: 1, Value: 9 * 984244},
			{Item: "T4_ORE", Map: "4000", First: time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC), Last: time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC), Harvests: 1, Amount: 7},
			{Item: "T6_WOOD", Map: "", First: at(22, 0, 0), Last: at(22, 0, 0), Harvests: 1, Amount: 1, Value: 7872000},
			{Item: "T6_WOOD", Map: "4000", First: at(21, 23, 59), Last: at(21, 23, 59), Harvests: 1, Amount: 1, Value: 7872000},
			{Item: "T5_ROCK", Map: "4000", First: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), Last: time.Date(2026, 11, 29, 0, 1, 0, 0, time.UTC), Harvests: 1, Amount: 1, Value: 984244},
			{Item: "T5_ROCK", Map: "4000", First: time.Date(2026, 11, 28, 23, 0, 0, 0, time.UTC), Last: time.Date(2026, 11, 28, 23, 1, 0, 0, time.UTC), Harvests: 1, Amount: 1, Value: 984244},
			// These overlap the first one or each other.
			{Item: "T6_WOOD", Map: "4000", First: at(28, 0, 2), Last: at(28, 0, 4), Harvests: 2, Amount: 2, Value: 2 * 7872000},
			{Item: "#5", Map: "9999-X", First: at(28, 0, 15), Last: at(28, 0, 20), Harvests: 4, Amount: 5},
			{Item: "T6_WOOD", Map: "9999-X", First: at(28, 0, 30), Last: at(28, 0, 31), Harvests: 1, Amount: 1, Value: 7872000},
		}},
		{Name: "Alt", Server: serverdetect.ServerLocationAsia, Records: []handlers.Gathering{
			{Item: "T4_ORE", Map: "4000", First: at(1, 9, 0), Last: at(1, 9, 0), Harvests: 1, Amount: 1, Value: 500000},
		}},
	}
	names := func(unique string) string { return "name of " + unique }
	got, err := json.MarshalIndent(toGatheringDTO(characters, errors.New("Americas: cannot read"), now, at(28, 0, 15), true, names), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/gathering.json")
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	// Git checks the file out with CRLF on Windows.
	if strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) != string(got) {
		t.Errorf("gathering = %s\nwant %s", got, want)
	}
	if characters[0].Records[1].Item != "T4_ORE" {
		t.Error("the records were sorted in place")
	}
}

// A dungeon has another index at each visit, which tells nothing to the player.
func TestGatheringByKindOfMap(t *testing.T) {
	var records []handlers.Gathering
	for i, index := range []string{"@RANDOMDUNGEON@1a", "@MISTS@2b", "@RANDOMDUNGEON@3c", "@MISTSDUNGEON@4d", "@ISLAND@5e", "@HIDEOUT@4000@6f", "9999-X", "DNG-KPR-01-MAIN-01", ""} {
		records = append(records, handlers.Gathering{Item: "T5_ROCK", Map: index, Amount: 1, Value: int64(100-i) * 10000})
	}
	same := func(name string) string { return name }
	var got []string
	for _, group := range toPeriodDTO(records, same).Maps {
		got = append(got, fmt.Sprintf("%s:%s:%d", group.ID, group.Name, group.Amount))
	}
	var want []string
	for _, kind := range []handlers.MapType{
		handlers.MapTypeRandomDungeon, handlers.MapTypeMists, handlers.MapTypeMistsDungeon, handlers.MapTypeIsland, handlers.MapTypeHideout,
	} {
		amount := 1
		if kind == handlers.MapTypeRandomDungeon {
			amount = 2
		}
		want = append(want, fmt.Sprintf("%s:%s:%d", kind, kind, amount))
	}
	want = append(want, "9999-X:9999-X:1", "DNG-KPR-01-MAIN-01:DNG-KPR-01-MAIN-01:1", "::1")
	if !slices.Equal(got, want) {
		t.Errorf("maps = %q, want %q", got, want)
	}
}

func TestGetGathering(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetGathering(); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if got, err := json.Marshal(must(svc.GetGathering())); err != nil || string(got) != `{"characters":[],"error":""}` {
		t.Errorf("without a history = %s, %v", got, err)
	}

	now := time.Now()
	sess.gathering = []session.CharacterGathering{{Name: "Hero", Records: []handlers.Gathering{{Item: "T5_ROCK", First: now, Last: now, Harvests: 1, Amount: 2}}}}
	sess.gatheringErr = errors.New("cannot read")
	got := must(svc.GetGathering())
	if got.Error != "cannot read" || len(got.Characters) != 1 {
		t.Fatalf("gathering = %+v", got)
	}
	p := got.Characters[0].Periods
	if p.Session.Amount != 0 || p.Today.Amount != 2 || p.Today.Resources[0].Name != "item T5_ROCK" {
		t.Errorf("without a play session = %+v", p)
	}
	sess.lastPlay = now.Add(-time.Hour)
	if got := must(svc.GetGathering()).Characters[0].Periods.Session.Amount; got != 2 {
		t.Errorf("amount of the session = %d, want 2", got)
	}
	sess.lastPlay = now.Add(time.Nanosecond)
	if got := must(svc.GetGathering()).Characters[0].Periods.Session.Amount; got != 0 {
		t.Errorf("amount before the session = %d, want 0", got)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
