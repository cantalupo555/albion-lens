package handlers

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// TestNewAlbionHandler tests handler creation
func TestNewAlbionHandler(t *testing.T) {
	handler := NewAlbionHandler()

	if handler == nil {
		t.Fatal("NewAlbionHandler returned nil")
	}

	if handler.discoveredEvents == nil {
		t.Error("discoveredEvents map not initialized")
	}

	if handler.debug.Load() != false {
		t.Error("debug should default to false")
	}

	if handler.discovery.Load() != false {
		t.Error("discovery should default to false")
	}
}

// TestSetDebug tests debug mode toggle
func TestSetDebug(t *testing.T) {
	handler := NewAlbionHandler()

	handler.SetDebug(true)
	if handler.debug.Load() != true {
		t.Error("SetDebug(true) failed")
	}

	handler.SetDebug(false)
	if handler.debug.Load() != false {
		t.Error("SetDebug(false) failed")
	}
}

// TestSetDiscoveryMode tests discovery mode toggle
func TestSetDiscoveryMode(t *testing.T) {
	handler := NewAlbionHandler()

	handler.SetDiscoveryMode(true)
	if handler.discovery.Load() != true {
		t.Error("SetDiscoveryMode(true) failed")
	}

	handler.SetDiscoveryMode(false)
	if handler.discovery.Load() != false {
		t.Error("SetDiscoveryMode(false) failed")
	}
}

// TestSetEventCallback tests callback registration
func TestSetEventCallback(t *testing.T) {
	handler := NewAlbionHandler()

	called := false
	callback := func(eventType, message string, data interface{}) {
		called = true
	}

	handler.SetEventCallback(callback)
	handler.notifyEvent("test", "test message", nil)

	if !called {
		t.Error("callback was not called")
	}
}

// TestNotifyEventNoCallback tests that notifyEvent doesn't panic without callback
func TestNotifyEventNoCallback(t *testing.T) {
	handler := NewAlbionHandler()

	// Should not panic
	handler.notifyEvent("test", "test message", nil)
}

// TestSessionCounters tests kill/death/loot counters
func TestSessionCounters(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	// Initial values should be 0
	if handler.GetTotalKills() != 0 {
		t.Error("initial kills should be 0")
	}
	if handler.GetTotalDeaths() != 0 {
		t.Error("initial deaths should be 0")
	}
	if handler.GetTotalLoot() != 0 {
		t.Error("initial loot should be 0")
	}

	// EventKilledPlayer is a no-op; kills are counted via EventDied.
	handler.OnEvent(byte(events.EventKilledPlayer), photon.MapParams{})
	if handler.GetTotalKills() != 0 {
		t.Errorf("EventKilledPlayer should not count kills, got %d", handler.GetTotalKills())
	}

	// Local player kills someone -> kill counted.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Enemy",
		10: "Hero",
	})
	if handler.GetTotalKills() != 1 {
		t.Errorf("expected 1 kill, got %d", handler.GetTotalKills())
	}

	// Local player dies -> death counted.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Hero",
		10: "Enemy",
	})
	if handler.GetTotalDeaths() != 1 {
		t.Errorf("expected 1 death, got %d", handler.GetTotalDeaths())
	}
}

// TestGetTotalFame tests fame getter
func TestGetTotalFame(t *testing.T) {
	handler := NewAlbionHandler()

	if handler.GetTotalFame() != 0 {
		t.Error("initial session fame should be 0")
	}
}

// TestGetTotalSilver tests silver getter
func TestGetTotalSilver(t *testing.T) {
	handler := NewAlbionHandler()

	if handler.GetTotalSilver() != 0 {
		t.Error("initial session silver should be 0")
	}
}

// TestHandleUpdateFameDetailedFormat tests fame handling with detailed format (Event #82)
func TestHandleUpdateFameDetailedFormat(t *testing.T) {
	handler := NewAlbionHandler()

	var receivedData *FameEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "fame" {
			receivedData = data.(*FameEventData)
		}
	})

	// Simulate detailed fame event (Event #82)
	// Values are in FixPoint format (multiply by 10000)
	params := photon.MapParams{
		0:                     int64(123456),      // Player ID
		1:                     int64(50000000000), // Total fame (5M in FixPoint)
		2:                     int64(10000000),    // Gained fame (1000 in FixPoint)
		3:                     int64(0),           // Zone fame
		events.ParamEventCode: int16(events.EventUpdateFame),
	}

	handler.OnEvent(byte(events.EventUpdateFame), params)

	if receivedData == nil {
		t.Fatal("fame callback was not called")
	}

	if receivedData.Gained != 1000 {
		t.Errorf("expected gained 1000, got %d", receivedData.Gained)
	}

	if handler.GetTotalFame() != 1000 {
		t.Errorf("expected session fame 1000, got %d", handler.GetTotalFame())
	}

	// Daily bucket must track today's gains end-to-end through the callback.
	if receivedData.Daily != 1000 {
		t.Errorf("expected daily fame 1000 (same day as cumulative), got %d", receivedData.Daily)
	}
}

// TestHandleUpdateFameSimpleFormat tests fame handling with simple format (Event #81)
func TestHandleUpdateFameSimpleFormat(t *testing.T) {
	handler := NewAlbionHandler()
	// Set initial total fame
	handler.totalFame.Store(int64(40000000000)) // 4M in FixPoint

	var receivedData *FameEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "fame" {
			receivedData = data.(*FameEventData)
		}
	})

	// Simulate simple fame event (Event #81) - gain of 500 fame
	// 500 fame in FixPoint = 500 * 10000 = 5000000
	params := photon.MapParams{
		0:                     int64(123456),      // Player ID
		1:                     int64(40005000000), // New total fame (4M + 500 in FixPoint)
		events.ParamEventCode: int16(events.EventUpdateFame),
	}

	handler.OnEvent(byte(events.EventUpdateFame), params)

	if receivedData == nil {
		t.Fatal("fame callback was not called")
	}

	if receivedData.Gained != 500 {
		t.Errorf("expected gained 500, got %d", receivedData.Gained)
	}
}

// TestHandleUpdateFameDuplicateIgnored tests that duplicate fame events are ignored
func TestHandleUpdateFameDuplicateIgnored(t *testing.T) {
	handler := NewAlbionHandler()

	callCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "fame" {
			callCount++
		}
	})

	// First fame event
	params := photon.MapParams{
		1: int64(50000000000), // Total fame
		2: int64(10000000),    // Gained fame
	}
	handler.OnEvent(byte(events.EventUpdateFame), params)

	// Duplicate event with same total fame, as late as the game sends it
	later := time.Now().Add(250 * time.Millisecond)
	handler.nowFunc = func() time.Time { return later }
	handler.OnEvent(byte(events.EventUpdateFame), params)

	if callCount != 1 {
		t.Errorf("expected 1 callback, got %d (duplicate should be ignored)", callCount)
	}
}

// TestHandleUpdateFameLowTotalIgnored tests that low total fame values are ignored
func TestHandleUpdateFameLowTotalIgnored(t *testing.T) {
	handler := NewAlbionHandler()

	callCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "fame" {
			callCount++
		}
	})

	// Fame event with low total (below threshold)
	params := photon.MapParams{
		1: int64(500000), // Total fame below 1M threshold
		2: int64(10000),  // Gained fame
	}
	handler.OnEvent(byte(events.EventUpdateFame), params)

	if callCount != 0 {
		t.Errorf("expected 0 callbacks (low fame should be ignored), got %d", callCount)
	}
}

// TestHandleOtherGrabbedLootSilver tests silver loot handling
func TestHandleOtherGrabbedLootSilver(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Player1")

	var receivedData *SilverEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "silver" {
			receivedData = data.(*SilverEventData)
		}
	})

	// Simulate silver loot event
	// Silver is in FixPoint format (multiply by 10000)
	// Note: EventOtherGrabbedLoot (278) > 255, so we pass it via ParamEventCode
	params := photon.MapParams{
		1:                     "Monster",       // Looted from
		2:                     "Player1",       // Looted by
		3:                     true,            // Is silver
		4:                     int32(0),        // Item ID (0 for silver)
		5:                     int64(50000000), // Quantity (5000 silver in FixPoint)
		events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
	}

	handler.OnEvent(0, params) // Event code comes from param 252

	if receivedData == nil {
		t.Fatal("silver callback was not called")
	}

	if receivedData.Amount != 5000 {
		t.Errorf("expected 5000 silver, got %d", receivedData.Amount)
	}

	if receivedData.LootedBy != "Player1" {
		t.Errorf("expected LootedBy 'Player1', got '%s'", receivedData.LootedBy)
	}

	if receivedData.LootedFrom != "Monster" {
		t.Errorf("expected LootedFrom 'Monster', got '%s'", receivedData.LootedFrom)
	}

	if handler.GetTotalSilver() != 5000 {
		t.Errorf("expected session silver 5000, got %d", handler.GetTotalSilver())
	}

	// Daily bucket must track today's silver end-to-end through the callback.
	if receivedData.Daily != 5000 {
		t.Errorf("expected daily silver 5000 (same day as cumulative), got %d", receivedData.Daily)
	}
}

// TestHandleOtherGrabbedLootItem tests item loot handling
func TestHandleOtherGrabbedLootItem(t *testing.T) {
	handler := NewAlbionHandler()

	var receivedData *LootEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "loot" {
			if lootData, ok := data.(*LootEventData); ok {
				receivedData = lootData
			}
		}
	})

	// Simulate item loot event
	// Note: EventOtherGrabbedLoot (278) > 255, so we pass it via ParamEventCode
	params := photon.MapParams{
		1:                     "Chest",      // Looted from
		2:                     "Player1",    // Looted by
		3:                     false,        // Is silver (false = item)
		4:                     int32(12345), // Item ID
		5:                     int32(3),     // Quantity
		events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
	}

	handler.OnEvent(0, params) // Event code comes from param 252

	if receivedData == nil {
		t.Fatal("loot callback was not called")
	}

	if receivedData.LootedBy != "Player1" {
		t.Errorf("expected LootedBy 'Player1', got %s", receivedData.LootedBy)
	}

	if receivedData.LootedFrom != "Chest" {
		t.Errorf("expected LootedFrom 'Chest', got %s", receivedData.LootedFrom)
	}

	if receivedData.Quantity != 3 {
		t.Errorf("expected Quantity 3, got %d", receivedData.Quantity)
	}

	if handler.GetTotalLoot() != 0 {
		t.Errorf("what others take was counted: %d", handler.GetTotalLoot())
	}
}

// TestHandleKilledPlayer tests that EventKilledPlayer is a no-op. Kills are
// counted via EventDied (where killer == localPlayer), which carries a victim
// identifier and can be deduped per kill.
func TestHandleKilledPlayer(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	called := false
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "kill" {
			called = true
		}
	})

	handler.OnEvent(byte(events.EventKilledPlayer), photon.MapParams{})

	if called {
		t.Error("EventKilledPlayer should not produce a kill callback")
	}

	if handler.GetTotalKills() != 0 {
		t.Errorf("expected 0 kills (no-op), got %d", handler.GetTotalKills())
	}
}

// TestHandleDied tests death event handling and the victim name default.
func TestHandleDied(t *testing.T) {
	handler := NewAlbionHandler()

	var receivedData *DeathEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "death" {
			if deathData, ok := data.(*DeathEventData); ok {
				receivedData = deathData
			}
		}
	})

	// Empty victim name defaults to "Someone".
	handler.OnEvent(byte(events.EventDied), photon.MapParams{})

	if receivedData == nil {
		t.Fatal("death callback was not called")
	}

	if receivedData.Victim != "Someone" {
		t.Errorf("expected Victim 'Someone', got %s", receivedData.Victim)
	}

	// Without a known local player, deaths are not counted.
	if receivedData.TotalDeaths != 0 {
		t.Errorf("expected SessionDeaths 0 (no local player), got %d", receivedData.TotalDeaths)
	}

	if handler.GetTotalDeaths() != 0 {
		t.Errorf("expected 0 deaths (no local player), got %d", handler.GetTotalDeaths())
	}
}

// TestDiscoveryModeTracking tests event discovery tracking
func TestDiscoveryModeTracking(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	// Trigger an event
	params := photon.MapParams{
		1: int32(100),
		2: "test",
	}
	handler.OnEvent(50, params)

	// Check discovered events
	discovered := handler.GetDiscoveredEvents()
	if len(discovered) != 1 {
		t.Errorf("expected 1 discovered event, got %d", len(discovered))
	}

	event, exists := discovered[50]
	if !exists {
		t.Fatal("event code 50 not found in discovered events")
	}

	if event.Count != 1 {
		t.Errorf("expected count 1, got %d", event.Count)
	}

	if event.Code != 50 {
		t.Errorf("expected code 50, got %d", event.Code)
	}

	// Trigger same event again
	handler.OnEvent(50, params)

	discovered = handler.GetDiscoveredEvents()
	event = discovered[50]
	if event.Count != 2 {
		t.Errorf("expected count 2 after second event, got %d", event.Count)
	}
}

