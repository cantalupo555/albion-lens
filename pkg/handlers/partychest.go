package handlers

import (
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// togetherWindow is how close two messages are when the game sends them for the same
// action. In a recording they had the same millisecond, and the ones of different
// actions were at least 400 ms apart.
const togetherWindow = 100 * time.Millisecond

// chestShare is what a chest still reserves for the other members, by type of item.
type chestShare struct {
	item, quality, amount, value int64 // value is of one, in ten-thousandths of silver
	equipment                    bool  // other kinds have a quality that means nothing
}

// partyChest follows a chest that gives each member of the party a share. The game tells
// what leaves it only while the player has it open, and never who took it. It also tells
// who has not finished yet, which is enough when only one member could have done it.
type partyChest struct {
	waiting []string          // user ids of the other members who have not finished
	names   map[string]string // of the members seen here, who may leave the party later
	shares  []chestShare
	// missed has who could have taken what left since the last message about the
	// shares, as while the player has the chest closed.
	missed []string
	// undecided is what left last, until the game had time to tell who finished with it.
	undecided   []Loot
	undecidedAt time.Time
	character   string // whose loot history has undecided
	// left is what the chest had when the player closed it, if nothing was reserved.
	left []itemStack
}

// handleUpdateLootChest keeps who has a share of the chest [0]: [3] has everyone who had
// one and [5] who has not finished. A member who finishes leaves [5] right after the
// message of the last items that they took.
func (h *AlbionHandler) handleUpdateLootChest(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.looting.updateRarity(params)
	unfinished := getGUIDs(params, 5)
	if left := numbers(params, 5); unfinished == nil && (left == nil || len(left) > 0) {
		return // a list that cannot be read does not mean that everyone finished
	}
	object := number(params, 0)
	c := h.looting.chests[object]
	if shared := numbers(params, 3); c != nil && shared != nil && len(shared) == 0 {
		// The shares are over, and anyone may take what is left.
		h.decideLocked(c, nil)
		delete(h.looting.chests, object)
		for _, bag := range h.looting.bags {
			if bag.free == c {
				bag.free = nil
			}
		}
		return
	}
	if c == nil {
		if h.party.localGUID == "" || len(getGUIDs(params, 3)) == 0 {
			return // nobody has a share, or the player's own could not be told apart
		}
		c = &partyChest{names: make(map[string]string)}
		if h.looting.chests == nil {
			h.looting.chests = make(map[int64]*partyChest)
		}
		h.looting.chests[object] = c
	}
	var waiting []string
	for _, guid := range unfinished {
		if guid == "" || guid == h.party.localGUID {
			continue
		}
		waiting = append(waiting, guid)
		if name := h.party.resolveName(guid, ""); name != "" {
			c.names[guid] = name
		}
	}
	finished := slices.DeleteFunc(slices.Clone(c.waiting), func(guid string) bool {
		return slices.Contains(waiting, guid)
	})
	if number(params, 1) >= chestEmpty {
		// Who left the list since the last message may have taken something too.
		c.waiting = append(c.waiting, waiting...)
		h.emptyFreeLocked(c, object)
	}
	c.waiting = waiting
	if len(c.undecided) == 0 {
		return
	}
	if h.nowFunc().Sub(c.undecidedAt) <= togetherWindow {
		h.decideLocked(c, finished)
		c.missed = waiting
		return
	}
	h.decideLocked(c, nil)
}

// handlePartyLootItems keeps the shares of the others in the chest [0], which the game
// sends each time that the player opens it: [2] has the items, [4] their quality, [5]
// the durability of equipment, [9] how many and [11] the value of one. What is gone since
// the last time was taken with the chest closed. Bags of mobs come here too, and other
// messages tell who takes from them.
func (h *AlbionHandler) handlePartyLootItems(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	c := h.looting.chests[number(params, 0)]
	items, amounts := numbers(params, 2), numbers(params, 9)
	if c == nil || items == nil || amounts == nil || len(items) != len(amounts) { // not a list that can be read
		return
	}
	at := func(list []int64, i int) int64 {
		if i < len(list) {
			return max(0, list[i])
		}
		return 0
	}
	qualities, durabilities, values := numbers(params, 4), numbers(params, 5), numbers(params, 11)
	shares := make([]chestShare, len(items))
	for i, item := range items {
		shares[i] = chestShare{
			item: item, quality: at(qualities, i), amount: at(amounts, i), value: at(values, i),
			equipment: at(durabilities, i) > 0,
		}
	}
	var gone []Loot
	for _, before := range c.shares {
		left := int64(0)
		if i := findShare(shares, before.item, before.quality); i >= 0 {
			left = shares[i].amount
		}
		if before.amount > left {
			gone = append(gone, h.shareLootLocked(number(params, 0), before, before.amount-left))
		}
	}
	c.shares = shares
	if len(gone) > 0 { // otherwise the last ones may still be decided
		h.decideLocked(c, nil)
		h.leaveLocked(c, gone)
		h.decideLocked(c, c.missed)
	}
	c.missed = c.waiting
}

// handlePartyLootItemTypesRemoved tells what left the shares of the chest [0] while the
// player has it open: [1] has the items, [2] their quality and [4] how many. The player's
// own items are not in the shares, so they are never booked here.
func (h *AlbionHandler) handlePartyLootItemTypesRemoved(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	c := h.looting.chests[number(params, 0)]
	if c == nil {
		return
	}
	qualities, amounts := numbers(params, 2), numbers(params, 4)
	var gone []Loot
	for i, item := range numbers(params, 1) {
		if i >= len(qualities) || i >= len(amounts) {
			break
		}
		j := findShare(c.shares, item, qualities[i])
		if j < 0 {
			continue
		}
		amount := min(amounts[i], c.shares[j].amount)
		if amount <= 0 {
			continue
		}
		c.shares[j].amount -= amount
		gone = append(gone, h.shareLootLocked(number(params, 0), c.shares[j], amount))
	}
	if len(gone) == 0 {
		return // the last ones may still be decided
	}
	h.decideLocked(c, nil)
	h.leaveLocked(c, gone)
	c.missed = c.waiting
	if len(c.waiting) == 1 {
		h.decideLocked(c, c.waiting)
	}
}

func findShare(shares []chestShare, item, quality int64) int {
	return slices.IndexFunc(shares, func(s chestShare) bool { return s.item == item && s.quality == quality })
}

// shareLootLocked describes amount of a share that left a chest now. The caller holds
// fameMu.
func (h *AlbionHandler) shareLootLocked(chest int64, s chestShare, amount int64) Loot {
	l := Loot{
		Item: h.uniqueName(s.item), From: h.looting.sources[chest], Map: h.GetCurrentZone().ClusterIndex,
		First: h.nowFunc(), Amount: amount, Value: amount * s.value,
	}
	if s.equipment {
		l.Quality = s.quality
	}
	return l
}

// leaveLocked keeps what left a chest until it is decided who took it. The caller holds
// fameMu.
func (h *AlbionHandler) leaveLocked(c *partyChest, gone []Loot) {
	if h.GetLocalPlayer() != "" {
		for _, l := range gone { // now, since the run may be over when it is decided
			h.countOthersLoot(l.Amount, l.Value)
		}
	}
	c.undecided, c.undecidedAt, c.character = gone, h.nowFunc(), h.GetLocalPlayer()
}

// decideLocked books what left last, by the only one of takers. With more or none, or
// without a name, it was someone of the party. The caller holds fameMu.
func (h *AlbionHandler) decideLocked(c *partyChest, takers []string) {
	by := ""
	if len(takers) == 1 {
		by = c.names[takers[0]]
	}
	guild := h.players.get(by)
	for _, l := range c.undecided {
		if c.character == "" {
			break
		}
		l.By, l.ByGuild, l.ByAlliance, l.Party = by, guild.guild, guild.alliance, by == ""
		h.othersLoot.add(c.character, l)
	}
	c.undecided = nil
}

// decideOldLocked books what left the chests long enough ago for the game to have told
// who finished with it, or all of it before the chests are forgotten. The caller holds
// fameMu.
func (h *AlbionHandler) decideOldLocked(all bool) {
	for _, c := range h.looting.chests {
		if all || h.nowFunc().Sub(c.undecidedAt) > togetherWindow {
			h.decideLocked(c, nil)
		}
	}
}
