package handlers

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const (
	heroObject = 84
	allyObject = 189
	mobObject  = 7
)

// fight is a handler with the local player Hero and the party member Ally on a map.
type fight struct {
	*AlbionHandler
	now time.Time
}

func newFight() *fight {
	f := &fight{AlbionHandler: NewAlbionHandler(), now: fameDay1}
	f.nowFunc = func() time.Time { return f.now }
	f.enter(heroObject, "3205")
	sendEvent(f.AlbionHandler, events.EventPartyPlayerJoined, photon.MapParams{1: testGUID(2), 2: "Ally"})
	f.see(allyObject, 2, "Ally")
	return f
}

func (f *fight) enter(object int, cluster string) {
	f.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(object), 1: testGUID(1), 2: "Hero", 8: cluster})
}

func (f *fight) see(object int, guid byte, name string) {
	sendEvent(f.AlbionHandler, events.EventNewCharacter, photon.MapParams{0: int32(object), 1: name, 7: testGUID(guid), 22: float32(1000)})
}

func (f *fight) after(d time.Duration) *fight { f.now = f.now.Add(d); return f }

// hit sends a change of health, in the form of the recording.
func (f *fight) hit(causer, target int, change, health float32) {
	p := photon.MapParams{0: int32(target), 1: int32(1), 2: change, 6: int32(causer)}
	if health != 0 { // the game leaves out a zero
		p[3] = health
	}
	sendEvent(f.AlbionHandler, events.EventHealthUpdate, p)
}

func (f *fight) combat(object int, attacks, attacked bool) {
	p := photon.MapParams{0: int32(object)}
	if attacks {
		p[1] = true
	}
	if attacked {
		p[2] = true
	}
	sendEvent(f.AlbionHandler, events.EventInCombatStateUpdate, p)
}

func (f *fight) check(t *testing.T, want ...Fighter) {
	t.Helper()
	if got := f.Fighters(); !slices.Equal(got, want) {
		t.Errorf("fighters = %+v, want %+v", got, want)
	}
}

func TestDamageOfPlayerAndParty(t *testing.T) {
	f := newFight()
	f.check(t)
	f.see(300, 3, "Stranger")
	for _, object := range []int{heroObject, allyObject, 300} {
		f.combat(object, true, false)
	}
	f.after(10 * time.Second)
	f.hit(heroObject, mobObject, -100.4, 900)
	f.hit(heroObject, mobObject, -200.4, 0)
	f.hit(allyObject, mobObject, -400, 500)
	f.hit(300, mobObject, -999, 1)
	f.hit(mobObject, heroObject, -50, 950)
	f.hit(heroObject, heroObject, -30, 920) // the cost of a spell
	f.hit(0, mobObject, -30, 920)
	f.hit(heroObject, mobObject, 0, 920)
	f.check(t,
		Fighter{Name: "Ally", Damage: 400, Combat: 10 * time.Second},
		Fighter{Name: "Hero", Self: true, Damage: 301, Combat: 10 * time.Second},
	)
}

func TestFightersWithoutAChangeAreLeftOut(t *testing.T) {
	f := newFight()
	f.hit(heroObject, mobObject, 0, 920)
	f.check(t)
}

func TestFightersInOrder(t *testing.T) {
	f := newFight()
	for i, name := range []string{"Cid", "Bea", "Ann"} {
		guid, object := byte(10+i), 500+i
		sendEvent(f.AlbionHandler, events.EventPartyPlayerJoined, photon.MapParams{1: testGUID(guid), 2: name})
		f.see(object, guid, name)
		f.hit(object, mobObject, -10, 90)
	}
	f.hit(500, 600, 5, 100)
	f.check(t, Fighter{Name: "Cid", Damage: 10, Healing: 5}, Fighter{Name: "Ann", Damage: 10}, Fighter{Name: "Bea", Damage: 10})
}

