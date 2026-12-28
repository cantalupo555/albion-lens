package handlers

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

var fameDay1 = time.Date(2026, 12, 27, 20, 0, 0, 0, time.Local)

func fameHandler(name string, now time.Time) *AlbionHandler {
	h := NewAlbionHandler()
	h.nowFunc = func() time.Time { return now }
	joinAs(h, name)
	return h
}

// joinAs feeds the Join response the server sends when a character enters.
func joinAs(h *AlbionHandler, name string) {
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: name})
}

// sendFame feeds a fame event with whole fame values. A gain of 0 sends the
// format that carries only the total.
func sendFame(h *AlbionHandler, total, gained int64) {
	p := photon.MapParams{
		1:                     total * 10000,
		events.ParamEventCode: int16(events.EventUpdateFame),
	}
	if gained > 0 {
		p[2] = gained * 10000
	}
	h.OnEvent(byte(events.EventUpdateFame), p)
}

// restart saves h and loads the file into a new handler, like a new launch.
func restart(t *testing.T, h *AlbionHandler, name string, now time.Time) *AlbionHandler {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	next := fameHandler(name, now)
	if err := next.LoadFameHistory(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	return next
}

// checkFame compares one character and checks that its days add up.
func checkFame(t *testing.T, h *AlbionHandler, name string, start, total int64, days map[string]FameDay) {
	t.Helper()
	c, ok := h.fameHistory.snapshot()[name]
	if !ok {
		t.Fatalf("no history for %s", name)
	}
	if c.StartTotal != start || c.Total != total {
		t.Errorf("%s: start %d, total %d; want %d and %d", name, c.StartTotal, c.Total, start, total)
	}
	for day, d := range c.Days {
		c.Days[day] = withoutTypes(d) // tested on their own
	}
	if !reflect.DeepEqual(c.Days, days) {
		t.Errorf("%s: days = %+v, want %+v", name, c.Days, days)
	}
	if now := h.nowFunc(); !c.UpdatedAt.Equal(now) {
		t.Errorf("%s: updated at %v, want %v", name, c.UpdatedAt, now)
	}
	sum := c.StartTotal
	for _, d := range c.Days {
		sum += d.Gained + d.Away
	}
	if sum != c.Total {
		t.Errorf("%s: start and days add up to %d, total is %d", name, sum, c.Total)
	}
}

func withoutTypes(d FameDay) FameDay {
	d.Types = nil
	return d
}

func TestFameHistoryStartsBeforeFirstGain(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	if got := h.fameHistory.snapshot(); len(got) != 0 {
		t.Fatalf("history before any fame event = %+v, want none", got)
	}
	sendFame(h, 5_000_000, 1000)
	checkFame(t, h, "Hero", 4_999_000, 5_000_000, map[string]FameDay{
		"2026-12-27": {Total: 5_000_000, Gained: 1000},
	})
	started := fameDay1
	h.nowFunc = func() time.Time { return started.Add(time.Hour) }
	sendFame(h, 5_001_000, 1000)
	checkFame(t, h, "Hero", 4_999_000, 5_001_000, map[string]FameDay{
		"2026-12-27": {Total: 5_001_000, Gained: 2000},
	})
	if got := h.fameHistory.snapshot()["Hero"].StartedAt; !got.Equal(fameDay1) {
		t.Errorf("started at %v, want %v", got, fameDay1)
	}
}

func TestFameHistoryStartsWithoutAUsableGain(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 0) // the gain is unknown
	checkFame(t, h, "Hero", 5_000_000, 5_000_000, map[string]FameDay{
		"2026-12-27": {Total: 5_000_000},
	})
	h = fameHandler("Hero", fameDay1)
	sendFame(h, 5000, 9000) // more than the total
	checkFame(t, h, "Hero", 0, 5000, map[string]FameDay{
		"2026-12-27": {Total: 5000, Gained: 5000},
	})
}

func TestFameHistoryKeepsEachDay(t *testing.T) {
	now := fameDay1
	h := fameHandler("Hero", now)
	h.nowFunc = func() time.Time { return now }
	sendFame(h, 5_000_000, 0)
	// The total grows more than the reported gain: the total is what counts.
	sendFame(h, 5_001_500, 1000)
	sendFame(h, 5_002_000, 0)
	now = now.AddDate(0, 0, 1)
	sendFame(h, 5_003_000, 1000)
	now = now.AddDate(1, 0, 0) // far beyond the 90 days of the other counters
	sendFame(h, 5_004_000, 1000)
	checkFame(t, h, "Hero", 5_000_000, 5_004_000, map[string]FameDay{
		"2026-12-27": {Total: 5_002_000, Gained: 2000},
		"2026-12-28": {Total: 5_003_000, Gained: 1000},
		"2027-12-28": {Total: 5_004_000, Gained: 1000},
	})
}

