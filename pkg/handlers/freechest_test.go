package handlers

import (
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

var chestID = []byte("free chest")

// freeParty returns a handler and its clock, with a chest where nothing is reserved. It
// has silver bags in 211, souls in 212, runes in 213 and a cape in 214.
func freeParty(t *testing.T, others ...[]byte) (*AlbionHandler, *time.Time) {
	t.Helper()
	h, now, _ := silverHandler()
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{0: "3206"})
	joinLocal(h, "Hero", hero)
	meet(h, "Ann", "Wolves", "ABC")
	names := map[string]string{string(ann): "Ann", string(bob): "Bob"}
	list := []string{"Hero"}
	for _, guid := range others {
		list = append(list, names[string(guid)])
	}
	party := guidList(append([][]byte{hero}, others...)...)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: party, 9: list})
	sendEvent(h, events.EventNewLootChest, photon.MapParams{0: int16(partyChestObject), 3: "AVALON_CHEST"})
	freeWaits(h, hero, ann)
	return h, now
}

func freeWaits(h *AlbionHandler, guids ...[]byte) { freeState(h, chestOpen, guids...) }

func freeState(h *AlbionHandler, state byte, guids ...[]byte) {
	list := append([]byte{}, guidList(guids...)...) // the game sends an empty one, not none
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 1: state, 3: list, 5: list})
}

func openFree(h *AlbionHandler, slots ...byte) {
	chestShares(h)
	for _, slot := range slots {
		switch slot {
		case 211, 212, 213:
			item := map[byte]int16{211: 522, 212: 2014, 213: 2005}[slot]
			sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: slot, 1: item, 2: byte(8), 4: int32(100)})
		case 214:
			sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: slot, 1: int16(2514), 2: byte(1), 4: int32(100), 7: byte(2)})
		}
	}
	sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: int16(partyChestObject), 1: chestID, 3: slots, 5: byte(len(slots))})
}

func closeFree(h *AlbionHandler) {
	sendEvent(h, events.EventDetachItemContainer, photon.MapParams{0: chestID})
}

func goneFrom(h *AlbionHandler, object byte) {
	sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: object})
}

func askFree(h *AlbionHandler, stacks ...byte) {
	amounts := make([]byte, len(stacks))
	for i := range amounts {
		amounts[i] = 8
	}
	h.OnRequest(1, photon.MapParams{0: chestID, 1: byte(2), 2: ownID, 3: byte(2), 4: stacks, 5: amounts, 253: int16(events.OperationInventoryMoveItems)})
}

func freeLoot(by, item string, amount, quality int64, at time.Time) Loot {
	l := Loot{
		By: by, Party: by == "", Item: item, Quality: quality, From: "AVALON_CHEST", Map: "3206",
		First: at, Last: at, Amount: amount, Value: amount * 100,
	}
	if by == "Ann" {
		l.ByGuild, l.ByAlliance = "Wolves", "ABC"
	}
	return l
}

func checkOwnRunes(t *testing.T, h *AlbionHandler, want int64) {
	t.Helper()
	total := int64(0)
	for _, l := range h.LootHistory()["Hero"] {
		if l.Item != "#2005" {
			t.Errorf("own loot has %+v", l)
		}
		total += l.Amount
	}
	if total != want {
		t.Errorf("own runes = %d, want %d", total, want)
	}
}

// The messages are the ones of a recording with one other player.
func TestFreeChest(t *testing.T) {
	h, now := freeParty(t, ann)
	openFree(h, 211, 212, 213, 214)
	first := *now
	goneFrom(h, 211)
	*now = now.Add(time.Second)
	goneFrom(h, 214)
	askFree(h, 213)
	containerState(h, chestID, []byte{0, 212, 0, 0})
	sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: byte(213), 1: byte(2)})
	want := []Loot{freeLoot("Ann", "#522", 8, 0, first), freeLoot("Ann", "#2514", 1, 2, *now)}
	checkOthersLoot(t, h, want...)
	checkOwnRunes(t, h, 8)

	// The same chest has what is left, with other numbers, and then nothing.
	closeFree(h)
	openFree(h, 212)
	checkOthersLoot(t, h, want...)
	closeFree(h)
	*now = now.Add(time.Second)
	openFree(h, 0)
	checkOthersLoot(t, h, append(want, freeLoot("Ann", "#2014", 8, 0, *now))...)
}

