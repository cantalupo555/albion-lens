package handlers

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// Fighter is what the local player or a party member did in fights since the last
// reset.
type Fighter struct {
	Name        string // empty until it is known
	Self        bool   // the local player
	Damage      int64  // whole hits, also the part beyond the health that was left
	Healing     int64
	Overhealing int64         // the part of the heals that found the health full
	Combat      time.Duration // time in the fights where the player hit or healed
	Weapon      string        // unique name of the last one seen, empty until it is known
}

// damageMeter adds up the damage and healing of the local player and the party. It
// lives in memory only, and the caller holds fameMu.
type damageMeter struct {
	// fighters are by user id, with the local player under localFighter.
	fighters map[string]*fighterTotals
	// actors are the players of this map, by object number. Those outside the party
	// are here because a member can join later; nothing they do is kept.
	actors map[int64]*actor
	// health has the last health that the game told of each object of this map.
	health map[int64]lastHealth
	// weapons has the item in the main hand of each fighter, by the same key. Those of
	// other players are not kept.
	weapons map[string]int64
}

// newMapWindow is how long before the map change the game can already describe the
// players of the new map. In recordings it takes up to 0.6 seconds, after at least 1.7
// seconds of silence while the map loads.
const newMapWindow = time.Second

type lastHealth struct {
	value float64
	at    time.Time
}

// localFighter is the key of the local player, whose user id may not be known.
const localFighter = ""

type fighterTotals struct {
	name                         string
	damage, healing, overhealing float64
	combat                       time.Duration // without the open fight
}

type actor struct {
	guid  string
	at    time.Time // when the game described the player
	known bool      // whether the game told if the player is in combat
	since time.Time // when the open fight began, zero outside of one
	acted string    // the fighter who hit or healed in the open fight
	did   bool      // whether acted has one
}

// begin opens a fight, unless one is open.
func (a *actor) begin(now time.Time) {
	if a.since.IsZero() {
		a.since = now
	}
}

// end closes the open fight of a. Its time counts only when the player did something,
// so that running away from an enemy does not lower the damage per second.
func (m *damageMeter) end(a *actor, now time.Time) {
	if f := m.fighters[a.acted]; a.did && f != nil {
		f.combat += max(0, now.Sub(a.since))
	}
	a.since, a.acted, a.did = time.Time{}, "", false
}

// forget drops an object that went out of sight.
func (m *damageMeter) forget(object int64, now time.Time) {
	if a := m.actors[object]; a != nil {
		m.end(a, now)
		delete(m.actors, object)
	}
	delete(m.health, object)
}

// changeMap forgets the objects of the old map, since the new one uses the numbers
// again.
func (m *damageMeter) changeMap(now time.Time) {
	for object, a := range m.actors {
		if now.Sub(a.at) > newMapWindow {
			m.end(a, now)
			delete(m.actors, object)
		}
	}
	maps.DeleteFunc(m.health, func(_ int64, h lastHealth) bool { return now.Sub(h.at) > newMapWindow })
}

// reset starts to count from zero. Open fights go on from now.
func (m *damageMeter) reset(now time.Time) {
	m.fighters = nil
	for _, a := range m.actors {
		if !a.since.IsZero() {
			a.since = now
		}
	}
}

func (m *damageMeter) setHealth(object int64, health float64, now time.Time) {
	if object == 0 {
		return
	}
	if m.health == nil {
		m.health = make(map[int64]lastHealth)
	}
	m.health[object] = lastHealth{health, now}
}

// setWeapon keeps what a fighter has in the main hand, the first of the equipment.
// Without anything there the last one stays, since it did the damage so far.
func (m *damageMeter) setWeapon(key string, equipment []int64) {
	if len(equipment) == 0 || equipment[0] <= 0 {
		return
	}
	if m.weapons == nil {
		m.weapons = make(map[string]int64)
	}
	m.weapons[key] = equipment[0]
}

func (m *damageMeter) actor(object int64) *actor {
	a := m.actors[object]
	if a == nil {
		if m.actors == nil {
			m.actors = make(map[int64]*actor)
		}
		a = &actor{}
		m.actors[object] = a
	}
	return a
}

