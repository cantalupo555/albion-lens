package handlers

import (
	"fmt"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

const partyChestObject = 10186

var hero, ann, bob, cid = testGUID(1), testGUID(2), testGUID(3), testGUID(4)

// chestParty returns a handler and its clock, with the party of Hero around a chest.
func chestParty(t *testing.T) (*AlbionHandler, *time.Time) {
	t.Helper()
	h, now, _ := silverHandler()
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3206"})
	joinLocal(h, "Hero", hero)
	meet(h, "Ann", "Wolves", "ABC")
	sendEvent(h, events.EventPartyJoined, photon.MapParams{
		8: guidList(ann, bob, cid, hero), 9: []string{"Ann", "Bob", "Cid", "Hero"},
	})
	sendEvent(h, events.EventNewLootChest, photon.MapParams{0: int16(partyChestObject), 3: "AVALON_CHEST"})
	return h, now
}

func chestWaits(h *AlbionHandler, waiting ...[]byte) {
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{
		0: int16(partyChestObject), 3: guidList(ann, bob, cid, hero), 5: guidList(waiting...),
	})
}

type share struct {
	item               int16
	quality            byte
	durability, amount int32
	value              int64
}

var (
	rune5  = share{item: 2005, quality: 1, amount: 309, value: 105159}
	relic  = share{item: 2030, quality: 1, amount: 2, value: 21522534}
	sword  = share{item: 5174, quality: 2, durability: 683440000, amount: 1, value: 515353696}
	sword1 = share{item: 5174, quality: 1, durability: 683440000, amount: 1, value: 500000000}
)

func (s share) of(amount int32) share {
	s.amount = amount
	return s
}

func chestShares(h *AlbionHandler, shares ...share) {
	n := len(shares)
	stacks, items, qualities := make([]int16, n), make([]int16, n), make([]byte, n)
	durabilities, amounts, values := make([]int32, n), make([]int32, n), make([]int64, n)
	for i, s := range shares {
		stacks[i], items[i], qualities[i] = -1, s.item, s.quality
		durabilities[i], amounts[i], values[i] = s.durability, s.amount, s.value
	}
	sendEvent(h, events.EventPartyLootItems, photon.MapParams{
		0: int16(partyChestObject), 1: stacks, 2: items, 4: qualities, 5: durabilities, 9: amounts, 11: values,
	})
}

func leaveChest(h *AlbionHandler, shares ...share) {
	n := len(shares)
	items, qualities, amounts := make([]int16, n), make([]byte, n), make([]int16, n)
	for i, s := range shares {
		items[i], qualities[i], amounts[i] = s.item, s.quality, int16(s.amount)
	}
	sendEvent(h, events.EventPartyLootItemTypesRemoved, photon.MapParams{
		0: int16(partyChestObject), 1: items, 2: qualities, 3: make([]bool, n), 4: amounts,
	})
}

// from is what checkOthersLoot expects of a share that one member took.
func (s share) from(by string, amount int64, at time.Time) Loot {
	l := Loot{
		By: by, Party: by == "", Item: fmt.Sprintf("#%d", s.item),
		From: "AVALON_CHEST", Map: "3206", First: at, Last: at, Amount: amount, Value: amount * s.value,
	}
	if s.durability > 0 {
		l.Quality = int64(s.quality)
	}
	if by == "Ann" {
		l.ByGuild, l.ByAlliance = "Wolves", "ABC"
	}
	return l
}

// The order, the times and the numbers are of a recording: two others had not finished,
// one item left, then many together with the one who finished.
func TestPartyChest(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, cid, hero)
	chestWaits(h, ann, bob, hero)
	chestShares(h, relic, rune5, sword)

	first := *now
	leaveChest(h, sword)
	*now = now.Add(time.Second)
	second := *now
	leaveChest(h, relic.of(1), rune5.of(187))
	chestWaits(h, bob, hero)
	chestWaits(h, bob)
	want := []Loot{
		sword.from("", 1, first),
		relic.from("Ann", 1, second), rune5.from("Ann", 187, second),
	}
	checkOthersLoot(t, h, want...)

	// What is left is of the other one, and the same list again has nothing new.
	*now = now.Add(time.Second)
	chestShares(h, relic.of(1), rune5.of(122))
	chestShares(h, relic.of(1), rune5.of(122))
	checkOthersLoot(t, h, want...)
	leaveChest(h, relic.of(1))
	want = append(want, relic.from("Bob", 1, *now))
	checkOthersLoot(t, h, want...)
	*now = now.Add(time.Second)
	chestShares(h, rune5.of(100)) // taken with the chest closed
	checkOthersLoot(t, h, append(want, rune5.from("Bob", 22, *now))...)
	if own := h.LootHistory()["Hero"]; len(own) > 0 {
		t.Errorf("own loot = %+v", own)
	}
}

