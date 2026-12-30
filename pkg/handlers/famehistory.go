package handlers

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// fameHistoryVersion is the current on-disk schema version. The format is
// additive-only.
const fameHistoryVersion = 1

// FameDay is what is known about one character's fame on one day.
type FameDay struct {
	// Total is the last total the game reported that day.
	Total int64 `json:"total"`
	// Gained is how much the total grew while the app was following the
	// character.
	Gained int64 `json:"gained"`
	// Away is growth found that day but earned since the previous record,
	// while the app was not following the character. The day it was earned is
	// unknown.
	Away int64 `json:"away,omitempty"`
	// How much of Gained came from each activity. The rest has no known type.
	PvE       int64 `json:"pve,omitempty"`
	Gathering int64 `json:"gathering,omitempty"`
	Crafting  int64 `json:"crafting,omitempty"`
	Fishing   int64 `json:"fishing,omitempty"`
	// FishEaten is fishing fame from eating fish. The game does not add it to
	// the total, so it is not part of Gained.
	FishEaten int64 `json:"fish_eaten,omitempty"`
	// Types is the character's Types at the end of the day, when it changed.
	Types *FameTypes `json:"types,omitempty"`
}

// CharacterFame is the total fame of one character over time. StartTotal plus
// the Gained and Away of all days is always Total.
type CharacterFame struct {
	StartedAt  time.Time `json:"started_at"`
	StartTotal int64     `json:"start_total"`
	UpdatedAt  time.Time `json:"updated_at"`
	Total      int64     `json:"total"`
	// Days is keyed "2006-01-02" (local calendar date) and never pruned.
	Days map[string]FameDay `json:"days"`
	// Profiles holds the last profile read each day, keyed like Days. A day on
	// which the player did not open the profile has none.
	Profiles map[string]FameProfile `json:"profiles,omitempty"`
	// Types is the last profile plus the gains typed since. It is nil until
	// the player opens the profile. The value is replaced, never changed.
	Types *FameTypes `json:"types,omitempty"`
	// TypesSince is when the app began to type gains, and to count fishing.
	TypesSince time.Time `json:"types_since,omitzero"`
	// TypedAt is saved because the profile may still be late after a restart.
	TypedAt TypedAt `json:"typed_at,omitzero"`
	// ReSpec is nil until the game reports it.
	ReSpec *ReSpecHistory `json:"respec,omitempty"`
	// Points has the kinds that were seen.
	Points map[PointKind]PointsHistory `json:"points,omitempty"`
	// Faction is empty when the character has none, or before the game told.
	Faction Faction `json:"faction,omitempty"`
}

// TypedAt is when each type last gained.
type TypedAt struct {
	PvE       time.Time `json:"pve,omitzero"`
	Gathering time.Time `json:"gathering,omitzero"`
	Crafting  time.Time `json:"crafting,omitzero"`
}

// FameTypes splits the total fame by type.
type FameTypes struct {
	PvP       int64 `json:"pvp"`
	PvE       int64 `json:"pve"`
	Gathering int64 `json:"gathering"`
	Crafting  int64 `json:"crafting"`
	// Accounted is the total fame this split was made from. What the total has
	// above it is not typed yet.
	Accounted int64 `json:"accounted"`
}

