package handlers

import (
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The values are those of a real character, compared with the game's own page.
func TestStandingsByDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	join := func(standings any) {
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero", 107: standings})
	}
	sendFame(h, 1000, 100)
	join(map[any]any{byte(0): int64(13236133323), byte(1): int32(242428675), byte(2): int32(43126666), byte(3): byte(0)})
	now = now.AddDate(0, 0, 1)
	join(map[any]any{byte(0): int64(13236133323), byte(1): int32(242528675), byte(2): nil, byte(3): byte(5), byte(4): int32(9)})
	join(map[any]any{byte(1): int32(242538675), byte(3): byte(4)}) // a total that fell is no gain
	for _, bad := range []any{nil, byte(1), []int64{1, 2, 3, 4}, map[any]any{int32(-1): int32(9)}} {
		join(bad)
	}

	day := func(total, gained int64) PointsDay { return PointsDay{Total: &total, Gained: gained} }
	checkPoints(t, h, map[PointKind]PointsHistory{
		StandingBrecilien: {Since: fameDay1, Total: new(int64(13236133323)), Days: map[string]PointsDay{
			"2026-12-27": day(13236133323, 0), "2026-12-28": day(13236133323, 0),
		}},
		StandingSmugglers: {Since: fameDay1, Total: new(int64(242538675)), Days: map[string]PointsDay{
			"2026-12-27": day(242428675, 0), "2026-12-28": day(242538675, 110000),
		}},
		StandingAntiquarian: {Since: fameDay1, Total: new(int64(43126666)), Days: map[string]PointsDay{
			"2026-12-27": day(43126666, 0),
		}},
		StandingDragons: {Since: fameDay1, Total: new(int64(4)), Days: map[string]PointsDay{
			"2026-12-27": day(0, 0), "2026-12-28": day(4, 5),
		}},
	})
}

func TestStandingRank(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	if got, ok := h.StandingRank(StandingBrecilien, 0); ok {
		t.Errorf("rank without the game = %+v", got)
	}
	standings := make(map[string][]gamedata.Rank)
	for _, name := range []string{"mistcity", "smugglers", "hell", "dragons"} {
		standings[name] = []gamedata.Rank{
			{Standing: 0, Titles: map[string]string{name: "First of " + name}},
			{Standing: 50000, Titles: map[string]string{name: "Second of " + name}},
		}
	}
	h.LoadGameData(&gamedata.Data{Standings: standings})
	for kind, name := range map[PointKind]string{
		"standing_brecilien": "mistcity", "standing_smugglers": "smugglers",
		"standing_antiquarian": "hell", "standing_dragons": "dragons",
	} {
		want := Rank{Title: "First of " + name, Next: "Second of " + name, NextAt: 50000}
		if got, ok := h.StandingRank(kind, 242428675); !ok || got != want {
			t.Errorf("%s = %+v, %v; want %+v", kind, got, ok, want)
		}
		want = Rank{Title: "Second of " + name}
		if got, ok := h.StandingRank(kind, 500000000); !ok || got != want {
			t.Errorf("%s from 50,000 = %+v, %v; want %+v", kind, got, ok, want)
		}
	}
	if got, ok := h.StandingRank(PointsMight, 0); ok {
		t.Errorf("rank of Might = %+v", got)
	}
}
