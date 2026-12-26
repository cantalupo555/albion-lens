package items

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// resetDatabase resets the global database for testing
func resetDatabase() {
	db = nil
	once = sync.Once{}
}

// TestGetDatabase tests singleton database creation
func TestGetDatabase(t *testing.T) {
	resetDatabase()

	db1 := GetDatabase()
	if db1 == nil {
		t.Fatal("GetDatabase returned nil")
	}

	db2 := GetDatabase()
	if db1 != db2 {
		t.Error("GetDatabase should return the same instance")
	}

	if db1.items == nil {
		t.Error("items map not initialized")
	}

	if db1.itemsByID == nil {
		t.Error("itemsByID map not initialized")
	}
}

// TestIsLoaded tests the loaded state
func TestIsLoaded(t *testing.T) {
	resetDatabase()
	db := GetDatabase()

	if db.IsLoaded() {
		t.Error("database should not be loaded initially")
	}
}

// TestItemCount tests item counting
func TestItemCount(t *testing.T) {
	resetDatabase()
	db := GetDatabase()

	if db.ItemCount() != 0 {
		t.Error("initial item count should be 0")
	}
}

// TestParseTierAndEnchantment tests tier and enchantment parsing
func TestParseTierAndEnchantment(t *testing.T) {
	testCases := []struct {
		name            string
		expectedTier    int
		expectedEnchant int
	}{
		{"T4_BAG", 4, 0},
		{"T8_LEATHER", 8, 0},
		{"T4_BAG@1", 4, 1},
		{"T8_LEATHER@3", 8, 3},
		{"T6_SWORD@2", 6, 2},
		{"T1_WOOD", 1, 0},
		{"SOME_ITEM", 0, 0},     // No tier prefix
		{"T4", 4, 0},            // Just tier
		{"@2", 0, 2},            // Just enchantment
		{"", 0, 0},              // Empty string
		{"NOTIER_ITEM@1", 0, 1}, // No tier but has enchantment
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tier, enchant := parseTierAndEnchantment(tc.name)
			if tier != tc.expectedTier {
				t.Errorf("tier: expected %d, got %d", tc.expectedTier, tier)
			}
			if enchant != tc.expectedEnchant {
				t.Errorf("enchantment: expected %d, got %d", tc.expectedEnchant, enchant)
			}
		})
	}
}

// TestFormatItemName tests item name formatting
func TestFormatItemName(t *testing.T) {
	testCases := []struct {
		input    string
		expected string
	}{
		{"T4_BAG", "T4 Bag"},
		{"T8_LEATHER", "T8 Leather"},
		{"T4_BAG@1", "T4.1 Bag"},
		{"T8_LEATHER@3", "T8.3 Leather"},
		{"T6_LONG_SWORD", "T6 Long Sword"},
		{"SOME_RANDOM_ITEM", "Some Random Item"},
		{"", "Unknown"},
		{"T4", "T4 "},
	}

	for _, tc := range testCases {
		t.Run(tc.input, func(t *testing.T) {
			result := formatItemName(tc.input)
			if result != tc.expected {
				t.Errorf("expected '%s', got '%s'", tc.expected, result)
			}
		})
	}
}

// TestGetByUniqueName tests retrieval by unique name
func TestGetByUniqueName(t *testing.T) {
	resetDatabase()
	db := GetDatabase()

	// Add test item directly
	db.mu.Lock()
	db.items["T4_TEST_ITEM"] = ItemInfo{
		UniqueName: "T4_TEST_ITEM",
		Index:      1,
		Tier:       4,
	}
	db.mu.Unlock()

	// Test retrieval
	info, ok := db.GetByUniqueName("T4_TEST_ITEM")
	if !ok {
		t.Fatal("item not found")
	}

	if info.UniqueName != "T4_TEST_ITEM" {
		t.Errorf("expected 'T4_TEST_ITEM', got '%s'", info.UniqueName)
	}

	if info.Tier != 4 {
		t.Errorf("expected tier 4, got %d", info.Tier)
	}

	// Test missing item
	_, ok = db.GetByUniqueName("NONEXISTENT")
	if ok {
		t.Error("should return false for missing item")
	}
}

