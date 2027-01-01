// Package gamedata reads items, mobs and zones from the files of an installed
// Albion Online. It never writes to the game's folder.
package gamedata

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/cantalupo555/albion-lens/internal/storage"
)

// Item is one item, with the number the game uses for it in network events.
type Item struct {
	Index      int    `json:"i"`
	UniqueName string `json:"u"`
	Name       string `json:"n,omitempty"` // English name, empty when the game has none
	// Category is the ID of the Category that the item has in the market, or of one that
	// is not in the menu. It is empty for what the market does not sell.
	Category string `json:"c,omitempty"`
}

// Category is a part of the menu of the market, in the order of the game.
type Category struct {
	// ID has the ones above it in front: weapons/axe/axe_halberd.
	ID   string     `json:"i"`
	Name string     `json:"n"`
	Subs []Category `json:"s,omitempty"`
}

// Mob is one mob. Its position in the list is what network events refer to.
type Mob struct {
	UniqueName string `json:"u"`
	Tier       int    `json:"t"`
	Health     int    `json:"h,omitempty"` // the most it has, before any bonus
}

// Spell is one spell. Its position in the list is what network events refer to.
type Spell struct {
	UniqueName string `json:"u"`
	Name       string `json:"n,omitempty"` // English name, empty when the game has none
}

// MobHealth has by how much the game multiplies the health of the mobs of random
// dungeons. It is empty when the game does not tell all of it.
type MobHealth struct {
	Levels []float64 `json:"levels"` // by the level of the dungeon, from 0
	Zones  []float64 `json:"zones"`  // that the map with the entrance can have, with 1 for most
}

// Zone is one map. Tier and Area are empty when its file name does not tell them.
type Zone struct {
	Index string `json:"i"`
	Name  string `json:"n"`
	Tier  string `json:"t,omitempty"`
	Area  string `json:"a,omitempty"` // CTY, OUT, ROY, MIS or empty
	Type  string `json:"y,omitempty"`
}

// Challenge has the goals of the challenge of one month, in points.
type Challenge struct {
	Month int   `json:"m"`
	Daily int64 `json:"d"` // for the daily bonus
	Total int64 `json:"t"` // for the whole month
}

// Rank is one rank of the factions or of another standing. In a faction its title
// depends on the land that names it, such as Mountain for Fort Sterling.
type Rank struct {
	Standing int64             `json:"s"` // the least standing it needs
	Titles   map[string]string `json:"t"` // English, by faction or standing
}

// Data is what the app uses from the game's files.
type Data struct {
	Items []Item `json:"items"`
	Mobs  []Mob  `json:"mobs"`
	Zones []Zone `json:"zones"`
	// Spells is empty when the game does not tell them.
	Spells []Spell `json:"spells"`

	MobHealth MobHealth `json:"mob_health"`
	// Challenges is empty when the game does not tell them.
	Challenges []Challenge `json:"challenges"`
	// Ranks is empty when the game does not tell them.
	Ranks []Rank `json:"ranks"`
	// FactionDaily has the faction points of one day that give a reward each,
	// from the lowest. It is empty when the game does not tell them.
	FactionDaily []int64 `json:"faction_daily"`
	// Standings has the ranks of the standings outside the factions, by the name
	// the game gives them, such as mistcity. It is empty when it does not tell.
	Standings map[string][]Rank `json:"standings"`
	// Sources has the English name of what leaves loot, by what the game sends for
	// it: @MOB_KEEPER_GIANT for a mob, and the unique name for a chest.
	Sources map[string]string `json:"sources"`
	// Categories is the menu of the market, only with what has items. It is empty when the
	// game does not tell it.
	Categories []Category `json:"categories"`
	// PremiumGold is how much gold 30 days of Premium cost. It is zero when the
	// game does not tell.
	PremiumGold int64 `json:"premium_gold"`
}

// ErrNotFound means that no folder has the game's data files.
var ErrNotFound = errors.New("Albion Online was not found")

// cacheVersion must change whenever the extracted data does.
const cacheVersion = 11

// cache is what is stored after an extraction. Files tells whether the game was
// updated since then.
type cache struct {
	Version int         `json:"version"`
	Folder  string      `json:"folder"`
	Files   []fileStamp `json:"files"`
	Data    Data        `json:"data"`
}

type fileStamp struct {
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// Folders the package uses, replaced in tests.
var (
	installFolders = defaultFolders
	cacheFile      = func() (string, error) {
		dir, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "albion-lens", "game-data.json"), nil
	}
	choiceFile = func() (string, error) { return storage.DataFile("game-folder.json") }
)

