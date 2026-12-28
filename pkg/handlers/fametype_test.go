package handlers

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// typeStep is one event of a recording. at is in milliseconds.
type typeStep struct {
	at     int64
	code   events.EventCode
	params photon.MapParams
}

func gain(at, object, total, gained int64) typeStep {
	return typeStep{at, events.EventUpdateFame, photon.MapParams{0: object, 1: total, 2: gained}}
}

// mobGain has zone fame, as a harvest in the black zone has too.
func mobGain(at, object, total, gained, zone int64) typeStep {
	s := gain(at, object, total, gained)
	s.params[3] = zone
	return s
}

func harvested(at, object int64) typeStep {
	return typeStep{at, events.EventHarvestFinished, photon.MapParams{0: object, 5: int64(3)}}
}

func crafted(at, object int64) typeStep {
	return typeStep{at, events.EventCraftItemFinished, photon.MapParams{0: object, 1: int64(698)}}
}

func fishing(at, object, state int64) typeStep {
	return typeStep{at, events.EventFishingStart, photon.MapParams{0: object, 3: state}}
}

func playTypes(h *AlbionHandler, steps ...typeStep) {
	for _, s := range steps {
		h.nowFunc = func() time.Time { return fameDay1.Add(time.Duration(s.at) * time.Millisecond) }
		s.params[events.ParamEventCode] = int16(s.code)
		h.OnEvent(byte(s.code), s.params)
	}
}

func today(h *AlbionHandler, name string) FameDay {
	return h.FameHistory()[name].Days[fameDay1.Format("2006-01-02")]
}

// Recorded from the game on 2026-12-27, and the black zone a day later. After the
// others, the profile of the game had grown by the same fame in each type.
func TestFameTypeFromRecordings(t *testing.T) {
	for name, tc := range map[string]struct {
		before int64
		steps  []typeStep
		want   FameDay
	}{
		"two mobs": {32309514118, []typeStep{
			mobGain(0, 108, 32332183534, 22669416, 18439416),
			mobGain(1699, 108, 32353727518, 21543984, 17523984),
		}, FameDay{Gained: 4421, PvE: 4421}},
		"flax": {32353727518, []typeStep{
			gain(0, 810253, 32353817518, 90000), harvested(0, 810253),
			gain(3013, 810253, 32353907518, 90000), harvested(3013, 810253),
			gain(6014, 810253, 32353997518, 90000), harvested(6015, 810253),
		}, FameDay{Gained: 27, Gathering: 27}},
		"harvests in the black zone": {14028478999681, []typeStep{
			mobGain(0, 113223, 14028479652181, 652500, 202500), harvested(0, 113223),
			mobGain(3809, 113223, 14028480957181, 1305000, 405000), harvested(3809, 113223),
			mobGain(8612, 113223, 14028483567181, 2610000, 810000), harvested(8612, 113223),
		}, FameDay{Gained: 457, Gathering: 457}},
		"wolf, killed and skinned": {32354837518, []typeStep{
			mobGain(0, 167649, 32355611518, 774000, 414000),
			gain(3293, 167649, 32355701518, 90000), harvested(3293, 167649),
			gain(5543, 167649, 32355791518, 90000), harvested(5543, 167649),
			gain(7793, 167649, 32355881518, 90000), harvested(7793, 167649),
		}, FameDay{Gained: 105, PvE: 78, Gathering: 27}},
		"fish, caught and eaten": {32354537518, []typeStep{
			fishing(-300, 361551, 7),
			gain(0, 361551, 32354837518, 300000), fishing(0, 361551, 9),
			gain(246344, 166622, 32354837518, 150000),
		}, FameDay{Gained: 30, Fishing: 30}},
		"planks, first batch repeated": {32355881518, []typeStep{
			gain(0, 1477371, 32358881518, 3000000), crafted(0, 1477371),
			crafted(262, 1477371), gain(262, 1477371, 32358881518, 3000000),
			gain(6710, 1477371, 32359976518, 1095000), crafted(6710, 1477371),
		}, FameDay{Gained: 409, Crafting: 409}},
		"bows of several qualities": {32366591518, []typeStep{
			gain(0, 1477371, 32370431518, 2400000),
			gain(0, 1477371, 32370431518, 960000),
			gain(0, 1477371, 32370431518, 480000), crafted(0, 1477371),
			gain(2391, 1477371, 32371391518, 480000),
			gain(2391, 1477371, 32371391518, 480000), crafted(2391, 1477371),
		}, FameDay{Gained: 480, Crafting: 480}},
	} {
		for _, first := range []bool{false, true} {
			sub := name
			if first {
				sub += ", first after launch"
			}
			t.Run(sub, func(t *testing.T) {
				h := fameHandler("Hero", fameDay1)
				if !first {
					playTypes(h, gain(-5000, 1, tc.before, 0))
				}
				playTypes(h, tc.steps...)
				got := today(h, "Hero")
				got.Total = 0
				if got != tc.want {
					t.Errorf("day = %+v, want %+v", got, tc.want)
				}
			})
		}
	}
}

