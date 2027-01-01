package handlers

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// LootGap is how long a character may go without taking an item from the same kind
// of source on a map before the next one starts another record.
const LootGap = 10 * time.Minute

// maxOthersLoot bounds the records of what others took, which a large battle fills
// quickly. The oldest ones go first.
const maxOthersLoot = 5000

// Loot is one item that a character took from bags or chests of one kind on one
// map, without a long pause.
type Loot struct {
	// By is who took it, and is empty in the character's own loot and with Party.
	By string `json:"by,omitempty"`
	// ByGuild and ByAlliance are empty too when they are not known.
	ByGuild    string `json:"by_guild,omitempty"`
	ByAlliance string `json:"by_alliance,omitempty"`
	// Party means that a member of the party took it, and that it is not known who. By
	// is empty then.
	Party bool `json:"party,omitempty"`

	Item string `json:"item"` // unique name, or "#979" when it is not known
	// Quality goes from 1, normal, to 5, masterpiece. It is 0 for items without one.
	Quality int64  `json:"quality,omitempty"`
	From    string `json:"from,omitempty"` // as the game sends it: a mob, a chest or a player
	// FromGuild and FromAlliance are of a player, and only known in the loot of others.
	FromGuild    string `json:"from_guild,omitempty"`
	FromAlliance string `json:"from_alliance,omitempty"`

	Map    string    `json:"map"` // cluster index, empty when it is not known
	First  time.Time `json:"first"`
	Last   time.Time `json:"last"`
	Amount int64     `json:"amount"`
	// Value is the game's estimate for Amount at the time, in ten-thousandths of
	// silver, 0 when it is not known.
	Value int64 `json:"value,omitempty"`
	// BlackMarket is like Value, for a sale on the Black Market. Only equipment has it.
	BlackMarket int64 `json:"black_market,omitempty"`
}

// lootHistory has what each character of one server took, in the order it began.
type lootHistory struct {
	max        int // records of each character, 0 for no limit
	mu         sync.Mutex
	characters map[string][]Loot
	// newFrom keeps older records as they are, so that each play session has its
	// own.
	newFrom time.Time
}

// lootFile is the on-disk form.
type lootFile struct {
	Characters map[string][]Loot `json:"characters"`
	// Others has what each character saw others take.
	Others map[string][]Loot `json:"others,omitempty"`
}

// add books one stack. l has its values, and First is when it was taken.
func (f *lootHistory) add(name string, l Loot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := l.First
	l.Last = now
	records := f.characters[name]
	for i := len(records) - 1; i >= 0 && sameDay(records[i].First, now); i-- {
		r := &records[i]
		if r.By != l.By || r.Item != l.Item || r.Quality != l.Quality || r.From != l.From || r.Map != l.Map {
			continue
		}
		if (r.Value == 0) != (l.Value == 0) || (r.BlackMarket == 0) != (l.BlackMarket == 0) {
			continue // together, a value would look like the one of the whole amount
		}
		if pause := now.Sub(r.Last); pause < 0 || pause >= LootGap || r.First.Before(f.newFrom) {
			break
		}
		r.Last = now
		r.Amount += l.Amount
		r.Value += l.Value
		r.BlackMarket += l.BlackMarket
		if l.ByGuild != "" { // it may not have been known before
			r.ByGuild, r.ByAlliance = l.ByGuild, l.ByAlliance
		}
		if l.FromGuild != "" {
			r.FromGuild, r.FromAlliance = l.FromGuild, l.FromAlliance
		}
		return
	}
	if f.characters == nil {
		f.characters = make(map[string][]Loot)
	}
	records = append(records, l)
	if f.max > 0 && len(records) > f.max {
		records = records[len(records)-f.max:]
	}
	f.characters[name] = records
}

// snapshot returns a copy that shares nothing with the history.
func (f *lootHistory) snapshot() map[string][]Loot {
	f.mu.Lock()
	defer f.mu.Unlock()
	characters := maps.Clone(f.characters)
	for name, records := range characters {
		characters[name] = slices.Clone(records)
	}
	return characters
}

func (f *lootHistory) replace(characters map[string][]Loot, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.characters, f.newFrom = characters, now
}

// split keeps the records up to now as they are.
func (f *lootHistory) split(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newFrom = now
}

