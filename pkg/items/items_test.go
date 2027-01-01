package items

import (
	"strings"
	"sync"
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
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

func TestLoadGameReplacesTheItems(t *testing.T) {
	resetDatabase()
	db := GetDatabase()
	db.LoadGame([]gamedata.Item{{Index: 4501, UniqueName: "T7_SHOES_LEATHER_UNDEAD@3"}})
	info, ok := db.GetByUniqueName("T7_SHOES_LEATHER_UNDEAD@3")
	if want := (ItemInfo{UniqueName: "T7_SHOES_LEATHER_UNDEAD@3", Index: 4501, Tier: 7, Enchantment: 3}); !ok || info != want {
		t.Errorf("got %+v, %v; want %+v", info, ok, want)
	}
	db.LoadGame([]gamedata.Item{
		{Index: 1, UniqueName: "UNIQUE_HIDEOUT", Name: "Hideout Kit"},
		{Index: 2, UniqueName: "T4_BAG", Name: "Adept's Bag"},
		{Index: 3, UniqueName: "T4_BAG@1", Name: "Adept's Bag"},
		{Index: 4, UniqueName: "T5_NAMELESS_THING@2"},
	})
	for id, want := range map[int]string{
		1:    "Hideout Kit",
		2:    "T4 Adept's Bag",
		3:    "T4.1 Adept's Bag",
		4:    "T5.2 Nameless Thing",
		4501: "Item#4501", // only in the previous list
	} {
		if got := db.GetItemName(id); got != want {
			t.Errorf("item %d = %q, want %q", id, got, want)
		}
	}
	if !db.IsLoaded() || db.ItemCount() != 4 {
		t.Errorf("loaded = %v, count = %d; want true, 4", db.IsLoaded(), db.ItemCount())
	}
}

func TestGetItemNameUsesTheEnglishName(t *testing.T) {
	resetDatabase()
	db := GetDatabase()
	db.LoadGame([]gamedata.Item{{Index: 3, UniqueName: "T4_BAG@1", Name: "Adept's Bag"}})
	for _, id := range []any{int(3), int32(3), int64(3)} {
		if got := db.GetItemName(id); got != "T4.1 Adept's Bag" {
			t.Errorf("%T: %q", id, got)
		}
	}
}

// The game can be chosen while loot arrives; the race detector checks the rest.
func TestLoadGameWhileReading(t *testing.T) {
	resetDatabase()
	db := GetDatabase()
	list := []gamedata.Item{{Index: 3, UniqueName: "T4_BAG", Name: "Adept's Bag"}}
	db.LoadGame(list)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			db.LoadGame(list)
		}
	})
	for range 200 {
		if got := db.GetItemName(3); got != "T4 Adept's Bag" {
			t.Errorf("got %q", got)
			break
		}
	}
	wg.Wait()
}

func TestLoadGameWithoutItemsForgetsTheOldOnes(t *testing.T) {
	resetDatabase()
	db := GetDatabase()
	db.LoadGame([]gamedata.Item{{Index: 3, UniqueName: "T4_BAG", Name: "Adept's Bag"}})
	db.LoadGame(nil)
	if !db.IsLoaded() || db.ItemCount() != 0 {
		t.Errorf("loaded = %v with %d items, want an empty list in use", db.IsLoaded(), db.ItemCount())
	}
	if got := db.GetItemName(3); got != "Item#3" {
		t.Errorf("the old item is still %q", got)
	}
}

