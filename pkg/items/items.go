// Package items provides item ID to name translation using the data of the
// installed game
package items

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

// ItemDatabase holds the loaded items data
type ItemDatabase struct {
	searched  map[string]string   // the name that Search looks at, of each item that the market sells
	items     map[string]ItemInfo // key: uniquename (e.g., "T4_BAG")
	itemsByID map[int]ItemInfo    // key: number used in network events
	mu        sync.RWMutex
	loaded    bool
}

// ItemInfo contains item information
type ItemInfo struct {
	UniqueName  string
	Name        string // English name, empty when the game has none
	Index       int    // Number the game uses for the item in network events
	Tier        int    // Parsed tier (1-8)
	Enchantment int    // Enchantment level (0-4)
	Category    string // where it is in the market, as in gamedata.Category, empty when it is not sold
}

// Global database instance
var db *ItemDatabase
var once sync.Once

// GetDatabase returns the global item database
func GetDatabase() *ItemDatabase {
	once.Do(func() {
		db = &ItemDatabase{
			items:     make(map[string]ItemInfo),
			itemsByID: make(map[int]ItemInfo),
		}
	})
	return db
}

// LoadGame replaces the items by those of the installed game.
func (d *ItemDatabase) LoadGame(list []gamedata.Item) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.items = make(map[string]ItemInfo, len(list))
	d.itemsByID = make(map[int]ItemInfo, len(list))
	d.searched = make(map[string]string, len(list))
	for _, item := range list {
		info := ItemInfo{UniqueName: item.UniqueName, Name: item.Name, Index: item.Index, Category: item.Category}
		info.Tier, info.Enchantment = parseTierAndEnchantment(info.UniqueName)
		d.items[info.UniqueName] = info
		d.itemsByID[info.Index] = info
		if info.Name != "" && info.Category != "" {
			d.searched[info.UniqueName] = " " + searchText(info.displayName()) + " " // so that each word is between spaces
		}
	}
	d.loaded = true
}

// displayName is the name players know, with the tier in front, since it alone
// does not tell the enchantment: "T4.1 Adept's Bag".
func (info ItemInfo) displayName() string {
	if info.Name == "" {
		return formatItemName(info.UniqueName)
	}
	switch {
	case info.Tier == 0:
		return info.Name
	case info.Enchantment == 0:
		return fmt.Sprintf("T%d %s", info.Tier, info.Name)
	}
	return fmt.Sprintf("T%d.%d %s", info.Tier, info.Enchantment, info.Name)
}

// parseTierAndEnchantment extracts tier and enchantment from item name
func parseTierAndEnchantment(name string) (tier int, enchantment int) {
	// Format examples: T4_BAG, T4_BAG@1, T8_LEATHER@3
	parts := strings.Split(name, "@")
	baseName := parts[0]

	if len(parts) > 1 {
		if e, err := strconv.Atoi(parts[1]); err == nil {
			enchantment = e
		}
	}

	if len(baseName) >= 2 && baseName[0] == 'T' {
		if t, err := strconv.Atoi(string(baseName[1])); err == nil {
			tier = t
		}
	}

	return
}

// GetByUniqueName returns item info by unique name
func (d *ItemDatabase) GetByUniqueName(name string) (ItemInfo, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	info, ok := d.items[name]
	return info, ok
}

// GetByID returns item info by numeric ID
func (d *ItemDatabase) GetByID(id int) (ItemInfo, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	info, ok := d.itemsByID[id]
	return info, ok
}

// GetItemName returns a human-readable name for an item
// It accepts either a numeric ID or a string unique name
func (d *ItemDatabase) GetItemName(itemID interface{}) string {
	d.mu.RLock()
	defer d.mu.RUnlock()

	switch id := itemID.(type) {
	case int:
		if info, ok := d.itemsByID[id]; ok {
			return info.displayName()
		}
		return fmt.Sprintf("Item#%d", id)
	case int32:
		if info, ok := d.itemsByID[int(id)]; ok {
			return info.displayName()
		}
		return fmt.Sprintf("Item#%d", id)
	case int64:
		if info, ok := d.itemsByID[int(id)]; ok {
			return info.displayName()
		}
		return fmt.Sprintf("Item#%d", id)
	case string:
		return formatItemName(id)
	default:
		return fmt.Sprintf("Item<%v>", itemID)
	}
}