// The values are those of a real fight.
func TestDamageInOneEvent(t *testing.T) {
	f := newFight()
	send := func(healths []float32) {
		sendEvent(f.AlbionHandler, events.EventHealthUpdates, photon.MapParams{
			0: int32(mobObject), 1: []int32{1, 2, 3}, 2: []float32{-730, -54, -58}, 3: healths,
			6: []byte{heroObject, allyObject, heroObject},
		})
	}
	send([]float32{33845, 33798}) // cannot be told apart
	sendEvent(f.AlbionHandler, events.EventHealthUpdates, photon.MapParams{
		0: int32(mobObject), 2: []float32{-730, -54}, 3: []float32{33845, 33798}, 6: []byte{heroObject},
	})
	f.check(t)
	send([]float32{33845, 33798, 33755})
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 788}, Fighter{Name: "Ally", Damage: 54})
}

// The game sends whole numbers in smaller types.
func TestHealingInOneEvent(t *testing.T) {
	f := newFight()
	f.hit(mobObject, allyObject, -500, 500)
	sendEvent(f.AlbionHandler, events.EventHealthUpdates, photon.MapParams{
		0: int32(allyObject), 2: []int16{300, 300}, 3: []int32{800, 1000}, 6: []byte{heroObject, heroObject},
	})
	f.hit(heroObject, allyObject, 50, 1000)
	f.check(t, Fighter{Name: "Hero", Self: true, Healing: 500, Overhealing: 150})
}

func TestHealthInWholeNumbers(t *testing.T) {
	f := newFight()
	sendEvent(f.AlbionHandler, events.EventRegenerationHealthChanged, photon.MapParams{0: int32(allyObject), 2: int16(960)})
	sendEvent(f.AlbionHandler, events.EventHealthUpdate, photon.MapParams{0: int32(allyObject), 2: byte(100), 3: int16(1000), 6: byte(heroObject)})
	sendEvent(f.AlbionHandler, events.EventHealthUpdate, photon.MapParams{0: int32(mobObject), 2: int16(-300), 3: int16(700), 6: byte(heroObject)})
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 300, Healing: 40, Overhealing: 60})
}

func TestHealing(t *testing.T) {
	f := newFight()
	heal := func(health float32, healing, over int64) {
		t.Helper()
		f.ResetFighters()
		f.hit(heroObject, allyObject, 100, health)
		f.check(t, Fighter{Name: "Hero", Self: true, Healing: healing, Overhealing: over})
	}
	heal(1000, 0, 100) // full, as NewCharacter told
	f.hit(mobObject, allyObject, -60, 940)
	heal(1000, 60, 40)
	f.hit(mobObject, allyObject, -500, 500)
	heal(620, 100, 0) // some health came back by itself
	sendEvent(f.AlbionHandler, events.EventRegenerationHealthChanged, photon.MapParams{0: int32(allyObject), 2: float32(990)})
	heal(1000, 10, 90)
	f.hit(mobObject, allyObject, -5, 995)
	heal(990, 0, 100) // someone else's hit was not seen
	f.ResetFighters()
	f.hit(heroObject, 400, 100, 1000) // of unknown health
	f.check(t, Fighter{Name: "Hero", Self: true, Healing: 100})
}

