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

// The messages are those of a recording of an objective in the Mists.
func TestObjectiveInTheMists(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	fame := func(total, gained int64) {
		sendEvent(h, events.EventUpdateFame, photon.MapParams{0: int32(2318), 1: total, 2: gained})
	}
	standing := func(params photon.MapParams) { sendEvent(h, events.EventUpdateStanding, params) }
	run := func(step string, fame, brecilien int64) {
		t.Helper()
		if r := h.GetActiveDungeon(); r.Fame != fame || r.Points[StandingBrecilien] != brecilien {
			t.Errorf("%s: %d fame, %d of Brecilien", step, r.Fame, r.Points[StandingBrecilien])
		}
	}
	objective := func(total int64) {
		standing(photon.MapParams{0: byte(0), 1: int32(4676800), 3: int64(13245486923), 5: byte(47)})
		fame(total, 45598800)
	}
	fame(14285781426520, 5214000)
	now = now.Add(4 * time.Second)
	objective(14285781426520) // without a run
	enterFrom(h, "@MISTS@a", "4000")
	fame(14285806627520, 25201000)
	before := h.TotalSnapshot().Fame
	run("a mob", 2520, 0)
	now = now.Add(4 * time.Second)
	objective(14285806627520)
	run("an objective", 2520+4559, 4676800)
	if got := h.TotalSnapshot().Fame; got != before {
		t.Errorf("the character gained %d fame, which the game does not count", got-before)
	}
	now = now.Add(fameSignalWindow)
	fame(14285806627520, 45598800) // a fish
	standing(photon.MapParams{0: byte(4), 1: int32(9)})
	standing(photon.MapParams{0: int32(-1), 1: int32(9)})
	standing(photon.MapParams{0: byte(0), 1: int32(0)})
	fame(14285806627520, 45598800)
	standing(photon.MapParams{0: byte(3), 1: int32(5)})
	fame(9285806627520, 45598800) // of someone else
	run("other events", 2520+4559, 4676800)
	if got := h.GetActiveDungeon().Points; len(got) != 2 || got[StandingDragons] != 5 {
		t.Errorf("points = %v", got)
	}
	h.fameHistory.mu.Lock()
	last := h.fameHistory.characters["Hero"].Points[StandingBrecilien].Total
	h.fameHistory.mu.Unlock()
	if last == nil || *last != 13245486923 {
		t.Errorf("total after the gains = %v", last)
	}

	// The next map has the total of the last gain, which must not count twice.
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Hero", 8: "4000", 65: "@MISTS@a",
		107: map[any]any{byte(0): int64(13245486923)}})
	if r := h.GetDungeonRuns(); r[0].Fame != 2520+4559 {
		t.Errorf("fame of the finished run = %d", r[0].Fame)
	}

	h.fameHistory.mu.Lock()
	defer h.fameHistory.mu.Unlock()
	points := h.fameHistory.characters[h.GetLocalPlayer()].Points
	p, day := points[StandingBrecilien], now.Format("2006-01-02")
	if p.Total == nil || *p.Total != 13245486923 || p.Days[day].Gained != 2*4676800 || p.Days[day].Total == nil || points[StandingDragons].Days[day].Gained != 5 {
		t.Errorf("history = %+v", points)
	}
}

func TestStandingBeforeAnotherCharacter(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	sendEvent(h, events.EventUpdateStanding, photon.MapParams{0: byte(0), 1: int32(4676800)})
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: gatherer, 2: "Other", 8: "@MISTS@a"})
	total := int64(14285806627520)
	sendEvent(h, events.EventUpdateFame, photon.MapParams{0: gatherer, 1: total})
	sendEvent(h, events.EventUpdateFame, photon.MapParams{0: gatherer, 1: total, 2: int64(45598800)})
	if got := h.GetActiveDungeon().Fame; got != 0 {
		t.Errorf("the standing of another character counted %d fame", got)
	}
}