func (t *FameTypes) clone() *FameTypes {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// profileLag is how long the profile may leave recent gains out. It missed the
// crafting fame of 30 seconds before, and had it 100 seconds later.
const profileLag = 10 * time.Minute

// FameProfile is what the game shows when a player opens their own profile.
// It splits the total fame by type. The split can lag behind TotalFame by the
// last few gains, so the types do not have to add up to it.
type FameProfile struct {
	ReadAt    time.Time `json:"read_at"`
	TotalFame int64     `json:"total_fame"`
	PvP       int64     `json:"pvp"`
	PvE       int64     `json:"pve"`
	Gathering int64     `json:"gathering"`
	Crafting  int64     `json:"crafting"`
	// Unidentified is part of the total, but the profile does not name it.
	Unidentified  int64 `json:"unidentified"`
	Silver        int64 `json:"silver"`
	PlayersKilled int64 `json:"players_killed"`
}

// fameHistoryFile is the on-disk form: the characters of one server, by name.
type fameHistoryFile struct {
	Version    int                      `json:"version"`
	Characters map[string]CharacterFame `json:"characters"`
}

// fameHistory keeps the total fame of each character of the active server.
type fameHistory struct {
	mu         sync.Mutex
	characters map[string]CharacterFame
	// following is the character whose last total was recorded by this run,
	// with no other character in between. Empty after a load.
	following string
	// lastNew and lastAway tell how the last growth booked the fame from before
	// its gain: as the start of a new character, or as earned while away.
	// lastDay is the day it was booked on.
	lastNew  bool
	lastAway int64
	lastDay  string
}

// record stores a total reported by the game. before is the total without the
// gain that came with it. Both are whole fame.
func (f *fameHistory) record(name string, before, total int64, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordLocked(name, before, total, now) {
		f.typingLocked(name, now)
	}
}

// typingLocked notes when the app began to type the gains of the character.
func (f *fameHistory) typingLocked(name string, now time.Time) {
	if c := f.characters[name]; c.TypesSince.IsZero() {
		c.TypesSince = now
		f.characters[name] = c
	}
}

// recordLocked reports whether the total belongs to the character.
func (f *fameHistory) recordLocked(name string, before, total int64, now time.Time) bool {
	if name == "" {
		return false // not known yet
	}
	day := now.Format("2006-01-02")
	c, known := f.characters[name]
	if !known {
		if f.characters == nil {
			f.characters = make(map[string]CharacterFame)
		}
		// The gain that came with the first total was seen, so it counts.
		start := min(max(0, before), total)
		f.characters[name] = CharacterFame{
			StartedAt:  now,
			StartTotal: start,
			UpdatedAt:  now,
			Total:      total,
			Days:       map[string]FameDay{day: {Total: total, Gained: total - start}},
		}
		f.following = name
		f.lastNew, f.lastAway, f.lastDay = true, 0, day
		return true
	}
	// Total fame never falls, so a lower value is not this character's.
	if total < c.Total {
		return false
	}

	var away int64
	if f.following != name {
		away = min(max(0, before-c.Total), total-c.Total)
	}
	if total > c.Total || f.following != name {
		// A profile with the same total leaves the last record as it was.
		f.lastNew, f.lastAway, f.lastDay = false, away, day
	}
	d := c.Days[day]
	d.Away += away
	d.Gained += total - c.Total - away
	d.Total = total
	c.Days[day] = d
	c.Total = total
	c.UpdatedAt = now
	f.characters[name] = c
	f.following = name
	return true
}

// extendFirst raises the gain of the last growth by n: the game reported more
// gains with the same total. The total stays, so n leaves the start of a new
// character or the fame booked as away.
func (f *fameHistory) extendFirst(name string, n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, known := f.characters[name]
	if !known || f.following != name {
		return
	}
	d := c.Days[f.lastDay]
	if f.lastNew {
		n = min(n, c.StartTotal)
		c.StartTotal -= n
	} else {
		n = min(n, f.lastAway)
		f.lastAway -= n
		d.Away -= n
	}
	d.Gained += n
	c.Days[f.lastDay] = d
	f.characters[name] = c
}

// addType gives a type to n of the fame gained on the day of at. It returns how
// much of n got the type.
func (f *fameHistory) addType(name string, at time.Time, kind fameType, n int64) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, known := f.characters[name]
	if !known {
		return 0
	}
	day := at.Format("2006-01-02")
	d := c.Days[day]
	// A profile read before the event may have booked part of it as away.
	n = min(n, d.Gained-d.PvE-d.Gathering-d.Crafting-d.Fishing)
	if n <= 0 {
		return 0
	}
	var types FameTypes
	current := c.CurrentTypes()
	if current != nil {
		types = *current
	}
	switch kind {
	case famePvE:
		d.PvE += n
		types.PvE += n
		c.TypedAt.PvE = at
	case fameGathering:
		d.Gathering += n
		types.Gathering += n
		c.TypedAt.Gathering = at
	case fameCrafting:
		d.Crafting += n
		types.Crafting += n
		c.TypedAt.Crafting = at
	case fameFishing:
		d.Fishing += n // the profile has no field for it
	default:
		return 0
	}
	types.Accounted += n
	if current != nil {
		c.Types, d.Types = &types, &types
	}
	c.Days[day] = d
	f.characters[name] = c
	return n
}