func TestPartyChestOfUnknownTaker(t *testing.T) {
	for name, tt := range map[string]func(h *AlbionHandler, now *time.Time){
		"nobody finished":      func(h *AlbionHandler, _ *time.Time) { chestWaits(h, ann, bob, hero) },
		"two finished at once": func(h *AlbionHandler, _ *time.Time) { chestWaits(h, hero) },
		"the player finished":  func(h *AlbionHandler, _ *time.Time) { chestWaits(h, ann, bob) },
		"the shares are over": func(h *AlbionHandler, _ *time.Time) {
			sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: []byte{}, 5: []byte{}})
		},
		"finished much later": func(h *AlbionHandler, now *time.Time) {
			*now = now.Add(togetherWindow + 1)
			chestWaits(h, bob, hero)
		},
		"nothing more":            func(h *AlbionHandler, now *time.Time) { *now = now.Add(togetherWindow + 1) },
		"the player left the map": func(h *AlbionHandler, _ *time.Time) { h.forgetLocalObject() },
		"the chest opened again": func(h *AlbionHandler, now *time.Time) {
			chestShares(h, rune5)
			*now = now.Add(time.Second)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, now := chestParty(t)
			chestWaits(h, ann, bob, hero)
			chestShares(h, rune5, sword)
			at := *now
			leaveChest(h, sword)
			tt(h, now)
			checkOthersLoot(t, h, sword.from("", 1, at))
		})
	}
}

// Until the game had time to tell who finished, nobody is booked.
func TestPartyChestWaitsForWhoFinished(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, sword)
	at := *now
	leaveChest(h, sword)
	*now = now.Add(togetherWindow)
	checkOthersLoot(t, h)
	chestWaits(h, bob, hero)
	checkOthersLoot(t, h, sword.from("Ann", 1, at))
}

// The one who finished took only what left last.
func TestPartyChestOfTwoTakers(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, rune5, sword)
	leaveChest(h, sword)
	leaveChest(h, rune5)
	chestWaits(h, bob, hero)
	checkOthersLoot(t, h, sword.from("", 1, *now), rune5.from("Ann", 309, *now))
}

// Neither the same list again nor a message with nothing to read comes between an item
// and who finished.
func TestPartyChestIgnoresAnEmptyMessage(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, sword)
	leaveChest(h, sword)
	chestShares(h)
	leaveChest(h)
	for _, unreadable := range []any{[]byte("cut"), []any{[]byte("short")}, nil} {
		sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: guidList(ann, bob, hero), 5: unreadable})
	}
	sendEvent(h, events.EventPartyLootItemTypesRemoved, photon.MapParams{0: int16(partyChestObject), 1: []int16{5174}})
	chestWaits(h, bob, hero)
	checkOthersLoot(t, h, sword.from("Ann", 1, *now))
}

// What left while the chest was open is not gone once more when it is opened again.
func TestPartyChestBooksOnceWhenOpenedAgain(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, rune5, sword)
	first := *now
	leaveChest(h, sword)
	*now = now.Add(time.Second)
	chestShares(h, rune5.of(300))
	checkOthersLoot(t, h, sword.from("", 1, first), rune5.from("", 9, *now))
}

// When everyone has finished, the last one waiting did not take what leaves later.
func TestPartyChestAfterEveryoneFinished(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, bob)
	chestShares(h, sword)
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: guidList(bob, hero), 5: []byte{}})
	at := *now
	leaveChest(h, sword)
	*now = now.Add(time.Second)
	checkOthersLoot(t, h, sword.from("", 1, at))
}

// The recording has the messages of one action together, and other actions at least 400 ms
// apart.
func TestPartyChestTimes(t *testing.T) {
	for after, by := range map[time.Duration]string{50 * time.Millisecond: "Ann", 400 * time.Millisecond: ""} {
		h, now := chestParty(t)
		chestWaits(h, ann, bob, hero)
		chestShares(h, sword)
		at := *now
		leaveChest(h, sword)
		*now = now.Add(after)
		chestWaits(h, bob, hero)
		checkOthersLoot(t, h, sword.from(by, 1, at))
	}
}