// formatItemName converts internal name to readable format
// T4_BAG -> "T4 Bag"
// T8_LEATHER@3 -> "T8.3 Leather"
func formatItemName(name string) string {
	if name == "" {
		return "Unknown"
	}

	// Handle enchantment suffix
	parts := strings.Split(name, "@")
	baseName := parts[0]
	enchant := ""
	if len(parts) > 1 {
		enchant = "." + parts[1]
	}

	// Split by underscore and format
	nameParts := strings.Split(baseName, "_")
	if len(nameParts) == 0 {
		return name
	}

	// First part is typically tier (T4, T5, etc.)
	if len(nameParts[0]) >= 2 && nameParts[0][0] == 'T' {
		tier := nameParts[0] + enchant
		rest := strings.Join(nameParts[1:], " ")
		rest = strings.Title(strings.ToLower(rest))
		return fmt.Sprintf("%s %s", tier, rest)
	}

	return strings.Title(strings.ToLower(strings.ReplaceAll(name, "_", " ")))
}

// IsLoaded returns whether the database has been loaded
func (d *ItemDatabase) IsLoaded() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.loaded
}

// ItemCount returns the number of loaded items
func (d *ItemDatabase) ItemCount() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.items)
}

// Query is what to look for. The zero Tier and a negative Enchantment are for all.
type Query struct {
	Text        string // every word must be in the name, which has the tier in front
	Category    string // an ID of gamedata.Category, or empty for all
	Tier        int
	Enchantment int
}

// Search returns up to limit items that the market sells: first the ones with the words as
// they are in the name, then by tier and enchantment. Without a word or a category it
// returns nothing.
func (d *ItemDatabase) Search(q Query, limit int) []ItemInfo {
	words := strings.Fields(searchText(q.Text))
	if len(words) == 0 && q.Category == "" {
		return nil
	}
	type match struct {
		ItemInfo
		partial int // words that are only a part of one in the name
	}
	var found []match
	d.mu.RLock()
	for unique, name := range d.searched {
		info := d.items[unique]
		if !inCategory(info.Category, q.Category) || q.Tier > 0 && info.Tier != q.Tier || q.Enchantment >= 0 && info.Enchantment != q.Enchantment {
			continue
		}
		m := match{ItemInfo: info}
		for _, word := range words {
			if !strings.Contains(name, word) {
				m.partial = -1
				break
			}
			if !strings.Contains(name, " "+word+" ") {
				m.partial++
			}
		}
		if m.partial >= 0 {
			found = append(found, m)
		}
	}
	d.mu.RUnlock()
	slices.SortFunc(found, func(a, b match) int {
		return cmp.Or(cmp.Compare(a.partial, b.partial), cmp.Compare(a.Tier, b.Tier),
			cmp.Compare(a.Enchantment, b.Enchantment), cmp.Compare(a.Name, b.Name), cmp.Compare(a.UniqueName, b.UniqueName))
	})
	found = found[:max(0, min(limit, len(found)))]
	out := make([]ItemInfo, 0, len(found))
	for _, m := range found {
		out = append(out, m.ItemInfo)
	}
	return out
}

func inCategory(category, wanted string) bool {
	return wanted == "" || category == wanted || strings.HasPrefix(category, wanted+"/")
}

// searchText leaves out what people do not type, as the apostrophe of "Adept's".
func searchText(s string) string { return apostrophes.Replace(strings.ToLower(s)) }

var apostrophes = strings.NewReplacer("'", "", "’", "")