// TestDiscoveryRetainsFirstSample verifies that discovery keeps the first
// occurrence's sample data and param types when the same event recurs with
// different values, while still recording newly appearing params.
func TestDiscoveryRetainsFirstSample(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	assertRetained := func(stage string) {
		t.Helper()
		event := handler.GetDiscoveredEvents()[52]
		if event == nil {
			t.Fatal("event code 52 not found in discovered events")
		}
		if got := event.SampleData[1]; got != int32(100) {
			t.Errorf("%s: SampleData[1] = %#v, want first value int32(100) retained", stage, got)
		}
		if got := event.ParamTypes[1]; got != "int32" {
			t.Errorf("%s: ParamTypes[1] = %q, want first type int32 retained", stage, got)
		}
		if got := event.SampleData[2]; got != "test" {
			t.Errorf("%s: SampleData[2] = %#v, want first value test retained", stage, got)
		}
		if got := event.ParamTypes[2]; got != "string" {
			t.Errorf("%s: ParamTypes[2] = %q, want first type string retained", stage, got)
		}
	}

	// Ordered Parameters (not MapParams) so key iteration is deterministic:
	// existing keys 1,2 are visited before new key 3 on recurrence.
	handler.OnEvent(52, photon.Parameters{
		{ID: 1, Kind: photon.P18CompressedInt, Blob: []byte{0xC8, 0x01}},
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x04, 't', 'e', 's', 't'}},
	})
	assertRetained("after first event")

	// Differing types for existing params plus a new param: types and
	// samples for params 1-2 stay at their first occurrence, param 3 is
	// recorded now. Asserting here (before the same-type third event)
	// pins ParamTypes retention against overwrite-on-recurrence.
	handler.OnEvent(52, photon.Parameters{
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x05, 'o', 't', 'h', 'e', 'r'}},
		{ID: 2, Kind: photon.P18CompressedInt, Blob: []byte{0xCE, 0x0F}},
		{ID: 3, Kind: photon.P18Boolean, Blob: []byte{0x01}},
	})
	assertRetained("after differing-type recurrence")
	event := handler.GetDiscoveredEvents()[52]
	if got := event.ParamTypes[3]; got != "bool" {
		t.Errorf("after differing-type recurrence: ParamTypes[3] = %q, want bool recorded", got)
	}
	if got := event.SampleData[3]; got != true {
		t.Errorf("after differing-type recurrence: SampleData[3] = %#v, want newly appearing param recorded", got)
	}

	// Same types as the first event, different values: still retained.
	handler.OnEvent(52, photon.Parameters{
		{ID: 1, Kind: photon.P18CompressedInt, Blob: []byte{0x90, 0x03}},
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x06, 'o', 't', 'h', 'e', 'r', '2'}},
	})
	assertRetained("after same-type recurrence")
	event = handler.GetDiscoveredEvents()[52]
	if event.Count != 3 {
		t.Errorf("Count = %d, want 3", event.Count)
	}
	if got := event.ParamTypes[3]; got != "bool" {
		t.Errorf("after same-type recurrence: ParamTypes[3] = %q, want bool retained", got)
	}
	if got := event.SampleData[3]; got != true {
		t.Errorf("after same-type recurrence: SampleData[3] = %#v, want recorded param retained", got)
	}
}

// TestDiscoveryModeNilParamsCounts tests that discovery still counts an event
// when the caller passes nil params, as exported frontends and tests can do.
func TestDiscoveryModeNilParamsCounts(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	handler.OnEvent(51, nil)

	discovered := handler.GetDiscoveredEvents()
	event, exists := discovered[51]
	if !exists {
		t.Fatal("event code 51 not found in discovered events")
	}
	if event.Count != 1 {
		t.Errorf("expected count 1 with nil params, got %d", event.Count)
	}
	if event.LastSeen.IsZero() {
		t.Error("LastSeen not updated for nil params")
	}
	if len(event.SampleData) != 0 {
		t.Errorf("expected no sample data with nil params, got %v", event.SampleData)
	}
}

// TestDiscoveryModeParamTypes tests that param types are recorded correctly
func TestDiscoveryModeParamTypes(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	params := photon.MapParams{
		1: int32(100),
		2: "test",
		3: true,
		4: int64(999),
	}
	handler.OnEvent(60, params)

	discovered := handler.GetDiscoveredEvents()
	event := discovered[60]

	expectedTypes := map[byte]string{
		1: "int32",
		2: "string",
		3: "bool",
		4: "int64",
	}

	for key, expectedType := range expectedTypes {
		if event.ParamTypes[key] != expectedType {
			t.Errorf("param %d: expected type %s, got %s", key, expectedType, event.ParamTypes[key])
		}
	}
}

// TestSaveDiscoveredEvents tests saving discovered events to file
func TestSaveDiscoveredEvents(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	// Trigger some events
	handler.OnEvent(100, photon.MapParams{1: int32(1)})
	handler.OnEvent(101, photon.MapParams{1: "test"})

	// Save to temp file
	tmpDir := t.TempDir()
	filename := filepath.Join(tmpDir, "subdir", "discovered.json")

	err := handler.SaveDiscoveredEvents(filename)
	if err != nil {
		t.Fatalf("SaveDiscoveredEvents failed: %v", err)
	}

	// Check file exists
	if _, err := os.Stat(filename); os.IsNotExist(err) {
		t.Error("output file was not created")
	}
}

// TestGetDiscoveredEventsReturnsCopy tests that GetDiscoveredEvents returns a copy
func TestGetDiscoveredEventsReturnsCopy(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	handler.OnEvent(50, photon.MapParams{})

	discovered := handler.GetDiscoveredEvents()
	// Modify the returned map
	delete(discovered, 50)

	// Original should still have the event
	original := handler.GetDiscoveredEvents()
	if _, exists := original[50]; !exists {
		t.Error("GetDiscoveredEvents should return a copy, not the original map")
	}
}

// TestOnEventWithParamEventCode tests that event code is read from param 252
func TestOnEventWithParamEventCode(t *testing.T) {
	handler := NewAlbionHandler()

	called := false
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "death" {
			called = true
		}
	})

	// Send event with event code in param 252
	params := photon.MapParams{
		events.ParamEventCode: int16(events.EventDied),
	}
	handler.OnEvent(0, params) // byte code is 0, but actual code is in param 252

	if !called {
		t.Error("event code from param 252 was not used")
	}
}

// TestOnEventParamEventCodeConversion tests different types for param event code
func TestOnEventParamEventCodeConversion(t *testing.T) {
	testCases := []struct {
		name    string
		codeVal interface{}
	}{
		{"int16", int16(events.EventDied)},
		{"int32", int32(events.EventDied)},
		{"int64", int64(events.EventDied)},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewAlbionHandler()
			called := false
			h.SetEventCallback(func(eventType, message string, data interface{}) {
				if eventType == "death" {
					called = true
				}
			})
			params := photon.MapParams{
				events.ParamEventCode: tc.codeVal,
			}
			h.OnEvent(0, params)
			if !called {
				t.Errorf("expected death callback with %s, got none", tc.name)
			}
		})
	}
}

// TestConcurrentDiscoveryAccess tests thread safety of discovery mode
func TestConcurrentDiscoveryAccess(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	var wg sync.WaitGroup

	// Spawn multiple goroutines to trigger events
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(code int) {
			defer wg.Done()
			handler.OnEvent(byte(code%10), photon.MapParams{1: int32(code)})
		}(i)
	}

	// Also spawn goroutines reading discovered events
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = handler.GetDiscoveredEvents()
		}()
	}

	wg.Wait()

	// If we get here without race conditions, the test passes
}

// TestHelperGetInt64 tests the getInt64 helper function
func TestHelperGetInt64(t *testing.T) {
	params := photon.MapParams{
		1: int64(100),
		2: int32(200),
		3: int16(300),
		4: int(400),
		5: "not a number",
	}

	if v := getInt64(params, 1); v != 100 {
		t.Errorf("expected 100, got %d", v)
	}
	if v := getInt64(params, 2); v != 200 {
		t.Errorf("expected 200, got %d", v)
	}
	if v := getInt64(params, 3); v != 300 {
		t.Errorf("expected 300, got %d", v)
	}
	if v := getInt64(params, 4); v != 400 {
		t.Errorf("expected 400, got %d", v)
	}
	if v := getInt64(params, 5); v != 0 {
		t.Errorf("expected 0 for string, got %d", v)
	}
	if v := getInt64(params, 99); v != 0 {
		t.Errorf("expected 0 for missing key, got %d", v)
	}
}

// TestHelperGetInt32 tests the getInt32 helper function
func TestHelperGetInt32(t *testing.T) {
	params := photon.MapParams{
		1: int32(100),
		2: int64(200),
		3: int16(300),
		4: int(400),
	}

	if v := getInt32(params, 1); v != 100 {
		t.Errorf("expected 100, got %d", v)
	}
	if v := getInt32(params, 2); v != 200 {
		t.Errorf("expected 200, got %d", v)
	}
	if v := getInt32(params, 3); v != 300 {
		t.Errorf("expected 300, got %d", v)
	}
	if v := getInt32(params, 4); v != 400 {
		t.Errorf("expected 400, got %d", v)
	}
}

// TestHelperGetString tests the getString helper function
func TestHelperGetString(t *testing.T) {
	params := photon.MapParams{
		1: "hello",
		2: int32(100),
	}

	if v := getString(params, 1); v != "hello" {
		t.Errorf("expected 'hello', got '%s'", v)
	}
	if v := getString(params, 2); v != "" {
		t.Errorf("expected empty string for int, got '%s'", v)
	}
	if v := getString(params, 99); v != "" {
		t.Errorf("expected empty string for missing key, got '%s'", v)
	}
}

// TestHelperGetBool tests the getBool helper function
func TestHelperGetBool(t *testing.T) {
	params := photon.MapParams{
		1: true,
		2: false,
		3: "true", // string, not bool
	}

	if v := getBool(params, 1); v != true {
		t.Error("expected true, got false")
	}
	if v := getBool(params, 2); v != false {
		t.Error("expected false, got true")
	}
	if v := getBool(params, 3); v != false {
		t.Error("expected false for string 'true', got true")
	}
	if v := getBool(params, 99); v != false {
		t.Error("expected false for missing key, got true")
	}
}

// TestHelperToInt64 tests the toInt64 helper function
func TestHelperToInt64(t *testing.T) {
	testCases := []struct {
		input    interface{}
		expected int64
	}{
		{int64(100), 100},
		{int32(200), 200},
		{int16(300), 300},
		{int(400), 400},
		{uint8(50), 50},
		{float32(1.5), 1},
		{float64(2.9), 2},
		{"not a number", 0},
		{nil, 0},
	}

	for _, tc := range testCases {
		result := toInt64(tc.input)
		if result != tc.expected {
			t.Errorf("toInt64(%v) = %d, expected %d", tc.input, result, tc.expected)
		}
	}
}

// TestOnRequestDebugMode tests request handling in debug mode
func TestOnRequestDebugMode(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDebug(true)

	// Should not panic
	handler.OnRequest(1, photon.MapParams{1: "test"})
}

// TestOnResponseDebugMode tests response handling in debug mode
func TestOnResponseDebugMode(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDebug(true)

	// Should not panic
	handler.OnResponse(1, 0, "debug message", photon.MapParams{1: "test"})
}

// TestFameEventDataStructure tests the FameEventData struct fields
func TestFameEventDataStructure(t *testing.T) {
	data := &FameEventData{
		Gained:  100,
		Total:   5000,
		AllTime: 500,
	}

	if data.Gained != 100 {
		t.Errorf("Gained field incorrect")
	}
	if data.Total != 5000 {
		t.Errorf("Total field incorrect")
	}
	if data.AllTime != 500 {
		t.Errorf("AllTime field incorrect")
	}
}

// TestSilverEventDataStructure tests the SilverEventData struct fields
func TestSilverEventDataStructure(t *testing.T) {
	data := &SilverEventData{
		Amount:     1000,
		Total:      5000,
		LootedBy:   "Player1",
		LootedFrom: "Monster",
	}

	if data.Amount != 1000 {
		t.Errorf("Amount field incorrect")
	}
	if data.Total != 5000 {
		t.Errorf("Total field incorrect")
	}
	if data.LootedBy != "Player1" {
		t.Errorf("LootedBy field incorrect")
	}
	if data.LootedFrom != "Monster" {
		t.Errorf("LootedFrom field incorrect")
	}
}

// TestHandleUpdateReSpecPoints tests respec credit handling (Event #84)
func TestHandleUpdateReSpecPoints(t *testing.T) {
	handler := NewAlbionHandler()

	var receivedData *RespecEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "respec" {
			receivedData = data.(*RespecEventData)
		}
	})

	// Values are in FixPoint format (multiply by 10000)
	params := photon.MapParams{
		2:                     int64(10000000), // Gained respec (1000 in FixPoint)
		3:                     int64(5000000),  // Paid silver (500 in FixPoint)
		events.ParamEventCode: int16(events.EventUpdateReSpecPoints),
	}

	handler.OnEvent(byte(events.EventUpdateReSpecPoints), params)

	if receivedData == nil {
		t.Fatal("respec callback was not called")
	}

	if receivedData.Gained != 1000 {
		t.Errorf("expected gained 1000, got %d", receivedData.Gained)
	}

	if receivedData.PaidSilver != 500 {
		t.Errorf("expected paid silver 500, got %d", receivedData.PaidSilver)
	}

	if receivedData.Total != 1000 {
		t.Errorf("expected session total 1000, got %d", receivedData.Total)
	}

	if receivedData.TotalSilver != 500 {
		t.Errorf("expected session silver total 500, got %d", receivedData.TotalSilver)
	}

	if handler.GetTotalRespec() != 1000 {
		t.Errorf("expected session respec 1000, got %d", handler.GetTotalRespec())
	}

	if handler.GetTotalRespecSilver() != 500 {
		t.Errorf("expected session respec silver 500, got %d", handler.GetTotalRespecSilver())
	}

	// Daily bucket must track today's respec end-to-end through the callback.
	if receivedData.Daily != 1000 {
		t.Errorf("expected daily respec 1000 (same day as cumulative), got %d", receivedData.Daily)
	}
}

