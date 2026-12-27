package handlers

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// sendReSpec feeds a gain with raw FixPoint values, as the game sends them.
func sendReSpec(h *AlbionHandler, total any, gained, silver int64) {
	p := photon.MapParams{0: total, 2: gained, events.ParamEventCode: int16(events.EventUpdateReSpecPoints)}
	if silver > 0 {
		p[3] = silver // left out when nothing was paid
	}
	h.OnEvent(byte(events.EventUpdateReSpecPoints), p)
}

func reSpecOf(t *testing.T, h *AlbionHandler, name string) ReSpecHistory {
	t.Helper()
	r := h.FameHistory()[name].ReSpec
	if r == nil {
		t.Fatalf("%s has no ReSpec", name)
	}
	return *r
}

func TestReSpecByDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	join := func(total int64) {
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero", 43: []int64{0, total, 0, 0, 0}})
	}
	join(12365526127)
	if h.FameHistory()["Hero"].ReSpec != nil {
		t.Error("a character without fame history got one from its ReSpec")
	}
	sendFame(h, 1000, 100)
	// The gain of 997 of a real fight, without the option that costs silver.
	sendReSpec(h, []int64{0, 12375496127, 0, 0, 0}, 9970000, 0)
	want := ReSpecHistory{Since: now, Total: 1237549, Days: map[string]ReSpecDay{
		"2026-12-27": {Total: 1237549, Gained: 997},
	}}
	if got := reSpecOf(t, h, "Hero"); !reflect.DeepEqual(got, want) {
		t.Errorf("ReSpec = %+v, want %+v", got, want)
	}
	if got := h.GetTotalRespec(); got != 997 {
		t.Errorf("session ReSpec = %d, want 997", got)
	}

	now = now.AddDate(0, 0, 1)
	join(200_0000) // most of it was spent
	if got := reSpecOf(t, h, "Hero"); got.Total != 200 || got.Days["2026-12-28"] != (ReSpecDay{Total: 200}) {
		t.Errorf("after the login ReSpec = %+v, want 200 and no gain", got)
	}
	sendReSpec(h, []int32{0, 250_0000, 0, 0, 0}, 50_0000, 30_0000)
	sendReSpec(h, []int32{0, 260_0000, 0, 0, 0}, 10_0000, 5_0000)
	want.Total = 260
	want.Days["2026-12-28"] = ReSpecDay{Total: 260, Gained: 60, Silver: 35}
	if got := reSpecOf(t, h, "Hero"); !reflect.DeepEqual(got, want) {
		t.Errorf("ReSpec = %+v, want %+v", got, want)
	}
}

// Gains of 0.6 add up to 6, on Overview and in the history alike.
func TestReSpecKeepsFractions(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	for i := int64(1); i <= 10; i++ {
		sendReSpec(h, []int64{0, 5000_0000 + i*6000}, 6000, 0)
	}
	if day := reSpecOf(t, h, "Hero").Days["2026-12-27"]; day.Gained != 6 || h.GetTotalRespec() != 6 {
		t.Errorf("history gained %d and session %d, want 6", day.Gained, h.GetTotalRespec())
	}
}

func TestReSpecWithoutATotal(t *testing.T) {
	for name, list := range map[string]any{"none": nil, "short": []int64{5}, "short 32": []int32{5}, "other": "text"} {
		h := fameHandler("Hero", fameDay1)
		sendFame(h, 1000, 100)
		h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero", 43: list})
		sendReSpec(h, list, 20_0000, 0)
		if h.FameHistory()["Hero"].ReSpec != nil || h.GetTotalRespec() != 20 {
			t.Errorf("%s: ReSpec %+v, session %d; want none and 20", name, h.FameHistory()["Hero"].ReSpec, h.GetTotalRespec())
		}
	}
}

func TestReSpecIsSavedAndCopied(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 1000, 100)
	sendReSpec(h, []int64{0, 100_0000}, 10_0000, 5_0000)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	copied := reSpecOf(t, h, "Hero")
	copied.Days["2026-12-27"] = ReSpecDay{}
	after := fameHandler("Hero", fameDay1)
	if err := after.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	sendReSpec(after, []int64{0, 110_0000}, 10_0000, 5_0000)
	for want, h := range map[ReSpecDay]*AlbionHandler{
		{Total: 100, Gained: 10, Silver: 5}:  h,
		{Total: 110, Gained: 20, Silver: 10}: after,
	} {
		if got := reSpecOf(t, h, "Hero").Days["2026-12-27"]; got != want {
			t.Errorf("day = %+v, want %+v", got, want)
		}
	}
}

// A file with ReSpec but no days must not break the next gain.
func TestReSpecFileWithoutDays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fame-history.json")
	data := `{"characters":{"Hero":{"start_total":1000,"total":1000,"respec":{"total":90}}}}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	h := fameHandler("Hero", fameDay1)
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	sendFame(h, 1100, 100)
	sendReSpec(h, []int64{0, 100_0000}, 10_0000, 0)
	if got := reSpecOf(t, h, "Hero").Days["2026-12-27"]; got != (ReSpecDay{Total: 100, Gained: 10}) {
		t.Errorf("day = %+v, want a total of 100 and a gain of 10", got)
	}
}