// Some time after it is opened, a chest has no shares anymore. Whoever takes the rest, even
// the player, is not the one who had not finished.
func TestPartyChestOpenToAnyone(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, rune5, relic, sword)
	at := *now
	leaveChest(h, sword)
	chestWaits(h, bob, hero)
	leaveChest(h, relic) // by Bob, the only one left
	want := []Loot{sword.from("Ann", 1, at), relic.from("Bob", 2, at)}
	checkOthersLoot(t, h, want...)

	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: []byte{}, 5: []byte{}})
	*now = now.Add(time.Second)
	chestShares(h)
	leaveChest(h, rune5)
	checkOthersLoot(t, h, want...)
}

// A message without the list of who had a share does not mean that the shares are over.
func TestPartyChestWithoutTheListOfShares(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, sword)
	leaveChest(h, sword)
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 5: guidList(bob, hero)})
	checkOthersLoot(t, h, sword.from("Ann", 1, *now))
}

func TestPartyChestTakenWhileClosed(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob, hero)
	chestShares(h, rune5)
	chestWaits(h, bob, hero) // either of them could have taken what is gone
	chestShares(h, rune5.of(300))
	want := []Loot{rune5.from("", 9, *now)}
	checkOthersLoot(t, h, want...)
	*now = now.Add(time.Second)
	chestShares(h) // everything is gone, and only one could have done it
	checkOthersLoot(t, h, append(want, rune5.from("Bob", 300, *now))...)
}

// What the player sees leave shows that the chest is open, so only those who had not
// finished by then could have taken more after it was closed.
func TestPartyChestClosedAfterSomeoneFinished(t *testing.T) {
	for name, before := range map[string]func(h *AlbionHandler){
		"with the last item": func(h *AlbionHandler) {
			leaveChest(h, sword)
			chestWaits(h, bob, hero)
		},
		"before another item": func(h *AlbionHandler) {
			chestWaits(h, bob, hero)
			leaveChest(h, sword)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, now := chestParty(t)
			chestWaits(h, ann, bob, hero)
			chestShares(h, rune5, sword)
			before(h)
			*now = now.Add(time.Second)
			chestShares(h)
			got := h.OthersLootHistory()["Hero"]
			if len(got) != 2 || got[1].By != "Bob" || got[1].Amount != 309 {
				t.Errorf("others took %+v, want the rest by Bob", got)
			}
		})
	}
}

// The same item may have more than one quality.
func TestPartyChestTellsQualitiesApart(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, bob)
	chestShares(h, sword1, sword)
	leaveChest(h, sword)
	checkOthersLoot(t, h, sword.from("Bob", 1, *now))
}

// Only what is reserved for the others counts, never more than there was.
func TestPartyChestBooksOnlyTheShares(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, bob, hero)
	leaveChest(h, sword)
	chestShares(h, rune5.of(2))
	leaveChest(h, sword, rune5.of(5))
	leaveChest(h, rune5.of(1))
	checkOthersLoot(t, h, rune5.from("Bob", 2, *now))
}

// Someone who left the party after the chest keeps the name.
func TestPartyChestKeepsNames(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, bob)
	chestShares(h, sword)
	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: bob})
	leaveChest(h, sword)
	checkOthersLoot(t, h, sword.from("Bob", 1, *now))
}

// The app may start with the party already together, and then only the description of a
// player tells the name.
func TestPartyChestOfSomeoneDescribedBefore(t *testing.T) {
	h, now := chestParty(t)
	dan := testGUID(9)
	sendEvent(h, events.EventNewCharacter, photon.MapParams{1: "Dan", 7: dan})
	chestWaits(h, dan)
	chestShares(h, sword)
	leaveChest(h, sword)
	checkOthersLoot(t, h, sword.from("Dan", 1, *now))
}

func TestPartyChestOfSomeoneWithoutAName(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, testGUID(9))
	chestShares(h, sword)
	leaveChest(h, sword)
	checkOthersLoot(t, h, sword.from("", 1, *now))
}

