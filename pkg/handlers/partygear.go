package handlers

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// gearSlots is how many items the game lists for a character: main hand, off hand, head,
// chest, shoes, bag, cape, mount, potion and food.
const gearSlots = 10

// MemberGear is what one player of the party wears.
type MemberGear struct {
	PartyMember
	// Items has the unique names by slot, in the order of the game and empty for an empty
	// slot. It is nil until the game described the player.
	Items []string
	// Spells has the spells that the player chose in the weapon and in the armor pieces, by
	// the same slots. A slot has none until the game told them.
	Spells [][]GearSpell
	// Power is 0 until the game told it.
	Power ItemPower
}

// ItemPower is the average item power of a player, as the game worked it out when the
// player opened the party finder or inspected them. It does not follow later changes.
type ItemPower struct {
	Value  float64
	ReadAt time.Time
}

// GearSpell is a spell of an item.
type GearSpell struct {
	UniqueName string
	Name       string // the English name, empty when the game has none
}

// outfit is what a player wears, by slot.
type outfit struct {
	items           [gearSlots]int64
	active, passive slotSpells
}

// slotSpells has the numbers of the spells of each slot. It is nil when the game did not
// tell them.
type slotSpells map[int][]int64

// spellSlots are the slots where the player chooses spells.
var spellSlots = []int{0, 2, 3, 4}

// activeSpells reads the list that comes with the look of a character: the three of the
// weapon, and those of the chest, head and shoes. The others are not of these slots.
func activeSpells(list []int64) slotSpells {
	order := []int{0, 0, 0, 3, 2, 4}
	if len(list) < len(order) {
		return nil
	}
	out := make(slotSpells)
	for i, slot := range order {
		out[slot] = append(out[slot], list[i])
	}
	return out
}

