package handlers

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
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
}

// record stores a total reported by the game. before is the total without the
// gain that came with it. Both are whole fame.
func (f *fameHistory) record(name string, before, total int64, now time.Time) {
	if name == "" {
		return // not known until the next map change
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	day := now.Format("2006-01-02")
	c, known := f.characters[name]
	if !known {
		if f.characters == nil {
			f.characters = make(map[string]CharacterFame)
		}
		f.characters[name] = CharacterFame{
			StartedAt:  now,
			StartTotal: total,
			UpdatedAt:  now,
			Total:      total,
			Days:       map[string]FameDay{day: {Total: total}},
		}
		f.following = name
		return
	}
	// Total fame never falls, so a lower value is not this character's.
	if total < c.Total {
		return
	}

	var away int64
	if f.following != name {
		away = min(max(0, before-c.Total), total-c.Total)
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
}

// snapshot returns a copy that shares nothing with the history.
func (f *fameHistory) snapshot() map[string]CharacterFame {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]CharacterFame, len(f.characters))
	for name, c := range f.characters {
		c.Days = maps.Clone(c.Days)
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

// SaveFameHistory persists the total fame of each character to path.
func (h *AlbionHandler) SaveFameHistory(path string) error {
	return storage.Save(path, fameHistoryFile{
		Version:    fameHistoryVersion,
		Characters: h.fameHistory.snapshot(),
	})
}

// LoadFameHistory restores the total fame of each character from path. A
// missing file is an empty history. A file that cannot be read is returned as
// err and leaves the history unchanged. It is also moved aside, because the
// next save would replace a history that cannot be collected again.
func (h *AlbionHandler) LoadFameHistory(path string) error {
	f, err := storage.Load[fameHistoryFile](path)
	if err != nil {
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
	h.fameHistory.replace(f.Characters)
	return nil
}
