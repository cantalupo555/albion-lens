package handlers

import (
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// Eating a fish gives fishing fame that is not part of the total fame: the
// event reports a gain while the total stays. The same instant one fish leaves
// the bag, which tells it from the other events that do not move the total.

// fameRepeatWindow is how long after a gain an event with the same total may be
// a repeat of it. The repeat of a refining run came about 250 ms later, and it
// may have used up a fish too.
const fameRepeatWindow = time.Second

// maxFishStacks bounds the fish kept in memory. Every map change sends the bag
// again with new object numbers, and nothing removes the old ones.
const maxFishStacks = 1000

// fishStack is a stack of fish the game told us about.
type fishStack struct {
	count int64
	at    time.Time
}

// fishMeal is fame that may come from an eaten fish.
type fishMeal struct {
	player string
	day    string
	amount int64 // FixPoint
	at     time.Time
}

// fishEating pairs that fame with the fish that left the bag. It is guarded by
// fameMu.
type fishEating struct {
	stacks map[int64]fishStack // by object number
	usedAt time.Time           // when a fish last left a stack
	meal   fishMeal
	rest   int64 // FixPoint below one fame, kept for the next meal
}

// isFish tells whether an item is a fish as it was caught. Dishes, sauces and
// baits have other names.
func isFish(uniqueName string) bool {
	_, name, _ := strings.Cut(uniqueName, "_")
	return strings.HasPrefix(name, "FISH_")
}

// handleFishStack uses the events about items in the bag.
func (h *AlbionHandler) handleFishStack(code events.EventCode, params photon.Params) {
	switch code {
	case events.EventNewSimpleItem:
		h.fishStackSent(params)
	case events.EventInventoryDeleteItem:
		h.fishStackGone(params)
	}
}

// fishStackSent follows the stacks of fish: [0] is the object, [1] the
// item and [2] how many there are. A stack that is partly used is sent again.
func (h *AlbionHandler) fishStackSent(params photon.Params) {
	db := h.itemDB.Load()
	if params == nil || db == nil {
		return
	}
	object, count := number(params, 0), number(params, 2)
	item, known := db.GetByID(int(number(params, 1)))
	now := h.nowFunc()

	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	f := &h.fishEating
	if !known || !isFish(item.UniqueName) {
		delete(f.stacks, object) // the number is in use for something else now
		return
	}
	before := f.stacks[object].count // 0 for a new stack
	if f.stacks == nil {
		f.stacks = make(map[int64]fishStack)
	}
	f.stacks[object] = fishStack{count: count, at: now}
	if len(f.stacks) > maxFishStacks {
		f.dropOldest()
	}
	if count < before {
		f.usedAt = now
		h.matchMealLocked()
	}
}

// fishStackGone sees the last fish of a stack go: [0] is the object.
func (h *AlbionHandler) fishStackGone(params photon.Params) {
	object := number(params, 0)
	now := h.nowFunc()
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if _, ok := h.fishEating.stacks[object]; !ok {
		return
	}
	delete(h.fishEating.stacks, object)
	h.fishEating.usedAt = now
	h.matchMealLocked()
}

// mealFameLocked keeps the reported gain of an event that did not move the
// total, in case a fish was eaten. Caller must hold h.fameMu.
func (h *AlbionHandler) mealFameLocked(total, reported int64, now time.Time) {
	if reported <= 0 || total != h.totalFame.Load() || now.Sub(h.lastGrowth) < fameRepeatWindow {
		return
	}
	h.fishEating.meal = fishMeal{
		player: h.GetLocalPlayer(),
		day:    now.Format("2006-01-02"),
		amount: reported,
		at:     now,
	}
	h.matchMealLocked()
}

// matchMealLocked books the fame of a meal when a fish left the bag with it, and
// uses up both. Caller must hold h.fameMu.
func (h *AlbionHandler) matchMealLocked() {
	f := &h.fishEating
	if f.meal.amount == 0 || f.usedAt.IsZero() || f.meal.at.Sub(f.usedAt).Abs() >= fameSignalWindow {
		return
	}
	m := f.meal
	f.meal, f.usedAt = fishMeal{}, time.Time{}
	f.rest += m.amount
	h.fameHistory.addFishEaten(m.player, m.day, f.rest/10000)
	f.rest %= 10000
}

func (f *fishEating) dropOldest() {
	var oldest int64
	var at time.Time
	for object, s := range f.stacks {
		if at.IsZero() || s.at.Before(at) {
			oldest, at = object, s.at
		}
	}
	delete(f.stacks, oldest)
}