// TestHandleUpdateReSpecPointsZeroGained tests that events with zero gained are ignored
func TestHandleUpdateReSpecPointsZeroGained(t *testing.T) {
	handler := NewAlbionHandler()

	callCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "respec" {
			callCount++
		}
	})

	params := photon.MapParams{
		2:                     int64(0), // Zero gained
		3:                     int64(0),
		events.ParamEventCode: int16(events.EventUpdateReSpecPoints),
	}

	handler.OnEvent(byte(events.EventUpdateReSpecPoints), params)

	if callCount != 0 {
		t.Errorf("expected 0 callbacks for zero gained, got %d", callCount)
	}

	if handler.GetTotalRespec() != 0 {
		t.Errorf("expected session respec 0, got %d", handler.GetTotalRespec())
	}
}

// TestHandleUpdateReSpecPointsFreeRespec tests the common case where respec is
// free (premium): gained credits > 0 but paidSilver == 0. The credits must be
// counted, the silver cost must stay zero, and the silver bucket must not be
// written.
func TestHandleUpdateReSpecPointsFreeRespec(t *testing.T) {
	handler := NewAlbionHandler()

	var receivedData *RespecEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "respec" {
			receivedData = data.(*RespecEventData)
		}
	})

	// gained 1000 credits (FixPoint), zero silver paid.
	params := photon.MapParams{
		2:                     int64(10000000), // gained 1000 (FixPoint)
		3:                     int64(0),        // free respec
		events.ParamEventCode: int16(events.EventUpdateReSpecPoints),
	}

	handler.OnEvent(byte(events.EventUpdateReSpecPoints), params)

	if receivedData == nil {
		t.Fatal("respec callback was not called")
	}
	if handler.GetTotalRespec() != 1000 {
		t.Errorf("expected total respec 1000, got %d", handler.GetTotalRespec())
	}
	if handler.GetTotalRespecSilver() != 0 {
		t.Errorf("expected total respec silver 0 (free respec), got %d", handler.GetTotalRespecSilver())
	}
	if receivedData.PaidSilver != 0 {
		t.Errorf("expected PaidSilver 0, got %d", receivedData.PaidSilver)
	}
}

// TestHandleUpdateReSpecPointsAccumulation tests multiple events accumulate correctly
func TestHandleUpdateReSpecPointsAccumulation(t *testing.T) {
	handler := NewAlbionHandler()

	var lastTotal int64
	var lastTotalSilver int64
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "respec" {
			if respecData, ok := data.(*RespecEventData); ok {
				lastTotal = respecData.Total
				lastTotalSilver = respecData.TotalSilver
			}
		}
	})

	// First event: 500 credits, 100 silver
	handler.OnEvent(byte(events.EventUpdateReSpecPoints), photon.MapParams{
		2:                     int64(5000000), // 500 in FixPoint
		3:                     int64(1000000), // 100 in FixPoint
		events.ParamEventCode: int16(events.EventUpdateReSpecPoints),
	})

	// Second event: 300 credits, 50 silver
	handler.OnEvent(byte(events.EventUpdateReSpecPoints), photon.MapParams{
		2:                     int64(3000000), // 300 in FixPoint
		3:                     int64(500000),  // 50 in FixPoint
		events.ParamEventCode: int16(events.EventUpdateReSpecPoints),
	})

	if lastTotal != 800 {
		t.Errorf("expected session total 800, got %d", lastTotal)
	}

	if lastTotalSilver != 150 {
		t.Errorf("expected session silver total 150, got %d", lastTotalSilver)
	}

	if handler.GetTotalRespec() != 800 {
		t.Errorf("expected session respec 800, got %d", handler.GetTotalRespec())
	}

	if handler.GetTotalRespecSilver() != 150 {
		t.Errorf("expected session respec silver 150, got %d", handler.GetTotalRespecSilver())
	}
}

// TestDiscoveredEventStructure tests the DiscoveredEvent struct
func TestDiscoveredEventStructure(t *testing.T) {
	now := time.Now()
	event := &DiscoveredEvent{
		Code:       100,
		Count:      5,
		FirstSeen:  now,
		LastSeen:   now,
		SampleData: photon.MapParams{1: "test"},
		ParamTypes: map[byte]string{1: "string"},
	}

	if event.Code != 100 {
		t.Errorf("Code field incorrect")
	}
	if event.Count != 5 {
		t.Errorf("Count field incorrect")
	}
	if len(event.SampleData) != 1 {
		t.Errorf("SampleData field incorrect")
	}
	if len(event.ParamTypes) != 1 {
		t.Errorf("ParamTypes field incorrect")
	}
}

// TestSetLocalPlayer tests that SetLocalPlayer ignores empty values and
// overwrites the previous name (used internally by OpJoin auto-detection).
func TestSetLocalPlayer(t *testing.T) {
	handler := NewAlbionHandler()

	if got := handler.GetLocalPlayer(); got != "" {
		t.Errorf("expected empty local player initially, got %q", got)
	}

	// Empty value is ignored.
	handler.SetLocalPlayer("")
	if got := handler.GetLocalPlayer(); got != "" {
		t.Errorf("empty SetLocalPlayer should be ignored, got %q", got)
	}

	handler.SetLocalPlayer("Hero")

	if got := handler.GetLocalPlayer(); got != "Hero" {
		t.Errorf("expected 'Hero', got %q", got)
	}

	// A subsequent call overwrites (e.g. relog with a different character).
	handler.SetLocalPlayer("Hero2")
	if got := handler.GetLocalPlayer(); got != "Hero2" {
		t.Errorf("expected 'Hero2' after overwrite, got %q", got)
	}
}

// TestOpJoinSetsLocalPlayer tests that the OpJoin response captures the local
// player name from parameters[2].
func TestOpJoinSetsLocalPlayer(t *testing.T) {
	handler := NewAlbionHandler()

	handler.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		2: "cantalupo",
	})

	if got := handler.GetLocalPlayer(); got != "cantalupo" {
		t.Errorf("expected local player 'cantalupo', got %q", got)
	}
}

// TestOpJoinIgnoredForUnknownOpCode tests that other operation codes do not set
// the local player.
func TestOpJoinIgnoredForUnknownOpCode(t *testing.T) {
	handler := NewAlbionHandler()

	handler.OnResponse(99, 0, "", photon.MapParams{
		2: "Someone",
	})

	if got := handler.GetLocalPlayer(); got != "" {
		t.Errorf("non-Join response must not set local player, got %q", got)
	}
}

// TestOpJoinIgnoresEmptyName tests that an OpJoin response with an empty or
// missing player name does not set the local player.
func TestOpJoinIgnoresEmptyName(t *testing.T) {
	handler := NewAlbionHandler()

	// Missing parameter 2 entirely.
	handler.OnResponse(events.OperationJoin, 0, "", photon.MapParams{})
	if got := handler.GetLocalPlayer(); got != "" {
		t.Errorf("missing OpJoin name must not set local player, got %q", got)
	}

	// Empty string parameter.
	handler.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		2: "",
	})
	if got := handler.GetLocalPlayer(); got != "" {
		t.Errorf("empty OpJoin name must not set local player, got %q", got)
	}
}

// TestDiedNoKillCountedWhenLocalUnknown tests that, before the local player is
// known, kills are not counted even when EventDied arrives. This guards against
// reintroducing unconditional kill counting.
func TestDiedNoKillCountedWhenLocalUnknown(t *testing.T) {
	handler := NewAlbionHandler()

	killCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "kill" {
			killCount++
		}
	})

	// No local player set: a death where someone happens to be the killer must
	// not be attributed as the local player's kill.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Victim",
		10: "Someone",
	})

	if handler.GetTotalKills() != 0 {
		t.Errorf("expected 0 kills when local player unknown, got %d", handler.GetTotalKills())
	}
	if killCount != 0 {
		t.Errorf("expected 0 kill callbacks when local player unknown, got %d", killCount)
	}
}

// TestDiedCountsKillWhenLocalPlayerIsKiller tests that a kill is counted once when
// the local player is the killer, and that redundant copies are collapsed.
func TestDiedCountsKillWhenLocalPlayerIsKiller(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("cantalupo")

	killCount := 0
	deathCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		switch eventType {
		case "kill":
			killCount++
		case "death":
			deathCount++
		}
	})

	// The server delivers EventDied redundantly when the local player is the killer.
	deathParams := photon.MapParams{
		2:  "TNTAbyss",
		10: "cantalupo",
	}
	for i := 0; i < 3; i++ {
		handler.OnEvent(byte(events.EventDied), deathParams)
	}

	if handler.GetTotalKills() != 1 {
		t.Errorf("expected 1 kill (deduped), got %d", handler.GetTotalKills())
	}
	if killCount != 1 {
		t.Errorf("expected 1 kill callback, got %d", killCount)
	}
	if deathCount != 0 {
		t.Errorf("expected 0 death callbacks for a local kill, got %d", deathCount)
	}

	// Local player was the killer, not the victim: deaths must not be counted.
	if handler.GetTotalDeaths() != 0 {
		t.Errorf("expected 0 deaths, got %d", handler.GetTotalDeaths())
	}
}

// TestDiedDedupByVictimKiller tests that distinct victims within the dedup window
// are counted separately (rapid multi-kills are preserved), while the same
// victim+killer is collapsed.
func TestDiedDedupByVictimKiller(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	// Two different victims back-to-back: both counted.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "VictimA",
		10: "Hero",
	})
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "VictimB",
		10: "Hero",
	})

	if handler.GetTotalKills() != 2 {
		t.Errorf("expected 2 kills for distinct victims, got %d", handler.GetTotalKills())
	}

	// A duplicate of the first kill is collapsed.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "VictimA",
		10: "Hero",
	})

	if handler.GetTotalKills() != 2 {
		t.Errorf("expected deduped 2 kills, got %d", handler.GetTotalKills())
	}
}

// TestDiedOnlyCountsLocalDeaths tests that a death is counted only when the local
// player is the victim; deaths of other players do not increment sessionDeaths.
func TestDiedOnlyCountsLocalDeaths(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	// Another player dies: not counted.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Stranger",
		10: "SomeoneElse",
	})
	if handler.GetTotalDeaths() != 0 {
		t.Errorf("foreign death must not count, got %d", handler.GetTotalDeaths())
	}

	// Local player dies: counted.
	handler.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Hero",
		10: "Killer",
	})
	if handler.GetTotalDeaths() != 1 {
		t.Errorf("expected 1 local death, got %d", handler.GetTotalDeaths())
	}
}

// silverEventParams builds a silver loot event parameter map for tests.
// silverAmountRaw is in FixPoint format (value * 10000).
func silverEventParams(lootedBy, lootedFrom string, silverAmountRaw int64) photon.MapParams {
	return photon.MapParams{
		1:                     lootedFrom,
		2:                     lootedBy,
		3:                     true, // is silver
		4:                     int32(0),
		5:                     silverAmountRaw,
		events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
	}
}

// TestSilverExcludesForeignLoot tests that silver looted by another player is
// notified (still visible) but not added to the session total, while silver looted
// by the local player is both notified and counted.
func TestSilverExcludesForeignLoot(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	var events []SilverEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "silver" {
			if sd, ok := data.(*SilverEventData); ok {
				events = append(events, *sd)
			}
		}
	})

	// 5000 silver looted by the local player.
	handler.OnEvent(0, silverEventParams("Hero", "Monster", 5000*10000))
	// 420000 silver looted by someone else (foreign).
	handler.OnEvent(0, silverEventParams("Stranger", "Monster", 420000*10000))

	if len(events) != 2 {
		t.Fatalf("expected 2 silver callbacks, got %d", len(events))
	}

	if events[0].Amount != 5000 || events[0].LootedBy != "Hero" || !events[0].Counted {
		t.Errorf("local silver event mismatch: %+v", events[0])
	}
	if events[1].Amount != 420000 || events[1].LootedBy != "Stranger" || events[1].Counted {
		t.Errorf("foreign silver should not be counted: %+v", events[1])
	}

	// Only the local player's 5000 silver counts toward the session total.
	if handler.GetTotalSilver() != 5000 {
		t.Errorf("expected session silver 5000, got %d", handler.GetTotalSilver())
	}
}

// TestSilverCountsAllWhenLocalUnknown tests that, before the local player is known,
// all silver is counted (backward compatible).
func TestSilverNotCountedWhenLocalUnknown(t *testing.T) {
	handler := NewAlbionHandler()

	countedCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "silver" {
			if sd, ok := data.(*SilverEventData); ok && sd.Counted {
				countedCount++
			}
		}
	})

	handler.OnEvent(0, silverEventParams("Stranger", "Monster", 5000*10000))
	handler.OnEvent(0, silverEventParams("OtherGuy", "Monster", 3000*10000))

	if countedCount != 0 {
		t.Errorf("expected 0 counted events when local unknown, got %d", countedCount)
	}
	if handler.GetTotalSilver() != 0 {
		t.Errorf("expected session silver 0 (nothing counted), got %d", handler.GetTotalSilver())
	}
}

// TestSilverEmptyLootedWithKnownLocal tests the malformed-packet edge case where
// lootedBy is empty while a local player is known. Such silver must NOT be counted
// toward the session total (it does not match the local player).
func TestSilverEmptyLootedWithKnownLocal(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	var received *SilverEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "silver" {
			if sd, ok := data.(*SilverEventData); ok {
				received = sd
			}
		}
	})

	handler.OnEvent(0, silverEventParams("", "Monster", 5000*10000))

	if received == nil {
		t.Fatal("silver callback was not called")
	}
	if received.Counted {
		t.Error("empty LootedBy must not be counted toward the session total")
	}
	if handler.GetTotalSilver() != 0 {
		t.Errorf("expected session silver 0, got %d", handler.GetTotalSilver())
	}
}

