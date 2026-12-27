package handlers

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const (
	rudd  = 144
	chops = 186
	soup  = 728
	stone = 977
)

func fishHandler() *AlbionHandler { return withFish(fameHandler("Hero", fameDay1)) }

func withFish(h *AlbionHandler) *AlbionHandler {
	h.LoadGameData(&gamedata.Data{Items: []gamedata.Item{
		{Index: rudd, UniqueName: "T1_FISH_FRESHWATER_ALL_COMMON"},
		{Index: chops, UniqueName: "T1_FISHCHOPS"},
		{Index: soup, UniqueName: "T1_MEAL_SOUP_FISH"},
		{Index: stone, UniqueName: "T2_ROCK"},
	}})
	return h
}

func stack(at, object, item, count int64) typeStep {
	return typeStep{at, events.EventNewSimpleItem, photon.MapParams{0: object, 1: item, 2: count}}
}

func gone(at, object int64) typeStep {
	return typeStep{at, events.EventInventoryDeleteItem, photon.MapParams{0: object}}
}

func TestIsFish(t *testing.T) {
	for name, want := range map[string]bool{
		"T1_FISH_FRESHWATER_ALL_COMMON":        true,
		"T7_FISH_FRESHWATER_DRAGON_AREA_RARE":  true,
		"T8_FISH_SALTWATER_ALL_BOSS_SHARK":     true,
		"T1_FISHCHOPS":                         false,
		"T1_FISHSAUCE_LEVEL1":                  false,
		"T1_FISHINGBAIT":                       false,
		"T1_MEAL_GRILLEDFISH":                  false,
		"T1_MEAL_SOUP_FISH":                    false,
		"QUESTITEM_EXP_TOKEN_HRD_FISHBUSINESS": false,
		"FISH":                                 false,
		"":                                     false,
	} {
		if got := isFish(name); got != want {
			t.Errorf("isFish(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestFishEaten(t *testing.T) {
	const me, base = 10, 50000000000
	eat := func(at int64) typeStep { return gain(at, me, base, 150000) }
	for name, tc := range map[string]struct {
		steps []typeStep
		want  FameDay
	}{
		// The order the game used on 2026-12-27.
		"the last fish":                 {[]typeStep{stack(0, 5, rudd, 1), gone(9000, 5), eat(9000)}, FameDay{FishEaten: 15}},
		"fame first":                    {[]typeStep{stack(0, 5, rudd, 1), eat(9000), gone(9099, 5)}, FameDay{FishEaten: 15}},
		"fish long before":              {[]typeStep{stack(0, 5, rudd, 1), gone(9000, 5), eat(9100)}, FameDay{}},
		"fish long after":               {[]typeStep{stack(0, 5, rudd, 1), eat(9000), gone(9100, 5)}, FameDay{}},
		"one of a stack":                {[]typeStep{stack(0, 5, rudd, 3), stack(9000, 5, rudd, 2), eat(9000)}, FameDay{FishEaten: 15}},
		"fame before the smaller stack": {[]typeStep{stack(0, 5, rudd, 3), eat(9000), stack(9000, 5, rudd, 2)}, FameDay{FishEaten: 15}},
		"a stack that grew":             {[]typeStep{stack(0, 5, rudd, 3), stack(9000, 5, rudd, 4), eat(9000)}, FameDay{}},
		"a stack sent again":            {[]typeStep{stack(0, 5, rudd, 3), stack(9000, 5, rudd, 3), eat(9000)}, FameDay{}},
		"stack in a new place":          {[]typeStep{stack(0, 5, rudd, 3), gone(9000, 5), eat(9000), stack(9000, 6, rudd, 2), gone(19000, 6), eat(19000)}, FameDay{FishEaten: 30}},
		"a dish":                        {[]typeStep{stack(0, 5, soup, 1), gone(9000, 5), eat(9000)}, FameDay{}},
		"chopped fish":                  {[]typeStep{stack(0, 5, chops, 2), stack(9000, 5, chops, 1), eat(9000)}, FameDay{}},
		"an unknown item":               {[]typeStep{gone(9000, 5), eat(9000)}, FameDay{}},
		"an item not in the game data": {[]typeStep{
			stack(0, 5, 99999, 1), gone(9000, 5), eat(9000),
		}, FameDay{}},
		"a number used again": {[]typeStep{
			stack(0, 5, rudd, 1), stack(5000, 5, stone, 1), gone(9000, 5), eat(9000),
		}, FameDay{}},
		"one fish, two events": {[]typeStep{
			stack(0, 5, rudd, 1), gone(9000, 5), eat(9000), eat(9010),
		}, FameDay{FishEaten: 15}},
		"one fish, sent twice": {[]typeStep{
			stack(0, 5, rudd, 1), gone(9000, 5), eat(9000), gone(9250, 5), eat(9250),
		}, FameDay{FishEaten: 15}},
		"two fish, one event": {[]typeStep{
			stack(0, 5, rudd, 1), stack(0, 6, rudd, 1), eat(9000), gone(9000, 5), gone(9010, 6),
		}, FameDay{FishEaten: 15}},
		"an event without a gain between": {[]typeStep{
			stack(0, 5, rudd, 1), eat(9000), gain(9000, me, base, 0), gone(9000, 5),
		}, FameDay{FishEaten: 15}},
		"cooked for less than one fame": {[]typeStep{
			stack(0, 5, rudd, 9),
			stack(3000, 5, rudd, 8), gain(3000, me, base+5000, 5000),
			stack(6000, 5, rudd, 7), gain(6000, me, base+10000, 5000),
			stack(9000, 5, rudd, 6), gain(9000, me, base+15000, 5000),
		}, FameDay{Gained: 1}},
		"no fame": {[]typeStep{
			stack(0, 5, rudd, 1), gone(9000, 5), gain(9000, me, base, 0),
		}, FameDay{}},
		"another total": {[]typeStep{
			stack(0, 5, rudd, 1), gone(9000, 5), gain(9000, me, base-10000, 150000),
		}, FameDay{}},
		// Cooking uses fish, and its first batch is sent twice.
		"cooked, then repeated": {[]typeStep{
			stack(0, 5, rudd, 20),
			stack(9000, 5, rudd, 10), gain(9000, me, base+150000, 150000), crafted(9000, me),
			stack(9200, 5, rudd, 5), crafted(9250, me), gain(9250, me, base+150000, 150000),
		}, FameDay{Gained: 15, Crafting: 15}},
		"after a gain": {[]typeStep{
			stack(0, 5, rudd, 2), mobGain(5000, me, base+90000, 90000, 90000),
			stack(6000, 5, rudd, 1), gain(6000, me, base+90000, 150000),
		}, FameDay{Gained: 9, PvE: 9, FishEaten: 15}},
		"too soon after a gain": {[]typeStep{
			stack(0, 5, rudd, 2), mobGain(5000, me, base+90000, 90000, 90000),
			stack(5999, 5, rudd, 1), gain(5999, me, base+90000, 150000),
		}, FameDay{Gained: 9, PvE: 9}},
	} {
		t.Run(name, func(t *testing.T) {
			h := fishHandler()
			playTypes(h, gain(-5000, me, base, 0))
			playTypes(h, tc.steps...)
			got := today(h, "Hero")
			got.Total = 0
			if got != tc.want {
				t.Errorf("day = %+v, want %+v", got, tc.want)
			}
			if all := h.GetTotalFame(); all != tc.want.Gained {
				t.Errorf("counted %d on Overview, want %d", all, tc.want.Gained)
			}
		})
	}
}

// With premium a meal gives half a fame, which must not be lost each time.
func TestFishEatenKeepsFractions(t *testing.T) {
	h := fishHandler()
	playTypes(h, gain(-5000, 10, 50000000000, 0))
	for i := range int64(3) {
		meal := gain(i*9000, 10, 50000000000, 150000)
		meal.params[5] = true
		playTypes(h, stack(i*9000-10, 5, rudd, 1), gone(i*9000, 5), meal)
	}
	if got := today(h, "Hero").FishEaten; got != 67 { // 3 × 22.5
		t.Errorf("fish eaten = %d, want 67", got)
	}
}

func TestFishEatenOnANewDay(t *testing.T) {
	h := fishHandler()
	playTypes(h, gain(0, 10, 50000000000, 0), stack(0, 5, rudd, 1))
	const day = 24 * 60 * 60 * 1000
	playTypes(h, gone(day, 5), gain(day, 10, 50000000000, 150000))

	path := filepath.Join(t.TempDir(), "fame-history.json")
	if err := h.SaveFameHistory(path); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadFameHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	date := fameDay1.Add(24 * time.Hour).Format("2006-01-02")
	want := FameDay{Total: 5_000_000, FishEaten: 15}
	if got := saved["Hero"].Days[date]; got != want {
		t.Errorf("day = %+v, want %+v", got, want)
	}
}

// The first event after launch has the saved total, so nothing was gained.
func TestFishEatenRightAfterLaunch(t *testing.T) {
	h := fishHandler()
	h.fameHistory.record("Hero", 5_000_000, 5_000_000, fameDay1)
	playTypes(h, stack(0, 5, rudd, 1), gone(9000, 5), gain(9000, 10, 50000000000, 150000))
	want := FameDay{Total: 5_000_000, FishEaten: 15}
	if got := today(h, "Hero"); got != want {
		t.Errorf("day = %+v, want %+v", got, want)
	}
}

func TestFishMealAfterCharacterChange(t *testing.T) {
	h := fishHandler()
	playTypes(h, gain(-5000, 10, 50000000000, 0), stack(0, 5, rudd, 1), gain(9000, 10, 50000000000, 150000))
	joinAs(h, "Alt")
	playTypes(h, gone(9001, 5))
	if got := today(h, "Hero").FishEaten; got != 0 {
		t.Errorf("fish eaten after the switch = %d, want 0", got)
	}

	// The bag may be sent before the character is named, so its fish still count.
	playTypes(h, stack(15000, 6, rudd, 1), gain(15000, 10, 60000000000, 0))
	joinAs(h, "Third")
	playTypes(h, gain(16000, 10, 70000000000, 0), gone(20000, 6), gain(20000, 10, 70000000000, 150000))
	if got := today(h, "Third").FishEaten; got != 15 {
		t.Errorf("fish eaten from a bag sent before the switch = %d, want 15", got)
	}

	// Half a fame of one character is not given to the next.
	h = fishHandler()
	for i, name := range []string{"Hero", "Alt"} {
		joinAs(h, name)
		at, total := int64(i)*9000, int64(50000000000+i)
		playTypes(h, gain(at, 10, total, 0), stack(at, 5, rudd, 1), gone(at+5000, 5), gain(at+5000, 10, total, 155000))
		if got := today(h, name).FishEaten; got != 15 {
			t.Errorf("%s: fish eaten = %d, want 15", name, got)
		}
	}
}

// Without game data or parameters the events are ignored.
func TestFishStackWithoutData(t *testing.T) {
	h := fameHandler("Hero", fameDay1)
	h.itemDB.Store(nil)
	playTypes(h, stack(0, 5, rudd, 1))
	for _, code := range []events.EventCode{events.EventNewSimpleItem, events.EventInventoryDeleteItem} {
		h.OnEvent(byte(code), nil)
		fishHandler().OnEvent(byte(code), nil)
	}
	if got := len(h.fishEating.stacks); got != 0 {
		t.Errorf("%d stacks kept, want 0", got)
	}
}

func TestFishStacksAreBounded(t *testing.T) {
	h := fishHandler()
	// Object numbers have no order: the oldest stack has neither the lowest nor
	// the highest one.
	const oldest = 500
	playTypes(h, stack(0, oldest, rudd, 1))
	for i := range int64(maxFishStacks) {
		if i != oldest {
			playTypes(h, stack(maxFishStacks-i, i, rudd, 1))
		}
	}
	if got := len(h.fishEating.stacks); got != maxFishStacks {
		t.Fatalf("%d stacks kept, want %d", got, maxFishStacks)
	}
	playTypes(h, stack(maxFishStacks+1, maxFishStacks+7, rudd, 1))
	if got := len(h.fishEating.stacks); got != maxFishStacks {
		t.Errorf("%d stacks kept, want %d", got, maxFishStacks)
	}
	if _, ok := h.fishEating.stacks[oldest]; ok {
		t.Error("the oldest stack was kept")
	}
}

// The total may be known before the name of the character.
func TestFishEatenWithoutACharacter(t *testing.T) {
	h := withFish(NewAlbionHandler())
	playTypes(h, gain(-5000, 10, 50000000000, 0), stack(0, 5, rudd, 1), gone(9000, 5), gain(9000, 10, 50000000000, 150000))
	if got := h.FameHistory(); len(got) != 0 {
		t.Errorf("history without a character = %+v", got)
	}
}

// A gain of one character does not hide a meal of the next.
func TestFishEatenRightAfterCharacterChange(t *testing.T) {
	h := fishHandler()
	h.fameHistory.record("Alt", 6_000_000, 6_000_000, fameDay1)
	playTypes(h, mobGain(0, 10, 50000000000, 90000, 90000))
	joinAs(h, "Alt")
	playTypes(h, stack(100, 5, rudd, 1), gone(500, 5), gain(500, 10, 60000000000, 150000))
	if got := today(h, "Alt").FishEaten; got != 15 {
		t.Errorf("fish eaten = %d, want 15", got)
	}
}

// For the race detector: the page and the save read while a meal is booked.
func TestFishEatenWhileHistoryIsRead(t *testing.T) {
	h := fishHandler()
	playTypes(h, gain(-5000, 10, 50000000000, 0))
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = h.FameHistory()
			}
		}
	}()
	for i := range int64(200) {
		playTypes(h, stack(i*1000, 5, rudd, 1), gone(i*1000, 5), gain(i*1000, 10, 50000000000, 150000))
	}
	close(stop)
	<-done
	if got := today(h, "Hero").FishEaten; got != 200*15 {
		t.Errorf("fish eaten = %d, want %d", got, 200*15)
	}
}

// The game sends the real event code in the parameters, not in the header.
func TestFishEatenWithAnotherHeader(t *testing.T) {
	h := fishHandler()
	playTypes(h, gain(-5000, 10, 50000000000, 0))
	for _, s := range []typeStep{stack(0, 5, rudd, 1), gone(9000, 5), gain(9000, 10, 50000000000, 150000)} {
		h.nowFunc = func() time.Time { return fameDay1.Add(time.Duration(s.at) * time.Millisecond) }
		s.params[events.ParamEventCode] = int16(s.code)
		h.OnEvent(1, s.params)
	}
	if got := today(h, "Hero").FishEaten; got != 15 {
		t.Errorf("fish eaten = %d, want 15", got)
	}
}