// itemStack is a stack of items that the game described.
type itemStack struct {
	item, amount, quality int64
	value, blackMarket    int64   // of one, in ten-thousandths of silver, 0 when unknown
	active, passive       []int64 // the spells chosen in equipment
}

// wholeStack asks for all of a stack, whose size may not be known yet.
const wholeStack = -1

// openBag is a bag or chest that the player has open.
type openBag struct {
	from   string
	chest  string          // its key in the active run, empty for a bag
	slots  []int64         // the stack in each slot, 0 when it is empty
	wanted map[int64]int64 // how many of each stack the player asked for
	// free is set for a chest of the party where nothing is reserved.
	free *partyChest
}

// lootTracker follows how the player empties bags and chests. The numbers of
// objects are only good on one map. The caller holds fameMu.
type lootTracker struct {
	sources  map[int64]string      // bags and chests on the map, by object
	stacks   map[int64]itemStack   // by object
	rarities map[int64]int         // of the chests among the sources, -1 until one is open
	bags     map[string]*openBag   // open ones, by the id of the container
	chests   map[int64]*partyChest // the ones with shares for the party, by object
}

func (t *lootTracker) addSource(params photon.Params) {
	if t.sources == nil {
		t.sources = make(map[int64]string)
	}
	t.sources[number(params, 0)] = getString(params, 3)
}

// addChest is for the sources that are chests. The game sends them again when they come
// back in sight.
func (t *lootTracker) addChest(params photon.Params) {
	t.addSource(params)
	if t.rarities == nil {
		t.rarities = make(map[int64]int)
	}
	if _, known := t.rarities[number(params, 0)]; !known {
		t.rarities[number(params, 0)] = -1
	}
}

// handleLootSource keeps who or what left a bag, or which chest it is.
func (h *AlbionHandler) handleLootSource(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.looting.addSource(params)
}

// handleChestSource is handleLootSource for a chest.
func (h *AlbionHandler) handleChestSource(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.looting.addChest(params)
}

// handleItemStack keeps a stack of items: [0] is its object, [1] the item, [2] how
// many and [4] the value of one. Equipment has its value on the Black Market in [5], its
// quality in [7] and the spells that are chosen in it in [9] and [10], where other kinds
// have something else.
func (h *AlbionHandler) handleItemStack(params photon.Params, equipment bool) {
	s := itemStack{item: number(params, 1), amount: number(params, 2), value: max(0, number(params, 4))}
	if equipment {
		s.blackMarket = max(0, number(params, 5))
		s.quality = number(params, 7)
		s.active, s.passive = numbers(params, 9), numbers(params, 10)
	}
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.looting.stacks == nil {
		h.looting.stacks = make(map[int64]itemStack)
	}
	object := number(params, 0)
	h.looting.stacks[object] = s
	if object == h.askedSpell.object && h.nowFunc().Sub(h.askedSpell.at) < spellAnswerWait {
		h.choseSpells(s)
	}
}

// handleOpenContainer starts to follow a bag or chest. [0] is its object, [1] its id
// and [3] what is in each slot. [2] has the player when it is their share of a chest. The
// bank and the player's own bags come here too, and have no source.
func (h *AlbionHandler) handleOpenContainer(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	from, ok := h.looting.sources[number(params, 0)]
	id := getID(params, 1)
	// What the player dropped is not loot when it is picked up again.
	if !ok || id == "" || from == h.GetLocalPlayer() {
		return
	}
	if h.looting.bags == nil {
		h.looting.bags = make(map[string]*openBag)
	}
	bag := &openBag{from: from, slots: numbers(params, 3), wanted: make(map[int64]int64)}
	bag.chest = h.openChestLocked(number(params, 0), from)
	h.looting.bags[id] = bag
	if c := h.looting.chests[number(params, 0)]; c != nil && getID(params, 2) == "" {
		bag.free = c
		h.openFreeLocked(bag)
	}
}

// handleCloseContainer has the id of the container in [0].
func (h *AlbionHandler) handleCloseContainer(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	id := getID(params, 0)
	if bag := h.looting.bags[id]; bag != nil && bag.free != nil {
		bag.free.left = h.stacksLocked(bag)
	}
	delete(h.looting.bags, id)
}