// TestDiedDedupWindowExpiry tests that a death signature stops being considered a
// duplicate once deathDedupWindow has elapsed, so two legitimately separate kills of
// the same victim far enough apart are both counted.
func TestDiedDedupWindowExpiry(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")

	// Use a virtual clock so the test does not have to sleep.
	base := time.Now()
	handler.nowFunc = func() time.Time { return base }
	handler.deathDedupWindow = 100 * time.Millisecond

	deathParams := photon.MapParams{
		2:  "Victim",
		10: "Hero",
	}

	// First kill: counted.
	handler.OnEvent(byte(events.EventDied), deathParams)
	if handler.GetTotalKills() != 1 {
		t.Fatalf("expected 1 kill after first death, got %d", handler.GetTotalKills())
	}

	// Immediate duplicate: suppressed.
	handler.OnEvent(byte(events.EventDied), deathParams)
	if handler.GetTotalKills() != 1 {
		t.Fatalf("expected duplicate to be suppressed, got %d", handler.GetTotalKills())
	}

	// Advance time past the dedup window: the same victim+killer is counted again.
	base = base.Add(handler.deathDedupWindow + time.Second)
	handler.OnEvent(byte(events.EventDied), deathParams)
	if handler.GetTotalKills() != 2 {
		t.Errorf("expected 2 kills after window expiry, got %d", handler.GetTotalKills())
	}
}

// TestDiedDedupNotConsumedBeforeIdentity tests that a death arriving before the
// local player is identified does NOT consume the dedup window. Without this
// guard, the first real kill after identity capture would be permanently lost
// because the dedup key was already recorded during the unknown-player phase.
func TestDiedDedupNotConsumedBeforeIdentity(t *testing.T) {
	handler := NewAlbionHandler()
	// local player NOT set yet (simulating tool started mid-session)

	deathParams := photon.MapParams{
		2:  "Victim",
		10: "Hero",
	}

	// Death arrives while identity is unknown: not counted, not deduped.
	handler.OnEvent(byte(events.EventDied), deathParams)
	if handler.GetTotalKills() != 0 {
		t.Fatalf("expected 0 kills before identity, got %d", handler.GetTotalKills())
	}

	// Identity captured (e.g. from OpJoin). The same victim+killer death arrives
	// again — it must NOT be treated as a duplicate because the dedup key was
	// never recorded during the unknown phase.
	handler.SetLocalPlayer("Hero")
	handler.OnEvent(byte(events.EventDied), deathParams)
	if handler.GetTotalKills() != 1 {
		t.Errorf("expected 1 kill after identity (dedup not pre-consumed), got %d", handler.GetTotalKills())
	}
}

// TestDebugNotifyOnLocalPlayerCapture tests that debug traces are emitted for local
// player identity capture (only in debug mode).
func TestDebugNotifyOnLocalPlayerCapture(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDebug(true)

	debugMsgs := []string{}
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "debug" {
			debugMsgs = append(debugMsgs, message)
		}
	})

	// OpJoin auto-detection emits a debug trace.
	handler.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		2: "Hero",
	})

	found := false
	for _, m := range debugMsgs {
		if m == "local player detected from OpJoin" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected OpJoin debug trace, got %v", debugMsgs)
	}
}

// TestDebugNotifySuppressedWhenDebugOff tests that debug traces are NOT emitted when
// debug mode is disabled.
func TestDebugNotifySuppressedWhenDebugOff(t *testing.T) {
	handler := NewAlbionHandler()
	// debug is off by default

	debugCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "debug" {
			debugCount++
		}
	})

	handler.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		2: "Hero",
	})
	handler.OnEvent(byte(events.EventKilledPlayer), photon.MapParams{})
	// Unknown (unhandled) codes take the default-branch debug
	// notification, guarded by the same debug flag.
	handler.OnEvent(200, photon.MapParams{1: int32(1)})

	if debugCount != 0 {
		t.Errorf("expected no debug events when debug off, got %d", debugCount)
	}
}

// TestSessionCountersConcurrent verifies that session counters are safe for
// concurrent access: one goroutine writes via OnEvent while another reads via
// CurrentStats and the GetTotal* getters. Under `go test -race` this would flag
// a data race if the counters were still plain int/int64 fields.
func TestSessionCountersConcurrent(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Hero")
	handler.deathDedupWindow = 0 // collapse nothing — each victim is unique anyway

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// Reader goroutine: polls all getters continuously until the writer is done.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = handler.GetTotalKills()
				_ = handler.GetTotalDeaths()
				_ = handler.GetTotalLoot()
				_ = handler.GetTotalFame()
				_ = handler.GetTotalSilver()
				_ = handler.GetTotalRespec()
				_ = handler.GetTotalRespecSilver()
				_ = handler.CurrentStats(time.Now())
			}
		}
	}()

	// Writer goroutine: fires events that mutate every counter, then signals stop.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(stop)
		for i := 0; i < 200; i++ {
			handler.OnEvent(0, photon.MapParams{
				0: int32(1),
				1: int64(40_000_010_000 + i), // increasing total fame
			})
			handler.OnEvent(0, photon.MapParams{
				1:                     "Hero",      // looted by
				2:                     "Monster",   // looted from
				3:                     true,        // is silver
				4:                     int32(9999), // item id (silver)
				5:                     int32(1000), // quantity
				events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
			})
			handler.OnEvent(byte(events.EventDied), photon.MapParams{
				2:  fmt.Sprintf("Victim%d", i),
				10: "Hero",
			})
		}
	}()

	wg.Wait()

	// Final sanity: getters return sensible non-negative values.
	if k := handler.GetTotalKills(); k < 0 {
		t.Errorf("sessionKills should be >= 0, got %d", k)
	}
}

// TestGetFloatPair directly exercises the position-array helper.
func TestGetFloatPair(t *testing.T) {
	tests := []struct {
		name  string
		val   interface{}
		expX  float64
		expY  float64
		expOK bool
	}{
		{"float32", []float32{1.5, 2.5}, 1.5, 2.5, true},
		{"float64", []float64{3, 4}, 3, 4, true},
		{"interface numeric", []interface{}{float64(5), int(6)}, 5, 6, true},
		{"int", []int{7, 8}, 7, 8, true},
		{"int32", []int32{9, 10}, 9, 10, true},
		{"int64", []int64{11, 12}, 11, 12, true},
		{"too short", []float64{1}, 0, 0, false},
		{"wrong type", "not-an-array", 0, 0, false},
		{"interface non-numeric", []interface{}{"a", "b"}, 0, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			params := photon.MapParams{1: tc.val}
			x, y, ok := getFloatPair(params, 1)
			if ok != tc.expOK {
				t.Errorf("ok: expected %v, got %v", tc.expOK, ok)
			}
			if x != tc.expX {
				t.Errorf("x: expected %v, got %v", tc.expX, x)
			}
			if y != tc.expY {
				t.Errorf("y: expected %v, got %v", tc.expY, y)
			}
		})
	}

	// Missing key
	if _, _, ok := getFloatPair(photon.MapParams{}, 1); ok {
		t.Error("expected ok=false for missing key")
	}
}

// TestParamHelpersNilParams verifies the untyped-nil guard in every typed
// parameter helper, not only the typed-nil MapParams path.
func TestParamHelpersNilParams(t *testing.T) {
	if got := getInt64(nil, 1); got != 0 {
		t.Errorf("getInt64(nil) = %d, want 0", got)
	}
	if got := getInt32(nil, 1); got != 0 {
		t.Errorf("getInt32(nil) = %d, want 0", got)
	}
	if got := getString(nil, 1); got != "" {
		t.Errorf("getString(nil) = %q, want empty", got)
	}
	if got := getBool(nil, 1); got != false {
		t.Errorf("getBool(nil) = %v, want false", got)
	}
	if x, y, ok := getFloatPair(nil, 1); ok || x != 0 || y != 0 {
		t.Errorf("getFloatPair(nil) = (%v, %v, %v), want (0, 0, false)", x, y, ok)
	}
}

// TestDumpParamsNil verifies that debug parameter rendering handles nil.
func TestDumpParamsNil(t *testing.T) {
	if got := dumpParams(nil); got != "{}" {
		t.Fatalf("dumpParams(nil) = %q, want {}", got)
	}
}

// orderedParams returns keys in a fixed unsorted order so dumpParams' sort is
// observable regardless of map iteration order.
type orderedParams struct {
	keys   []byte
	values map[byte]any
}

func (p orderedParams) Len() int     { return len(p.keys) }
func (p orderedParams) Keys() []byte { return append([]byte(nil), p.keys...) }
func (p orderedParams) GetAny(key byte) (any, bool) {
	v, ok := p.values[key]
	return v, ok
}
func (p orderedParams) Range(fn func(id byte, value any)) {
	for _, k := range p.keys {
		fn(k, p.values[k])
	}
}
func (p orderedParams) RangeWhere(want func(id byte) bool, fn func(id byte, value any)) {
	for _, k := range p.keys {
		if want(k) {
			fn(k, p.values[k])
		}
	}
}

// TestDumpParamsNonNil pins the sorted rendering and the truncation threshold.
func TestDumpParamsNonNil(t *testing.T) {
	params := orderedParams{
		keys: []byte{2, 1, 3, 4, 5},
		values: map[byte]any{
			1: "a",
			2: "b",
			3: strings.Repeat("x", 50),
			4: strings.Repeat("y", 40),
			5: strings.Repeat("z", 41),
		},
	}
	want := "{[1]=a [2]=b [3]=" + strings.Repeat("x", 37) + "... [4]=" + strings.Repeat("y", 40) + " [5]=" + strings.Repeat("z", 37) + "...}"
	if got := dumpParams(params); got != want {
		t.Fatalf("dumpParams() = %q, want %q", got, want)
	}
}

// TestDumpParamsDuplicateKeys verifies that duplicate parameter IDs render
// once with the last value, matching the old map decoder's overwrite
// semantics instead of repeating the last value per occurrence.
func TestDumpParamsDuplicateKeys(t *testing.T) {
	params := photon.Parameters{
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x01, 'a'}},
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x01, 'b'}},
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x01, 'c'}},
	}
	if got := dumpParams(params); got != "{[1]=b [2]=c}" {
		t.Fatalf("dumpParams() = %q, want {[1]=b [2]=c}", got)
	}
}

// TestHandleUpdateFameNilParams verifies that a nil parameter table is a
// no-op instead of a panic.
func TestHandleUpdateFameNilParams(t *testing.T) {
	h := NewAlbionHandler()
	h.handleUpdateFame(nil)
	if got := h.totalFame.Load(); got != 0 {
		t.Fatalf("totalFame = %d, want 0 after nil params", got)
	}
}

func TestOnResponseOpJoinCreatesDungeonRun(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }

	// No active run before OpJoin.
	if h.GetActiveDungeon() != nil {
		t.Fatal("expected nil active run before OpJoin")
	}

	// Simulate an OpJoin response with a random dungeon map in param[8].
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		byte(253): int16(events.OperationJoin), // param[253] = real op code
		byte(2):   "TestPlayer",                // param[2] = username
		byte(8):   "@RANDOMDUNGEON@06a1a448-166d-4022-a4b1-ae3cc7ba1144",
	})

	// Player name should be set.
	if h.GetLocalPlayer() != "TestPlayer" {
		t.Errorf("expected local player 'TestPlayer', got %q", h.GetLocalPlayer())
	}

	// A dungeon run should be active.
	active := h.GetActiveDungeon()
	if active == nil {
		t.Fatal("expected active dungeon run after OpJoin with @RANDOMDUNGEON@ map")
	}
	if active.Status != RunStatusActive {
		t.Errorf("expected Status=Active, got %v", active.Status)
	}

	// Zone should reflect Random Dungeon.
	zone := h.GetCurrentZone()
	if zone.MapType != MapTypeRandomDungeon {
		t.Errorf("expected MapType=RandomDungeon, got %v", zone.MapType)
	}
}

func TestOnResponseOpJoinExitsDungeon(t *testing.T) {
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }

	// Enter dungeon via OpJoin.
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		byte(253): int16(events.OperationJoin),
		byte(8):   "@RANDOMDUNGEON@abc123",
	})

	if h.GetActiveDungeon() == nil {
		t.Fatal("expected active run after entering dungeon")
	}

	// Exit to open world via a second OpJoin with a non-dungeon map.
	t1 := t0.Add(5 * time.Minute)
	h.nowFunc = func() time.Time { return t1 }
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		byte(253): int16(events.OperationJoin),
		byte(8):   "4000", // open-world cluster (Fort Sterling)
	})

	// No active run after exit.
	if h.GetActiveDungeon() != nil {
		t.Error("expected nil active run after exiting dungeon")
	}

	// The dungeon run should be Done.
	runs := h.GetDungeonRuns()
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	if runs[0].Status != RunStatusDone {
		t.Errorf("expected Done, got %v", runs[0].Status)
	}
}

// --- Event-to-classification integration tests ---

// enterDungeonHelper enters a random dungeon via OpJoin and returns the handler.
func enterDungeonHelper(t *testing.T) *AlbionHandler {
	t.Helper()
	h := NewAlbionHandler()
	t0 := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return t0 }
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{
		byte(253): int16(events.OperationJoin),
		byte(8):   "@RANDOMDUNGEON@test-guid",
	})
	if h.GetActiveDungeon() == nil {
		t.Fatal("expected active dungeon run after OpJoin")
	}
	return h
}

func TestOnEventNewShrineClassifiesRun(t *testing.T) {
	h := enterDungeonHelper(t)

	h.OnEvent(0, photon.MapParams{
		byte(252): int16(events.EventNewShrine),
		byte(3):   "RD_SOLO_KEEPER_SHRINE",
	})

	active := h.GetActiveDungeon()
	if active == nil {
		t.Fatal("expected active run after NewShrine")
	}
	if active.Mode != DungeonModeSolo {
		t.Errorf("expected Mode=Solo from shrine, got %v", active.Mode)
	}
	if active.Faction != "Keeper" {
		t.Errorf("expected Faction=Keeper from shrine, got %q", active.Faction)
	}
}

