package handlers

import (
	"maps"
	"slices"
	"strings"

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
}

// PartyGear returns what the players of the party wear, in the order of Party.
func (h *AlbionHandler) PartyGear() []MemberGear {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	var out []MemberGear
	for _, e := range h.partyLocked() {
		m := MemberGear{PartyMember: e.PartyMember}
		if items, ok := h.gearOf(e); ok {
			m.Items = make([]string, gearSlots)
			for i, item := range items {
				if item > 0 {
					m.Items[i] = h.uniqueName(item)
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// gearOf returns what one player of the party wears. The caller holds fameMu.
func (h *AlbionHandler) gearOf(e partyEntry) (items [gearSlots]int64, ok bool) {
	if items, ok = h.gear[e.key]; !ok { // from before the user id was known
		items, ok = h.gear[nameKey(e.Name)]
	}
	return items, ok
}

// setGear keeps what the local player or a member of the party wears, by the key of
// fighterOf. That of anyone else is never kept. The caller holds fameMu.
func (h *AlbionHandler) setGear(key string, items []int64) {
	if len(items) != gearSlots {
		return
	}
	if h.gear == nil {
		h.gear = make(map[string][gearSlots]int64)
	}
	h.gear[key] = [gearSlots]int64(items)
}

// forgetGear drops what those who are no longer in the party wear. What was kept by name
// goes to the user id once it is known. The caller holds fameMu.
func (h *AlbionHandler) forgetGear() {
	for guid, name := range h.party.members {
		items, ok := h.gear[nameKey(name)]
		if _, newer := h.gear[guid]; ok && !newer && name != "" {
			h.gear[guid] = items
		}
	}
	maps.DeleteFunc(h.gear, func(key string, _ [gearSlots]int64) bool {
		name, byName := strings.CutPrefix(key, nameKey(""))
		if byName {
			return !slices.Contains(h.party.named, name)
		}
		return key != localFighter && !h.party.isMember(key)
	})
}

// handleInspect keeps what a member of the party wears when the player inspects them in
// the game: [0] has the user id and [1] the objects of the equipment. The app never asks
// for it by itself, and ignores those outside the party.
func (h *AlbionHandler) handleInspect(params photon.Params) {
	guid := getGUID(params, 0)
	items, known := h.equipment(numbers(params, 1))
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if known && h.party.isMember(guid) {
		h.setGear(guid, items)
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
			h.setGear(e.key, numbers(params, 1))
			return
		}
	}
}

// equipment returns the items of a list of objects. The game describes them right before
// it. An object that was not described gives 0, and known tells whether there was none.
func (h *AlbionHandler) equipment(objects []int64) (items []int64, known bool) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	known = true
	for _, object := range objects {
		item := h.looting.stacks[object].item
		if object > 0 && item == 0 {
			known = false
		}
		items = append(items, item)
	}
	return items, known
}
