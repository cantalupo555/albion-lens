package handlers

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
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
	wearing := func(member PartyMember, items []string) MemberGear {
		if items == nil {
			return MemberGear{PartyMember: member}
		}
		return MemberGear{PartyMember: member, Items: items, Spells: make([][]GearSpell, gearSlots)}
	}
	me := func(items []string) MemberGear { return wearing(PartyMember{"Hero", true}, items) }
	other := func(name string, items []string) MemberGear { return wearing(PartyMember{Name: name}, items) }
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

func TestPartySpells(t *testing.T) {
	h := NewAlbionHandler()
	hero, ann, stranger := testGUID(1), testGUID(2), testGUID(3)
	// check has the spells of each player by slot, as in "0:QWE 3:R".
	check := func(when string, want ...string) {
		t.Helper()
		var got []string
		for _, m := range h.PartyGear() {
			var slots []string
			for slot, spells := range m.Spells {
				text := ""
				for _, s := range spells {
					if s.Name != "name of "+s.UniqueName {
						t.Errorf("%s: name = %q", when, s.Name)
					}
					text += s.UniqueName
				}
				if text != "" {
					slots = append(slots, string(rune('0'+slot))+":"+text)
				}
			}
			got = append(got, strings.Join(slots, " "))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: spells = %q, want %q", when, got, want)
		}
	}
	wears := []int32{100, 0, 102, 103, 104, 105, 0, 0, 0, 0}
	chosen := []int16{0, 1, 2, 3, 4, 5, 6, 6, 6, 6, 6, 6, 6, 6}
	changes := func(items []int32, spells any) {
		sendEvent(h, events.EventCharacterEquipmentChanged, photon.MapParams{0: int32(10), 2: items, 7: spells})
	}
	describe := func(object, item int32, active, passive any) {
		sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: object, 1: item, 2: int32(1), 9: active, 10: passive})
	}

	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(50), 1: hero, 2: "Hero"})
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(10), 1: "Ann", 7: ann, 40: wears, 43: chosen})
	check("the game was not read", "", "")
	var spells []gamedata.Spell
	for _, name := range strings.Split("QWERDFX", "") {
		spells = append(spells, gamedata.Spell{UniqueName: name, Name: "name of " + name})
	}
	h.LoadGameData(&gamedata.Data{Spells: spells})
	check("Ann comes into sight", "", "0:QWE 2:D 3:R 4:F")
	changes(wears, []int16{2, -1, 7, -1, 4, 5, -1})
	check("other spells, one unknown", "", "0:E 2:D 4:F")
	changes(wears, []int16{1, 2})
	check("a list that is not the spells", "", "0:E 2:D 4:F")

	// The passive ones come only with an inspection, which works from another map.
	inspect := func(guid []byte) {
		describe(80, 100, []int16{0, 1}, []byte{6})
		describe(82, 102, []byte{4}, []byte{})
		describe(83, 103, []int16{3}, []int16{6})
		describe(84, 104, []int16{5}, []byte{6})
		describe(85, 105, nil, []byte{6}) // a bag has no choice
		h.OnResponse(events.OperationGetCharacterEquipment, 0, "", photon.MapParams{0: guid, 1: []int32{80, 0, 82, 83, 84, 85, 0, 0, 0, 0}})
	}
	inspect(stranger)
	inspect(ann)
	check("inspected", "", "0:QWX 2:D 3:RX 4:FX")
	other := []int32{100, 0, 102, 203, 0, 0, 0, 0, 0, 0}
	changes(other, []int16{2, 1, 0, 4, -1, -1})
	check("another chest", "", "0:EWQX 3:D")
	sendEvent(h, events.EventPartyFinderEquipmentSnapshot, photon.MapParams{0: "Ann", 1: []int32{100, 0, 102, 103, 0, 0, 0, 0, 0, 0}})
	check("the finder has no spells", "", "0:EWQX")

	describe(90, 100, []int16{5}, []byte{6})
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(50), 1: hero, 2: "Hero", 52: []int32{90, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
	check("the player on a new map", "0:FX", "0:EWQX")
	h.OnResponse(events.OperationGetCharacterEquipment, 0, "", photon.MapParams{0: ann, 1: []int32{90}})
	check("a list that is not the equipment", "0:FX", "0:EWQX")
	if len(h.gear) != 2 {
		t.Errorf("gear of %d players, want 2", len(h.gear))
	}
}