func TestCombatTime(t *testing.T) {
	const second = time.Second
	for name, tc := range map[string]struct {
		play func(f *fight)
		want time.Duration
	}{
		"attacks, then is attacked": {func(f *fight) {
			f.combat(allyObject, true, false)
			f.after(2*second).hit(allyObject, mobObject, -10, 90)
			f.after(2*second).combat(allyObject, false, true)
			f.after(2*second).combat(allyObject, false, false)
			f.after(60 * second)
		}, 6 * second},
		"two fights": {func(f *fight) {
			for range 2 {
				f.combat(allyObject, true, true)
				f.hit(allyObject, mobObject, -5, 90)
				f.after(3*second).combat(allyObject, false, false)
				f.after(30 * second)
			}
		}, 6 * second},
		"a fight without a hit": {func(f *fight) {
			f.combat(allyObject, true, false)
			f.hit(allyObject, mobObject, -10, 90)
			f.after(3*second).combat(allyObject, false, false)
			f.combat(allyObject, false, true)
			f.after(30*second).combat(allyObject, false, false)
		}, 3 * second},
		"poison after the fight": {func(f *fight) {
			f.combat(allyObject, false, false)
			f.hit(allyObject, mobObject, -10, 90)
			f.after(30 * second)
		}, 0},
		"seen in the middle of a fight": {func(f *fight) {
			f.hit(allyObject, mobObject, -10, 90)
			f.after(4*second).combat(allyObject, false, false)
			f.after(30 * second)
		}, 4 * second},
		"out of sight": {func(f *fight) {
			f.combat(allyObject, true, false)
			f.hit(allyObject, mobObject, -10, 90)
			sendEvent(f.after(5*second).AlbionHandler, events.EventLeave, photon.MapParams{0: int32(allyObject)})
			f.after(30 * second)
		}, 5 * second},
		"another map": {func(f *fight) {
			f.combat(allyObject, true, false)
			f.hit(allyObject, mobObject, -10, 90)
			f.after(5*second).enter(44, "4000")
			f.after(30 * second)
		}, 5 * second},
		"left the party": {func(f *fight) {
			f.combat(allyObject, true, false)
			f.hit(allyObject, mobObject, -10, 90)
			sendEvent(f.AlbionHandler, events.EventPartyPlayerLeft, photon.MapParams{1: testGUID(2)})
			f.hit(allyObject, mobObject, -999, 90) // does not count any more
			f.after(5*second).combat(allyObject, false, false)
			f.after(30 * second)
		}, 5 * second},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFight()
			tc.play(f)
			got := f.Fighters()
			if len(got) != 1 || got[0].Name != "Ally" || got[0].Damage != 10 || got[0].Combat != tc.want {
				t.Errorf("fighters = %+v, want 10 of damage by Ally in %v", got, tc.want)
			}
		})
	}
}

// A fight where the ally does nothing must not add time to anyone.
func TestCombatTimeOfTwoPlayers(t *testing.T) {
	f := newFight()
	f.combat(heroObject, true, false)
	f.combat(allyObject, false, true)
	f.hit(heroObject, mobObject, -10, 90)
	f.after(3*time.Second).combat(heroObject, false, false)
	f.after(30*time.Second).combat(allyObject, false, false)
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 10, Combat: 3 * time.Second})
}

func TestDamageForgetsObjects(t *testing.T) {
	f := newFight()
	for object := range 50 {
		f.combat(1000+object, true, true)
	}
	if got := len(f.damage.actors); got != 1 {
		t.Errorf("%d players on the map, want only the ally", got)
	}
	sendEvent(f.AlbionHandler, events.EventLeave, photon.MapParams{0: int32(allyObject)})
	f.hit(allyObject, mobObject, -10, 90) // the number is of no one now
	f.hit(heroObject, allyObject, 100, 1000)
	f.check(t, Fighter{Name: "Hero", Self: true, Healing: 100})
}

// Until the first map change after a start, the number of the player is not known.
func TestDamageWithoutTheLocalPlayer(t *testing.T) {
	f := &fight{AlbionHandler: NewAlbionHandler(), now: fameDay1}
	f.hit(0, mobObject, -10, 90)
	f.check(t)
}

// The game uses the numbers of the objects again on the next map, and describes the
// players there a moment before the Join response.
func TestDamageAfterMapChange(t *testing.T) {
	f := newFight()
	f.after(30*time.Second).see(50, 2, "Ally")
	f.after(newMapWindow/2).enter(51, "4000")
	f.hit(allyObject, mobObject, -10, 90) // now another object
	f.hit(heroObject, mobObject, -10, 90)
	f.check(t)
	f.hit(50, mobObject, -20, 90)
	f.hit(51, 50, 100, 1000) // its health is known too
	f.check(t, Fighter{Name: "Ally", Damage: 20}, Fighter{Name: "Hero", Self: true, Overhealing: 100})
	f.ResetFighters()
	f.hit(51, allyObject, 100, 1000) // full on the old map, unknown here
	f.check(t, Fighter{Name: "Hero", Self: true, Healing: 100})
}

// A player of the new map can get the number of someone who was in a fight on the old
// one, before the Join response.
func TestCombatTimeWhenANumberIsUsedAgain(t *testing.T) {
	for _, object := range []int{heroObject, allyObject} {
		f := newFight()
		f.combat(object, true, false)
		f.hit(object, mobObject, -10, 90)
		f.after(5*time.Second).see(object, 9, "Stranger")
		f.after(newMapWindow/2).enter(51, "4000")
		f.after(time.Minute)
		if got := f.Fighters(); len(got) != 1 || got[0].Combat != 5*time.Second {
			t.Errorf("object %d: fighters = %+v, want 5s of combat", object, got)
		}
	}
}