// Without the player's own id, their share would look like someone else's.
func TestPartyChestWithoutTheOwnID(t *testing.T) {
	h, now := chestParty(t)
	h.party.localGUID = ""
	chestWaits(h, bob, hero)
	chestShares(h, sword)
	leaveChest(h, sword)
	*now = now.Add(time.Second)
	checkOthersLoot(t, h)
}

// A bag of a mob has the same list, but other messages tell who takes from it.
func TestPartySharesOfABag(t *testing.T) {
	h, _ := chestParty(t)
	chestShares(h, sword)
	leaveChest(h, sword)
	chestShares(h)
	checkOthersLoot(t, h)
}

func TestPartyChestOfUnreadableMessages(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, bob, hero)
	chestShares(h, sword)
	object := int16(partyChestObject)
	sendEvent(h, events.EventPartyLootItems, photon.MapParams{0: object})
	sendEvent(h, events.EventPartyLootItems, photon.MapParams{0: object, 2: []byte{}})
	sendEvent(h, events.EventPartyLootItems, photon.MapParams{0: object, 2: []int16{2005, 2030}, 9: []byte{1}})
	sendEvent(h, events.EventPartyLootItemTypesRemoved, photon.MapParams{0: object, 1: []int16{5174}})
	sendEvent(h, events.EventPartyLootItemTypesRemoved, photon.MapParams{0: object, 1: []int16{5174}, 2: []byte{2}, 4: []int16{-1}})
	checkOthersLoot(t, h)
	leaveChest(h, sword)
	checkOthersLoot(t, h, sword.from("Bob", 1, *now))
}

// A list may miss what is not known of an item, and a negative number means nothing.
func TestPartyChestOfPartlyReadableLists(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, bob, hero)
	object := int16(partyChestObject)
	sendEvent(h, events.EventPartyLootItems, photon.MapParams{0: object, 2: []int16{2005, 2030}, 9: []byte{3, 4}})
	sendEvent(h, events.EventPartyLootItemTypesRemoved, photon.MapParams{0: object, 1: []int16{2005}, 2: []byte{0}})
	sendEvent(h, events.EventPartyLootItemTypesRemoved, photon.MapParams{0: object, 1: []int16{2005}, 4: []byte{1}})
	checkOthersLoot(t, h)
	sendEvent(h, events.EventPartyLootItems, photon.MapParams{
		0: object, 2: []int16{2030, 5174}, 4: []int16{0, 1}, 5: []int32{-1, -1}, 9: []int16{-4, 1}, 11: []int64{0, -1},
	})
	chest := func(item string, amount int64) Loot {
		return Loot{By: "Bob", Item: item, From: "AVALON_CHEST", Map: "3206", First: *now, Last: *now, Amount: amount}
	}
	want := []Loot{chest("#2005", 3), chest("#2030", 4)}
	checkOthersLoot(t, h, want...)
	chestShares(h)
	checkOthersLoot(t, h, append(want, chest("#5174", 1))...)
}

// Without anyone who had a share, it is not a chest of the party.
func TestPartyChestOfNobody(t *testing.T) {
	h, now := chestParty(t)
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: []byte{}, 5: guidList(bob)})
	chestShares(h, sword)
	leaveChest(h, sword)
	*now = now.Add(time.Second)
	checkOthersLoot(t, h)
}

// An id that cannot be read is not one more who could have taken the item.
func TestPartyChestWithAnUnreadableID(t *testing.T) {
	h, now := chestParty(t)
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{
		0: int16(partyChestObject), 3: guidList(bob, hero), 5: []any{bob, []byte("short"), hero},
	})
	chestShares(h, sword)
	leaveChest(h, sword)
	checkOthersLoot(t, h, sword.from("Bob", 1, *now))
}

func TestPartyChestIsSaved(t *testing.T) {
	h, now := chestParty(t)
	chestWaits(h, ann, bob)
	chestShares(h, sword)
	at := *now
	leaveChest(h, sword)
	*now = now.Add(time.Second)
	path := filepath.Join(t.TempDir(), "loot.json")
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	loaded, _, _ := silverHandler()
	if err := loaded.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	checkOthersLoot(t, loaded, sword.from("", 1, at))
}