// The app starts in the middle of a map, and the player chooses other spells.
func TestOwnGearFromASpellChange(t *testing.T) {
	hero, ann := testGUID(1), testGUID(2)
	var h *AlbionHandler
	now := fameDay1
	var spells []gamedata.Spell
	for _, name := range strings.Split("-QWERDFXY", "") {
		spells = append(spells, gamedata.Spell{UniqueName: name})
	}
	start := func() {
		h = NewAlbionHandler()
		h.nowFunc = func() time.Time { return now }
		h.LoadGameData(&gamedata.Data{Spells: spells})
		sendEvent(h, events.EventPartyFinderUpdate, photon.MapParams{1: byte(1), 2: hero, 4: "Hero", 5: []string{"Hero", "Ann"}})
		h.setLocalIdentity("Hero", string(hero))
	}
	asks := func(object int32, active bool, spell int16) {
		params := photon.MapParams{0: object, 3: spell, events.ParamOperationCode: int16(events.OperationChangeEquipmentSpell)}
		if active {
			params[1] = true
		}
		h.OnRequest(byte(events.OperationChangeEquipmentSpell&0xff), params)
	}
	look := func(object, weapon int32, q int16) {
		sendEvent(h, events.EventCharacterEquipmentChanged, photon.MapParams{
			0: object, 2: []int32{weapon, 0, 0, 103, 0, 0, 0, 0, 0, 0}, 7: []int16{q, 3, 4, 5, -1, -1, -1},
		})
	}
	item := func(object, item int32, passive byte) {
		sendEvent(h, events.EventNewEquipmentItem, photon.MapParams{0: object, 1: item, 2: int32(1), 9: []int16{1, 3, 4}, 10: []byte{passive}})
	}
	check := func(when, want string) {
		t.Helper()
		got := ""
		if m := h.PartyGear()[0]; m.Items != nil {
			got = m.Items[0] + " "
			for _, slot := range m.Spells {
				for _, s := range slot {
					got += s.UniqueName
				}
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}

	start()
	look(50, 100, 1)
	check("nobody asked", "")
	asks(70, true, 1)
	look(60, 200, 2)
	check("someone near has other spells", "")
	sendEvent(h, events.EventNewCharacter, photon.MapParams{0: int32(60), 1: "Stranger", 7: ann})
	look(60, 200, 1)
	check("someone who the game described", "")
	if h.localObject != 0 {
		t.Errorf("the player is number %d, who is someone else", h.localObject)
	}
	now = now.Add(spellAnswerWait)
	look(50, 100, 1)
	check("too late", "")
	asks(70, false, 1)
	look(62, 200, 1)
	check("a passive one has no answer", "")
	asks(70, true, 1)
	item(70, 100, 7)
	item(71, 100, 8) // another one, such as in the bag
	look(50, 100, 1)
	check("the player has the spell", "#100 QERXD")
	look(50, 100, 2)
	check("another spell", "#100 WERXD")
	asks(70, true, 2)
	look(61, 300, 2)
	check("someone else has the same spell", "#100 WERXD")
	asks(70, false, 8)
	item(70, 100, 8)
	check("another passive one", "#100 WERYD")
	now = now.Add(spellAnswerWait)
	item(70, 100, 7)
	check("described long after", "#100 WERYD")
	look(50, 101, 2)
	check("another weapon", "#101 WERD")
	look(50, 100, 2)
	check("the first weapon again", "#100 WERYD")
	sendEvent(h, events.EventCharacterEquipmentChanged, photon.MapParams{
		0: int32(50), 2: []int32{100, 0, 102, 103, 104, 0, 0, 0, 0, 0}, 7: []int16{2, 3, 4, 5, 1, 6, -1},
	})
	for i, passive := range []byte{7, 8, 7} { // of the head, chest and shoes
		object := int32(72 + i)
		asks(object, false, int16(passive))
		item(object, object+30, passive)
	}
	check("passive ones of the armor", "#100 WERY"+"QX"+"DY"+"FX")

	// A new map tells all of it.
	item(80, 100, 7)
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(51), 1: hero, 2: "Hero", 52: []int32{80, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
	check("a new map", "#100 QERX")
	look(51, 100, 2)
	check("the choices of the last map are old", "#100 WERXD")

	start()
	asks(0, true, 0)
	look(50, 100, 0)
	check("a request without a spell", "")
	asks(70, true, 1)
	look(0, 100, 1)
	check("nobody", "")
	asks(70, false, 7)
	item(70, 100, 7) // before the app knows what the player wears
	item(70, 0, 7)
	check("only the item", "")
}

func TestPartyItemPower(t *testing.T) {
	h := NewAlbionHandler()
	now := fameDay1
	h.nowFunc = func() time.Time { return now }
	hero, ann, stranger := testGUID(1), testGUID(2), testGUID(3)
	check := func(when string, want ...ItemPower) {
		t.Helper()
		var got []ItemPower
		for _, m := range h.PartyGear() {
			got = append(got, m.Power)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: power = %v, want %v", when, got, want)
		}
	}
	finder := func(own byte, names []string, power any) {
		now = now.Add(time.Minute)
		sendEvent(h, events.EventPartyFinderUpdate, photon.MapParams{1: own, 2: hero, 4: "Hero", 5: names, 10: power})
	}
	inspect := func(guid []byte, objects []int32, power any) {
		now = now.Add(time.Minute)
		h.OnResponse(events.OperationGetCharacterEquipment, 0, "", photon.MapParams{0: guid, 1: objects, 3: power})
	}
	unknown := ItemPower{}
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(50), 1: hero, 2: "Hero"})
	sendEvent(h, events.EventPartyJoined, photon.MapParams{8: guidList(hero, ann), 9: []string{"Hero", "Ann"}})
	check("nothing told it", unknown, unknown)
	unnamed := testGUID(4)
	sendEvent(h, events.EventPartyPlayerJoined, photon.MapParams{1: unnamed})
	inspect(unnamed, make([]int32, 10), float32(900)) // it would show for all without a name
	check("a member without a name", unknown, unknown, unknown)
	sendEvent(h, events.EventPartyPlayerLeft, photon.MapParams{1: unnamed})

	finder(1, []string{"Ann", "", "Hero", "Bob"}, []float32{1000.5, 7, 1200, 0})
	first := now
	check("the finder", ItemPower{1200, first}, ItemPower{1000.5, first}, unknown)
	finder(1, []string{"Ann", "Hero", "Bob"}, []float32{0, 0, 1300})
	bob := ItemPower{1300, now}
	check("the finder knows one", ItemPower{1200, first}, ItemPower{1000.5, first}, bob)
	finder(0, []string{"Ann", "Hero", "Bob"}, []float32{5, 5, 5})
	finder(1, []string{"Ann", "Hero", "Bob"}, []float32{5, 5})
	finder(1, []string{"Ann", "Hero", "Bob"}, nil)
	inspect(stranger, make([]int32, 10), float32(9))
	inspect(ann, make([]int32, 10), nil)
	check("nothing about the party", ItemPower{1200, first}, ItemPower{1000.5, first}, bob)
	inspect(ann, []int32{99}, float32(1100)) // the items are not known, but the power is
	inspected := ItemPower{1100, now}
	check("Ann was inspected", ItemPower{1200, first}, inspected, bob)

	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{0: int32(51), 1: hero, 2: "Hero"})
	check("a new map", ItemPower{1200, first}, inspected, bob)
	finder(1, []string{"Ann", "Hero"}, []float32{0, 0})
	check("Bob left", ItemPower{1200, first}, inspected)
	if len(h.itemPower) != 2 {
		t.Errorf("power of %d players, want 2", len(h.itemPower))
	}
	sendEvent(h, events.EventPartyDisbanded, photon.MapParams{})
	if len(h.itemPower) != 0 {
		t.Errorf("power of %d players without a party", len(h.itemPower))
	}
}

func TestFloats(t *testing.T) {
	for _, tt := range []struct {
		value any
		want  []float64
	}{
		{float32(1.5), []float64{1.5}},
		{2.5, []float64{2.5}},
		{[]float32{1.5, 0}, []float64{1.5, 0}},
		{[]float64{2.5}, []float64{2.5}},
		{[]interface{}{float32(1.5), "x", 3.5}, []float64{1.5, 0, 3.5}},
		{"x", nil},
		{nil, nil},
	} {
		if got := floats(photon.MapParams{3: tt.value}, 3); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%v = %v, want %v", tt.value, got, tt.want)
		}
	}
	if got := floats(nil, 3); got != nil {
		t.Errorf("without parameters = %v", got)
	}
}
