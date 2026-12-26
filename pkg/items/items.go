// Package items provides item ID to name translation using ao-bin-dumps data
package items

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	Index       int // Number the game uses for the item in network events
	Tier        int // Parsed tier (1-8)
	Enchantment int // Enchantment level (0-4)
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

// LoadFromFile loads items from the formatted/items.json file of ao-bin-dumps.
// On error the items already loaded are kept.
func (d *ItemDatabase) LoadFromFile(filePath string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("failed to read items file: %w", err)
	}

	if err := d.parseItemsJSON(data); err != nil {
		return fmt.Errorf("%s: %w", filePath, err)
	}
	return nil
}

// LoadFromPath finds and loads the item list from an ao-bin-dumps folder, its
// formatted subfolder, or a folder next to or above it.
func (d *ItemDatabase) LoadFromPath(basePath string) error {
	paths := []string{
		filepath.Join(basePath, "formatted", "items.json"),
		filepath.Join(basePath, "ao-bin-dumps", "formatted", "items.json"),
		filepath.Join(basePath, "..", "ao-bin-dumps", "formatted", "items.json"),
		filepath.Join(basePath, "items.json"),
	}

	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return d.LoadFromFile(path)
		}
	}

	return fmt.Errorf("formatted/items.json not found in any of the expected locations")
}

// parseItemsJSON parses the item list. It needs the formatted file because the
// other items.json groups items by category, which loses the order that gives
// each item its number.
func (d *ItemDatabase) parseItemsJSON(data []byte) error {
	var list []struct {
		Index      string
		UniqueName string
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("not the formatted item list of ao-bin-dumps: %w", err)
	}

	items := make(map[string]ItemInfo, len(list))
	itemsByID := make(map[int]ItemInfo, len(list))
	for _, entry := range list {
		index, err := strconv.Atoi(entry.Index)
		if err != nil || entry.UniqueName == "" {
			continue
		}
		info := ItemInfo{UniqueName: entry.UniqueName, Index: index}
		info.Tier, info.Enchantment = parseTierAndEnchantment(entry.UniqueName)
		items[info.UniqueName] = info
		itemsByID[index] = info
	}
	if len(itemsByID) == 0 {
		return fmt.Errorf("the item list has no items")
	}

	d.items = items
	d.itemsByID = itemsByID
	d.loaded = true
	return nil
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
			return formatItemName(info.UniqueName)
		}
		return fmt.Sprintf("Item#%d", id)
	case int32:
		if info, ok := d.itemsByID[int(id)]; ok {
			return formatItemName(info.UniqueName)
		}
		return fmt.Sprintf("Item#%d", id)
	case int64:
		if info, ok := d.itemsByID[int(id)]; ok {
			return formatItemName(info.UniqueName)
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
