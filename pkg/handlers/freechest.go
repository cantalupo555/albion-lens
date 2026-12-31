package handlers

import "slices"

// The leader of a party can let everyone take anything from its chests. Nothing is
// reserved then: the player sees all the items, and the game tells which ones leave while
// the chest is open, but not who took them.

// openFreeLocked books what left a chest since the player closed it. It compares the
// items and not their objects, which may have other numbers now. The caller holds fameMu.
func (h *AlbionHandler) openFreeLocked(bag *openBag) {
	before := bag.free.left
	bag.free.left = nil
	if bag.slots == nil {
		return
	}
	now := h.stacksLocked(bag)
	if len(now) != len(slices.DeleteFunc(slices.Clone(bag.slots), func(object int64) bool { return object == 0 })) {
		return // something in it was not described, and would look taken
	}
	var gone []itemStack
	for _, s := range before {
		for i := range now {
			if now[i].item == s.item && now[i].quality == s.quality {
				same := min(s.amount, now[i].amount)
				s.amount -= same
				now[i].amount -= same
			}
		}
		if s.amount > 0 {
			gone = append(gone, s)
		}
	}
	h.bookFreeLocked(bag, gone)
}

// emptyFreeLocked books what the chest still had when the player closed it, now that the
// game tells that it is empty. Only the party could take it. The caller holds fameMu.
func (h *AlbionHandler) emptyFreeLocked(c *partyChest, object int64) {
	gone := c.left
	c.left = nil
	h.bookFreeLocked(&openBag{from: h.looting.sources[object], free: c}, gone)
}

// stacksLocked returns the known stacks that are in the bag. The caller holds fameMu.
func (h *AlbionHandler) stacksLocked(bag *openBag) []itemStack {
	var stacks []itemStack
	for _, object := range bag.slots {
		if s, ok := h.looting.stacks[object]; ok && object != 0 {
			stacks = append(stacks, s)
		}
	}
	return stacks
}

// takeFreeLocked books a stack that someone else took while the player had the chest
// open. The player's own are no longer in the slots. The caller holds fameMu.
func (h *AlbionHandler) takeFreeLocked(bag *openBag, object int64) {
	i := slices.Index(bag.slots, object)
	if bag.free == nil || object == 0 || i < 0 {
		return
	}
	bag.slots[i] = 0
	if s, ok := h.looting.stacks[object]; ok {
		h.bookFreeLocked(bag, []itemStack{s})
	}
}

// bookFreeLocked books what the others took. Any member of the party may take from the
// chest, also one who came later, so there is a name only in a party of two. The caller
// holds fameMu.
func (h *AlbionHandler) bookFreeLocked(bag *openBag, stacks []itemStack) {
	character := h.GetLocalPlayer()
	if character == "" {
		return
	}
	others := make(map[string]bool)
	for _, guid := range bag.free.waiting {
		others[guid] = true
	}
	for guid := range h.party.members {
		if guid != h.party.localGUID {
			others[guid] = true
		}
	}
	by := ""
	if len(others) == 1 {
		for guid := range others {
			by = h.party.resolveName(guid, bag.free.names[guid])
		}
	}
	guild := h.players.get(by)
	for _, s := range stacks {
		if s.amount <= 0 {
			continue
		}
		h.countOthersLoot(s.amount, s.amount*s.value)
		h.othersLoot.add(character, Loot{
			By: by, ByGuild: guild.guild, ByAlliance: guild.alliance, Party: by == "",
			Item: h.uniqueName(s.item), Quality: s.quality, From: bag.from,
			Map: h.GetCurrentZone().ClusterIndex, First: h.nowFunc(),
			Amount: s.amount, Value: s.amount * s.value,
		})
	}
}