func TestDamageReset(t *testing.T) {
	f := newFight()
	f.combat(heroObject, true, false)
	f.hit(heroObject, mobObject, -10, 90)
	f.ResetFighters()
	f.combat(heroObject, false, false) // ends without a new hit
	f.check(t)
	f.combat(heroObject, true, false)
	f.hit(heroObject, mobObject, -10, 90)
	f.after(5 * time.Second).ResetFighters()
	f.check(t)
	f.after(2*time.Second).hit(heroObject, mobObject, -30, 60)
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 30, Combat: 2 * time.Second})

	f.combat(heroObject, false, false)
	f.ResetFighters() // between two fights
	f.after(5*time.Second).hit(heroObject, mobObject, -30, 60)
	f.after(5 * time.Second)
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 30})

	f.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(9), 1: testGUID(5), 2: "Other", 8: "3205"})
	f.check(t) // another character
	f.hit(9, mobObject, -30, 60)
	f.ResetPersistedState() // another server
	f.check(t)
}

// wear sends the equipment of a player, with the item of the main hand first.
func (f *fight) wear(object int, items ...int16) {
	sendEvent(f.AlbionHandler, events.EventCharacterEquipmentChanged, photon.MapParams{0: int32(object), 2: items})
}

func (f *fight) weapons() map[string]string {
	out := make(map[string]string)
	for _, fighter := range f.Fighters() {
		out[fighter.Name] = fighter.Weapon
	}
	return out
}

func TestWeapons(t *testing.T) {
	f := newFight()
	want := func(step, hero, ally string) {
		t.Helper()
		if got := f.weapons(); got["Hero"] != hero || got["Ally"] != ally {
			t.Errorf("%s: weapons = %v, want %q and %q", step, got, hero, ally)
		}
	}
	f.itemDB.Store(nil) // items keep their numbers
	f.hit(heroObject, mobObject, -10, 90)
	f.hit(allyObject, mobObject, -10, 80)
	want("not known", "", "")
	f.wear(heroObject, 7749, 2402)
	f.wear(allyObject, 8413, 0)
	want("change", "#7749", "#8413")
	f.wear(heroObject, 0, 2402) // the last one stays
	f.wear(heroObject)
	want("empty hand", "#7749", "#8413")

	// On a map change the game describes our items right before the Join response, and
	// the others as they come into sight.
	join := photon.MapParams{0: int32(9), 1: testGUID(1), 2: "Hero", 8: "3206", 52: []int32{2282931, 0}}
	f.after(time.Minute)
	sendEvent(f.AlbionHandler, events.EventNewEquipmentItem, photon.MapParams{0: int32(2282931), 1: int16(7896), 2: byte(1)})
	f.OnResponse(events.OperationJoin, 0, "", join)
	sendEvent(f.AlbionHandler, events.EventNewCharacter, photon.MapParams{0: int32(20), 1: "Ally", 7: testGUID(2), 40: []byte{44, 0}})
	want("new map", "#7896", "#44")
	f.after(time.Minute).OnResponse(events.OperationJoin, 0, "", join) // the item was not described
	want("unknown item", "#7896", "#44")

	f.ResetFighters()
	f.hit(9, mobObject, -10, 90)
	want("reset", "#7896", "")
	f.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(9), 1: testGUID(5), 2: "Other", 8: "3205"})
	f.hit(9, mobObject, -10, 90)
	if got := f.weapons(); got["Other"] != "" {
		t.Errorf("the weapon of another character stayed: %v", got)
	}
}

// The equipment of players outside the party must not be kept.
func TestWeaponsOfOthersAreNotKept(t *testing.T) {
	f := newFight()
	sendEvent(f.AlbionHandler, events.EventNewCharacter, photon.MapParams{0: int32(300), 1: "Stranger", 7: testGUID(3), 40: []int16{8413}})
	f.wear(300, 7749)
	f.wear(0, 7749)
	f.fameMu.Lock()
	defer f.fameMu.Unlock()
	if len(f.damage.weapons) != 0 {
		t.Errorf("weapons = %v, want none", f.damage.weapons)
	}
}