// What the rest of the party takes counts for the run, by whichever way it is known.
func TestRunCountsTheLootOfTheParty(t *testing.T) {
	check := func(h *AlbionHandler, when string, want RunLoot) {
		t.Helper()
		if got := *h.GetActiveDungeon().OthersLoot; got != want {
			t.Errorf("%s = %+v, want %+v", when, got, want)
		}
	}
	h, now := chestParty(t)
	othersTake(h, int16(979), byte(9), mobName, "Ann") // before the run
	h.EnterDungeon(*now)
	entered := h.GetActiveDungeon()
	check(h, "nothing", RunLoot{})
	othersTake(h, int16(979), byte(3), mobName, "Ann")
	othersTake(h, int16(979), byte(50), mobName, "Stranger")
	othersTake(h, int16(979), byte(50), mobName, "Hero")
	check(h, "a bag", RunLoot{Items: 3, Unvalued: 3})
	chestWaits(h, ann, bob, hero)
	chestShares(h, relic, sword)
	leaveChest(h, relic) // still undecided when the run ends
	check(h, "a share", RunLoot{Items: 5, Value: 2 * relic.value, Unvalued: 3})
	if *entered.OthersLoot != (RunLoot{}) {
		t.Error("a copy of the run changes with it")
	}
	h.ExitDungeon(*now)
	leaveChest(h, sword)
	othersTake(h, int16(979), byte(3), mobName, "Ann")
	h.OthersLootHistory()
	if got := *h.GetDungeonRuns()[0].OthersLoot; got != (RunLoot{Items: 5, Value: 2 * relic.value, Unvalued: 3}) {
		t.Errorf("after the run = %+v", got)
	}

	h, now = freeParty(t, ann, bob)
	h.EnterDungeon(*now)
	openFree(h, 211)
	goneFrom(h, 211)
	check(h, "a chest that is free for all", RunLoot{Items: 8, Value: 800})

	h, now = chestParty(t)
	h.EnterDungeon(*now)
	chestWaits(h, ann, hero)
	chestShares(h, relic)
	h.localPlayer = ""
	leaveChest(h, relic)
	check(h, "without a character", RunLoot{})
}

// The value of an item is known from the saved loot, before it comes up again.
func TestRunUsesTheSavedValues(t *testing.T) {
	now := fameDay1
	h := gatheringHandler(&now)
	at := func(minute int) time.Time { return now.Add(time.Duration(minute) * time.Minute) }
	path := filepath.Join(t.TempDir(), "loot.json")
	h.loot.replace(map[string][]Loot{
		"Hero": {{Item: "T5_ROCK", Last: at(2), Amount: 2, Value: 60}, {Item: "T5_ROCK", Last: at(1), Amount: 1, Value: 10}},
		"Alt":  {{Item: "T5_ROCK", Last: at(3), Amount: 1}, {Item: "#5", Last: at(1), Amount: 1, Value: 10}},
	}, now)
	h.othersLoot.replace(map[string][]Loot{
		"Hero": {{Item: "T5_ROCK", Last: at(4), Quality: 2, Amount: 1, Value: 99}, {Item: "T5_ROCK", Last: at(5), Value: 99}, {Item: "T4_ORE", Last: at(1), Amount: 1, Value: 7}},
	}, now)
	if err := h.SaveLoot(path); err != nil {
		t.Fatal(err)
	}
	h.ResetPersistedState()
	if err := h.LoadLoot(path); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{"T5_ROCK": 30, "T4_ORE": 7}; !maps.Equal(h.savedValues, want) {
		t.Errorf("values = %v, want %v", h.savedValues, want)
	}
	h.setLocalIdentity("Hero", string(hero))
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
	h.EnterDungeon(now)
	othersTake(h, int16(979), byte(2), mobName, "Ann")
	if got := *h.GetActiveDungeon().OthersLoot; got != (RunLoot{Items: 2, Value: 60}) {
		t.Errorf("run = %+v", got)
	}
	// The history has only what the game told.
	if got := h.OthersLootHistory()["Hero"]; got[len(got)-1].Value != 0 {
		t.Errorf("history = %+v", got[len(got)-1])
	}
	sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: int32(2), 1: int16(979), 2: byte(1), 4: int32(50)})
	othersTake(h, int16(979), byte(1), mobName, "Ann")
	if got := *h.GetActiveDungeon().OthersLoot; got != (RunLoot{Items: 3, Value: 110}) {
		t.Errorf("with a newer value = %+v", got)
	}
	h.ResetPersistedState()
	if len(h.savedValues) != 0 {
		t.Error("another server has the values of the last one")
	}
}
