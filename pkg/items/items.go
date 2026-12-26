// Package items provides item ID to name translation using the data of the
// installed game
package items

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

// ItemDatabase holds the loaded items data
type ItemDatabase struct {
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
	for _, item := range list {
		info := ItemInfo{UniqueName: item.UniqueName, Name: item.Name, Index: item.Index}
		info.Tier, info.Enchantment = parseTierAndEnchantment(info.UniqueName)
		d.items[info.UniqueName] = info
		d.itemsByID[info.Index] = info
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