func TestOnEventNewLootChestClassifiesRun(t *testing.T) {
	h := enterDungeonHelper(t)

	h.OnEvent(0, photon.MapParams{
		byte(252): int16(events.EventNewLootChest),
		byte(3):   "T4_RD_VETERAN_MORGANA_CHEST",
	})

	active := h.GetActiveDungeon()
	if active == nil {
		t.Fatal("expected active run after NewLootChest")
	}
	if active.Mode != DungeonModeStandard {
		t.Errorf("expected Mode=Standard from chest, got %v", active.Mode)
	}
	if active.Faction != "Morgana" {
		t.Errorf("expected Faction=Morgana from chest, got %q", active.Faction)
	}
}

func TestOnEventNewMobClassifiesTier(t *testing.T) {
	h := enterDungeonHelper(t)
	h.mobDB.Store(&MobDatabase{
		mobs: []mobEntry{
			{UniqueName: "T4_MOB_RD_UNDEAD_SKELLETTON", Tier: 4},
		},
		loaded: true,
	})

	h.OnEvent(0, photon.MapParams{
		byte(252): int16(events.EventNewMob),
		byte(1):   int32(inGameMobIndexOffset), // server mobIndex = offset → dataIndex 0
	})

	active := h.GetActiveDungeon()
	if active == nil {
		t.Fatal("expected active run after NewMob")
	}
	if active.Tier != 3 {
		t.Errorf("expected Tier=3 (mob tier 4 - 1), got %d", active.Tier)
	}
}

func TestOnEventNewShrineNoActiveRun(t *testing.T) {
	h := NewAlbionHandler()

	// Should not panic when no active run exists.
	h.OnEvent(0, photon.MapParams{
		byte(252): int16(events.EventNewShrine),
		byte(3):   "RD_SOLO_KEEPER_SHRINE",
	})

	if h.GetActiveDungeon() != nil {
		t.Error("expected nil active run when no dungeon entered")
	}
}

// totalStatsEqual reports whether two TotalStats snapshots are equal, treating
// nil and empty bucket maps as equivalent (apply/snapshot normalize to empty).
// Required because TotalStats now contains maps and is no longer comparable
// with ==.
func totalStatsEqual(a, b TotalStats) bool {
	if a.Fame != b.Fame || a.Silver != b.Silver || a.Respec != b.Respec ||
		a.RespecSilver != b.RespecSilver || a.Kills != b.Kills ||
		a.Deaths != b.Deaths || a.Loot != b.Loot {
		return false
	}
	return statValuesMapEqual(a.Daily, b.Daily) && statValuesMapEqual(a.Hourly, b.Hourly)
}

func statValuesMapEqual(a, b map[string]StatValues) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if v != b[k] {
			return false
		}
	}
	return true
}

func TestSaveLoadTotalStatsRoundTrip(t *testing.T) {
	h := NewAlbionHandler()
	h.stats.apply(TotalStats{Fame: 1500, Silver: 25000, Respec: 300, RespecSilver: 4500, Kills: 7, Deaths: 2, Loot: 11})

	path := filepath.Join(t.TempDir(), "session-stats.json")
	if err := h.SaveTotalStats(path); err != nil {
		t.Fatalf("SaveTotalStats: %v", err)
	}

	fresh := NewAlbionHandler()
	if err := fresh.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}
	got := fresh.TotalSnapshot()
	want := TotalStats{Fame: 1500, Silver: 25000, Respec: 300, RespecSilver: 4500, Kills: 7, Deaths: 2, Loot: 11}
	if !totalStatsEqual(got, want) {
		t.Errorf("snapshot = %+v, want %+v", got, want)
	}
}

func TestLoadTotalStatsMissingFileLeavesZeroNoError(t *testing.T) {
	h := NewAlbionHandler()
	path := filepath.Join(t.TempDir(), "nope.json")
	if err := h.LoadTotalStats(path); err != nil {
		t.Errorf("LoadTotalStats missing file: %v", err)
	}
	if got := h.TotalSnapshot(); !totalStatsEqual(got, TotalStats{}) {
		t.Errorf("expected zero snapshot, got %+v", got)
	}
}

func TestLoadTotalStatsBackwardCompatMissingField(t *testing.T) {
	// Older file written before respec_silver existed: that field must default
	// to zero while the rest loads normally (additive schema).
	path := filepath.Join(t.TempDir(), "old-stats.json")
	raw := []byte(`{"version":1,"fame":100,"silver":200,"respec":30,"kills":1,"deaths":0,"loot":2,"saved_at":"2026-01-01T00:00:00Z"}`)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	h := NewAlbionHandler()
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}
	got := h.TotalSnapshot()
	want := TotalStats{Fame: 100, Silver: 200, Respec: 30, RespecSilver: 0, Kills: 1, Deaths: 0, Loot: 2}
	if !totalStatsEqual(got, want) {
		t.Errorf("snapshot = %+v, want %+v (respec_silver defaulting to 0)", got, want)
	}
}

func TestLoadTotalStatsCorruptFileReturnsError(t *testing.T) {
	h := NewAlbionHandler()
	h.stats.apply(TotalStats{Fame: 999}) // pre-existing value must survive a corrupt load

	path := filepath.Join(t.TempDir(), "bad-stats.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := h.LoadTotalStats(path); err == nil {
		t.Fatal("expected error loading corrupt stats file, got nil")
	}
	if got := h.stats.fameNow(); got != 999 {
		t.Errorf("corrupt load should leave counters unchanged; Fame = %d, want 999", got)
	}
}

func TestLoadTotalStatsVersionAbsentStillLoads(t *testing.T) {
	// An even older file written before the `version` field existed: version
	// defaults to zero (!= 1) but the schema is additive, so values still load.
	path := filepath.Join(t.TempDir(), "no-version.json")
	raw := []byte(`{"fame":50,"silver":60,"respec":7,"respec_silver":8,"kills":1,"deaths":0,"loot":1,"saved_at":"2026-06-29T00:00:00Z"}`)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	h := NewAlbionHandler()
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}
	got := h.TotalSnapshot()
	want := TotalStats{Fame: 50, Silver: 60, Respec: 7, RespecSilver: 8, Kills: 1, Deaths: 0, Loot: 1}
	if !totalStatsEqual(got, want) {
		t.Errorf("snapshot = %+v, want %+v (loaded despite missing version)", got, want)
	}
}

func TestSaveTotalStatsErrorPropagates(t *testing.T) {
	h := NewAlbionHandler()
	h.stats.apply(TotalStats{Fame: 100})

	// Make the final path a non-empty directory so storage.Save's rename step
	// fails — a deterministic way (no root/FS assumptions) to exercise error
	// propagation through SaveTotalStats.
	dir := t.TempDir()
	path := filepath.Join(dir, "stats.json")
	if err := os.MkdirAll(filepath.Join(path, "blocker"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	if err := h.SaveTotalStats(path); err == nil {
		t.Fatal("expected error from SaveTotalStats when storage save fails, got nil")
	}
	// Counters must be untouched by a failed save.
	if got := h.stats.fameNow(); got != 100 {
		t.Errorf("failed save should not mutate counters; Fame = %d, want 100", got)
	}
}

// --- Daily / hourly bucketing (issue #112) ---

func TestStatsBucketDailyFame(t *testing.T) {
	h := NewAlbionHandler()
	day := time.Date(2026, 7, 1, 14, 30, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return day }

	h.stats.addFame(1000, h.nowFunc())
	h.stats.addSilver(2500, h.nowFunc())

	snap := h.TotalSnapshot()
	dk := day.Format("2006-01-02")
	d, ok := snap.Daily[dk]
	if !ok {
		t.Fatalf("expected daily bucket for %s, got %v", dk, snap.Daily)
	}
	if d.Fame != 1000 {
		t.Errorf("daily fame = %d, want 1000", d.Fame)
	}
	if d.Silver != 2500 {
		t.Errorf("daily silver = %d, want 2500", d.Silver)
	}
	// Cumulative total must also be updated.
	if got := h.GetTotalFame(); got != 1000 {
		t.Errorf("cumulative fame = %d, want 1000", got)
	}
}

func TestStatsBucketHourlyFame(t *testing.T) {
	h := NewAlbionHandler()
	hour := time.Date(2026, 7, 1, 14, 30, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return hour }

	h.stats.addFame(500, h.nowFunc())

	snap := h.TotalSnapshot()
	hk := hour.Format("2006-01-02T15")
	hv, ok := snap.Hourly[hk]
	if !ok {
		t.Fatalf("expected hourly bucket for %s, got %v", hk, snap.Hourly)
	}
	if hv.Fame != 500 {
		t.Errorf("hourly fame = %d, want 500", hv.Fame)
	}
}

func TestStatsBucketSeparatesByDay(t *testing.T) {
	h := NewAlbionHandler()
	day1 := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 7, 2, 10, 0, 0, 0, time.UTC)

	h.nowFunc = func() time.Time { return day1 }
	h.stats.addFame(100, h.nowFunc())
	h.nowFunc = func() time.Time { return day2 }
	h.stats.addFame(200, h.nowFunc())

	snap := h.TotalSnapshot()
	if got := snap.Daily[day1.Format("2006-01-02")].Fame; got != 100 {
		t.Errorf("day1 fame = %d, want 100", got)
	}
	if got := snap.Daily[day2.Format("2006-01-02")].Fame; got != 200 {
		t.Errorf("day2 fame = %d, want 200", got)
	}
	if got := h.GetTotalFame(); got != 300 {
		t.Errorf("cumulative fame = %d, want 300", got)
	}
}

func TestStatsBucketCountsKillDeathLoot(t *testing.T) {
	h := NewAlbionHandler()
	day := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return day }

	h.stats.addKill(h.nowFunc())
	h.stats.addKill(h.nowFunc())
	h.stats.addDeath(h.nowFunc())
	h.stats.addLoot(3, h.nowFunc())

	snap := h.TotalSnapshot()
	d := snap.Daily[day.Format("2006-01-02")]
	if d.Kills != 2 {
		t.Errorf("daily kills = %d, want 2", d.Kills)
	}
	if d.Deaths != 1 {
		t.Errorf("daily deaths = %d, want 1", d.Deaths)
	}
	if d.Loot != 3 {
		t.Errorf("daily loot = %d, want 3", d.Loot)
	}
	if got := snap.Hourly[day.Format("2006-01-02T15")]; got != d {
		t.Errorf("hourly = %+v, want %+v", got, d)
	}
}

func TestStatsBucketPruneOldEntries(t *testing.T) {
	h := NewAlbionHandler()
	// Use a short prune age so old buckets are dropped.
	h.stats.pruneAge = 1 * time.Hour

	old := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return old }
	h.stats.addFame(1000, h.nowFunc())

	// Sanity: the old bucket exists before pruning.
	snap := h.TotalSnapshot()
	if _, ok := snap.Daily[old.Format("2006-01-02")]; !ok {
		t.Fatalf("pre-prune: expected daily bucket for %s", old.Format("2006-01-02"))
	}

	// Advance well past the prune age; the next increment triggers a prune.
	future := old.Add(48 * time.Hour)
	h.nowFunc = func() time.Time { return future }
	h.stats.addFame(50, h.nowFunc())

	snap = h.TotalSnapshot()
	if _, ok := snap.Daily[old.Format("2006-01-02")]; ok {
		t.Errorf("post-prune: old daily bucket should have been removed")
	}
	// The new bucket remains.
	if _, ok := snap.Daily[future.Format("2006-01-02")]; !ok {
		t.Errorf("post-prune: expected daily bucket for %s", future.Format("2006-01-02"))
	}
}

func TestStatsSnapshotReturnsIndependentMaps(t *testing.T) {
	h := NewAlbionHandler()
	day := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return day }
	h.stats.addFame(100, h.nowFunc())

	snap := h.TotalSnapshot()
	// Mutate the returned map; the next snapshot must be unaffected.
	snap.Daily[day.Format("2006-01-02")] = StatValues{Fame: 999999}

	snap2 := h.TotalSnapshot()
	if got := snap2.Daily[day.Format("2006-01-02")].Fame; got != 100 {
		t.Errorf("snapshot isolation broken: fame = %d, want 100 (returned map was mutated)", got)
	}
}

func TestSaveLoadTotalStatsRoundTripWithBuckets(t *testing.T) {
	h := NewAlbionHandler()
	day := time.Date(2026, 7, 1, 14, 0, 0, 0, time.UTC)
	h.nowFunc = func() time.Time { return day }
	h.stats.addFame(1000, h.nowFunc())
	h.stats.addSilver(2500, h.nowFunc())

	path := filepath.Join(t.TempDir(), "session-stats.json")
	if err := h.SaveTotalStats(path); err != nil {
		t.Fatalf("SaveTotalStats: %v", err)
	}

	fresh := NewAlbionHandler()
	if err := fresh.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}
	snap := fresh.TotalSnapshot()
	d := snap.Daily[day.Format("2006-01-02")]
	if d.Fame != 1000 {
		t.Errorf("restored daily fame = %d, want 1000", d.Fame)
	}
	if d.Silver != 2500 {
		t.Errorf("restored daily silver = %d, want 2500", d.Silver)
	}
	hr := snap.Hourly[day.Format("2006-01-02T15")]
	if hr.Fame != 1000 {
		t.Errorf("restored hourly fame = %d, want 1000", hr.Fame)
	}
}

func TestLoadTotalStatsV1FileLoadsEmptyBuckets(t *testing.T) {
	// A v1 file (no daily/hourly fields) must load with empty buckets while
	// cumulative counters are intact — the additive-schema guarantee for #112.
	path := filepath.Join(t.TempDir(), "v1-stats.json")
	raw := []byte(`{"version":1,"fame":100,"silver":200,"respec":30,"respec_silver":8,"kills":1,"deaths":0,"loot":2,"saved_at":"2026-06-29T00:00:00Z"}`)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	h := NewAlbionHandler()
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}
	snap := h.TotalSnapshot()
	if got := snap.Fame; got != 100 {
		t.Errorf("cumulative fame = %d, want 100", got)
	}
	if len(snap.Daily) != 0 {
		t.Errorf("v1 file should load with empty daily buckets, got %d entries", len(snap.Daily))
	}
	if len(snap.Hourly) != 0 {
		t.Errorf("v1 file should load with empty hourly buckets, got %d entries", len(snap.Hourly))
	}
}