func TestFreeChestOfManyHasNoName(t *testing.T) {
	h, now := freeParty(t, ann, bob) // Bob was not there when it was opened
	openFree(h, 211)
	goneFrom(h, 211)
	checkOthersLoot(t, h, freeLoot("", "#522", 8, 0, *now))
}

// Both may ask for the same stack, and only one gets it.
func TestFreeChestSomeoneWasFaster(t *testing.T) {
	h, now := freeParty(t, ann)
	openFree(h, 211, 213)
	askFree(h, 213)
	goneFrom(h, 213)
	containerState(h, chestID, []byte{211, 0})
	checkOthersLoot(t, h, freeLoot("Ann", "#2005", 8, 0, *now))
	checkOwnRunes(t, h, 0)
}

func TestFreeChestThatIsNotOfTheParty(t *testing.T) {
	for name, open := range map[string]func(h *AlbionHandler){
		"the player's share": func(h *AlbionHandler) {
			sendEvent(h, events.EventNewSimpleItem, photon.MapParams{0: byte(211), 1: int16(522), 2: byte(8)})
			sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: int16(partyChestObject), 1: chestID, 2: hero, 3: []byte{211}})
		},
		"anyone may take": func(h *AlbionHandler) {
			openFree(h, 211)
			sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: []byte{}, 5: []byte{}})
		},
		"closed": func(h *AlbionHandler) { openFree(h, 211); closeFree(h) },
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := freeParty(t, ann)
			open(h)
			goneFrom(h, 211)
			checkOthersLoot(t, h)
		})
	}
}

// A stack without a description must not look like one that was taken.
func TestFreeChestWithAnUnknownStack(t *testing.T) {
	h, _ := freeParty(t, ann)
	openFree(h, 211)
	closeFree(h)
	openFree(h, 99)
	checkOthersLoot(t, h)
}

// With the app started in the middle of a party, only the chest tells who is there.
func TestFreeChestWithoutThePartyList(t *testing.T) {
	h, now := freeParty(t, ann)
	h.party.clearMembers()
	openFree(h, 211)
	goneFrom(h, 211)
	checkOthersLoot(t, h, freeLoot("Ann", "#522", 8, 0, *now))
}

func TestFreeChestTellsQualitiesApart(t *testing.T) {
	h, now := freeParty(t, ann)
	sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: byte(215), 1: int16(2514), 2: byte(1), 4: int32(100), 7: byte(4)})
	openFree(h, 214, 215)
	closeFree(h)
	openFree(h, 0, 215)
	checkOthersLoot(t, h, freeLoot("Ann", "#2514", 1, 2, *now))
}

// The player's stack is only deleted when it joins another one in the bag.
func TestFreeChestOwnStackJoinsAnother(t *testing.T) {
	h, _ := freeParty(t, ann)
	openFree(h, 213)
	moveOne(h, byte(0), chestID, ownID)
	sendEvent(h, events.EventInventoryDeleteItem, photon.MapParams{0: byte(213), 1: byte(2)})
	checkOthersLoot(t, h)
	checkOwnRunes(t, h, 8)
}

// Who takes everything at once empties the slots, and no stack is deleted.
func TestFreeChestOfWhoTakesAll(t *testing.T) {
	h, now := freeParty(t, ann)
	openFree(h, 211)
	containerState(h, chestID, []byte{0})
	want := freeLoot("Ann", "#522", 8, 0, *now)
	checkOthersLoot(t, h, want)
	closeFree(h)
	openFree(h, 0)
	checkOthersLoot(t, h, want)
	checkOwnRunes(t, h, 0)
}

// In a recording, the player took a stack, saw another one leave and closed the chest. The
// rest left it later, which the game only tells by the state of the chest.
func TestFreeChestEmptiedWhileClosed(t *testing.T) {
	h, now := freeParty(t, ann, bob)
	openFree(h, 211, 212, 213, 214)
	first := *now
	goneFrom(h, 211)
	askFree(h, 213)
	containerState(h, chestID, []byte{0, 212, 0, 214})
	closeFree(h)
	want := []Loot{freeLoot("", "#522", 8, 0, first)}
	*now = now.Add(20 * time.Second)
	freeWaits(h, hero, ann) // Bob has finished, but it still has something
	checkOthersLoot(t, h, want...)

	*now = now.Add(11 * time.Second)
	freeState(h, chestEmpty, hero, ann, bob)
	want = append(want, freeLoot("", "#2014", 8, 0, *now), freeLoot("", "#2514", 1, 2, *now))
	checkOthersLoot(t, h, want...)
	freeState(h, chestEmpty, hero, ann, bob) // sent again
	openFree(h, 0, 0, 0, 0)
	checkOthersLoot(t, h, want...)
	checkOwnRunes(t, h, 8)
}