// fighterOf returns the key and the name of who object is. It accepts only the local
// player and the members of the party. The caller holds fameMu.
func (h *AlbionHandler) fighterOf(object int64) (key, name string, ok bool) {
	if object == 0 {
		return "", "", false
	}
	a := h.damage.actors[object]
	// The game describes only the others. A new map does it before we know our number on
	// it, so one of them can have the number that was ours.
	if object == h.localObject && (a == nil || a.guid == "" || a.guid == h.party.localGUID) {
		return localFighter, h.GetLocalPlayer(), true
	}
	if a == nil || !h.party.isMember(a.guid) {
		return "", "", false
	}
	return a.guid, h.party.name(a.guid), true
}

// handleCombat follows the events that the damage meter needs.
func (h *AlbionHandler) handleCombat(code events.EventCode, params photon.Params) {
	switch code {
	case events.EventHealthUpdate, events.EventHealthUpdates, events.EventRegenerationHealthChanged,
		events.EventInCombatStateUpdate, events.EventNewCharacter, events.EventLeave,
		events.EventCharacterEquipmentChanged:
	default:
		return
	}
	object := number(params, 0)
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	now := h.nowFunc()
	switch code {
	case events.EventHealthUpdate:
		change, _ := amount(params, 2)
		health, _ := amount(params, 3)
		h.addHealthChange(object, number(params, 6), change, health, now)
	case events.EventHealthUpdates:
		// The same as HealthUpdate, with a list of each value.
		changes, healths, causers := amounts(params, 2), amounts(params, 3), numbers(params, 6)
		if len(healths) != len(changes) || len(causers) != len(changes) {
			return
		}
		for i, change := range changes {
			h.addHealthChange(object, causers[i], change, healths[i], now)
		}
	case events.EventRegenerationHealthChanged:
		if health, ok := amount(params, 2); ok {
			h.damage.setHealth(object, health, now)
		}
	case events.EventInCombatStateUpdate:
		if object == 0 || (object != h.localObject && h.damage.actors[object] == nil) {
			return
		}
		a := h.damage.actor(object)
		a.known = true
		// [1] is set while the player attacks and [2] while someone attacks the player.
		if getBool(params, 1) || getBool(params, 2) {
			a.begin(now)
		} else {
			h.damage.end(a, now)
		}
	case events.EventNewCharacter:
		// Someone else may have had the number, and even be in a fight, on the old map.
		h.damage.forget(object, now)
		if guid := getGUID(params, 7); object != 0 && guid != "" {
			a := h.damage.actor(object)
			a.guid, a.at = guid, now
		}
		if health, ok := amount(params, 22); ok {
			h.damage.setHealth(object, health, now)
		}
		if key, _, ok := h.fighterOf(object); ok {
			h.damage.setWeapon(key, numbers(params, 40))
			h.setLook(key, numbers(params, 40), numbers(params, 43))
		}
	case events.EventCharacterEquipmentChanged:
		h.findLocalBySpell(object, numbers(params, 7), now)
		if key, _, ok := h.fighterOf(object); ok {
			h.damage.setWeapon(key, numbers(params, 2))
			h.setLook(key, numbers(params, 2), numbers(params, 7))
		}
	case events.EventLeave:
		h.damage.forget(object, now)
	}
}

// addHealthChange books one hit or heal that causer gave to target, whose health is
// now the given one. The game leaves the health out when it is zero.
func (h *AlbionHandler) addHealthChange(target, causer int64, change, health float64, now time.Time) {
	before := h.damage.health[target]
	h.damage.setHealth(target, health, now)
	if change == 0 || (change < 0 && target == causer) {
		return // what players lose by their own spells is not damage dealt
	}
	key, name, ok := h.fighterOf(causer)
	if !ok {
		return
	}
	if h.damage.fighters == nil {
		h.damage.fighters = make(map[string]*fighterTotals)
	}
	f := h.damage.fighters[key]
	if f == nil {
		f = &fighterTotals{}
		h.damage.fighters[key] = f
	}
	if name != "" {
		f.name = name
	}
	if change < 0 {
		f.damage -= change
	} else {
		// Of an unknown health, before is zero and the whole heal counts. Health that came
		// back by itself since then can only make over smaller.
		over := change - min(change, max(0, health-before.value))
		f.healing += change - over
		f.overhealing += over
	}
	a := h.damage.actor(causer)
	if !a.known {
		a.known = true
		a.begin(now) // it came into sight in the middle of a fight
	}
	if !a.since.IsZero() {
		a.acted, a.did = key, true
	}
}

// Fighters returns what the local player and the party did since the last reset, the
// most damage first. Members who left the party keep what they did.
func (h *AlbionHandler) Fighters() []Fighter {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	return h.fightersLocked()
}