func TestFameTypeMatching(t *testing.T) {
	const me, other, base = 10, 20, 50000000000
	for name, tc := range map[string]struct {
		steps []typeStep
		want  FameDay
	}{
		"no signal":                {[]typeStep{gain(0, me, base+90000, 90000)}, FameDay{Gained: 9}},
		"signal just in time":      {[]typeStep{gain(0, me, base+90000, 90000), harvested(99, me)}, FameDay{Gained: 9, Gathering: 9}},
		"signal too late":          {[]typeStep{gain(0, me, base+90000, 90000), harvested(100, me)}, FameDay{Gained: 9}},
		"signal first":             {[]typeStep{crafted(0, me), gain(99, me, base+90000, 90000)}, FameDay{Gained: 9, Crafting: 9}},
		"signal long before":       {[]typeStep{crafted(0, me), gain(100, me, base+90000, 90000)}, FameDay{Gained: 9}},
		"another player's":         {[]typeStep{gain(0, me, base+90000, 90000), harvested(0, other)}, FameDay{Gained: 9}},
		"another player's between": {[]typeStep{gain(0, me, base+90000, 90000), crafted(0, other), harvested(0, me)}, FameDay{Gained: 9, Gathering: 9}},
		"another player's before":  {[]typeStep{crafted(0, other), gain(1, me, base+90000, 90000)}, FameDay{Gained: 9}},
		"another player's after the signal": {[]typeStep{
			crafted(0, me), harvested(1, other), gain(2, me, base+90000, 90000),
		}, FameDay{Gained: 9, Crafting: 9}},
		"mob between a signal and a gain": {[]typeStep{
			crafted(0, me), mobGain(10, me, base+90000, 90000, 90000), gain(20, me, base+180000, 90000),
		}, FameDay{Gained: 18, PvE: 9}},
		"mob right before a late harvest": {[]typeStep{
			mobGain(0, me, base+90000, 90000, 90000), harvested(5, me),
		}, FameDay{Gained: 9, PvE: 9}},
		"zone harvest just in time": {[]typeStep{
			mobGain(0, me, base+90000, 90000, 90000), harvested(4, me),
		}, FameDay{Gained: 9, Gathering: 9}},
		"zone harvest, signal first": {[]typeStep{
			harvested(0, me), mobGain(1, me, base+90000, 90000, 90000), gain(2, me, base+180000, 90000),
		}, FameDay{Gained: 18, Gathering: 9}},
		"another player's harvest with a mob": {[]typeStep{
			mobGain(0, me, base+90000, 90000, 90000), harvested(0, other),
		}, FameDay{Gained: 9, PvE: 9}},
		"still fishing": {[]typeStep{gain(0, me, base+90000, 90000), fishing(0, me, 8)}, FameDay{Gained: 9}},
		"one signal, two gains": {[]typeStep{
			gain(0, me, base+90000, 90000), harvested(0, me), gain(10, me, base+180000, 90000),
		}, FameDay{Gained: 18, Gathering: 9}},
		"two signals, one gain": {[]typeStep{
			gain(0, me, base+90000, 90000), gain(10, me, base+180000, 90000), harvested(10, me), harvested(11, me),
		}, FameDay{Gained: 18, Gathering: 9}},
		"an old gain stays unknown": {[]typeStep{
			gain(0, me, base+90000, 90000), gain(10, me, base+180000, 90000), harvested(10, me),
		}, FameDay{Gained: 18, Gathering: 9}},
		"unknown gain, then a new map": {[]typeStep{
			gain(0, other, base+90000, 90000), crafted(500, me), gain(501, me, base+180000, 90000),
		}, FameDay{Gained: 18, Crafting: 9}},
		"mob after an unknown gain": {[]typeStep{
			gain(0, me, base+90000, 90000), mobGain(10, me, base+180000, 90000, 90000), harvested(20, me),
		}, FameDay{Gained: 18, PvE: 9}},
	} {
		t.Run(name, func(t *testing.T) {
			h := fameHandler("Hero", fameDay1)
			playTypes(h, gain(-5000, me, base, 0))
			playTypes(h, tc.steps...)
			got := today(h, "Hero")
			got.Total = 0
			if got != tc.want {
				t.Errorf("day = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The totals of the profile move with the type, and keep the same sum.
func TestFameTypeOfZoneHarvestWithProfile(t *testing.T) {
	const base = 50000000000
	h := fameHandler("Hero", fameDay1)
	playTypes(h, gain(-5000, 10, base, 0))
	h.fameHistory.recordProfile("Hero", FameProfile{ReadAt: fameDay1, TotalFame: 5000000, PvE: 4000000, Gathering: 1000000})
	playTypes(h, mobGain(0, 10, base+90000, 90000, 90000), mobGain(3000, 10, base+180000, 90000, 90000), harvested(3000, 10))
	want := FameTypes{PvE: 4000009, Gathering: 1000009, Accounted: 5000018}
	c := h.FameHistory()["Hero"]
	if got := c.CurrentTypes(); got == nil || *got != want {
		t.Errorf("types = %+v, want %+v", got, want)
	}
	if got := today(h, "Hero"); got.PvE != 9 || got.Gathering != 9 || got.Types == nil || *got.Types != want {
		t.Errorf("day = %+v", got)
	}
}

// Fame that was already booked as earned while away gets no type, so nothing may
// be taken from PvE when the harvest tells its own.
func TestFameTypeOfZoneHarvestBookedAsAway(t *testing.T) {
	const base = 50000000000
	h := fameHandler("Hero", fameDay1)
	playTypes(h, gain(-5000, 10, base, 0))
	h.fameHistory.following = "" // as when the game was played without the app
	h.fameHistory.record("Hero", base/10000+9, base/10000+9, fameDay1)
	playTypes(h, mobGain(0, 10, base+90000, 90000, 90000), harvested(0, 10))
	got := today(h, "Hero")
	if want := (FameDay{Total: base/10000 + 9, Away: 9}); got != want {
		t.Errorf("day = %+v, want %+v", got, want)
	}
}

// A small object number comes as a byte.
func TestFameTypeSmallObject(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	g, s := gain(0, 0, 50000000000, 90000), harvested(0, 0)
	g.params[0], s.params[0] = byte(108), int16(108)
	other := harvested(0, 0)
	other.params[0] = byte(7)
	playTypes(h, g, other)
	if got := today(h, "Hero"); got.Gathering != 0 {
		t.Errorf("another player's harvest typed the gain: %+v", got)
	}
	playTypes(h, s)
	if got := today(h, "Hero"); got.Gathering != 9 {
		t.Errorf("day = %+v, want 9 from gathering", got)
	}
}

func TestFameTypeAfterCharacterOrServerChange(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	playTypes(h, gain(0, 10, 50000000000, 90000))
	joinAs(h, "Alt")
	playTypes(h, harvested(1, 10))
	if got := today(h, "Hero"); got.Gathering != 0 {
		t.Errorf("a signal after the switch typed the gain: %+v", got)
	}

	h = fameHandler("Hero", fameDay1)
	playTypes(h, crafted(0, 10))
	h.ResetPersistedState()
	playTypes(h, gain(1, 10, 50000000000, 90000))
	if got := today(h, "Hero"); got.Crafting != 0 {
		t.Errorf("a signal before the reset typed the gain: %+v", got)
	}
}

func TestFameTypeUnknownCharacter(t *testing.T) {
	h := NewAlbionHandler()
	playTypes(h, gain(0, 10, 50000000000, 90000), harvested(0, 10))
	if got := h.FameHistory(); len(got) != 0 {
		t.Errorf("history without a character = %+v", got)
	}
}

// The types of a day are never more than its gain, even when a profile showed
// part of the growth first and it counted as earned while away.
func TestFameTypeNeverAboveTheGain(t *testing.T) {
	var f fameHistory
	day := fameDay1.Format("2006-01-02")
	f.record("Hero", 90, 100, fameDay1)
	f.addType("Hero", fameDay1, famePvE, 6)
	f.addType("Hero", fameDay1, fameFishing, 6)
	f.addType("Hero", fameDay1, fameCrafting, 6)
	want := FameDay{Total: 100, Gained: 10, PvE: 6, Fishing: 4}
	if got := f.snapshot()["Hero"].Days[day]; got != want {
		t.Errorf("day = %+v, want %+v", got, want)
	}
}

func TestFameTypeIsSaved(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	playTypes(h,
		mobGain(0, 10, 50000100000, 100000, 100000),
		gain(1000, 10, 50000300000, 200000), harvested(1000, 10),
		gain(2000, 10, 50000600000, 300000), crafted(2000, 10),
		gain(3000, 10, 50001000000, 400000), fishing(3000, 10, 9),
		gain(4000, 10, 50001500000, 500000),
	)
	want := FameDay{Total: 5_000_150, Gained: 150, PvE: 10, Gathering: 20, Crafting: 30, Fishing: 40}
	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFameHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if d := got["Hero"].Days[fameDay1.Format("2006-01-02")]; d != want {
		t.Errorf("saved day = %+v, want %+v", d, want)
	}
}

func TestFameSignalWithoutParams(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	for _, code := range []events.EventCode{
		events.EventHarvestFinished, events.EventCraftItemFinished, events.EventFishingStart,
	} {
		h.handleFameSignal(code, nil)
	}
	playTypes(h, gain(0, 10, 50000000000, 90000))
	want := FameDay{Total: 5_000_000, Gained: 9}
	if got := today(h, "Hero"); got != want {
		t.Errorf("day = %+v, want %+v", got, want)
	}
}

// Old signals of other players do not pile up.
func TestFameSignalsAreForgotten(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	for i := range int64(50) {
		playTypes(h, harvested(i*100, 100+i))
	}
	if got := len(h.fameSignals); got != 1 {
		t.Errorf("%d signals kept, want 1", got)
	}
}