// Who takes the rest while the player looks is already booked.
func TestFreeChestEmptiedWhileOpen(t *testing.T) {
	h, now := freeParty(t, ann)
	openFree(h, 211, 212)
	closeFree(h)
	openFree(h, 211, 212)
	containerState(h, chestID, []byte{0, 0})
	freeState(h, chestEmpty, hero, ann)
	checkOthersLoot(t, h, freeLoot("Ann", "#522", 8, 0, *now), freeLoot("Ann", "#2014", 8, 0, *now))
}

// The members may change while the player has the chest closed, and any of them may have
// taken the rest. The party has only Ann here.
func TestFreeChestEmptiedAfterTheMembersChanged(t *testing.T) {
	for name, tt := range map[string]struct {
		before, after []byte
		by            string
	}{
		"nobody":     {ann, ann, "Ann"},
		"Bob left":   {bob, ann, ""},
		"Bob joined": {ann, bob, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h, now := freeParty(t, ann)
			freeWaits(h, hero, tt.before)
			openFree(h, 211)
			closeFree(h)
			freeState(h, chestEmpty, hero, tt.after)
			checkOthersLoot(t, h, freeLoot(tt.by, "#522", 8, 0, *now))
		})
	}
}

// When the time of the party is over, anyone may take what is left.
func TestFreeChestEmptiedByAnyone(t *testing.T) {
	for _, states := range [][]byte{{chestOpen, chestEmpty}, {chestEmpty}} {
		h, _ := freeParty(t, ann)
		openFree(h, 211)
		closeFree(h)
		for _, state := range states {
			freeState(h, state)
		}
		checkOthersLoot(t, h)
	}
}

func TestFreeChestIgnoresOtherItems(t *testing.T) {
	h, _ := freeParty(t, ann)
	openFree(h, 211)
	goneFrom(h, 77) // from the player's bag
	checkOthersLoot(t, h)
}

func TestFreeChestWithoutACharacter(t *testing.T) {
	h := NewAlbionHandler()
	h.party.setLocal(string(hero), false)
	sendEvent(h, events.EventNewLootChest, photon.MapParams{0: int16(partyChestObject), 3: "AVALON_CHEST"})
	freeWaits(h, hero, ann)
	openFree(h, 211)
	goneFrom(h, 211)
	if got := h.OthersLootHistory(); len(got) != 0 {
		t.Errorf("kept %+v", got)
	}
}

// A list that cannot be read is not an empty chest.
func TestFreeChestWithUnreadableSlots(t *testing.T) {
	h, now := freeParty(t, ann)
	openFree(h, 211)
	closeFree(h)
	sendEvent(h, events.EventAttachItemContainer, photon.MapParams{0: int16(partyChestObject), 1: chestID, 3: "cut"})
	checkOthersLoot(t, h)

	openFree(h, 211)
	closeFree(h)
	openFree(h, []byte{}...)
	checkOthersLoot(t, h, freeLoot("Ann", "#522", 8, 0, *now))
}

func TestFreeChestWithOnlyThePartyList(t *testing.T) {
	h, now := freeParty(t, ann)
	delete(h.looting.chests, partyChestObject)
	sendEvent(h, events.EventUpdateLootChest, photon.MapParams{0: int16(partyChestObject), 3: guidList(hero, ann), 5: []byte{}})
	openFree(h, 211)
	goneFrom(h, 211)
	checkOthersLoot(t, h, freeLoot("Ann", "#522", 8, 0, *now))
}

func TestFreeChestTellsItemsApart(t *testing.T) {
	h, now := freeParty(t, ann)
	openFree(h, 211, 213)
	closeFree(h)
	openFree(h, 0, 213)
	checkOthersLoot(t, h, freeLoot("Ann", "#522", 8, 0, *now))
}
