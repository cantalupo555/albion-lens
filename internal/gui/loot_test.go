package gui

import (
	"encoding/json"
	"errors"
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
func TestLootMatchesFixture(t *testing.T) {
	// The fixture has UTC times, and the days are local.
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()

	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
	}
	const chest, mob, dungeon = "SOLO_CHEST", "@MOB_KEEPER", "@RANDOMDUNGEON@5a3fa"
	characters := []session.CharacterLoot{
		{Name: "Hero", Server: serverdetect.ServerLocationEurope, Current: true, Records: []handlers.Loot{
			// Out of order, as after the clock was set back.
			{Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(12, 28, 0, 0), Last: at(12, 28, 0, 8), Amount: 10, Value: 10 * 105813},
			{Item: "T4_BAG", Quality: 3, From: "Rival", Map: "", First: at(10, 1, 9, 0), Last: at(10, 1, 9, 0), Amount: 1, Value: 200000000, BlackMarket: 120000000},
			{Item: "T5_SPEAR", Quality: 1, From: chest, Map: dungeon, First: at(12, 28, 0, 6), Last: at(12, 28, 0, 6), Amount: 1, Value: 119493369, BlackMarket: 150007000},
			{Item: "T1_TOME", From: chest, Map: dungeon, First: at(12, 28, 0, 6), Last: at(12, 28, 0, 6), Amount: 12},
			{Item: "T4_SOUL", From: mob, Map: "9999-X", First: at(12, 28, 9, 0), Last: at(12, 28, 9, 2), Amount: 2, Value: 2 * 792593},
			{Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(12, 22, 0, 0), Last: at(12, 22, 0, 0), Amount: 1, Value: 105813},
			{Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(12, 21, 23, 59), Last: at(12, 21, 23, 59), Amount: 1, Value: 105813},
			{Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(11, 29, 0, 0), Last: at(11, 29, 0, 0), Amount: 1, Value: 105813},
			{Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(11, 28, 23, 0), Last: at(11, 28, 23, 0), Amount: 1, Value: 105813},
		}, Others: []handlers.Loot{
			{By: "Rival", ByGuild: "Wolves", ByAlliance: "ABC", Item: "T5_SPEAR", From: "Hero", Map: "9999-X", First: at(12, 27, 20, 0), Last: at(12, 27, 20, 0), Amount: 1},
			{By: "Rival", ByGuild: "Wolves", ByAlliance: "ABC", Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(12, 28, 9, 1), Last: at(12, 28, 9, 1), Amount: 6},
			{By: "Ally", Item: "T4_RUNE", From: mob, Map: "9999-X", First: at(12, 28, 9, 0), Last: at(12, 28, 9, 4), Amount: 5},
			{Party: true, Item: "T4_RUNE", From: "AVALON_CHEST", Map: dungeon, First: at(12, 20, 9, 0), Last: at(12, 20, 9, 0), Amount: 30, Value: 30 * 105813},
			{By: "Ally", Item: "T4_SOUL", From: "Rival", Map: "9999-X", First: at(12, 28, 9, 2), Last: at(12, 28, 9, 2), Amount: 1},
		}},
		{Name: "Alt", Server: serverdetect.ServerLocationAsia, Records: []handlers.Loot{
			{Item: "T1_TOME", From: chest, Map: dungeon, First: at(12, 1, 9, 0), Last: at(12, 1, 9, 0), Amount: 3},
		}},
	}
	names := func(unique string) string { return "name of " + unique }
	got, err := json.MarshalIndent(toLootDTO(characters, errors.New("Americas: cannot read"), now, at(12, 28, 9, 0), true, names, names), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/loot.json")
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	// Git checks the file out with CRLF on Windows.
	if strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) != string(got) {
		t.Errorf("loot = %s\nwant %s", got, want)
	}
	if characters[0].Records[1].Item != "T4_BAG" {
		t.Error("the records were sorted in place")
	}
}

func TestGetLoot(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetLoot(); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if got, err := json.Marshal(must(svc.GetLoot())); err != nil || string(got) != `{"characters":[],"error":""}` {
		t.Errorf("without a history = %s, %v", got, err)
	}

	now := time.Now()
	records := make([]handlers.Loot, maxLootRecords+1)
	for i := range records {
		at := now.Add(time.Duration(i) * time.Nanosecond)
		records[i] = handlers.Loot{Item: "T4_RUNE", From: "@MOB", First: at, Last: at, Amount: int64(i + 1)}
	}
	sess.loot = []session.CharacterLoot{{Name: "Hero", Records: records}}
	sess.lootErr = errors.New("cannot read")
	got := must(svc.GetLoot())
	if got.Error != "cannot read" || len(got.Characters) != 1 {
		t.Fatalf("loot = %+v", got)
	}
	c := got.Characters[0]
	if c.Periods.Session.Records != 0 || c.Periods.Today.Records != maxLootRecords+1 {
		t.Errorf("without a play session = %+v", c.Periods)
	}
	if len(c.Records) != maxLootRecords || c.Records[0].Amount != maxLootRecords+1 {
		t.Errorf("got %d records, the first with %+v; want the last %d", len(c.Records), c.Records[0], maxLootRecords)
	}
	if r := c.Records[0]; r.ItemName != "item T4_RUNE" || r.FromName != "source @MOB" {
		t.Errorf("names = %q and %q", r.ItemName, r.FromName)
	}
	sess.lastPlay = now.Add(time.Nanosecond)
	if got := must(svc.GetLoot()).Characters[0].Periods.Session.Records; got != maxLootRecords {
		t.Errorf("records of the session = %d, want %d", got, maxLootRecords)
	}
}