// killDeathLogEqual compares two kill/death log slices for equality (used by
// the persistence round-trip and reload tests).
func killDeathLogEqual(a, b []KillDeathLogEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type {
			return false
		}
		if !a[i].Timestamp.Equal(b[i].Timestamp) {
			return false
		}
		if a[i].Victim != b[i].Victim || a[i].Killer != b[i].Killer {
			return false
		}
		if a[i].Local != b[i].Local || a[i].Zone != b[i].Zone {
			return false
		}
	}
	return true
}

// TestKillDeathLogClassification verifies that only events involving the local
// player are logged: a kill when the local player is the killer, a death when
// the local player is the victim. Nearby deaths (neither party is the local
// player) must NOT be logged.
func TestKillDeathLogClassification(t *testing.T) {
	t0 := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	h.nowFunc = func() time.Time { return t0 }

	// Local player kills someone -> one kill entry.
	h.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Enemy",
		10: "Hero",
	})
	// Local player dies -> one death entry.
	t1 := t0.Add(time.Minute)
	h.nowFunc = func() time.Time { return t1 }
	h.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Hero",
		10: "Enemy2",
	})
	// Nearby death (neither party is local) -> NOT logged.
	t2 := t0.Add(2 * time.Minute)
	h.nowFunc = func() time.Time { return t2 }
	h.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Alice",
		10: "Bob",
	})

	got := h.KillDeathLog()
	if len(got) != 2 {
		t.Fatalf("expected 2 log entries (kill + death), got %d: %+v", len(got), got)
	}
	if got[0].Type != KillTypeKill || got[0].Victim != "Enemy" || got[0].Killer != "Hero" {
		t.Errorf("entry0 = %+v, want kill Victim=Enemy Killer=Hero", got[0])
	}
	if !got[0].Timestamp.Equal(t0) {
		t.Errorf("entry0 Timestamp = %v, want %v", got[0].Timestamp, t0)
	}
	if got[1].Type != KillTypeDeath || got[1].Victim != "Hero" || got[1].Killer != "Enemy2" {
		t.Errorf("entry1 = %+v, want death Victim=Hero Killer=Enemy2", got[1])
	}
}

// TestKillDeathLogSelfKill verifies the documented self-kill (suicide) edge
// case: when the local player is both killer and victim, a single EventDied
// produces one kill entry AND one death entry. This mirrors the reference,
// which would receive the same event from both /topkills and /deaths. The test
// locks in the intended behavior so a future guard against double-counting
// doesn't silently change the log semantics.
func TestKillDeathLogSelfKill(t *testing.T) {
	t0 := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	h.nowFunc = func() time.Time { return t0 }

	// Self-kill: killer == victim == local.
	h.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Hero",
		10: "Hero",
	})

	got := h.KillDeathLog()
	if len(got) != 2 {
		t.Fatalf("self-kill should produce 2 entries (kill + death), got %d: %+v", len(got), got)
	}
	// Kill branch runs first (isLocalKill), death branch second (victim == local).
	if got[0].Type != KillTypeKill {
		t.Errorf("entry0 Type = %q, want %q", got[0].Type, KillTypeKill)
	}
	if got[1].Type != KillTypeDeath {
		t.Errorf("entry1 Type = %q, want %q", got[1].Type, KillTypeDeath)
	}
	// Both entries describe the same victim/killer (the local player).
	for i, e := range got {
		if e.Victim != "Hero" || e.Killer != "Hero" {
			t.Errorf("entry%d = Victim=%q Killer=%q, want both Hero", i, e.Victim, e.Killer)
		}
	}
	// Counters are also incremented for both (consistent with the log).
	if h.GetTotalKills() != 1 {
		t.Errorf("kills counter = %d, want 1", h.GetTotalKills())
	}
	if h.GetTotalDeaths() != 1 {
		t.Errorf("deaths counter = %d, want 1", h.GetTotalDeaths())
	}
}

// TestKillDeathLogEnrichedFields verifies the local and zone context fields
// are captured from the handler state at event time.
func TestKillDeathLogEnrichedFields(t *testing.T) {
	t0 := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	h.nowFunc = func() time.Time { return t0 }

	// Establish a zone before the kill so DisplayString is non-empty.
	h.OnResponse(events.OperationChangeCluster, 0, "", photon.MapParams{
		0: "@ISLAND@my-island",
		2: "My Island",
	})

	h.OnEvent(byte(events.EventDied), photon.MapParams{
		2:  "Enemy",
		10: "Hero",
	})

	got := h.KillDeathLog()
	if len(got) != 1 {
		t.Fatalf("expected 1 log entry, got %d", len(got))
	}
	if got[0].Local != "Hero" {
		t.Errorf("Local = %q, want \"Hero\"", got[0].Local)
	}
	if got[0].Zone == "" {
		t.Errorf("Zone is empty, want a non-empty display string after ChangeCluster")
	}
}

// TestKillDeathLogDedup verifies that the redundant copies of EventDied
// delivered when the local player is the killer produce exactly one log entry.
func TestKillDeathLogDedup(t *testing.T) {
	t0 := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	h.nowFunc = func() time.Time { return t0 }

	params := photon.MapParams{2: "Enemy", 10: "Hero"}
	for i := 0; i < 5; i++ {
		h.OnEvent(byte(events.EventDied), params)
	}

	got := h.KillDeathLog()
	if len(got) != 1 {
		t.Errorf("expected 1 log entry after dedup, got %d: %+v", len(got), got)
	}
}

// TestKillDeathLogCap verifies the log is bounded to maxKillDeathLogEntries,
// keeping the newest entries when the cap is exceeded.
func TestKillDeathLogCap(t *testing.T) {
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	// Advance time per event so each kill is distinct (avoid dedup) and the
	// ordering of retained entries is deterministic. ts is freshly declared
	// each iteration, so the closure captures a distinct value per event.
	base := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	for i := 0; i < maxKillDeathLogEntries+50; i++ {
		ts := base.Add(time.Duration(i) * time.Second)
		h.nowFunc = func() time.Time { return ts }
		h.OnEvent(byte(events.EventDied), photon.MapParams{
			2:  fmt.Sprintf("Enemy%d", i),
			10: "Hero",
		})
	}

	got := h.KillDeathLog()
	if len(got) != maxKillDeathLogEntries {
		t.Fatalf("expected log capped to %d entries, got %d", maxKillDeathLogEntries, len(got))
	}
	// The newest maxKillDeathLogEntries should be retained (indices
	// 50..maxKillDeathLogEntries+49). The first retained victim reflects index 50.
	wantFirstVictim := "Enemy50"
	if got[0].Victim != wantFirstVictim {
		t.Errorf("oldest retained Victim = %q, want %q (cap should drop oldest)", got[0].Victim, wantFirstVictim)
	}
	wantLastVictim := fmt.Sprintf("Enemy%d", maxKillDeathLogEntries+49)
	if got[len(got)-1].Victim != wantLastVictim {
		t.Errorf("newest retained Victim = %q, want %q", got[len(got)-1].Victim, wantLastVictim)
	}
}

// TestSaveLoadKillDeathLogRoundTrip verifies the log survives save+reload
// intact.
func TestSaveLoadKillDeathLogRoundTrip(t *testing.T) {
	t0 := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	h.nowFunc = func() time.Time { return t0 }
	h.OnEvent(byte(events.EventDied), photon.MapParams{2: "Enemy", 10: "Hero"})

	t1 := t0.Add(time.Minute)
	h.nowFunc = func() time.Time { return t1 }
	h.OnEvent(byte(events.EventDied), photon.MapParams{2: "Hero", 10: "Enemy2"})

	want := h.KillDeathLog()
	if len(want) != 2 {
		t.Fatalf("expected 2 entries seeded, got %d", len(want))
	}

	path := filepath.Join(t.TempDir(), "kill-death-log.json")
	if err := h.SaveKillDeathLog(path); err != nil {
		t.Fatalf("SaveKillDeathLog: %v", err)
	}

	fresh := NewAlbionHandler()
	if err := fresh.LoadKillDeathLog(path); err != nil {
		t.Fatalf("LoadKillDeathLog: %v", err)
	}
	got := fresh.KillDeathLog()
	if !killDeathLogEqual(want, got) {
		t.Errorf("round-trip mismatch\nwant: %+v\ngot:  %+v", want, got)
	}
}

// TestLoadKillDeathLogMissingFile verifies a missing file is the first-run
// case: no error, empty log.
func TestLoadKillDeathLogMissingFile(t *testing.T) {
	h := NewAlbionHandler()
	path := filepath.Join(t.TempDir(), "does-not-exist.json")
	if err := h.LoadKillDeathLog(path); err != nil {
		t.Errorf("missing file should not error, got: %v", err)
	}
	if got := h.KillDeathLog(); len(got) != 0 {
		t.Errorf("expected empty log on missing file, got %d entries", len(got))
	}
}

// TestLoadKillDeathLogCorruptFile verifies a corrupt file returns an error and
// leaves any pre-existing in-memory log unchanged.
func TestLoadKillDeathLogCorruptFile(t *testing.T) {
	h := NewAlbionHandler()
	h.SetLocalPlayer("Hero")
	h.nowFunc = func() time.Time { return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC) }
	h.OnEvent(byte(events.EventDied), photon.MapParams{2: "Enemy", 10: "Hero"})
	pre := h.KillDeathLog()

	path := filepath.Join(t.TempDir(), "kill-death-log.json")
	if err := os.WriteFile(path, []byte("{broken json"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := h.LoadKillDeathLog(path); err == nil {
		t.Error("expected error loading corrupt file, got nil")
	}
	if got := h.KillDeathLog(); !killDeathLogEqual(pre, got) {
		t.Errorf("corrupt load should leave log unchanged\npre: %+v\npost: %+v", pre, got)
	}
}

// TestLoadKillDeathLogTrimsToCap verifies that loading more entries than the
// cap keeps only the newest. The oversized file is written directly (bypassing
// appendKillDeath, which trims at append time) so the load-time trim branch in
// LoadKillDeathLog is what's actually exercised.
func TestLoadKillDeathLogTrimsToCap(t *testing.T) {
	const n = maxKillDeathLogEntries + 20
	oversized := make([]*KillDeathLogEntry, 0, n)
	base := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		oversized = append(oversized, &KillDeathLogEntry{
			Type:      KillTypeKill,
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Victim:    fmt.Sprintf("Enemy%d", i),
			Killer:    "Hero",
		})
	}

	// Write the oversized slice directly to disk via the storage layer, so the
	// append-time trim never runs and the file genuinely contains n entries.
	path := filepath.Join(t.TempDir(), "kill-death-log.json")
	if err := storage.Save(path, oversized); err != nil {
		t.Fatalf("storage.Save oversized: %v", err)
	}

	fresh := NewAlbionHandler()
	if err := fresh.LoadKillDeathLog(path); err != nil {
		t.Fatalf("LoadKillDeathLog: %v", err)
	}
	got := fresh.KillDeathLog()
	if len(got) != maxKillDeathLogEntries {
		t.Fatalf("expected log trimmed to %d on load, got %d", maxKillDeathLogEntries, len(got))
	}
	// After trimming, the newest maxKillDeathLogEntries survive: indices
	// 20..n-1. The oldest retained entry reflects index 20; the newest index n-1.
	wantFirstVictim := "Enemy20"
	if got[0].Victim != wantFirstVictim {
		t.Errorf("oldest retained Victim = %q, want %q (load trim should drop oldest)", got[0].Victim, wantFirstVictim)
	}
	wantLastVictim := fmt.Sprintf("Enemy%d", n-1)
	if got[len(got)-1].Victim != wantLastVictim {
		t.Errorf("newest retained Victim = %q, want %q", got[len(got)-1].Victim, wantLastVictim)
	}
}

// appendTestVarint appends a protobuf-style varint to dst.
func appendTestVarint(dst []byte, v uint64) []byte {
	for v >= 0x80 {
		dst = append(dst, byte(v)|0x80)
		v >>= 7
	}
	return append(dst, byte(v))
}

func zigzag64(v int64) uint64 {
	return uint64((v << 1) ^ (v >> 63))
}

// buildEventPacket wraps one reliable Protocol18 event in the Photon session
// and command headers.
func buildEventPacket(eventCode byte, count uint32, params []byte) []byte {
	rel := []byte{0xF3, photon.MessageTypeEventData, eventCode}
	rel = appendTestVarint(rel, uint64(count))
	rel = append(rel, params...)

	cmdLen := uint32(12 + len(rel))
	cmd := make([]byte, 12)
	cmd[0] = photon.CommandTypeSendReliable
	cmd[4] = byte(cmdLen >> 24)
	cmd[5] = byte(cmdLen >> 16)
	cmd[6] = byte(cmdLen >> 8)
	cmd[7] = byte(cmdLen)

	sess := make([]byte, 12)
	sess[3] = 1 // command count
	return append(append(sess, cmd...), rel...)
}

func TestHandleUpdateFameFloatEncodedGained(t *testing.T) {
	handler := NewAlbionHandler()

	var received *FameEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "fame" {
			received = data.(*FameEventData)
		}
	})

	// A float-encoded gained value must keep working: handleUpdateFame uses
	// toInt64, not the integer-only getInt64 helper.
	params := photon.MapParams{
		1:                     int64(50_000_000_000),
		2:                     float32(10_000_000),
		3:                     float64(0),
		events.ParamEventCode: int16(events.EventUpdateFame),
	}
	handler.OnEvent(byte(events.EventUpdateFame), params)

	if received == nil {
		t.Fatal("fame callback was not called")
	}
	if received.Gained != 1000 {
		t.Fatalf("Gained = %d, want 1000", received.Gained)
	}
}