func TestDamageResetOnMap(t *testing.T) {
	f := newFight()
	f.hit(heroObject, mobObject, -10, 90)
	f.combat(heroObject, false, false)
	f.after(time.Minute).enter(heroObject, "3206")
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 10})
	f.SetDamageResetOnMap(true)
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 10}) // only from the next map on
	f.after(time.Minute).enter(heroObject, "3205")
	f.check(t)
	f.ResetPersistedState() // another server keeps the choice
	f.enter(heroObject, "3205")
	f.hit(heroObject, mobObject, -10, 90)
	f.after(time.Minute).enter(heroObject, "3206")
	f.check(t)
	f.SetDamageResetOnMap(false)
	f.hit(heroObject, mobObject, -10, 90)
	f.combat(heroObject, false, false)
	f.after(time.Minute).enter(heroObject, "3205")
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 10})
}

// The new map describes its players before we know our number on it, and one of them
// can have the number that was ours.
func TestWeaponOfAStrangerWithOurOldNumber(t *testing.T) {
	f := newFight()
	f.itemDB.Store(nil)
	f.wear(heroObject, 7749)
	f.hit(heroObject, mobObject, -10, 90)
	sendEvent(f.AlbionHandler, events.EventNewCharacter, photon.MapParams{0: int32(heroObject), 1: "Stranger", 7: testGUID(3), 40: []int16{8413}})
	f.wear(heroObject, 8414)
	f.hit(heroObject, mobObject, -500, 90)
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 10, Weapon: "#7749"})
	f.after(time.Minute).enter(heroObject, "3206") // the same number again, and now it is ours
	f.hit(heroObject, mobObject, -10, 90)
	f.check(t, Fighter{Name: "Hero", Self: true, Damage: 20, Weapon: "#7749"})
}

func TestWeaponHasItsName(t *testing.T) {
	f := newFight()
	f.LoadGameData(&gamedata.Data{Items: []gamedata.Item{{Index: 7749, UniqueName: "T4_2H_BOW"}}})
	f.wear(heroObject, 7749)
	f.hit(heroObject, mobObject, -10, 90)
	if got := f.weapons()["Hero"]; got != "T4_2H_BOW" {
		t.Errorf("weapon = %q", got)
	}
}

func TestDamageSetup(t *testing.T) {
	h := NewAlbionHandler()
	h.nowFunc = func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }
	want := func(step string, want DamageSetup) {
		t.Helper()
		if got := h.DamageSetup(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: setup = %+v, want %+v", step, got, want)
		}
	}
	see := func(object int, guid byte, name string) {
		sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(object), 1: name, 7: testGUID(guid)})
	}
	want("start", DamageSetup{MidMap: true})
	newBalance(h, heroObject)
	want("own number", DamageSetup{MidMap: true, Self: true})
	see(300, 9, "Stranger")
	see(allyObject, 2, "Ally")
	want("others in sight", DamageSetup{MidMap: true, Self: true})
	var guids []byte
	for i := range byte(5) {
		guids = append(guids, testGUID(i+1)...)
	}
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guids, 9: []string{"Hero", "Ally", "Zoe", "Bob", ""}}) // one has no name yet
	want("party without our name", DamageSetup{MidMap: true, Self: true, Party: true})
	pickUpSilver(h, heroObject, "Hero")
	newBalance(h, heroObject)
	want("party", DamageSetup{MidMap: true, Self: true, Party: true, Waiting: []string{"Bob", "Zoe"}})
	see(301, 3, "Zoe")
	want("one more in sight", DamageSetup{MidMap: true, Self: true, Party: true, Waiting: []string{"Bob"}})
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(9), 1: testGUID(1), 2: "Hero", 8: "3205"})
	want("map change", DamageSetup{})

	h = NewAlbionHandler()
	h.nowFunc = func() time.Time { return fameDay1 }
	newBalance(h, heroObject)
	pickUpSilver(h, heroObject, "Hero")
	newBalance(h, heroObject)
	h.OnRequest(byte(events.OperationGetPartyMemberCluster&0xff), photon.MapParams{0: "Bob", events.ParamOperationCode: int16(events.OperationGetPartyMemberCluster)})
	want("a member by name", DamageSetup{MidMap: true, Self: true, Party: true, Waiting: []string{"Bob"}})
	see(allyObject, 2, "Ally")
	sendEvent(h, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: testGUID(1), 4: "Hero", 5: []string{"Hero", "Ally", "Bob"}})
	want("party finder", DamageSetup{MidMap: true, Self: true, Party: true, Waiting: []string{"Bob"}})
	if _, name, ok := h.fighterOf(allyObject); !ok || name != "Ally" {
		t.Error("the hits of a member of the party finder do not count")
	}
}