// removePvE takes back what addType booked as PvE on the day of at.
func (f *fameHistory) removePvE(name string, at time.Time, n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, known := f.characters[name]
	if !known {
		return
	}
	day := at.Format("2006-01-02")
	d := c.Days[day]
	d.PvE -= n
	if current := c.CurrentTypes(); current != nil {
		types := *current
		types.PvE -= n
		types.Accounted -= n
		c.Types, d.Types = &types, &types
	}
	c.Days[day] = d
	f.characters[name] = c
}

// CurrentTypes returns the split of the total, or nil when no profile was read.
// A history written before the split was kept has only the profiles.
func (c CharacterFame) CurrentTypes() *FameTypes {
	if c.Types != nil || len(c.Profiles) == 0 {
		return c.Types
	}
	return c.Profiles[slices.Max(slices.Collect(maps.Keys(c.Profiles)))].Types()
}

// Types returns the split the profile shows.
func (p FameProfile) Types() *FameTypes {
	return &FameTypes{PvP: p.PvP, PvE: p.PvE, Gathering: p.Gathering, Crafting: p.Crafting, Accounted: p.TotalFame}
}

// correctTypes replaces the split by the one of a profile. A type keeps a higher
// value while its last gain is recent enough to be missing there. Before the
// first profile only what was seen is known, and a type cannot have less.
func (c *CharacterFame) correctTypes(p FameProfile) {
	types := p.Types()
	old := c.CurrentTypes()
	if old == nil {
		old = &FameTypes{}
		for _, d := range c.Days {
			old.PvE += d.PvE
			old.Gathering += d.Gathering
			old.Crafting += d.Crafting
		}
	}
	keep := func(at time.Time, now *int64, before int64) {
		if p.ReadAt.Sub(at) < profileLag {
			*now = max(*now, before)
		}
	}
	keep(c.TypedAt.PvE, &types.PvE, old.PvE)
	keep(c.TypedAt.Gathering, &types.Gathering, old.Gathering)
	keep(c.TypedAt.Crafting, &types.Crafting, old.Crafting)
	day := p.ReadAt.Format("2006-01-02")
	d := c.Days[day]
	c.Types, d.Types = types, types
	c.Days[day] = d
}

// addFishEaten books n fame from an eaten fish on a day.
func (f *fameHistory) addFishEaten(name, day string, n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, known := f.characters[name]
	if !known || n <= 0 {
		return
	}
	d, ok := c.Days[day]
	if !ok {
		d.Total = c.Total // nothing else happened that day yet
	}
	d.FishEaten += n
	c.Days[day] = d
}

// total returns the last total of the character, or 0 when there is none.
func (f *fameHistory) total(name string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.characters[name].Total
}

// recordProfile stores a profile as the last one of its day. Its total counts
// like the total of a fame event. Both change under one lock: a server switch
// in between would leave the profile in the other server's history.
func (f *fameHistory) recordProfile(name string, p FameProfile) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.recordLocked(name, p.TotalFame, p.TotalFame, p.ReadAt) {
		return
	}
	c := f.characters[name]
	c.correctTypes(p)
	if c.Profiles == nil {
		c.Profiles = make(map[string]FameProfile)
	}
	c.Profiles[p.ReadAt.Format("2006-01-02")] = p
	f.characters[name] = c
}