func TestSearch(t *testing.T) {
	d := &ItemDatabase{}
	d.LoadGame([]gamedata.Item{
		{Index: 1, UniqueName: "T5_BAG", Name: "Expert's Bag", Category: "bags/bags"},
		{Index: 2, UniqueName: "T4_BAG@1", Name: "Adept's Bag", Category: "bags/bags"},
		{Index: 3, UniqueName: "T4_BAG", Name: "Adept's Bag", Category: "bags/bags"},
		{Index: 4, UniqueName: "T3_BAGUETTE", Name: "Baguette", Category: "bagsofood"},
		{Index: 5, UniqueName: "T4_BAG_NONAME", Category: "bags"},
		{Index: 6, UniqueName: "UNIQUE_BAG", Name: "Old Bag", Category: "other"},
		{Index: 7, UniqueName: "T4_BAG_QUEST", Name: "Unsold Bag"},
	})
	for _, c := range []struct {
		q     Query
		limit int
		want  string
	}{
		{Query{Text: "bag", Enchantment: -1}, 9, "UNIQUE_BAG T4_BAG T4_BAG@1 T5_BAG T3_BAGUETTE"},
		{Query{Text: "bag", Enchantment: -1}, 2, "UNIQUE_BAG T4_BAG"},
		{Query{Text: "bag", Enchantment: -1}, -1, ""},
		{Query{Text: "BAG adepts", Enchantment: -1}, 9, "T4_BAG T4_BAG@1"},
		{Query{Text: "Adept’s", Enchantment: -1}, 9, "T4_BAG T4_BAG@1"},
		{Query{Text: "t4.1", Enchantment: -1}, 9, "T4_BAG@1"},
		{Query{Text: "bag", Tier: 4}, 9, "T4_BAG"},
		{Query{Text: "bag", Enchantment: 1}, 9, "T4_BAG@1"},
		{Query{Category: "bags", Enchantment: -1}, 9, "T4_BAG T4_BAG@1 T5_BAG"},
		{Query{Category: "bags/bags", Enchantment: -1, Tier: 5}, 9, "T5_BAG"},
		{Query{Category: "bag", Enchantment: -1}, 9, ""},
		{Query{Category: "other", Text: "adept", Enchantment: -1}, 9, ""},
		{Query{Text: "bag sword", Enchantment: -1}, 9, ""},
		{Query{Text: "sword baguett", Enchantment: -1}, 9, ""},
		{Query{Text: " ", Enchantment: -1}, 9, ""},
		{Query{Tier: 4, Enchantment: -1}, 9, ""},
		{Query{Enchantment: 1}, 9, ""},
	} {
		var got []string
		for _, item := range d.Search(c.q, c.limit) {
			got = append(got, item.UniqueName)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%+v = %v, want %s", c.q, got, c.want)
		}
	}
}

// The order of the unique names is the opposite of the one that is wanted.
func TestSearchOrder(t *testing.T) {
	d := &ItemDatabase{}
	d.LoadGame([]gamedata.Item{
		{Index: 1, UniqueName: "T4_A@1", Name: "Axe", Category: "x"},
		{Index: 2, UniqueName: "T4_B", Name: "Cape", Category: "x"},
		{Index: 3, UniqueName: "T4_D", Name: "Bow", Category: "x"},
		{Index: 4, UniqueName: "T4_C", Name: "Bow", Category: "x"},
	})
	for range 20 { // the order of a map changes
		var got []string
		for _, item := range d.Search(Query{Category: "x", Enchantment: -1}, 9) {
			got = append(got, item.UniqueName)
		}
		if want := "T4_C T4_D T4_B T4_A@1"; strings.Join(got, " ") != want {
			t.Fatalf("order = %v, want %s", got, want)
		}
	}
}

// The user may choose another folder of the game during a search.
func TestSearchWhileTheGameIsRead(t *testing.T) {
	d := &ItemDatabase{}
	game := []gamedata.Item{{Index: 1, UniqueName: "T4_BAG", Name: "Bag", Category: "bags"}}
	d.LoadGame(game)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 500 {
			d.LoadGame(game)
		}
	}()
	for range 500 {
		if got := d.Search(Query{Text: "bag", Enchantment: -1}, 5); len(got) != 1 {
			t.Fatalf("found %v", got)
		}
	}
	<-done
}

func TestSearchForgetsThePreviousGame(t *testing.T) {
	d := &ItemDatabase{}
	d.LoadGame([]gamedata.Item{{Index: 1, UniqueName: "T4_BAG", Name: "Bag", Category: "bags"}})
	d.LoadGame([]gamedata.Item{{Index: 1, UniqueName: "T4_CAPE", Name: "Cape", Category: "capes"}})
	if got := d.Search(Query{Text: "t4", Enchantment: -1}, 9); len(got) != 1 || got[0].UniqueName != "T4_CAPE" {
		t.Errorf("found %+v", got)
	}
}
