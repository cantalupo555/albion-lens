package handlers

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func sendFactionPoints(h *AlbionHandler, currency, gained, total any) {
	sendEvent(h, events.EventUpdateCurrency, photon.MapParams{0: byte(8), 2: currency, 3: gained, 5: byte(16), 6: int32(32841), 9: total})
}

func sendStanding(h *AlbionHandler, faction, gained, total any) {
	sendEvent(h, events.EventUpdateFactionStanding, photon.MapParams{0: faction, 1: gained, 3: total})
}

func joinWithFaction(h *AlbionHandler, faction, standings, balances any) {
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero", 104: balances, 105: standings, 106: faction})
}

// The values are those of a real fight for Fort Sterling. The chat said 16
// points and 4 standing: the game cuts the fraction.
func TestFactionByDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	join := func() {
		joinWithFaction(h, byte(4), []int64{0, 0, 0, 14007200099, 0, 0}, map[any]any{
			byte(1): int32(175010000), byte(3): int64(1628352399), byte(7): int32(456599445),
		})
	}
	join()
	if got := h.FameHistory(); len(got) != 0 {
		t.Errorf("history = %+v before the first fame, want none", got)
	}
	sendFame(h, 1000, 100)
	join()
	later := now.AddDate(0, 0, 1)
	now = later
	sendFactionPoints(h, byte(3), int32(164202), int64(1628516601))
	sendStanding(h, byte(4), int32(47289), int64(14007247388))
	sendFactionPoints(h, byte(7), int32(33793), int64(5)) // Favor has its own event
	want := map[PointKind]PointsHistory{
		"faction_points_fort_sterling": {Since: fameDay1, Total: new(int64(1628516601)), Days: map[string]PointsDay{
			"2026-12-27": {Total: new(int64(1628352399))},
			"2026-12-28": {Total: new(int64(1628516601)), Gained: 164202},
		}, Daily: &DailyPoints{Day: later.UTC().Format(time.DateOnly), Points: 164202}},
		"faction_standing_fort_sterling": {Since: fameDay1, Total: new(int64(14007247388)), Days: map[string]PointsDay{
			"2026-12-27": {Total: new(int64(14007200099))},
			"2026-12-28": {Total: new(int64(14007247388)), Gained: 47289},
		}},
		"faction_points_lymhurst": {Since: fameDay1, Total: new(int64(175010000)), Days: map[string]PointsDay{
			"2026-12-27": {Total: new(int64(175010000))},
		}},
		PointsFavor: {Since: fameDay1, Total: new(int64(456599445)), Days: map[string]PointsDay{
			"2026-12-27": {Total: new(int64(456599445))},
		}},
	}
	checkPoints(t, h, want)

	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	after := fameHandler("Hero", now)
	if err := after.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	checkPoints(t, after, want)
	if got := after.FameHistory()["Hero"].Faction; got != FactionFortSterling {
		t.Errorf("faction read from the file = %q", got)
	}
}

// The game numbers the factions and their currencies in different orders, as
// in its factionwarfare and currencies files.
func TestFactionNumbers(t *testing.T) {
	for _, c := range []struct {
		faction, currency byte
		want              Faction
	}{
		{1, 2, "martlock"}, {2, 4, "bridgewatch"}, {3, 1, "lymhurst"},
		{4, 3, "fort_sterling"}, {5, 5, "thetford"}, {6, 6, "caerleon"},
	} {
		h := fameHandler("Hero", fameDay1)
		sendFame(h, 1000, 100)
		standings := []int64{1, 2, 3, 4, 5, 6}
		joinWithFaction(h, c.faction, standings, nil)
		hero := h.FameHistory()["Hero"]
		if hero.Faction != c.want || len(hero.Points) != 1 {
			t.Errorf("faction %d = %q with %+v, want %q", c.faction, hero.Faction, hero.Points, c.want)
		}
		if got := hero.Points[c.want.Standing()].Total; got == nil || *got != int64(c.faction) {
			t.Errorf("standing of faction %d = %v", c.faction, got)
		}
		sendFactionPoints(h, c.currency, int32(10), int64(20))
		sendStanding(h, c.faction, int32(30), int64(40))
		points := h.FameHistory()["Hero"].Points
		if got := points[c.want.Points()].Days["2026-12-27"].Gained; got != 10 {
			t.Errorf("points of currency %d = %d, want 10", c.currency, got)
		}
		if got := points[c.want.Standing()].Days["2026-12-27"].Gained; got != 30 {
			t.Errorf("standing gained in faction %d = %d, want 30", c.faction, got)
		}
	}
}