// LoadInstalled loads the data of the installed game: the folder the user chose,
// or else the usual ones. It also returns the folder it used. An installation
// that cannot be read, such as a partial copy, does not hide the next ones.
func LoadInstalled() (*Data, string, error) {
	folders := installFolders()
	if chosen := chosenFolder(); chosen != "" {
		folders = append([]string{chosen}, folders...)
	}
	var firstErr error
	for _, folder := range withoutRepeats(folders) {
		found, ok := Find(folder)
		if !ok {
			continue
		}
		data, err := Load(found)
		if err == nil {
			return data, found, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, "", firstErr
	}
	return nil, "", ErrNotFound
}

// LoadFrom loads the game at or below folder. It also returns the folder with its
// data.
func LoadFrom(folder string) (*Data, string, error) {
	found, ok := Find(folder)
	if !ok {
		return nil, "", fmt.Errorf("%w in %s", ErrNotFound, folder)
	}
	data, err := Load(found)
	if err != nil {
		return nil, "", err
	}
	return data, found, nil
}

// Choose is LoadFrom that also remembers folder for the next start, unless the
// game cannot be loaded.
func Choose(folder string) (*Data, string, error) {
	data, found, err := LoadFrom(folder)
	if err != nil {
		return nil, "", err
	}
	path, err := choiceFile()
	if err == nil {
		err = storage.Save(path, folder)
	}
	if err != nil {
		return data, found, fmt.Errorf("the folder is in use but could not be remembered: %w", err)
	}
	return data, found, nil
}

func chosenFolder() string {
	path, err := choiceFile()
	if err != nil {
		return ""
	}
	folder, _ := storage.Load[string](path) // the game may still be in a usual place
	return folder
}

// withoutRepeats keeps the first of each folder: several places may point to the
// same one, and searching it is slow.
func withoutRepeats(folders []string) []string {
	seen := make(map[string]bool, len(folders))
	return slices.DeleteFunc(slices.Clone(folders), func(folder string) bool {
		key := folderKey(folder)
		repeated := seen[key]
		seen[key] = true
		return repeated
	})
}

// folderKey is the same for two spellings of a folder and for a link to it:
// Steam on Linux has one to its own folder.
func folderKey(folder string) string {
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		folder = real
	}
	folder = filepath.Clean(folder)
	if runtime.GOOS == "windows" {
		return strings.ToLower(folder)
	}
	return folder
}

// Load returns the data in a folder that Find returned. Reading the game's files
// takes seconds, so the result is stored and reused until they change.
func Load(folder string) (*Data, error) {
	files, err := stampFiles(folder)
	if err != nil {
		return nil, err
	}
	path, cacheErr := cacheFile()
	if cacheErr == nil {
		// A cache that cannot be read is simply made again.
		if stored, err := storage.Load[cache](path); err == nil && stored.Version == cacheVersion &&
			folderKey(stored.Folder) == folderKey(folder) && slices.EqualFunc(stored.Files, files, fileStamp.equal) {
			return &stored.Data, nil
		}
	}
	data, err := extract(folder)
	if err != nil {
		return nil, fmt.Errorf("could not read the game files in %s: %w", folder, err)
	}
	if cacheErr == nil {
		// Without a cache the next start only takes longer.
		_ = storage.Save(path, cache{Version: cacheVersion, Folder: folder, Files: files, Data: *data})
	}
	return data, nil
}

func (s fileStamp) equal(other fileStamp) bool {
	return s.Size == other.Size && s.Modified.Equal(other.Modified)
}

func stampFiles(folder string) ([]fileStamp, error) {
	stamps := make([]fileStamp, 0, len(dataFiles))
	for _, name := range dataFiles {
		info, err := os.Stat(filepath.Join(folder, name))
		if err != nil {
			return nil, err
		}
		stamps = append(stamps, fileStamp{Size: info.Size(), Modified: info.ModTime()})
	}
	for _, name := range []string{challengesFile, factionsFile, standingsFile, chestsFile, dungeonsFile, settingsFile, spellsFile} {
		var stamp fileStamp // the app works without this file
		if info, err := os.Stat(filepath.Join(folder, name)); err == nil {
			stamp = fileStamp{Size: info.Size(), Modified: info.ModTime()}
		}
		stamps = append(stamps, stamp)
	}
	return stamps, nil
}

func extract(folder string) (*Data, error) {
	var data Data
	var group errgroup.Group
	group.Go(func() error {
		items, names, categories, err := readItems(folder)
		if err != nil {
			return err
		}
		mobs, sources, err := readMobs(folder)
		if err != nil {
			return err
		}
		data.Mobs = mobs
		maps.Copy(sources, readChests(folder))
		ranks := readRanks(folder)
		standings := readStandings(folder)
		spells, spellKeys := readSpells(folder)
		texts := make(map[string]string, len(names)+len(spellKeys))
		for _, key := range spellKeys {
			wantText(texts, key)
		}
		wantCategories(texts, categories)
		for _, name := range names {
			name.want(texts)
		}
		for _, rank := range ranks {
			rank.want(texts)
		}
		for _, ranks := range standings {
			for _, rank := range ranks {
				rank.want(texts)
			}
		}
		for _, key := range sources {
			wantText(texts, key)
		}
		if err := readTexts(folder, texts); err != nil {
			return err
		}
		data.Sources = make(map[string]string, len(sources))
		for source, key := range sources {
			if text := texts[key]; text != "" {
				data.Sources[source] = text
			}
		}
		for i, name := range names {
			items[i].Name = name.in(texts)
		}
		data.Items = items
		data.Categories = menu(categories, items, texts)
		for i, key := range spellKeys {
			spells[i].Name = texts[strings.ToUpper(key)]
		}
		data.Spells = spells
		for _, rank := range ranks {
			data.Ranks = append(data.Ranks, rank.in(texts))
		}
		data.Standings = make(map[string][]Rank, len(standings))
		for name, ranks := range standings {
			for _, rank := range ranks {
				data.Standings[name] = append(data.Standings[name], rank.in(texts))
			}
		}
		return nil
	})
	group.Go(func() (err error) { data.Zones, err = readZones(folder); return err })
	group.Go(func() error { data.Challenges = readChallenges(folder); return nil })
	group.Go(func() error { data.MobHealth = readMobHealth(folder); return nil })
	group.Go(func() error { data.PremiumGold = readPremiumGold(folder); return nil })
	group.Go(func() error { data.FactionDaily = readFactionDaily(folder); return nil })
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return &data, nil
}