func TestMeterListsTheParty(t *testing.T) {
	f := newFight()
	check := func(when string, want ...Fighter) {
		t.Helper()
		if got := f.Meter(); !slices.Equal(got, want) {
			t.Errorf("%s: meter = %+v, want %+v", when, got, want)
		}
	}
	hero, ally := Fighter{Name: "Hero", Self: true}, Fighter{Name: "Ally"}
	check("before a fight", hero, ally)
	sendEvent(f.AlbionHandler, events.EventPartyFinderEquipmentSnapshot, photon.MapParams{0: "Ally", 1: []int32{5, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
	sendEvent(f.AlbionHandler, events.EventPartyFinderEquipmentSnapshot, photon.MapParams{0: "Hero", 1: []int32{0, 6, 0, 0, 0, 0, 0, 0, 0, 0}})
	ally.Weapon = "#5"
	check("equipment opened", hero, ally)
	sendEvent(f.AlbionHandler, events.EventPartyPlayerJoined, photon.MapParams{1: testGUID(9)})
	check("a member without a name", hero, ally)
	f.hit(allyObject, mobObject, -40, 60)
	check("one hits", Fighter{Name: "Ally", Damage: 40}, hero)
	f.hit(heroObject, mobObject, -50, 10)
	check("both hit", Fighter{Name: "Hero", Self: true, Damage: 50}, Fighter{Name: "Ally", Damage: 40})
	f.ResetFighters()
	check("reset", hero, ally)
	sendEvent(f.AlbionHandler, events.EventPartyDisbanded, photon.MapParams{})
	check("no party")

	f = newFight()
	f.hit(allyObject, mobObject, -40, 60)
	sendEvent(f.AlbionHandler, events.EventPartyDisbanded, photon.MapParams{})
	for range 2 { // two maps without Ally, so the user id is forgotten
		f.party.changeMap()
		f.see(12, 9, "Stranger")
	}
	sendEvent(f.AlbionHandler, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: testGUID(1), 4: "Hero", 5: []string{"Hero", "Ally"}})
	check("who came back is there once", Fighter{Name: "Ally", Damage: 40}, hero)

	f = &fight{AlbionHandler: NewAlbionHandler(), now: fameDay1}
	f.nowFunc = func() time.Time { return f.now }
	f.enter(heroObject, "3205")
	sendEvent(f.AlbionHandler, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: testGUID(1), 4: "Hero", 5: []string{"Hero", "Ally"}})
	sendEvent(f.AlbionHandler, events.EventPartyFinderEquipmentSnapshot, photon.MapParams{0: "Ally", 1: []int32{5, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
	f.see(allyObject, 2, "Ally")
	check("the user id came after the equipment", hero, ally)

	f = &fight{AlbionHandler: NewAlbionHandler(), now: fameDay1} // in the middle of a map
	f.nowFunc = func() time.Time { return f.now }
	sendEvent(f.AlbionHandler, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: testGUID(1), 4: "Hero", 5: []string{"Hero", "Ally"}})
	check("the player is not known", Fighter{Name: "Ally"}, Fighter{Name: "Hero"})
	newBalance(f.AlbionHandler, heroObject)
	f.hit(heroObject, mobObject, -50, 10)
	check("the player hits before that", Fighter{Self: true, Damage: 50})
	f.enter(heroObject, "3206")
	check("the player is known after hitting", Fighter{Self: true, Damage: 50}, Fighter{Name: "Ally"})
}