func TestParserToFameHandlerEndToEnd(t *testing.T) {
	handler := NewAlbionHandler()
	var received *FameEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "fame" {
			received = data.(*FameEventData)
		}
	})

	params := []byte{1, photon.P18CompressedLong}
	params = appendTestVarint(params, zigzag64(50_000_000_000))
	params = append(params, 2, photon.P18CompressedLong)
	params = appendTestVarint(params, zigzag64(10_000_000))
	params = append(params, events.ParamEventCode, photon.P18Int2, byte(events.EventUpdateFame), 0)

	parser := photon.NewParser(handler)
	defer parser.Close()

	if err := parser.ParsePacket(buildEventPacket(byte(events.EventUpdateFame), 3, params)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if received == nil {
		t.Fatal("fame callback was not called through the parser")
	}
	if received.Gained != 1000 || received.Total != 5_000_000 {
		t.Fatalf("fame = gained %d total %d, want gained 1000 total 5000000", received.Gained, received.Total)
	}
}

func TestDiscoverySampleDataDoesNotAliasPacket(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	params := []byte{1, photon.P18ByteArray, 3, 1, 2, 3}
	packet := buildEventPacket(50, 1, params)

	parser := photon.NewParser(handler)
	defer parser.Close()

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}

	discovered := handler.GetDiscoveredEvents()
	event := discovered[50]
	if event == nil {
		t.Fatal("event 50 was not discovered")
	}
	got, ok := event.SampleData[1].([]byte)
	if !ok {
		t.Fatalf("SampleData[1] type = %T, want []byte", event.SampleData[1])
	}
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("SampleData[1] = %v, want [1 2 3]", got)
	}

	// Mutate the packet bytes that carried the array. A blob-aliasing GetAny
	// would change the stored sample too.
	for i := len(packet) - 3; i < len(packet); i++ {
		packet[i] = 9
	}
	if got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("SampleData aliases the packet buffer: %v", got)
	}
}

func TestNilParamsEntryPointsNoPanic(t *testing.T) {
	handler := NewAlbionHandler()

	if got := resolveOperationCode(46, nil); got != 46 {
		t.Errorf("resolveOperationCode(46, nil) = %d, want header fallback 46", got)
	}
	handler.OnResponse(events.OperationJoin, 0, "", nil)
	handler.handleUpdateFame(nil)
	handler.handleUpdateReSpecPoints(nil)
	handler.handleNewMob(nil)
}

// TestDiscoveryResolvesParamEventCode pins discovery keying on the resolved
// actual event code: a header-0 event carrying ParamEventCode for a handled
// code must be tracked under the resolved code, not header 0, and handled
// events are tracked too.
func TestDiscoveryResolvesParamEventCode(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	params := photon.MapParams{
		events.ParamEventCode: int32(events.EventUpdateFame),
		1:                     int32(7),
	}
	handler.OnEvent(0, params)

	discovered := handler.GetDiscoveredEvents()
	event, ok := discovered[int16(events.EventUpdateFame)]
	if !ok {
		t.Fatalf("resolved event code %d not tracked; discovered=%v", events.EventUpdateFame, discovered)
	}
	if event.Code != int16(events.EventUpdateFame) {
		t.Fatalf("tracked code = %d, want resolved %d", event.Code, events.EventUpdateFame)
	}
	if _, ok := discovered[0]; ok {
		t.Fatal("header code 0 tracked instead of the resolved code")
	}
}

// countingParams wraps Parameters and records how handlers read it, so
// tests can prove dumpParams and discovery use a single pass and never
// GetAny. decodedIDs lists the entries RangeWhere decoded, in order.
type countingParams struct {
	inner           photon.Parameters
	rangeCalls      int
	rangeWhereCalls int
	keysCalls       int
	getAnyCalls     int
	getAnyKeys      []byte
	decodedIDs      []byte
}

func (c *countingParams) Len() int { return c.inner.Len() }
func (c *countingParams) Keys() []byte {
	c.keysCalls++
	return c.inner.Keys()
}
func (c *countingParams) GetAny(key byte) (any, bool) {
	c.getAnyCalls++
	c.getAnyKeys = append(c.getAnyKeys, key)
	return c.inner.GetAny(key)
}
func (c *countingParams) Range(fn func(id byte, value any)) {
	c.rangeCalls++
	c.inner.Range(fn)
}
func (c *countingParams) RangeWhere(want func(id byte) bool, fn func(id byte, value any)) {
	c.rangeWhereCalls++
	c.inner.RangeWhere(want, func(id byte, value any) {
		c.decodedIDs = append(c.decodedIDs, id)
		fn(id, value)
	})
}

func TestDumpParamsUsesRangeOnce(t *testing.T) {
	params := &countingParams{inner: photon.Parameters{
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x01, 'a'}},
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x01, 'b'}},
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x01, 'c'}},
	}}
	if got := dumpParams(params); got != "{[1]=b [2]=c}" {
		t.Fatalf("dumpParams() = %q, want {[1]=b [2]=c}", got)
	}
	if params.rangeCalls != 1 {
		t.Fatalf("Range calls = %d, want 1", params.rangeCalls)
	}
	if params.getAnyCalls != 0 {
		t.Fatalf("GetAny calls = %d, want 0 (single-pass Range)", params.getAnyCalls)
	}
}

// TestDiscoverySamplesCappedAtLimit pins the sampled-parameter cap: a wide
// first event stores at most maxSampledParams samples for its code.
func TestDiscoverySamplesCappedAtLimit(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	params := make(photon.MapParams, 100)
	for i := 0; i < 100; i++ {
		params[byte(i)] = int32(i)
	}
	handler.OnEvent(50, params)

	event := handler.GetDiscoveredEvents()[50]
	if event == nil {
		t.Fatal("event code 50 not discovered")
	}
	if got := len(event.ParamTypes); got != 64 {
		t.Fatalf("sampled ParamTypes = %d, want literal cap 64", got)
	}
	if got := len(event.SampleData); got != 64 {
		t.Fatalf("sampled SampleData = %d, want literal cap 64", got)
	}

	// The cap is cumulative per event code: a second wide event with
	// disjoint keys must not store another batch beyond the cap.
	more := make(photon.MapParams, 100)
	for i := 100; i < 200; i++ {
		more[byte(i)] = int32(i)
	}
	handler.OnEvent(50, more)
	event = handler.GetDiscoveredEvents()[50]
	if got := len(event.ParamTypes); got != 64 {
		t.Fatalf("after second wide event, sampled ParamTypes = %d, want cumulative literal cap 64", got)
	}

	// Once the cap is full, a further wide event must early-out without
	// decoding anything beyond the ParamEventCode resolution lookup.
	inner := make(photon.Parameters, 0, 100)
	for i := 100; i < 200; i++ {
		inner = append(inner, photon.Parameter{ID: byte(i), Kind: photon.P18String, Blob: []byte{0x01, 'v'}})
	}
	counting := &countingParams{inner: inner}
	handler.OnEvent(50, counting)
	if counting.rangeCalls != 0 || counting.rangeWhereCalls != 0 || counting.keysCalls != 0 {
		t.Fatalf("capped event Range/RangeWhere/Keys calls = %d/%d/%d, want 0 (early-out)",
			counting.rangeCalls, counting.rangeWhereCalls, counting.keysCalls)
	}
	if counting.getAnyCalls != 1 {
		t.Fatalf("capped event GetAny calls = %d, want 1 (resolution only)", counting.getAnyCalls)
	}
	if got := len(handler.GetDiscoveredEvents()[50].ParamTypes); got != 64 {
		t.Fatalf("after capped event, sampled ParamTypes = %d, want literal cap 64", got)
	}
	// Counting continues under the cap: all three events are counted even
	// though the third stored nothing new.
	if got := handler.GetDiscoveredEvents()[50].Count; got != 3 {
		t.Fatalf("after capped events, Count = %d, want 3", got)
	}
}

// TestDiscoveryDecodesOnlyUnknownParams pins the single RangeWhere pass in
// trackDiscoveredEvent: each unknown entry is decoded once (last duplicate
// wins), and a recurrence with only known IDs decodes nothing.
func TestDiscoveryDecodesOnlyUnknownParams(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	// observe handles one event and checks which entries discovery decoded.
	// The only GetAny call allowed is the ParamEventCode resolution lookup.
	observe := func(stage string, code byte, inner photon.Parameters, wantDecoded []byte) {
		t.Helper()
		params := &countingParams{inner: inner}
		handler.OnEvent(code, params)
		if params.rangeWhereCalls != 1 || params.rangeCalls != 0 || params.keysCalls != 0 {
			t.Fatalf("%s: RangeWhere/Range/Keys calls = %d/%d/%d, want 1/0/0",
				stage, params.rangeWhereCalls, params.rangeCalls, params.keysCalls)
		}
		if params.getAnyCalls != 1 {
			t.Fatalf("%s: GetAny calls = %d, want 1 (resolution only)", stage, params.getAnyCalls)
		}
		if !bytes.Equal(params.decodedIDs, wantDecoded) {
			t.Fatalf("%s: decoded IDs = %v, want %v", stage, params.decodedIDs, wantDecoded)
		}
	}

	table := photon.Parameters{
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x01, 'a'}},
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x01, 'b'}},
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x01, 'c'}},
	}
	observe("first event", 50, table, []byte{1, 2, 1})
	event := handler.GetDiscoveredEvents()[50]
	if event == nil || len(event.ParamTypes) != 2 {
		t.Fatalf("discovered event = %+v, want 2 sampled params", event)
	}
	// Duplicate ID within one event: candidates keep the last value,
	// matching GetAny last-match semantics.
	if got := event.SampleData[1]; got != "c" {
		t.Fatalf("SampleData[1] = %v, want last duplicate \"c\"", got)
	}

	observe("known-only recurrence", 50, table, nil)

	// A new ID next to known ones: only the new one is decoded.
	observe("new param", 50, append(table[:len(table):len(table)],
		photon.Parameter{ID: 4, Kind: photon.P18String, Blob: []byte{0x01, 'd'}}), []byte{4})

	// Present-null values are stored as candidates, so they are sampled
	// once instead of being re-decoded every recurrence.
	null := photon.Parameters{{ID: 3, Kind: photon.P18Null}}
	observe("null param", 51, null, []byte{3})
	nullEvent := handler.GetDiscoveredEvents()[51]
	if nullEvent == nil {
		t.Fatal("event code 51 not discovered")
	}
	if got := nullEvent.ParamTypes[3]; got != "<nil>" {
		t.Fatalf("ParamTypes[3] = %q, want %q for present-null param", got, "<nil>")
	}
	if v, ok := nullEvent.SampleData[3]; !ok || v != nil {
		t.Fatalf("SampleData[3] = %v, %v; want nil, true", v, ok)
	}
	observe("null recurrence", 51, null, nil)
}

// TestDiscoveryDecodeStopsAtSampleCap pins the cap on decoding, not only on
// storage: entries past the sample cap are never decoded, while a repeated
// ID that already has a slot still takes its last value.
func TestDiscoveryDecodeStopsAtSampleCap(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	inner := make(photon.Parameters, 0, 101)
	for i := 0; i < 100; i++ {
		inner = append(inner, photon.Parameter{ID: byte(i), Kind: photon.P18String, Blob: []byte{0x01, 'v'}})
	}
	inner = append(inner, photon.Parameter{ID: 0, Kind: photon.P18String, Blob: []byte{0x01, 'z'}})
	params := &countingParams{inner: inner}
	handler.OnEvent(50, params)

	want := make([]byte, 0, 65)
	for i := 0; i < 64; i++ {
		want = append(want, byte(i))
	}
	want = append(want, 0)
	if !bytes.Equal(params.decodedIDs, want) {
		t.Fatalf("decoded IDs = %v, want 0-63 and the repeated 0", params.decodedIDs)
	}
	event := handler.GetDiscoveredEvents()[50]
	if got := event.SampleData[0]; got != "z" {
		t.Fatalf("SampleData[0] = %v, want last duplicate \"z\"", got)
	}
	if got := len(event.SampleData); got != 64 {
		t.Fatalf("sampled SampleData = %d, want 64", got)
	}
}

// TestDiscoveryDecodeCapCountsKnownParams pins that already sampled params
// use up the decode cap: with 60 known, a wide event decodes only the 4 new
// IDs that still fit, plus repeats of those.
func TestDiscoveryDecodeCapCountsKnownParams(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	table := make(photon.Parameters, 0, 101)
	for i := 0; i < 100; i++ {
		table = append(table, photon.Parameter{ID: byte(i), Kind: photon.P18String, Blob: []byte{0x01, 'v'}})
	}
	handler.OnEvent(50, table[:60])
	if got := len(handler.GetDiscoveredEvents()[50].SampleData); got != 60 {
		t.Fatalf("seeded SampleData = %d, want 60", got)
	}

	params := &countingParams{inner: append(table,
		photon.Parameter{ID: 60, Kind: photon.P18String, Blob: []byte{0x01, 'z'}})}
	handler.OnEvent(50, params)

	if want := []byte{60, 61, 62, 63, 60}; !bytes.Equal(params.decodedIDs, want) {
		t.Fatalf("decoded IDs = %v, want %v", params.decodedIDs, want)
	}
	event := handler.GetDiscoveredEvents()[50]
	if got := len(event.SampleData); got != 64 {
		t.Fatalf("sampled SampleData = %d, want 64", got)
	}
	if got := event.SampleData[60]; got != "z" {
		t.Fatalf("SampleData[60] = %v, want last duplicate \"z\"", got)
	}
}