// snapshot returns a copy that shares nothing with the history.
func (f *fameHistory) snapshot() map[string]CharacterFame {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]CharacterFame, len(f.characters))
	for name, c := range f.characters {
		c.Types = c.Types.clone()
		c.ReSpec = c.ReSpec.clone()
		c.Points = clonePoints(c.Points)
		c.Days = maps.Clone(c.Days)
		for day, d := range c.Days {
			d.Types = d.Types.clone()
			c.Days[day] = d
		}
		c.Profiles = maps.Clone(c.Profiles)
		out[name] = c
	}
	return out
}

func (f *fameHistory) replace(characters map[string]CharacterFame) {
	for name, c := range characters {
		if c.Days == nil {
			c.Days = make(map[string]FameDay)
			characters[name] = c
		}
	}
	f.mu.Lock()
	f.characters = characters
	f.following = ""
	f.mu.Unlock()
}

// handleCharacterStats reads the profile the game sends when the player opens
// one. Only the local character's is kept. It may also tell who that is.
func (h *AlbionHandler) handleCharacterStats(params photon.Params) {
	h.fameMu.Lock() // a fame event must not see the history change halfway
	defer h.fameMu.Unlock()
	if h.localObject == 0 {
		h.setLocalObject(params) // ours, whoever the profile is of
	}
	name := getString(params, 1)
	h.identifyByProfile(name, number(params, 7)/10000)
	if name == "" || name != h.GetLocalPlayer() {
		return
	}
	whole := func(key byte) int64 { return number(params, key) / 10000 } // FixPoint
	p := FameProfile{
		ReadAt:        h.nowFunc(),
		TotalFame:     whole(7),
		PvP:           whole(11),
		PvE:           whole(13),
		Gathering:     whole(14),
		Crafting:      whole(16),
		Unidentified:  whole(21),
		Silver:        whole(6),
		PlayersKilled: number(params, 10),
	}
	if p.TotalFame <= 0 {
		return // not a profile we understand
	}
	h.fameHistory.recordProfile(name, p)
}

// SaveFameHistory persists the total fame of each character to path.
func (h *AlbionHandler) SaveFameHistory(path string) error {
	return storage.Save(path, fameHistoryFile{
		Version:    fameHistoryVersion,
		Characters: h.fameHistory.snapshot(),
	})
}

// FameHistory returns a copy of the total fame of each character of the active
// server, by name.
func (h *AlbionHandler) FameHistory() map[string]CharacterFame {
	return h.fameHistory.snapshot()
}

// ReadFameHistory returns the characters stored in path, and none when there
// is no such file. Unlike LoadFameHistory it changes nothing.
func ReadFameHistory(path string) (map[string]CharacterFame, error) {
	f, err := storage.Load[fameHistoryFile](path)
	return f.Characters, err
}

// LoadFameHistory restores the total fame of each character from path. A
// missing file is an empty history. A file that cannot be read is returned as
// err and leaves the history unchanged. It is also moved aside, because the
// next save would replace a history that cannot be collected again.
func (h *AlbionHandler) LoadFameHistory(path string) error {
	characters, err := ReadFameHistory(path)
	if err != nil {
		return h.keepAside(path, err)
	}
	h.fameHistory.replace(characters)
	return nil
}

// keepAside renames a history that failed to load with err, and returns err with
// the new name.
func (h *AlbionHandler) keepAside(path string, err error) error {
	base := path + ".corrupt-" + h.nowFunc().Format("20060102-150405")
	aside := base
	for i := 2; ; i++ { // never replace an earlier copy
		if _, statErr := os.Lstat(aside); statErr != nil {
			break
		}
		aside = fmt.Sprintf("%s-%d", base, i)
	}
	if renameErr := os.Rename(path, aside); renameErr != nil {
		return errors.Join(err, renameErr)
	}
	return fmt.Errorf("%w (kept as %s)", err, aside)
}