func TestFameHistoryShowsFameEarnedWhileClosed(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 0)

	h = restart(t, h, "Hero", fameDay1.AddDate(0, 0, 3))
	sendFame(h, 5_081_000, 1000)
	sendFame(h, 5_083_000, 2000)
	checkFame(t, h, "Hero", 5_000_000, 5_083_000, map[string]FameDay{
		"2026-12-27": {Total: 5_000_000},
		"2026-12-30": {Total: 5_083_000, Gained: 3000, Away: 80_000},
	})

	// Nothing was earned while closed this time.
	h = restart(t, h, "Hero", fameDay1.AddDate(0, 0, 4))
	sendFame(h, 5_084_000, 1000)
	if got := h.fameHistory.snapshot()["Hero"].Days["2026-12-31"]; got != (FameDay{Total: 5_084_000, Gained: 1000}) {
		t.Errorf("day after a restart = %+v, want only the gain", got)
	}
}

func TestFameHistoryTotalOnlyEventAfterRestart(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 0)
	h = restart(t, h, "Hero", fameDay1)
	sendFame(h, 5_010_000, 0)
	checkFame(t, h, "Hero", 5_000_000, 5_010_000, map[string]FameDay{
		"2026-12-27": {Total: 5_010_000, Away: 10_000},
	})
}

func TestFameHistorySeparatesCharacters(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 1000)
	joinAs(h, "Hero") // every map change repeats the character
	h.nowFunc = func() time.Time { return fameDay1.Add(time.Second) }
	sendFame(h, 5_000_000, 1000)
	if got := h.GetTotalFame(); got != 1000 {
		t.Errorf("fame gained = %d, want 1000: a repeated event counted after a map change", got)
	}
	sendFame(h, 5_001_000, 1000)

	// A lower total was rejected as a duplicate of the other character's.
	joinAs(h, "Alt")
	sendFame(h, 200_000, 500)
	sendFame(h, 200_500, 500)
	if got := h.GetTotalFame(); got != 3000 {
		t.Errorf("fame gained = %d, want 3000 from both characters", got)
	}

	joinAs(h, "Hero")
	sendFame(h, 5_002_000, 1000)
	// Growth beyond the reported gain is not "away" while following Hero.
	sendFame(h, 5_003_500, 1000)
	checkFame(t, h, "Hero", 4_999_000, 5_003_500, map[string]FameDay{
		"2026-12-27": {Total: 5_003_500, Gained: 4500},
	})
	checkFame(t, h, "Alt", 199_500, 200_500, map[string]FameDay{
		"2026-12-27": {Total: 200_500, Gained: 1000},
	})
}

func TestFameHistoryIgnoresWhatItCannotAttribute(t *testing.T) {
	h := NewAlbionHandler()
	sendFame(h, 5_000_000, 1000) // no character yet
	if got := h.fameHistory.snapshot(); len(got) != 0 {
		t.Errorf("history without a character = %+v, want none", got)
	}

	h = fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 0)
	h = restart(t, h, "Hero", fameDay1)
	sendFame(h, 4_000_000, 1000) // lower than the stored total
	checkFame(t, h, "Hero", 5_000_000, 5_000_000, map[string]FameDay{
		"2026-12-27": {Total: 5_000_000},
	})
}

func TestFameHistoryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fame-history.json")
	h := fameHandler("Hero", fameDay1)
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatalf("missing file: %v", err)
	}

	// A character without days must not break the next event.
	if err := os.WriteFile(path, []byte(`{"characters":{"Hero":{"start_total":1000,"total":1000}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatalf("file without days: %v", err)
	}
	sendFame(h, 1500, 500)
	checkFame(t, h, "Hero", 1000, 1500, map[string]FameDay{"2026-12-27": {Total: 1500, Gained: 500}})

	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := h.LoadFameHistory(path)
	if err == nil || !strings.Contains(err.Error(), ".corrupt-") {
		t.Fatalf("corrupt file: error = %v, want one that names the copy", err)
	}
	checkFame(t, h, "Hero", 1000, 1500, map[string]FameDay{"2026-12-27": {Total: 1500, Gained: 500}})
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(path + ".corrupt-*")
	if len(kept) != 1 {
		t.Fatalf("copies of the corrupt file = %v, want one", kept)
	}
	if data, _ := os.ReadFile(kept[0]); string(data) != "{bad" {
		t.Errorf("copy = %q, want the original content", data)
	}

	// Another corrupt file in the same second must not replace the copies.
	for _, content := range []string{"{bad again", "{bad once more"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := h.LoadFameHistory(path); err == nil {
			t.Fatal("corrupt file loaded without an error")
		}
	}
	kept, _ = filepath.Glob(path + ".corrupt-*")
	var contents []string
	for _, k := range kept {
		data, _ := os.ReadFile(k)
		contents = append(contents, string(data))
	}
	if want := []string{"{bad", "{bad again", "{bad once more"}; !reflect.DeepEqual(contents, want) {
		t.Errorf("copies = %q, want %q", contents, want)
	}
}

// Without a copy, the error must not name one.
func TestCorruptFileThatCannotBeMoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), strings.Repeat("x", 250)) // too long for a suffix
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := NewAlbionHandler().LoadFameHistory(path)
	var link *os.LinkError
	if !errors.As(err, &link) || strings.Contains(err.Error(), "kept as") {
		t.Errorf("error = %v, want one about the move", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{bad" {
		t.Errorf("the file = %q, %v; want it unchanged", data, err)
	}
}

// A corrupt file of the new server must not leave the old server's history in
// memory, or the next save would mix them.
func TestFameHistoryResetBeforeCorruptFile(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 1000)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.ResetPersistedState()
	if err := h.LoadFameHistory(path); err == nil {
		t.Fatal("corrupt file loaded without an error")
	}
	if got := h.fameHistory.snapshot(); len(got) != 0 {
		t.Errorf("history after the switch = %+v, want none", got)
	}
}

func TestFameHistoryAddsUpAwayFame(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 0)
	h = restart(t, h, "Hero", fameDay1)
	sendFame(h, 5_011_000, 1000)
	h = restart(t, h, "Hero", fameDay1)
	sendFame(h, 5_032_000, 1000)
	// A reported gain above the growth leaves nothing earned while away.
	h = restart(t, h, "Hero", fameDay1)
	sendFame(h, 5_037_000, 10_000)
	checkFame(t, h, "Hero", 5_000_000, 5_037_000, map[string]FameDay{
		"2026-12-27": {Total: 5_037_000, Gained: 7000, Away: 30_000},
	})
}

// Loading a file ends the following, so a gap after it counts as away even in
// the same run.
func TestFameHistoryLoadEndsFollowing(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	sendFame(h, 5_000_000, 0)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	h.ResetPersistedState()
	if err := h.LoadFameHistory(path); err != nil {
		t.Fatal(err)
	}
	sendFame(h, 5_011_000, 1000)
	checkFame(t, h, "Hero", 5_000_000, 5_011_000, map[string]FameDay{
		"2026-12-27": {Total: 5_011_000, Gained: 1000, Away: 10_000},
	})
}

func TestFameHistoryIsACopy(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	openProfile(h, profileParams("Hero"))
	want := h.FameHistory()
	got := h.FameHistory()
	got["Hero"].Days["2026-12-27"] = FameDay{Total: 1}
	got["Hero"].Profiles["2026-12-27"] = FameProfile{}
	delete(got, "Hero")
	if now := h.FameHistory(); len(now) != 1 || !reflect.DeepEqual(now, want) {
		t.Errorf("history = %+v, want %+v", now, want)
	}
}

// Saving runs beside the capture. The race detector fails this test when they
// share data without the lock.
func TestFameHistorySaveDuringCapture(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	path := filepath.Join(t.TempDir(), "fame-history.json")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range int64(500) {
			sendFame(h, 5_000_000+i*100, 100)
		}
	}()
	for range 20 {
		for _, c := range h.FameHistory() {
			_ = len(c.Days)
		}
		if err := h.SaveFameHistory(path); err != nil {
			t.Error(err)
		}
	}
	<-done
	checkFame(t, h, "Hero", 4_999_900, 5_049_900, map[string]FameDay{
		"2026-12-27": {Total: 5_049_900, Gained: 50_000},
	})
}