// PartyGear returns what the players of the party wear, in the order of Party.
func (h *AlbionHandler) PartyGear() []MemberGear {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	var out []MemberGear
	for _, e := range h.partyLocked() {
		m := MemberGear{PartyMember: e.PartyMember, Power: h.itemPower[e.Name]}
		if worn, ok := h.gearOf(e); ok {
			m.Items, m.Spells = make([]string, gearSlots), make([][]GearSpell, gearSlots)
			for i, item := range worn.items {
				if item > 0 {
					m.Items[i] = h.uniqueName(item)
					m.Spells[i] = append(h.gearSpells(worn.active[i]), h.gearSpells(worn.passive[i])...)
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// gearSpells names the spells that the installed game has. The game sends -1 for none.
func (h *AlbionHandler) gearSpells(numbers []int64) (out []GearSpell) {
	known := h.spells.Load()
	if known == nil {
		return nil
	}
	for _, n := range numbers {
		if n >= 0 && n < int64(len(*known)) {
			out = append(out, GearSpell(((*known)[n])))
		}
	}
	return out
}

// gearOf returns what one player of the party wears. The caller holds fameMu.
func (h *AlbionHandler) gearOf(e partyEntry) (worn outfit, ok bool) {
	if worn, ok = h.gear[e.key]; !ok { // from before the user id was known
		worn, ok = h.gear[nameKey(e.Name)]
	}
	return worn, ok
}

// setGear keeps what the local player or a member of the party wears, by the key of
// fighterOf. That of anyone else is never kept. Spells that this message did not tell stay
// while the item is the same. The caller holds fameMu.
func (h *AlbionHandler) setGear(key string, worn outfit) {
	last := h.gear[key]
	keep := func(now, before slotSpells) slotSpells {
		if now != nil {
			return now
		}
		same := make(slotSpells)
		for slot, spells := range before {
			if worn.items[slot] == last.items[slot] {
				same[slot] = spells
			}
		}
		return same
	}
	worn.active, worn.passive = keep(worn.active, last.active), keep(worn.passive, last.passive)
	if h.gear == nil {
		h.gear = make(map[string]outfit)
	}
	h.gear[key] = worn
}

// choseSpells follows the spells of an item of the local player, which the game describes
// again after each choice. The caller holds fameMu.
func (h *AlbionHandler) choseSpells(s itemStack) {
	if h.ownPassive == nil {
		h.ownPassive = make(map[int64][]int64)
	}
	h.ownPassive[s.item] = s.passive
	h.addOwnPassive()
}

// addOwnPassive completes the gear of the local player, since the look of a character has
// no passive spells. The caller holds fameMu.
func (h *AlbionHandler) addOwnPassive() {
	worn := h.gear[localFighter]
	for _, slot := range spellSlots {
		if passive, ok := h.ownPassive[worn.items[slot]]; ok && worn.passive != nil {
			worn.passive[slot] = passive
		}
	}
}

// setLook is setGear for the lists that come with the look of a character.
func (h *AlbionHandler) setLook(key string, items, spells []int64) {
	if len(items) == gearSlots {
		h.setGear(key, outfit{items: [gearSlots]int64(items), active: activeSpells(spells)})
		if key == localFighter {
			h.addOwnPassive()
		}
	}
}

// setItemPower keeps the item power of a member of the party. The finder has 0 for those
// that it does not know, which says nothing. The caller holds fameMu.
func (h *AlbionHandler) setItemPower(name string, value float64) {
	if name == "" || !(value > 0) {
		return
	}
	if h.itemPower == nil {
		h.itemPower = make(map[string]ItemPower)
	}
	h.itemPower[name] = ItemPower{Value: value, ReadAt: h.nowFunc()}
}

// forgetGear drops what those who are no longer in the party wear. What was kept by name
// goes to the user id once it is known. The caller holds fameMu.
func (h *AlbionHandler) forgetGear() {
	for guid, name := range h.party.members {
		worn, ok := h.gear[nameKey(name)]
		if _, newer := h.gear[guid]; ok && !newer && name != "" {
			h.gear[guid] = worn
		}
	}
	maps.DeleteFunc(h.gear, func(key string, _ outfit) bool {
		name, byName := strings.CutPrefix(key, nameKey(""))
		if byName {
			return !slices.Contains(h.party.named, name)
		}
		return key != localFighter && !h.party.isMember(key)
	})
	party := h.partyLocked()
	maps.DeleteFunc(h.itemPower, func(name string, _ ItemPower) bool {
		return !slices.ContainsFunc(party, func(e partyEntry) bool { return e.Name == name })
	})
}

// handleInspect keeps what a member of the party wears when the player inspects them in
// the game: [0] has the user id, [1] the objects of the equipment and [3] the average item
// power. The app never asks for it by itself, and ignores those outside the party.
func (h *AlbionHandler) handleInspect(params photon.Params) {
	guid := getGUID(params, 0)
	worn, known := h.equipment(numbers(params, 1))
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if !h.party.isMember(guid) {
		return
	}
	if known {
		h.setGear(guid, worn)
	}
	if power := floats(params, 3); len(power) == 1 {
		h.setItemPower(h.party.members[guid], power[0])
	}
}

// handleFinderEquipment keeps what a member of the party, or the local player, wears when
// the player opens it in the party finder of the game: [0] has the name and [1] the items.
// It works for members on other maps. Players of other parties are there too, and ignored.
func (h *AlbionHandler) handleFinderEquipment(params photon.Params) {
	name := getString(params, 0)
	if name == "" {
		return // it would match a member whose name is not known
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	for _, e := range h.partyLocked() {
		if e.Name == name {
			h.setLook(e.key, numbers(params, 1), nil) // it has no spells
			return
		}
	}
}

// equipment returns what a list of objects is. The game describes them right before it, with
// their spells. It is not known when one was not described, or without a slot for each.
func (h *AlbionHandler) equipment(objects []int64) (worn outfit, known bool) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	worn.active, worn.passive = make(slotSpells), make(slotSpells)
	known = len(objects) == gearSlots
	for i, object := range objects[:min(len(objects), gearSlots)] {
		stack := h.looting.stacks[object]
		if object > 0 && stack.item == 0 {
			known = false
		}
		worn.items[i] = stack.item
		if slices.Contains(spellSlots, i) {
			worn.active[i], worn.passive[i] = stack.active, stack.passive
		}
	}
	return worn, known
}