// handleMoveItem is the player's request to move the stack in slot [0] of the
// container [1] to the container [4].
func (h *AlbionHandler) handleMoveItem(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	id, slot := getID(params, 1), number(params, 0)
	bag := h.looting.bags[id]
	if bag == nil || id == getID(params, 4) || slot < 0 || slot >= int64(len(bag.slots)) {
		return
	}
	bag.wanted[bag.slots[slot]] = wholeStack
}

// handleMoveItems is the player's request to take many stacks from the container
// [0]: [4] has the stacks and [5] how many of each.
func (h *AlbionHandler) handleMoveItems(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	bag := h.looting.bags[getID(params, 0)]
	if bag == nil {
		return
	}
	amounts := numbers(params, 5)
	for i, object := range numbers(params, 4) {
		if i < len(amounts) && amounts[i] > 0 && slices.Contains(bag.slots, object) {
			bag.wanted[object] = amounts[i]
		}
	}
}

// handleContainerState has what is left in each slot, in [0], of the container [2].
// It answers a request for many stacks.
func (h *AlbionHandler) handleContainerState(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	bag, left := h.looting.bags[getID(params, 2)], numbers(params, 0)
	if bag == nil || left == nil { // a list that cannot be read is not an empty bag
		return
	}
	for _, object := range slices.Clone(bag.slots) {
		if !slices.Contains(left, object) {
			h.takeLocked(bag, object)
			h.takeFreeLocked(bag, object)
		}
	}
	bag.slots = left
	clear(bag.wanted) // the server refused these, as when the bag is full
}

// handlePutItem tells that the stack [0] is now in the container [2]. It answers a
// request for one stack.
func (h *AlbionHandler) handlePutItem(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	to := getID(params, 2)
	for id, bag := range h.looting.bags {
		if id != to {
			h.takeLocked(bag, number(params, 0))
		}
	}
}

// handleDeleteItem tells that the stack [0] is gone. This also answers a request for
// one stack, when it joins another in the player's bag, and then it has a number in [1].
// Without it, someone else took the stack, even if the player asked for it too.
func (h *AlbionHandler) handleDeleteItem(params photon.Params) {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	object, own := number(params, 0), number(params, 1) != 0
	for _, bag := range h.looting.bags {
		if bag.free != nil && !own {
			h.takeFreeLocked(bag, object)
			continue
		}
		h.takeLocked(bag, object)
	}
}

// takeLocked books a stack that left an open bag, when the player asked for it.
// Someone else may empty the same bag. The caller holds fameMu.
func (h *AlbionHandler) takeLocked(bag *openBag, object int64) {
	amount, ok := bag.wanted[object]
	if !ok {
		return
	}
	delete(bag.wanted, object)
	if i := slices.Index(bag.slots, object); i >= 0 {
		bag.slots[i] = 0
	}
	stack, known := h.looting.stacks[object] // its message may not have arrived
	if amount == wholeStack {
		amount = stack.amount
	}
	name := h.GetLocalPlayer()
	if !known || name == "" || amount <= 0 {
		return
	}
	now := h.nowFunc()
	item := h.uniqueName(stack.item)
	h.loot.add(name, Loot{
		Item: item, Quality: stack.quality, From: bag.from,
		Map: h.GetCurrentZone().ClusterIndex, First: now,
		Amount: amount, Value: amount * stack.value, BlackMarket: amount * stack.blackMarket,
	})
	h.countLoot(bag.chest, RunItem{Item: item, Quality: stack.quality, Amount: amount, Value: amount * stack.value, BlackMarket: amount * stack.blackMarket}, now)
}

// addOthersLoot books an item that someone else took nearby. The game tells neither
// its quality nor its value. The value is the last one that came with the same item, which
// is not kept for equipment, where it depends on the quality. What people dropped is not
// loot when they pick it up again.
func (h *AlbionHandler) addOthersLoot(item, amount int64, from, by string) {
	h.fameMu.Lock() // the guild and the history are of the same server
	defer h.fameMu.Unlock()
	name := h.GetLocalPlayer()
	if name == "" || by == "" || by == name || by == from || amount <= 0 {
		return
	}
	unique, value := h.uniqueName(item), h.itemValues[item]
	if slices.ContainsFunc(h.partyLocked(), func(e partyEntry) bool { return e.Name == by }) {
		h.countOthersLoot(amount, amount*cmp.Or(value, h.savedValues[unique]))
	}
	taker, owner := h.players.get(by), h.players.get(from)
	h.othersLoot.add(name, Loot{
		By: by, ByGuild: taker.guild, ByAlliance: taker.alliance, Item: unique,
		From: from, FromGuild: owner.guild, FromAlliance: owner.alliance,
		Map: h.GetCurrentZone().ClusterIndex, First: h.nowFunc(),
		Amount: amount, Value: amount * value,
	})
}

