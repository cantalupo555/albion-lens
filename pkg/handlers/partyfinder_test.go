package handlers

import (
	"slices"
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func TestPartyFromFinder(t *testing.T) {
	hero, ann, bob, cid := testGUID(1), testGUID(2), testGUID(3), testGUID(4)
	var h *AlbionHandler
	finder := func(own byte, leader []byte, names ...string) {
		sendEvent(h, events.EventPartyFinderUpdate, photon.MapParams{1: own, 2: leader, 4: names[0], 5: names})
	}
	wears := func(first int32) []int32 { return []int32{first, 0, 0, 0, 0, 0, 0, 0, 0, 0} }
	opens := func(name string, first int32) {
		sendEvent(h, events.EventPartyFinderEquipmentSnapshot, photon.MapParams{0: name, 1: wears(first)})
	}
	sees := func(guid []byte, name string) {
		sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(10), 1: name, 7: guid})
	}
	asks := func(name string) {
		h.OnRequest(byte(events.OperationGetPartyMemberCluster&0xff), photon.MapParams{0: name, events.ParamOperationCode: int16(events.OperationGetPartyMemberCluster)})
	}
	leaves := func(guid []byte) { sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: guid}) }
	check := func(when string, want ...string) {
		t.Helper()
		var got []string
		for _, m := range h.PartyGear() {
			text := m.Name
			if m.Self {
				text += "*"
			}
			if m.Items != nil {
				text += m.Items[0]
			}
			got = append(got, text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: party = %q, want %q", when, got, want)
		}
	}
	// start is a map that loads for a player who was already in a party led by leader.
	start := func(leader []byte) {
		h = NewAlbionHandler()
		joinLocal(h, "Hero", hero)
		sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: leader})
	}

	start(hero)
	check("only the leader is told, and it is the player")
	unknown := func(want bool) {
		t.Helper()
		if got := h.PartyUnknown(); got != want {
			t.Errorf("party unknown = %v, want %v", got, want)
		}
	}
	unknown(true)
	finder(0, ann, "Ann", "Bob")
	finder(1, ann, "Ann", "Bob")
	check("the party of others")
	finder(1, hero, "Hero", "Bob", "Ann")
	check("own party", "Hero*", "Ann", "Bob")
	unknown(false)
	finder(1, hero, "", "")
	check("a list without names", "Hero*", "Ann", "Bob")
	leaves(hero)
	check("the player left")
	asks("Bob")
	finder(1, hero, "Hero", "", "Bob", "Ann")
	check("one name is empty", "Hero*", "Ann", "Bob")
	opens("Ann", 5)
	opens("Hero", 6)
	opens("Stranger", 7)
	finder(1, hero, "Hero", "Bob", "Ann") // the game sends it many times
	check("equipment opened", "Hero*#6", "Ann#5", "Bob")
	sees(ann, "Ann")
	sees(cid, "Stranger")
	check("the user id is known later", "Hero*#6", "Ann#5", "Bob")
	if !h.party.isMember(string(ann)) || h.party.isMember(string(cid)) {
		t.Error("want Ann as a member by user id, and not the stranger")
	}
	leaves(ann)
	check("Ann left", "Hero*#6", "Bob")
	finder(1, hero, "Hero", "Bob", "Ann")
	check("Ann is back", "Hero*#6", "Ann", "Bob")
	opens("Bob", 8)
	leaves(bob) // nobody told who has this user id
	check("someone unknown left", "Hero*#6", "Ann")
	if len(h.gear) != 1 {
		t.Errorf("gear of %d players, want only the player's own", len(h.gear))
	}
	finder(1, hero, "Hero", "Bob")
	check("the list has no Ann", "Hero*#6", "Bob")
	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
	check("disbanded")
	unknown(false)

	start(ann)
	check("another player leads", "Hero*", "")
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: bob})
	finder(1, ann, "Ann", "Hero", "Bob")
	check("nobody shows twice", "Hero*", "Ann", "Bob")
	if h.party.name(string(ann)) != "Ann" {
		t.Error("the leader's user id has no name")
	}
	if !h.party.isMember(string(bob)) {
		t.Error("the finder dropped a member whose name was not known")
	}
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: cid})
	check("one more without a name", "Hero*", "Ann", "Bob", "")
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: cid, 2: "Cid"})
	check("one joins", "Hero*", "Ann", "Bob", "Cid")
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, cid), 9: []string{"Hero", "Cid"}})
	check("another party", "Hero*", "Cid")

	start(hero)
	asks("Ann")
	asks("Ann")
	asks("")
	check("the game asks about a member", "Hero*", "Ann")
	if len(h.party.named) != 1 {
		t.Errorf("named = %q, want Ann once", h.party.named)
	}
	sees(ann, "Ann")
	if !h.party.isMember(string(ann)) {
		t.Error("the game asked about Ann before she was seen")
	}
	start(ann)
	asks("Ann")
	check("the game asks about the leader", "Hero*", "Ann")
	// Who came to the player's map is not who the game asks about.
	start(hero)
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: bob})
	asks("Ann")
	check("one on the map and one on another", "Hero*", "Ann", "")
	finder(1, hero, "Hero", "Ann", "Bob")
	check("the finder has both", "Hero*", "Ann", "Bob")
	leaves(bob)
	check("one without a name left, who can be any of them")
	unknown(true) // so the page points to the finder, which has who stayed
	finder(1, hero, "Hero", "Ann")
	check("the finder tells who stayed", "Hero*", "Ann")
	start(hero)
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: bob})
	finder(1, hero, "Hero", "Ann", "Bob")
	leaves(bob)
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: cid})
	asks("Ann")
	check("again one on the map and one on another", "Hero*", "Ann", "")
	start(hero)
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: guidList(hero, bob)})
	asks("Ann")
	check("the map lists one, and another is elsewhere", "Hero*", "Ann", "")
	start(ann)
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: ann})
	leaves(ann)
	sendEvent(h, events.EventPartyOnClusterPartyJoined, photon.MapParams{0: ann})
	asks("Ann")
	check("was on the map before leaving", "Hero*", "Ann")

	start(hero)
	finder(1, hero, "Hero", "Ann", "Bob")
	opens("Ann", 5)
	finder(1, hero, "Hero", "Bob")
	finder(1, hero, "Hero", "Ann", "Bob")
	check("back without the old equipment", "Hero*", "Ann", "Bob")
	start(hero)
	sendEvent(h, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: ann, 4: "Ann", 5: []string{"Hero", "Bob"}})
	check("a leader who is not in the list", "Hero*", "Bob")
	start(hero)
	sees(bob, "Bob")
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(7), 1: hero, 2: "Hero", 8: "3206"})
	h.party.changeMap()
	finder(1, hero, "Hero", "Bob")
	if !h.party.isMember(string(bob)) {
		t.Error("Bob was seen on the previous map")
	}

	// A party list with user ids comes after equipment that was kept by name.
	start(hero)
	finder(1, hero, "Hero", "Ann", "Bob")
	opens("Ann", 5)
	opens("Bob", 8)
	opens("", 9)
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
	check("the list has Ann, with what she wears", "Hero*", "Ann#5")
	if len(h.gear) != 1 {
		t.Errorf("gear of %d players, want only that of Ann", len(h.gear))
	}

	start(hero)
	finder(1, hero, "Hero", "Ann")
	opens("Ann", 5)
	sees(ann, "Ann")
	opens("Ann", 6)
	finder(1, hero, "Hero", "Ann")
	check("the newest equipment stays", "Hero*", "Ann#6")

	start(hero)
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: bob})
	opens("", 9)
	asks("Ann")
	check("equipment without a name", "Hero*", "Ann", "")
	h.party.changeMap()
	check("another map, so the one without a name can be Ann", "Hero*", "Ann")

	start(hero)
	sees(bob, "Bob")
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: bob})
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, cid), 9: []string{"Hero", "Cid"}})
	sendEvent(h, events.EventPartySetRoleFlag, photon.MapParams{1: cid})
	finder(1, hero, "Hero", "Ann")
	if h.party.near[string(cid)] || h.party.listed[string(cid)] {
		t.Error("the finder has no Cid, who is still kept")
	}

	start(hero)
	sees(bob, "Bob")
	asks("Bob")
	if !h.party.isMember(string(bob)) {
		t.Error("the game asked about Bob, who was seen before")
	}

	start(hero)
	sees(bob, "Bob")
	finder(1, hero, "Hero", "Bob")
	if !h.party.isMember(string(bob)) {
		t.Error("Bob was seen before, so the user id is known")
	}
	finder(1, hero, "Hero", "Ann")
	joinLocal(h, "Hero", hero)
	check("the same player on another map", "Hero*", "Ann")
	joinLocal(h, "Other", cid)
	check("another character")
	finder(1, cid, "Other", "Ann")
	joinLocal(h, "Third", nil)
	check("another character without a user id")

	h = NewAlbionHandler()
	finder(0, bob, "Bob", "Cid")
	check("others, and the player is not known yet")
	finder(1, ann, "Ann", "Hero")
	check("the player is not known yet", "Ann", "Hero")
	finder(1, ann, "", "")
	check("a list without names, and the player is not known", "Ann", "Hero")
}