// TestAlbionHandlerSetDebugConcurrentWithOnEvent toggles debug/discovery
// while events are handled on other goroutines; run with -race it catches
// unsynchronized access to the handler flags (issue #128).
func TestAlbionHandlerSetDebugConcurrentWithOnEvent(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				handler.OnEvent(50, photon.MapParams{1: int32(7)})
			}
		}()
	}
	for i := 0; i < 200; i++ {
		handler.SetDebug(i%2 == 0)
		handler.SetDiscoveryMode(i%2 == 0)
	}
	wg.Wait()

	handler.SetDiscoveryMode(true)
	handler.OnEvent(50, photon.MapParams{1: int32(7)})
	if len(handler.GetDiscoveredEvents()) == 0 {
		t.Fatal("no events discovered after concurrent toggling")
	}
}

// TestDiscoveryOffDoesNotTrack pins the discovery guard: with discovery
// disabled, OnEvent must not record anything.
func TestDiscoveryOffDoesNotTrack(t *testing.T) {
	handler := NewAlbionHandler()
	// discovery is off by default

	handler.OnEvent(50, photon.MapParams{1: int32(7)})

	if got := len(handler.GetDiscoveredEvents()); got != 0 {
		t.Fatalf("discovered events = %d, want 0 with discovery off", got)
	}
}

// barrierParams blocks RangeWhere at its entry until released, letting a test
// hold two concurrent trackDiscoveredEvent calls between their candidate
// collection and the store lock.
type barrierParams struct {
	id      byte
	val     any
	entered chan struct{}
	release chan struct{}
	relOnce sync.Once
}

func (b *barrierParams) releaseOnce() { b.relOnce.Do(func() { close(b.release) }) }

func (b *barrierParams) Len() int     { return 1 }
func (b *barrierParams) Keys() []byte { return []byte{b.id} }
func (b *barrierParams) GetAny(key byte) (any, bool) {
	if key != b.id {
		return nil, false
	}
	return b.val, true
}
func (b *barrierParams) Range(fn func(id byte, value any)) { fn(b.id, b.val) }
func (b *barrierParams) RangeWhere(want func(id byte) bool, fn func(id byte, value any)) {
	if !want(b.id) {
		return
	}
	b.entered <- struct{}{}
	<-b.release
	fn(b.id, b.val)
}

// TestDiscoveryConcurrentFirstSampleWins pins the phase-3 recheck: when two
// concurrent first events race to store the same new parameter, the first
// sample stored wins and the loser does not overwrite it. Both writers are
// held at the barrier after snapshotting the empty known set; releasing
// them in order makes the store order deterministic, and completion is
// synchronized via the done channels (no polling).
func TestDiscoveryConcurrentFirstSampleWins(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDiscoveryMode(true)

	a := &barrierParams{id: 1, val: "a", entered: make(chan struct{}, 1), release: make(chan struct{})}
	b := &barrierParams{id: 1, val: "b", entered: make(chan struct{}, 1), release: make(chan struct{})}
	defer a.releaseOnce()
	defer b.releaseOnce()

	waitEntered := func(name string, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("writer %s never reached the barrier", name)
		}
	}
	waitDone := func(name string, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("writer %s never completed", name)
		}
	}

	doneA := make(chan struct{}, 1)
	doneB := make(chan struct{}, 1)
	go func() { handler.OnEvent(50, a); doneA <- struct{}{} }()
	waitEntered("a", a.entered)
	go func() { handler.OnEvent(50, b); doneB <- struct{}{} }()
	waitEntered("b", b.entered)

	a.releaseOnce()
	waitDone("a", doneA)
	b.releaseOnce()
	waitDone("b", doneB)

	event := handler.GetDiscoveredEvents()[50]
	if event == nil || event.SampleData[1] != "a" {
		t.Fatalf("SampleData[1] = %v, want first-stored \"a\"", event.SampleData[1])
	}
}

// TestHandleOtherGrabbedLootSilverReadsOnlySilverKeys pins the deferred
// item reads on the silver path: only keys 1, 2, 3, the int64 key 5 and key 0
// (who took it) are decoded, after the ParamEventCode resolution lookup, never
// key 4.
func TestHandleOtherGrabbedLootSilverReadsOnlySilverKeys(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetLocalPlayer("Player1")

	var receivedData *SilverEventData
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "silver" {
			receivedData = data.(*SilverEventData)
		}
	})

	params := &countingParams{inner: photon.Parameters{
		{ID: 1, Kind: photon.P18String, Blob: []byte{0x07, 'M', 'o', 'n', 's', 't', 'e', 'r'}},
		{ID: 2, Kind: photon.P18String, Blob: []byte{0x07, 'P', 'l', 'a', 'y', 'e', 'r', '1'}},
		{ID: 3, Kind: photon.P18Boolean, Blob: []byte{0x01}},
		{ID: 4, Kind: photon.P18CompressedInt, Blob: []byte{0x00}},
		{ID: 5, Kind: photon.P18CompressedLong, Blob: []byte{0x80, 0xC2, 0xD7, 0x2F}},
		{ID: events.ParamEventCode, Kind: photon.P18CompressedInt, Blob: []byte{0xAC, 0x04}}, // 278 zigzag-varint
	}}
	handler.OnEvent(0, params)

	if receivedData == nil || receivedData.Amount != 5000 {
		t.Fatalf("silver callback = %+v, want amount 5000", receivedData)
	}
	wantKeys := []byte{events.ParamEventCode, 1, 2, 3, 5, 0}
	if len(params.getAnyKeys) != len(wantKeys) {
		t.Fatalf("GetAny keys = %v, want %v (resolution + silver keys only)", params.getAnyKeys, wantKeys)
	}
	for i := range wantKeys {
		if params.getAnyKeys[i] != wantKeys[i] {
			t.Fatalf("GetAny keys = %v, want %v (resolution + silver keys only)", params.getAnyKeys, wantKeys)
		}
	}
}

// TestDebugNotifyOnUnknownCodeWhenDebugOn pins the default-branch debug
// emission: with debug enabled, an unhandled code emits exactly one debug
// callback.
func TestDebugNotifyOnUnknownCodeWhenDebugOn(t *testing.T) {
	handler := NewAlbionHandler()
	handler.SetDebug(true)

	debugCount := 0
	handler.SetEventCallback(func(eventType, message string, data interface{}) {
		if eventType == "debug" {
			debugCount++
		}
	})

	handler.OnEvent(200, photon.MapParams{1: int32(1)})

	if debugCount != 1 {
		t.Fatalf("debug callbacks = %d, want 1 for unknown code with debug on", debugCount)
	}
}

// TestCurrentStatsReturnsTotalsAndToday verifies the narrow accessor reads
// today's bucket (and only today's) under the fixed totals,today order.
func TestCurrentStatsReturnsTotalsAndToday(t *testing.T) {
	h := NewAlbionHandler()
	h.applyTotalStats(TotalStats{
		Fame: 9999, Silver: 8888, Respec: 777, RespecSilver: 666, Kills: 55, Deaths: 44, Loot: 33,
		Daily: map[string]StatValues{
			"2026-12-06": {Fame: 1111, Silver: 2222, Respec: 333, RespecSilver: 444, Kills: 5, Deaths: 4, Loot: 3},
			"2026-12-05": {Fame: 42},
		},
	})

	day := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	current := h.CurrentStats(day)
	totals, today := current.Total, current.Today
	if totals.Fame != 9999 || totals.Silver != 8888 || totals.Respec != 777 || totals.RespecSilver != 666 || totals.Kills != 55 || totals.Deaths != 44 || totals.Loot != 33 {
		t.Errorf("totals = %+v, want the seeded cumulative counters", totals)
	}
	if today.Fame != 1111 || today.Silver != 2222 || today.Respec != 333 || today.RespecSilver != 444 || today.Kills != 5 || today.Deaths != 4 || today.Loot != 3 {
		t.Errorf("today = %+v, want the 2026-12-06 bucket (totals/today swap must fail)", today)
	}
	if current.Session != (StatValues{}) {
		t.Errorf("session = %+v, want zero: loaded values are not gains", current.Session)
	}

	nextDay := h.CurrentStats(day.AddDate(0, 0, 1)).Today
	if nextDay != (StatValues{}) {
		t.Errorf("next day bucket = %+v, want zero for a day without a bucket", nextDay)
	}
}

// TestCurrentStatsConcurrentConsistent drives CurrentStats against
// concurrent applyTotalStats writes: the single-RLock read must never
// expose a torn totals/today pair (and must be race-free under -race).
func TestCurrentStatsConcurrentConsistent(t *testing.T) {
	h := NewAlbionHandler()
	day := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	state := func(v int64) TotalStats {
		return TotalStats{
			Fame: v, Silver: v,
			Daily: map[string]StatValues{"2026-12-06": {Fame: v, Silver: v}},
		}
	}
	h.applyTotalStats(state(111))

	var wg sync.WaitGroup
	var torn atomic.Int32
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				switch g % 3 {
				case 0:
					h.applyTotalStats(state(111))
				case 1:
					h.applyTotalStats(state(222))
				default:
					// In-place bucket writers (real event path): mutate the
					// daily map under lock while readers snapshot it.
					h.stats.addFame(1, day)
					h.stats.addSilver(1, day)
				}
			}
		}(g)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				current := h.CurrentStats(day)
				totals, today := current.Total, current.Today
				if totals.Fame != today.Fame || totals.Silver != today.Silver {
					torn.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if n := torn.Load(); n != 0 {
		t.Errorf("torn totals/today reads = %d, want consistent single-lock snapshots", n)
	}
}

// TestCurrentStatsNeverSplitsAGain verifies the session, today and the total
// come from one locked read: every gain reaches all three, so they stay equal.
func TestCurrentStatsNeverSplitsAGain(t *testing.T) {
	h := NewAlbionHandler()
	day := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	stop := make(chan struct{})
	var writers sync.WaitGroup
	for range 2 {
		writers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					h.stats.addFame(1, day)
				}
			}
		})
	}
	defer writers.Wait()
	defer close(stop)
	for h.CurrentStats(day).Total.Fame == 0 {
		runtime.Gosched() // read only while gains are arriving
	}
	for range 20000 {
		if got := h.CurrentStats(day); got.Session != got.Total || got.Today != got.Total {
			t.Fatalf("stats = %+v, want the same gains in all three", got)
		}
	}
}

// TestCurrentStatsUsesCallerZone verifies the today bucket keys off the
// caller-supplied timezone's calendar day, not UTC.
func TestCurrentStatsUsesCallerZone(t *testing.T) {
	h := NewAlbionHandler()
	h.applyTotalStats(TotalStats{
		Fame: 9999,
		Daily: map[string]StatValues{
			"2026-12-06": {Fame: 111},
			"2026-12-07": {Fame: 222},
		},
	})
	zone := time.FixedZone("UTC-3", -3*60*60)
	day := time.Date(2026, 12, 6, 23, 0, 0, 0, zone)
	today := h.CurrentStats(day).Today
	if today.Fame != 111 {
		t.Errorf("today.Fame = %d, want the 2026-12-06 bucket of the caller zone (UTC conversion must fail)", today.Fame)
	}
}

// TestSessionStatsCountOnlyGainsSinceLaunch verifies session values start at
// zero whatever was persisted, count every stat, and survive a region switch.
func TestSessionStatsCountOnlyGainsSinceLaunch(t *testing.T) {
	h := NewAlbionHandler()
	now := time.Date(2026, 12, 25, 3, 25, 0, 0, time.UTC)
	h.applyTotalStats(TotalStats{Fame: 6659, Silver: 1160, Kills: 9, Deaths: 8, Loot: 7})
	if got := h.CurrentStats(time.Now()).Session; got != (StatValues{}) {
		t.Fatalf("session after loading persisted totals = %+v, want zero", got)
	}

	h.stats.addFame(105, now)
	h.stats.addSilver(20, now)
	h.stats.addRespec(30, now)
	h.stats.addRespecSilver(40, now)
	h.stats.addKill(now)
	h.stats.addDeath(now)
	h.stats.addDeath(now)
	h.stats.addLoot(2, now)
	h.stats.addLoot(1, now)
	want := StatValues{Fame: 105, Silver: 20, Respec: 30, RespecSilver: 40, Kills: 1, Deaths: 2, Loot: 3}
	if got := h.CurrentStats(time.Now()).Session; got != want {
		t.Errorf("session = %+v, want %+v", got, want)
	}
	if got := h.GetTotalFame(); got != 6764 {
		t.Errorf("total fame = %d, want 6764", got)
	}

	h.ResetPersistedState()
	h.applyTotalStats(TotalStats{Fame: 50})
	if got := h.CurrentStats(time.Now()).Session; got != want {
		t.Errorf("session after a region switch = %+v, want %+v", got, want)
	}
}

// TestCurrentStatsWaitsForTheWholeGain verifies a reader cannot see a gain in
// some of the values only: while a writer holds the lock, a read must wait.
func TestCurrentStatsWaitsForTheWholeGain(t *testing.T) {
	day := time.Now()
	h := NewAlbionHandler()
	h.stats.mu.Lock()
	h.stats.session.Fame = 105 // the gain is only half applied

	got := make(chan CurrentStats, 1)
	go func() { got <- h.CurrentStats(day) }()
	select {
	case partial := <-got:
		h.stats.mu.Unlock()
		t.Fatalf("read %+v during a write", partial)
	case <-time.After(50 * time.Millisecond):
	}
	h.stats.fame = 105
	h.stats.daily[day.Format("2006-01-02")] = StatValues{Fame: 105}
	h.stats.mu.Unlock()

	want := StatValues{Fame: 105}
	if stats := <-got; stats != (CurrentStats{Session: want, Today: want, Total: want}) {
		t.Errorf("stats = %+v, want the gain in all three", stats)
	}
}