// SourceName returns the name that players know for the From of a Loot, or From
// itself when the game has none, as for a player.
func (h *AlbionHandler) SourceName(from string) string {
	if sources := h.sources.Load(); sources != nil {
		key := from
		if strings.HasPrefix(from, "@") {
			key = strings.ToUpper(from) // like all localization keys
		}
		if name, ok := (*sources)[key]; ok {
			return name
		}
	}
	return from
}

// SplitLoot makes the next items start new records, for a new play session.
func (h *AlbionHandler) SplitLoot() {
	now := h.nowFunc()
	h.loot.split(now)
	h.othersLoot.split(now)
}

// LootHistory returns a copy of what each character of the active server took from
// bags and chests, by name and in the order it began.
func (h *AlbionHandler) LootHistory() map[string][]Loot {
	return h.loot.snapshot()
}

// OthersLootHistory returns a copy of what each character of the active server saw
// others take, by name of the character and in the order it began. The game tells
// only about people nearby, so it is not all that they took.
func (h *AlbionHandler) OthersLootHistory() map[string][]Loot {
	h.fameMu.Lock()
	h.decideOldLocked(false)
	h.fameMu.Unlock()
	return h.othersLoot.snapshot()
}

// SaveLoot writes what was taken to path.
func (h *AlbionHandler) SaveLoot(path string) error {
	return storage.Save(path, lootFile{Characters: h.loot.snapshot(), Others: h.OthersLootHistory()})
}

// ReadLoot returns what the characters in path took and what they saw others take,
// and nothing when there is no such file. Unlike LoadLoot it changes nothing.
func ReadLoot(path string) (own, others map[string][]Loot, err error) {
	f, err := storage.Load[lootFile](path)
	return f.Characters, f.Others, err
}

// LoadLoot restores what was taken from path. A missing file is an empty history. A
// file that cannot be read is kept aside, as in LoadFameHistory.
func (h *AlbionHandler) LoadLoot(path string) error {
	own, others, err := ReadLoot(path)
	if err != nil {
		return h.keepAside(path, err)
	}
	now := h.nowFunc()
	h.loot.replace(own, now)
	h.othersLoot.replace(others, now)
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.savedValues = lastValues(own, others)
	return nil
}

// lastValues returns the last value of one of each item. Those with a quality are left out,
// since it changes the value, and those without a name, whose number changes with updates.
func lastValues(histories ...map[string][]Loot) map[string]int64 {
	values, at := make(map[string]int64), make(map[string]time.Time)
	for _, characters := range histories {
		for _, records := range characters {
			for _, l := range records {
				if l.Quality != 0 || l.Value <= 0 || l.Amount <= 0 || strings.HasPrefix(l.Item, "#") || !l.Last.After(at[l.Item]) {
					continue
				}
				values[l.Item], at[l.Item] = l.Value/l.Amount, l.Last
			}
		}
	}
	return values
}

// getID reads the id of a container, which the game sends as bytes.
func getID(params photon.Params, key byte) string {
	if params == nil {
		return ""
	}
	v, _ := params.GetAny(key)
	b, _ := v.([]byte)
	return string(b)
}

// numbers reads a list of whole numbers, which the game sends in the smallest type
// that holds all of them. It returns nil when there is no such list.
func numbers(params photon.Params, key byte) []int64 {
	if params == nil {
		return nil
	}
	v, _ := params.GetAny(key)
	switch v := v.(type) {
	case []byte:
		return toNumbers(v)
	case []int16:
		return toNumbers(v)
	case []int32:
		return toNumbers(v)
	case []int64:
		return slices.Clone(v)
	}
	return nil
}

func toNumbers[T byte | int16 | int32](list []T) []int64 {
	if list == nil { // it could not be read
		return nil
	}
	out := make([]int64, len(list))
	for i, n := range list {
		out[i] = int64(n)
	}
	return out
}