// TestGetByID tests retrieval by numeric ID
func TestGetByID(t *testing.T) {
	resetDatabase()
	db := GetDatabase()

	// Add test item directly
	db.mu.Lock()
	db.itemsByID[42] = ItemInfo{
		UniqueName: "T5_SWORD",
		Index:      42,
		Tier:       5,
	}
	db.mu.Unlock()

	// Test retrieval
	info, ok := db.GetByID(42)
	if !ok {
		t.Fatal("item not found")
	}

	if info.UniqueName != "T5_SWORD" {
		t.Errorf("expected 'T5_SWORD', got '%s'", info.UniqueName)
	}

	// Test missing item
	_, ok = db.GetByID(9999)
	if ok {
		t.Error("should return false for missing item")
	}
}

// TestGetItemName tests the GetItemName method with various input types
func TestGetItemName(t *testing.T) {
	resetDatabase()
	db := GetDatabase()

	// Add test items
	db.mu.Lock()
	db.itemsByID[100] = ItemInfo{UniqueName: "T4_BAG", Index: 100}
	db.itemsByID[200] = ItemInfo{UniqueName: "T8_LEATHER@3", Index: 200}
	db.mu.Unlock()

	// Test int
	name := db.GetItemName(100)
	if name != "T4 Bag" {
		t.Errorf("int: expected 'T4 Bag', got '%s'", name)
	}

	// Test int32
	name = db.GetItemName(int32(100))
	if name != "T4 Bag" {
		t.Errorf("int32: expected 'T4 Bag', got '%s'", name)
	}

	// Test int64
	name = db.GetItemName(int64(200))
	if name != "T8.3 Leather" {
		t.Errorf("int64: expected 'T8.3 Leather', got '%s'", name)
	}

	// Test string
	name = db.GetItemName("T6_SWORD")
	if name != "T6 Sword" {
		t.Errorf("string: expected 'T6 Sword', got '%s'", name)
	}

	// Test missing ID
	name = db.GetItemName(9999)
	if name != "Item#9999" {
		t.Errorf("missing: expected 'Item#9999', got '%s'", name)
	}

	// Test unknown type
	name = db.GetItemName(3.14)
	if name != "Item<3.14>" {
		t.Errorf("unknown type: expected 'Item<3.14>', got '%s'", name)
	}
}

// indexedItems is an excerpt of formatted/items.json (2026-11-26).
const indexedItems = `[
	{"Index": "1", "UniqueName": "UNIQUE_HIDEOUT", "LocalizedNames": {"EN-US": "Hideout Construction Kit"}},
	{"Index": "1501", "UniqueName": "T5_ARTEFACT_2H_KNUCKLES_HELL", "LocalizedNames": null},
	{"Index": "4501", "UniqueName": "T7_SHOES_LEATHER_UNDEAD@3"},
	{"Index": "12254", "UniqueName": "T8_JOURNAL_FISHING_EMPTY"},
	{"Index": "12255", "UniqueName": "T8_JOURNAL_FISHING_FULL"}
]`

// groupedItems has the format of the items.json at the root of ao-bin-dumps.
const groupedItems = `{"items": {"simpleitem": [{"@uniquename": "T4_BAG"}]}}`