// Meter returns Fighters and then the players of the party who did nothing yet.
func (h *AlbionHandler) Meter() []Fighter {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	out := h.fightersLocked()
	if h.damage.fighters[localFighter] != nil && h.GetLocalPlayer() == "" {
		return out // one of the party is the player, who must not show twice
	}
	fought := out
	for _, e := range h.partyLocked() {
		// By name too, since who left and came back can be known only by it.
		if e.Name == "" || h.damage.fighters[e.key] != nil ||
			slices.ContainsFunc(fought, func(f Fighter) bool { return f.Name == e.Name }) {
			continue
		}
		idle := Fighter{Name: e.Name, Self: e.Self}
		if worn, ok := h.gearOf(e); ok && worn.items[0] != 0 {
			idle.Weapon = h.uniqueName(worn.items[0])
		}
		out = append(out, idle)
	}
	return out
}

func (h *AlbionHandler) fightersLocked() []Fighter {
	now := h.nowFunc()
	open := make(map[string]time.Duration)
	for _, a := range h.damage.actors {
		if a.did {
			open[a.acted] += max(0, now.Sub(a.since))
		}
	}
	out := make([]Fighter, 0, len(h.damage.fighters))
	for key, f := range h.damage.fighters {
		weapon := ""
		if item := h.damage.weapons[key]; item != 0 {
			weapon = h.uniqueName(item)
		}
		out = append(out, Fighter{
			Name: f.name, Self: key == localFighter, Damage: round(f.damage), Healing: round(f.healing),
			Overhealing: round(f.overhealing), Combat: f.combat + open[key],
			Weapon: weapon,
		})
	}
	slices.SortFunc(out, func(a, b Fighter) int {
		return cmp.Or(cmp.Compare(b.Damage, a.Damage), cmp.Compare(b.Healing, a.Healing), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// SetDamageResetOnMap chooses whether each map change starts the damage meter from zero.
func (h *AlbionHandler) SetDamageResetOnMap(on bool) {
	h.damageResetOnMap.Store(on)
}

// DamageSetup tells what the damage meter still misses after a start in the middle of a
// map. A map change brings all of it.
type DamageSetup struct {
	MidMap bool // no map loaded since the start, and the rest counts only then
	Self   bool // our number on the map is known, so our hits count
	Party  bool // the game told who is in the party
	// Waiting has the party members whose hits do not count, since the game did not
	// describe them yet. It does when they come into sight.
	Waiting []string
}

// DamageSetup returns what the damage meter still misses.
func (h *AlbionHandler) DamageSetup() DamageSetup {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	if h.party.localGUID != "" && !h.party.midMap { // it came when a map loaded
		return DamageSetup{}
	}
	out := DamageSetup{MidMap: true, Self: h.localObject != 0, Party: len(h.party.members)+len(h.party.named) > 0}
	local := h.GetLocalPlayer()
	if local == "" {
		return out // one of the members is the player, and there is no telling which
	}
	seen := make(map[string]bool, len(h.damage.actors))
	for _, a := range h.damage.actors {
		seen[a.guid] = true
	}
	for _, e := range h.partyLocked() {
		if e.Name != "" && !e.Self && !seen[e.key] {
			out.Waiting = append(out.Waiting, e.Name)
		}
	}
	slices.Sort(out.Waiting)
	return out
}

// ResetFighters starts the damage meter from zero.
func (h *AlbionHandler) ResetFighters() {
	h.fameMu.Lock()
	defer h.fameMu.Unlock()
	h.damage.reset(h.nowFunc())
}

func round(v float64) int64 { return int64(math.Round(v)) }

// amount reads a number that can have a fraction. It tells whether there is one.
func amount(params photon.Params, key byte) (float64, bool) {
	if params == nil {
		return 0, false
	}
	v, ok := params.GetAny(key)
	if !ok {
		return 0, false
	}
	if f, ok := toFloat(v); ok {
		return f, true
	}
	return float64(toInt64(v)), true
}

// amounts reads a list of numbers that can have a fraction.
func amounts(params photon.Params, key byte) []float64 {
	if params == nil {
		return nil
	}
	v, _ := params.GetAny(key)
	if list, ok := v.([]float32); ok {
		out := make([]float64, len(list))
		for i, f := range list {
			out[i] = float64(f)
		}
		return out
	}
	list := numbers(params, key)
	out := make([]float64, len(list))
	for i, n := range list {
		out[i] = float64(n)
	}
	return out
}