// Changing the faction moves a part of the standing. It is not a gain of the
// new faction, nor a loss of the day in the old one.
func TestFactionChange(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	joinWithFaction(h, byte(4), []int64{0, 0, 0, 900, 0, 0}, nil)
	joinWithFaction(h, byte(1), []int64{300, 0, 0, 0, 0, 0}, nil)
	checkPoints(t, h, map[PointKind]PointsHistory{
		FactionFortSterling.Standing(): {Since: fameDay1, Total: new(int64(900)), Days: map[string]PointsDay{"2026-12-27": {Total: new(int64(900))}}},
		FactionMartlock.Standing():     {Since: fameDay1, Total: new(int64(300)), Days: map[string]PointsDay{"2026-12-27": {Total: new(int64(300))}}},
	})
	if got := h.FameHistory()["Hero"].Faction; got != FactionMartlock {
		t.Errorf("faction = %q, want martlock", got)
	}
	joinWithFaction(h, nil, []byte{0, 0, 0, 0, 0, 0}, nil)
	if got := h.FameHistory()["Hero"].Faction; got != "" {
		t.Errorf("faction after leaving = %q, want none", got)
	}
}

func TestFactionWithoutValues(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	h.handleUpdateCurrency(nil)
	h.handleUpdateFactionStanding(nil)
	for _, unknown := range []any{nil, "text", byte(0), byte(8), int32(-1)} {
		sendFactionPoints(h, unknown, int32(10), int64(20))
		sendStanding(h, unknown, int32(10), int64(20))
		joinWithFaction(h, unknown, []int64{1, 2, 3, 4, 5, 6}, nil)
	}
	sendStanding(h, byte(7), int32(10), int64(20))
	for _, standings := range []any{nil, "text", []int64{}, []int64{1, 2, 3}, []any{int32(1), int32(2), int32(3), nil}} {
		joinWithFaction(h, byte(4), standings, nil)
	}
	checkPoints(t, h, nil)
	if got := h.FameHistory()["Hero"].Faction; got != FactionFortSterling {
		t.Errorf("faction without its standing = %q", got)
	}

	// The last place of the list, a mixed list, and gains without a total.
	joinWithFaction(h, byte(4), []any{nil, nil, nil, int32(7)}, nil)
	sendFactionPoints(h, byte(3), int32(10), nil)
	sendStanding(h, byte(4), int32(5), nil)
	checkPoints(t, h, map[PointKind]PointsHistory{
		FactionFortSterling.Points():   {Since: fameDay1, Days: map[string]PointsDay{"2026-12-27": {Gained: 10}}, Daily: &DailyPoints{Day: fameDay1.UTC().Format(time.DateOnly), Points: 10}},
		FactionFortSterling.Standing(): {Since: fameDay1, Total: new(int64(7)), Days: map[string]PointsDay{"2026-12-27": {Total: new(int64(7)), Gained: 5}}},
	})
}