func writeItems(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFromFileUsesGameIndexes(t *testing.T) {
	resetDatabase()
	db := GetDatabase()
	path := filepath.Join(t.TempDir(), "items.json")
	writeItems(t, path, indexedItems)

	if err := db.LoadFromFile(path); err != nil {
		t.Fatal(err)
	}
	if !db.IsLoaded() || db.ItemCount() != 5 {
		t.Fatalf("loaded = %v, count = %d; want true, 5", db.IsLoaded(), db.ItemCount())
	}
	for id, want := range map[int32]string{
		1:     "Unique Hideout",
		1501:  "T5 Artefact 2h Knuckles Hell",
		4501:  "T7.3 Shoes Leather Undead",
		12254: "T8 Journal Fishing Empty",
		12255: "T8 Journal Fishing Full",
		2:     "Item#2",
	} {
		if got := db.GetItemName(id); got != want {
			t.Errorf("item %d = %q, want %q", id, got, want)
		}
	}
	info, ok := db.GetByUniqueName("T7_SHOES_LEATHER_UNDEAD@3")
	if want := (ItemInfo{UniqueName: "T7_SHOES_LEATHER_UNDEAD@3", Index: 4501, Tier: 7, Enchantment: 3}); !ok || info != want {
		t.Errorf("got %+v, %v; want %+v", info, ok, want)
	}
}

func TestLoadFromFileErrors(t *testing.T) {
	for name, content := range map[string]string{
		"invalid JSON":        "not valid json",
		"grouped by category": groupedItems,
		"empty list":          "[]",
		"no usable item":      `[{"Index": "x", "UniqueName": "T4_BAG"}, {"Index": "1"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			resetDatabase()
			db := GetDatabase()
			dir := t.TempDir()
			good, bad := filepath.Join(dir, "good.json"), filepath.Join(dir, "bad.json")
			writeItems(t, good, indexedItems)
			writeItems(t, bad, content)

			if err := db.LoadFromFile(bad); err == nil || db.IsLoaded() {
				t.Fatalf("err = %v, loaded = %v; want an error and nothing loaded", err, db.IsLoaded())
			}
			if err := db.LoadFromFile(good); err != nil {
				t.Fatal(err)
			}
			if err := db.LoadFromFile(bad); err == nil || !strings.Contains(err.Error(), bad) {
				t.Fatalf("err = %v; want one that names %s", err, bad)
			}
			if got := db.GetItemName(1501); db.ItemCount() != 5 || got != "T5 Artefact 2h Knuckles Hell" {
				t.Errorf("a failed load left %d items and item 1501 = %q", db.ItemCount(), got)
			}
		})
	}
}

func TestLoadFromFileNotFound(t *testing.T) {
	resetDatabase()
	if err := GetDatabase().LoadFromFile(filepath.Join(t.TempDir(), "items.json")); err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestLoadFromPath(t *testing.T) {
	for name, tc := range map[string]struct{ file, base string }{
		"dump folder":      {"formatted/items.json", "."},
		"formatted folder": {"formatted/items.json", "formatted"},
		"parent folder":    {"ao-bin-dumps/formatted/items.json", "."},
		"sibling folder":   {"ao-bin-dumps/formatted/items.json", "app"},
	} {
		t.Run(name, func(t *testing.T) {
			resetDatabase()
			db := GetDatabase()
			dir := t.TempDir()
			writeItems(t, filepath.Join(dir, tc.file), indexedItems)
			// A real dump also has the grouped file, which must not win.
			writeItems(t, filepath.Join(dir, tc.file, "../../items.json"), groupedItems)

			if err := db.LoadFromPath(filepath.Join(dir, tc.base)); err != nil {
				t.Fatal(err)
			}
			if db.ItemCount() != 5 {
				t.Errorf("got %d items, want 5", db.ItemCount())
			}
		})
	}
}

func TestLoadFromPathNotFound(t *testing.T) {
	resetDatabase()
	if err := GetDatabase().LoadFromPath(t.TempDir()); err == nil {
		t.Error("expected error when there is no item list")
	}
}

// TestConcurrentAccess tests thread safety
func TestConcurrentAccess(t *testing.T) {
	resetDatabase()
	db := GetDatabase()

	// Add some items
	db.mu.Lock()
	for i := 0; i < 100; i++ {
		db.itemsByID[i] = ItemInfo{UniqueName: "T4_ITEM", Index: i}
	}
	db.mu.Unlock()

	// Concurrent reads
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			db.GetByID(id)
			db.IsLoaded()
			db.ItemCount()
		}(i)
	}

	wg.Wait()
}