func TestLootTotals(t *testing.T) {
	start := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	record := func(first, last time.Duration, amount, value int64) handlers.Loot {
		return handlers.Loot{Item: "T4_RUNE", First: start.Add(first), Last: start.Add(last), Amount: amount, Value: value}
	}
	got := toLootTotalsDTO([]handlers.Loot{
		record(0, time.Minute, 1, 0),
		record(time.Minute+handlers.LootGap-time.Second, 12*time.Minute, 1, 0), // still the same time
		record(12*time.Minute+handlers.LootGap, 25*time.Minute, 1, 0),          // after a long pause
		record(25*time.Minute, 25*time.Minute, 0, 50000),                       // a damaged file
	}, func(unique string) string { return unique })
	if want := (15 * time.Minute).Milliseconds(); got.ActiveMs != want {
		t.Errorf("active = %d, want %d", got.ActiveMs, want)
	}
	got = toLootTotalsDTO([]handlers.Loot{
		{Amount: 2, Value: 50000, BlackMarket: 65000}, {Amount: 3, Value: 50000, BlackMarket: 65000},
		{Amount: 1, Value: 50000, BlackMarket: 40000}, {Amount: 1, Value: 50000, BlackMarket: 50000},
		{Amount: 1, BlackMarket: 90000}, {Amount: 1, Value: 50000},
	}, func(unique string) string { return unique })
	if got.BlackMarketItems != 5 || got.BlackMarketGain != 3 {
		t.Errorf("%d items gain %d on the Black Market, want 5 and 3", got.BlackMarketItems, got.BlackMarketGain)
	}
}

func TestLootBest(t *testing.T) {
	got := toLootTotalsDTO([]handlers.Loot{{Item: "T4_RUNE", Value: 50000}}, func(unique string) string { return unique })
	if got.Best == nil || *got.Best != (LootBestDTO{Name: "T4_RUNE", Value: 5}) {
		t.Errorf("best = %+v", got.Best)
	}
}

// The periods end now, and not when the last play session began.
func TestLootPeriodsAfterAnOldPlaySession(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.Local)
	var records []handlers.Loot
	for _, daysAgo := range []int{40, 20, 3, 0} {
		at := now.AddDate(0, 0, -daysAgo)
		records = append(records, handlers.Loot{Item: "T4_RUNE", First: at, Last: at, Amount: 1})
	}
	same := func(name string) string { return name }
	characters := []session.CharacterLoot{{Name: "Hero", Records: records}}
	p := toLootDTO(characters, nil, now, now.AddDate(0, 0, -21), true, same, same).Characters[0].Periods
	got := [5]int{p.Session.Records, p.Today.Records, p.Week.Records, p.Month.Records, p.All.Records}
	if want := [5]int{3, 1, 2, 3, 4}; got != want {
		t.Errorf("records = %v, want %v", got, want)
	}
}

func TestLootTakers(t *testing.T) {
	var records []handlers.Loot
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	for _, l := range []handlers.Loot{
		{By: "Zoe", ByGuild: "Wolves", ByAlliance: "ABC", Amount: 1},
		{By: "Ann", ByGuild: "Wolves", ByAlliance: "ABC", Amount: 1},
		{By: "Bob", Amount: 5, Value: 15000},
		{By: "Bob", Amount: 2, Value: 15000},
		{By: "Bob", Amount: 1},
		{By: "Ann", ByGuild: "Bears", Amount: 1},
		{By: "Zoe", Amount: 1}, // not known this time
		{Party: true, Amount: 2},
		{Amount: 9},
		{Party: true, Amount: 1},
	} {
		l.Item, l.First, l.Last = "T4_RUNE", at, at
		records = append(records, l)
	}
	got := toLootTotalsDTO(records, func(unique string) string { return unique }).Takers
	want := []LootTakerDTO{
		{Name: "Bob", Amount: 8, Value: 3, Unvalued: 1, Last: at},
		{Name: "", Amount: 3, Unvalued: 3, Last: at},                    // someone of the party
		{Name: "Ann", Guild: "Bears", Amount: 2, Unvalued: 2, Last: at}, // moved to a guild without an alliance
		{Name: "Zoe", Guild: "Wolves", Alliance: "ABC", Amount: 2, Unvalued: 2, Last: at},
	}
	if !slices.Equal(got, want) {
		t.Errorf("takers = %+v, want %+v", got, want)
	}
}