func TestFactionRank(t *testing.T) {
	h := NewAlbionHandler()
	if got, ok := h.FactionRank(FactionFortSterling, 0); ok {
		t.Errorf("rank without the game = %+v", got)
	}
	titles := func(rank string) map[string]string {
		return map[string]string{
			"Highland": rank + " of Martlock", "Steppe": rank + " of Bridgewatch", "Forest": rank + " of Lymhurst",
			"Mountain": rank + " of Fort Sterling", "Swamp": rank + " of Thetford", "Caerleon": rank + " of Caerleon",
		}
	}
	// In no order, since nothing says that the file has one.
	ranks := []gamedata.Rank{{Standing: 2000000, Titles: titles("Third")}, {Standing: 0, Titles: titles("First")}, {Standing: 1400000, Titles: titles("Second")}}
	h.ranks.Store(&ranks)
	for faction, city := range map[Faction]string{
		"martlock": "Martlock", "bridgewatch": "Bridgewatch", "lymhurst": "Lymhurst",
		"fort_sterling": "Fort Sterling", "thetford": "Thetford", "caerleon": "Caerleon",
	} {
		for _, c := range []struct {
			standing    int64
			title, next string
			nextAt      int64
		}{
			{0, "First", "Second", 1400000},
			{13999999999, "First", "Second", 1400000}, // 1,399,999.9999
			{14000000000, "Second", "Third", 2000000},
			{14007247388, "Second", "Third", 2000000},
			{20000000000, "Third", "", 0},
			{75000000000, "Third", "", 0},
		} {
			want := FactionRank{Title: c.title + " of " + city, NextAt: c.nextAt}
			if c.next != "" {
				want.Next = c.next + " of " + city
			}
			if got, ok := h.FactionRank(faction, c.standing); !ok || got != want {
				t.Errorf("%s with %d = %+v, %v; want %+v", city, c.standing, got, ok, want)
			}
		}
	}
	missing := []gamedata.Rank{
		{Standing: 0, Titles: titles("First")}, {Standing: 1400000, Titles: map[string]string{"Mountain": "Second"}},
		{Standing: 2000000, Titles: titles("Third")},
	}
	h.ranks.Store(&missing)
	if got, ok := h.FactionRank(FactionCaerleon, 0); !ok || got != (FactionRank{Title: "First of Caerleon", NextAt: 1400000}) {
		t.Errorf("rank before one without a title = %+v, %v", got, ok)
	}
	if got, ok := h.FactionRank(FactionCaerleon, 14007247388); ok {
		t.Errorf("rank without a title = %+v", got)
	}
	if got, ok := h.FactionRank("", 14007247388); ok {
		t.Errorf("rank without a faction = %+v", got)
	}
	h.LoadGameData(&gamedata.Data{Ranks: []gamedata.Rank{{Standing: 5, Titles: titles("Only")}}})
	if got, ok := h.FactionRank(FactionThetford, 40000); ok {
		t.Errorf("rank below the first one = %+v", got)
	}
	if got, ok := h.FactionRank(FactionThetford, 50000); !ok || got.Title != "Only of Thetford" {
		t.Errorf("rank after an update of the game = %+v, %v", got, ok)
	}
}

// The window showed 16 / 1,250 for the day and 16 / 25,000 for the week.
func TestFactionPointsOfTheDay(t *testing.T) {
	now := time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC)
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	check := func(when string, want *DailyPoints) {
		t.Helper()
		got := h.FameHistory()["Hero"].Points[FactionFortSterling.Points()].Daily
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s: %+v, want %+v", when, got, want)
		}
	}
	window := func(points any) {
		h.OnResponse(180, 0, "", photon.MapParams{0: make([]byte, 8), 1: points, 253: int16(436)})
	}
	sendFame(h, 1000, 100)
	window([]int32{5, 5})
	checkPoints(t, h, nil) // without a faction
	joinWithFaction(h, byte(4), []int64{0, 0, 0, 7, 0, 0}, map[any]any{byte(3): int64(100)})
	check("after the map", nil)
	sendFactionPoints(h, byte(3), nil, int64(90)) // some were spent
	check("without a gain", nil)
	sendFactionPoints(h, byte(3), int32(164202), int64(164292))
	check("a gain", &DailyPoints{Day: "2026-12-28", Points: 164202})
	window([]int32{300000, 900000})
	check("the window", &DailyPoints{Day: "2026-12-28", Points: 300000, Checked: true})
	window([]int32{900000, 310000})
	check("the other order", &DailyPoints{Day: "2026-12-28", Points: 310000, Checked: true})
	sendFactionPoints(h, byte(3), int32(10), int64(164302))
	check("a gain after the window", &DailyPoints{Day: "2026-12-28", Points: 310010, Checked: true})
	for _, points := range []any{nil, "text", []int32{}, []int32{1}, []int32{1, 2, 3}} {
		window(points)
	}
	h.handleFactionCampaign(0, nil)
	h.handleFactionCampaign(1, photon.MapParams{1: []int32{1, 1}})
	check("answers without points", &DailyPoints{Day: "2026-12-28", Points: 310010, Checked: true})

	now = now.Add(time.Hour) // midnight of the game
	sendFactionPoints(h, byte(3), int32(20), int64(164322))
	check("the next day", &DailyPoints{Day: "2026-12-29", Points: 20})
	window([]byte{0, 0})
	check("nothing yet", &DailyPoints{Day: "2026-12-29", Checked: true})

	// The time of the game, not of the computer.
	now = time.Date(2026, 12, 30, 0, 30, 0, 0, time.FixedZone("", 3600))
	window([]int32{40, 40})
	check("before midnight of the game", &DailyPoints{Day: "2026-12-29", Points: 40, Checked: true})
	sendFactionPoints(h, byte(3), int32(2), int64(164324))
	check("a gain then", &DailyPoints{Day: "2026-12-29", Points: 42, Checked: true})

	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	h = fameHandler("Hero", now)
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	check("from the file", &DailyPoints{Day: "2026-12-29", Points: 42, Checked: true})
}
