package handlers

import (
	"reflect"
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func TestPartyGear(t *testing.T) {
	h := NewAlbionHandler()
	hero, ann, bob, stranger := testGUID(1), testGUID(2), testGUID(3), testGUID(4)
	wears := func(first int32) []int32 { return []int32{first, 0, 0, 0, 0, 0, 0, 0, 0, 9} }
	items := func(first string) []string { return []string{first, "", "", "", "", "", "", "", "", "#9"} }
	sees := func(object int32, guid []byte, name string, first int32) {
		sendEvent(h, events.EventNewCharacter, photon.MapParams{0: object, 1: name, 7: guid, 40: wears(first)})
	}
	changes := func(object int32, gear any) {
		sendEvent(h, events.EventCharacterEquipmentChanged, photon.MapParams{0: object, 2: gear})
	}
	check := func(when string, want ...MemberGear) {
		t.Helper()
		if got := h.PartyGear(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: gear = %+v, want %+v", when, got, want)
		}
		for key := range h.gear {
			if key != localFighter && !h.party.isMember(key) {
				t.Errorf("%s: kept what someone outside the party wears", when)
			}
		}
	}
	me := func(items []string) MemberGear { return MemberGear{PartyMember{"Hero", true}, items} }
	other := func(name string, items []string) MemberGear { return MemberGear{PartyMember{Name: name}, items} }
	join := func(name string, guid []byte, objects ...int32) {
		params := photon.MapParams{0: int32(50), 1: guid, 2: name}
		if objects != nil {
			params[52] = objects
		}
		h.OnResponse(events.OperationJoin, 0, "", params)
	}

	join("Hero", hero)
	sees(10, ann, "Ann", 100)
	sees(11, stranger, "Stranger", 200)
	check("alone")
	party := func(guids ...[]byte) {
		sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(guids...), 9: []string{"Hero", "Ann", "Bob"}[:len(guids)]})
	}
	party(hero, ann, bob)
	check("described before the party", me(nil), other("Ann", nil), other("Bob", nil))

	sees(12, bob, "Bob", 300)
	changes(10, wears(101))
	changes(11, wears(201))
	check("the party is known", me(nil), other("Ann", items("#101")), other("Bob", items("#300")))
	changes(10, []int32{5})
	changes(10, nil)
	check("a list that is not the gear", me(nil), other("Ann", items("#101")), other("Bob", items("#300")))
	changes(50, wears(1))
	check("the player changes", me(items("#1")), other("Ann", items("#101")), other("Bob", items("#300")))

	// A new map has the player's own by object.
	objects := []int32{70, 0, 0, 0, 0, 0, 0, 0, 0, 79}
	describe := func(object, item int32) {
		sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: object, 1: item, 2: int32(1)})
	}
	describe(70, 2)
	join("Hero", hero, objects...)
	check("one object is not described", me(items("#1")), other("Ann", items("#101")), other("Bob", items("#300")))
	describe(70, 2)
	describe(79, 9)
	join("Hero", hero, objects...)
	check("after a map change", me(items("#2")), other("Ann", items("#101")), other("Bob", items("#300")))

	// The game describes the objects right before it answers an inspection.
	inspect := func(guid []byte, objects ...int32) {
		h.OnResponse(events.OperationGetCharacterEquipment, 0, "", photon.MapParams{0: guid, 1: objects})
	}
	describe(80, 102)
	describe(89, 9)
	inspect(ann, 80, 0, 0, 0, 0, 0, 0, 0, 0, 88)
	inspect(stranger, 80, 0, 0, 0, 0, 0, 0, 0, 0, 89)
	inspect(hero, 80, 0, 0, 0, 0, 0, 0, 0, 0, 89)
	inspect(nil)
	check("nothing new", me(items("#2")), other("Ann", items("#101")), other("Bob", items("#300")))
	inspect(ann, 80, 0, 0, 0, 0, 0, 0, 0, 0, 89)
	check("Ann was inspected", me(items("#2")), other("Ann", items("#102")), other("Bob", items("#300")))

	finder := func(name string, first int32) {
		sendEvent(h, events.EventPartyFinderEquipmentSnapshot, photon.MapParams{0: name, 1: wears(first)})
	}
	unnamed := testGUID(5)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: unnamed})
	finder("Stranger", 400)
	finder("", 400)
	check("nobody of the party in the finder", me(items("#2")), other("Ann", items("#102")), other("Bob", items("#300")), other("", nil))
	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: unnamed})
	finder("Ann", 103)
	finder("Hero", 3)
	check("opened in the finder", me(items("#3")), other("Ann", items("#103")), other("Bob", items("#300")))

	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: bob})
	check("Bob left", me(items("#3")), other("Ann", items("#103")))
	party(hero, bob)
	check("another party", me(items("#3")), other("Ann", nil))
	sees(12, bob, "Bob", 300)
	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
	check("no party")
	if len(h.gear) != 1 {
		t.Errorf("gear of %d players without a party, want only the player's own", len(h.gear))
	}

	party(hero, bob)
	join("Hero", hero) // the list of a party stays only until the next map
	sees(12, bob, "Bob", 300)
	if len(h.gear) != 2 {
		t.Errorf("gear of %d players, want 2", len(h.gear))
	}
	join("Other", ann)
	if len(h.gear) != 0 {
		t.Error("another character has the gear of the last one")
	}
}
