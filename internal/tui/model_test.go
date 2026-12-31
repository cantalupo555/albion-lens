package tui

import (
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
	"github.com/charmbracelet/x/ansi"
)

// updateModel is a test helper that calls Update and asserts the result is a Model.
func updateModel(m Model, msg tea.Msg) Model {
	nm, _ := m.Update(msg)
	return nm.(Model)
}

// readyModel creates a new Model with a WindowSizeMsg applied (ready=true).
func readyModel() Model {
	m := New(nil, nil, nil)
	return updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 24})
}

// ============================================
// formatNumber tests
// ============================================

func TestFormatNumberFull(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1000"},
		{4984, "4984"},
		{1000000, "1000000"},
	}
	for _, tt := range tests {
		got := formatNumber(tt.input, true)
		if got != tt.want {
			t.Errorf("formatNumber(%d, true) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestFormatNumberAbbreviated(t *testing.T) {
	tests := []struct {
		input int64
		want  string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1.0k"},
		{4984, "4.9k"},
		{999999, "999.9k"},
		{1000000, "1.0M"},
		{1500000, "1.5M"},
	}
	for _, tt := range tests {
		got := formatNumber(tt.input, false)
		if got != tt.want {
			t.Errorf("formatNumber(%d, false) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// ============================================
// New model tests
// ============================================

func TestNewModelDefaults(t *testing.T) {
	m := New(nil, nil, nil)

	if m.debug {
		t.Error("expected debug=false by default")
	}
	if !m.fullNumbers {
		t.Error("expected fullNumbers=true by default")
	}
	if m.quitting {
		t.Error("expected quitting=false by default")
	}
	if m.ready {
		t.Error("expected ready=false by default")
	}
}

// loadStats replaces the saved stats of h, as detecting a server region does.
func loadStats(t *testing.T, h *handlers.AlbionHandler, contents string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stats.json")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	h.ResetPersistedState()
	if err := h.LoadTotalStats(path); err != nil {
		t.Fatalf("LoadTotalStats: %v", err)
	}
}

// modelWithHandler returns a ready model, tall enough to show every stats row,
// that reads its stats from h.
func modelWithHandler(h *handlers.AlbionHandler) Model {
	m := New(nil, nil, nil)
	m.handler = func() *handlers.AlbionHandler { return h }
	return updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
}

// statsSection returns the panel lines under heading, up to the next section.
func statsSection(t *testing.T, m Model, heading string) string {
	t.Helper()
	view := ansi.Strip(m.statsPanel.View())
	_, after, found := strings.Cut(view, heading)
	if !found {
		t.Fatalf("stats panel has no %q section:\n%s", heading, view)
	}
	section, _, _ := strings.Cut(after, "─ to")
	return strings.Join(strings.Fields(section), " ")
}

// gainFame feeds h a fame event worth gained points.
func gainFame(h *handlers.AlbionHandler, total, gained int64) {
	h.OnEvent(0, photon.MapParams{
		1:                     total * 10_000,
		2:                     gained * 10_000,
		events.ParamEventCode: int16(events.EventUpdateFame),
	})
}

// TestStatsPanelFollowsRegionDetection verifies that totals loaded after the
// UI opened, when the server region is detected, appear without a game event
// and are not taken for gains of this session.
func TestStatsPanelFollowsRegionDetection(t *testing.T) {
	h := handlers.NewAlbionHandler()
	m := modelWithHandler(h)
	loadStats(t, h, `{"version":2,"fame":6659,"silver":1160,"kills":42,"deaths":17,"loot":99}`)

	m = updateModel(m, TickMsg(time.Now()))

	if got := statsSection(t, m, "This Session"); !strings.Contains(got, "Fame +0 ") || !strings.Contains(got, "Kills 0 ") {
		t.Errorf("session = %q, want it to start at zero", got)
	}
	got := statsSection(t, m, "─ total ─")
	for _, want := range []string{"Fame +6659", "Silver +1160", "Kills 42", "Deaths 17", "Loot 99 items"} {
		if !strings.Contains(got, want) {
			t.Errorf("total = %q, want %q in it", got, want)
		}
	}
}

// TestStatsPanelSeparatesSessionTodayAndTotal verifies a gain reaches the three
// sections with the values each one stands for.
func TestStatsPanelSeparatesSessionTodayAndTotal(t *testing.T) {
	h := handlers.NewAlbionHandler()
	today := time.Now().Format("2006-01-02")
	loadStats(t, h, `{"version":2,"fame":6659,"daily":{"`+today+`":{"fame":20}}}`)
	m := modelWithHandler(h)
	gainFame(h, 3_000_000, 105)

	m = updateModel(m, BulkEventMsg{{Type: "fame", Timestamp: time.Now()}})

	for heading, want := range map[string]string{
		"This Session": "Fame +105 ",
		"─ today ─":    "Fame +125 ",
		"─ total ─":    "Fame +6764 ",
	} {
		if got := statsSection(t, m, heading); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want %q in it", heading, got, want)
		}
	}
}

// TestStatsPanelShowsSavedTotalsOnStandardTerminal verifies an 80x24 terminal
// has room for the saved headline totals next to today's gains, and that the
// panel does not make the screen taller or wider than the terminal.
func TestStatsPanelShowsSavedTotalsOnStandardTerminal(t *testing.T) {
	h := handlers.NewAlbionHandler()
	loadStats(t, h, `{"version":2,"fame":6659,"silver":1160}`)
	gainFame(h, 3_000_000, 105)
	m := updateModel(modelWithHandler(h), tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updateModel(m, TickMsg(time.Now()))

	got := statsSection(t, m, "─ total ─")
	if !strings.Contains(got, "Fame +6764 ") || !strings.Contains(got, "Silver +1160 ") {
		t.Errorf("total = %q, want fame and silver", got)
	}
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if len(lines) > 24 {
		t.Errorf("screen is %d lines tall", len(lines))
	}
	for _, line := range lines[:len(lines)-1] { // the help bar has its own width
		if w := ansi.StringWidth(strings.TrimRight(line, " ")); w > 80 {
			t.Errorf("line is %d cells wide: %q", w, line)
		}
	}
}

// TestNewReadsStatsFromService verifies the model follows the service's own
// handler, both when it is created and on later refreshes.
func TestNewReadsStatsFromService(t *testing.T) {
	svc := backend.New(backend.WithDevice("albion-lens-nonexistent-device"))
	// The handler exists even though this device cannot be opened.
	if err := svc.Start(); err == nil {
		t.Cleanup(svc.Stop)
	}
	h := svc.Handler()
	if h == nil {
		t.Fatal("service has no handler")
	}
	loadStats(t, h, `{"version":2,"fame":105}`)
	m := New(svc, nil, nil)
	if got := statsSection(t, m, "─ total ─"); !strings.Contains(got, "Fame +105 ") {
		t.Errorf("new model shows %q, want the saved fame", got)
	}
	loadStats(t, h, `{"version":2,"fame":135}`)
	m = updateModel(m, TickMsg(time.Now()))
	if got := statsSection(t, m, "─ total ─"); !strings.Contains(got, "Fame +135 ") {
		t.Errorf("after a tick the model shows %q, want the new total", got)
	}
}

// TestStatsPanelFitsShortTerminal verifies the panel leaves room for the bars on
// the shortest terminal the layout supports.
func TestStatsPanelFitsShortTerminal(t *testing.T) {
	h := handlers.NewAlbionHandler()
	m := modelWithHandler(h)
	gainFame(h, 3_000_000, 1_234_567)
	m = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 11})
	m = updateModel(m, TickMsg(time.Now()))
	if got := statsSection(t, m, "This Session"); !strings.Contains(got, "+1234567") {
		t.Errorf("session = %q, want the fame", got)
	}
	if got := len(strings.Split(m.View().Content, "\n")); got > 11 {
		t.Errorf("screen is %d lines tall:\n%s", got, ansi.Strip(m.View().Content))
	}
}

func TestStatsPanelWithoutHandlerStaysEmpty(t *testing.T) {
	for name, handler := range map[string]func() *handlers.AlbionHandler{
		"no service":         nil,
		"service without it": func() *handlers.AlbionHandler { return nil },
	} {
		m := readyModel()
		m.handler = handler
		before := m.statsPanel.View()
		if got := updateModel(m, TickMsg(time.Now())).statsPanel.View(); got != before {
			t.Errorf("%s: a tick changed the panel to\n%s", name, got)
		}
	}
}

// ============================================
// Update: keyboard input tests
// ============================================

func TestUpdateKeyTabNext(t *testing.T) {
	m := readyModel()

	if m.tabBar.Active() != TabDashboard {
		t.Fatalf("expected Dashboard active initially, got %d", m.tabBar.Active())
	}

	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab})

	if m.tabBar.Active() != TabZone {
		t.Errorf("expected Zone active after Tab, got %d", m.tabBar.Active())
	}

	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab})

	if m.tabBar.Active() != TabDungeons {
		t.Errorf("expected Dungeons active after second Tab, got %d", m.tabBar.Active())
	}
}

func TestUpdateKeyTabPrev(t *testing.T) {
	m := readyModel()

	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

	if m.tabBar.Active() != TabDungeons {
		t.Errorf("expected Dungeons active after Shift+Tab, got %d", m.tabBar.Active())
	}
}

func TestUpdateKeyNumberSwitch(t *testing.T) {
	m := readyModel()

	// Press '2' → Zone tab.
	m = updateModel(m, tea.KeyPressMsg{Code: '2'})
	if m.tabBar.Active() != TabZone {
		t.Errorf("expected Zone active after '2', got %d", m.tabBar.Active())
	}

	// Press '3' → Dungeons tab.
	m = updateModel(m, tea.KeyPressMsg{Code: '3'})
	if m.tabBar.Active() != TabDungeons {
		t.Errorf("expected Dungeons active after '3', got %d", m.tabBar.Active())
	}

	// Press '1' → Dashboard tab.
	m = updateModel(m, tea.KeyPressMsg{Code: '1'})
	if m.tabBar.Active() != TabDashboard {
		t.Errorf("expected Dashboard active after '1', got %d", m.tabBar.Active())
	}
}

func TestUpdateKeyClearRouting(t *testing.T) {
	m := readyModel()

	// Add events to both event log and zone panel.
	m = updateModel(m, BulkEventMsg{
		{Type: "info", Message: "log event", Timestamp: time.Now()},
	})
	m = updateModel(m, BulkEventMsg{
		{
			Type:      "zone",
			Timestamp: time.Now(),
			Data: &handlers.ZoneEventData{
				MapType: handlers.MapTypeIsland,
				Display: "Island",
			},
		},
	})

	// Switch to Zone tab and clear — should clear zone panel, not event log.
	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab})
	m = updateModel(m, tea.KeyPressMsg{Code: 'c'})

	// Switch back to Dashboard and verify event log is intact.
	m = updateModel(m, tea.KeyPressMsg{Code: '1'})
	view := m.View().Content
	if !strings.Contains(view, "log event") {
		t.Error("expected event log to retain events after clearing zone panel")
	}
}

func TestUpdateKeyScrollRouting(t *testing.T) {
	m := readyModel()

	// These should not panic on either tab.
	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab})
	updateModel(m, tea.KeyPressMsg{Code: tea.KeyUp})
	updateModel(m, tea.KeyPressMsg{Code: tea.KeyDown})

	m = updateModel(m, tea.KeyPressMsg{Code: '1'})
	updateModel(m, tea.KeyPressMsg{Code: 'k'})
	updateModel(m, tea.KeyPressMsg{Code: 'j'})
}

// ============================================
// Update: BulkEventMsg zone tests
// ============================================

func TestUpdateBulkEventZone(t *testing.T) {
	m := readyModel()

	bulkMsg := BulkEventMsg{
		{
			Type:      "zone",
			Timestamp: time.Now(),
			Data: &handlers.ZoneEventData{
				MapType: handlers.MapTypeIsland,
				Display: "Island — Farm",
			},
		},
	}

	m = updateModel(m, bulkMsg)

	// Zone tab should contain the transition.
	m = updateModel(m, tea.KeyPressMsg{Code: '2'})
	view := m.View().Content
	if !strings.Contains(view, "Island") {
		t.Error("expected 'Island' in zone panel view after zone event")
	}

	// Dashboard event log should also show the zone transition.
	m = updateModel(m, tea.KeyPressMsg{Code: '1'})
	dashView := m.View().Content
	if !strings.Contains(dashView, "Island") {
		t.Error("expected zone transition in dashboard event log")
	}
}

// ============================================
// Original keyboard input tests
// ============================================

func TestUpdateKeyQuit(t *testing.T) {
	m := New(nil, nil, nil)

	newModel, cmd := m.Update(tea.KeyPressMsg{Code: 'q'})
	m2 := newModel.(Model)

	if !m2.quitting {
		t.Error("expected quitting=true after 'q'")
	}
	if cmd == nil {
		t.Error("expected non-nil command (tea.Quit)")
	}
}

func TestUpdateKeyCtrlC(t *testing.T) {
	m := New(nil, nil, nil)

	newModel, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m2 := newModel.(Model)

	if !m2.quitting {
		t.Error("expected quitting=true after ctrl+c")
	}
	if cmd == nil {
		t.Error("expected non-nil command (tea.Quit)")
	}
}

func TestUpdateKeyDebugToggle(t *testing.T) {
	m := New(nil, nil, nil)

	if m.debug {
		t.Error("expected debug=false initially")
	}

	m = updateModel(m, tea.KeyPressMsg{Code: 'd'})
	if !m.debug {
		t.Error("expected debug=true after pressing 'd'")
	}

	m = updateModel(m, tea.KeyPressMsg{Code: 'd'})
	if m.debug {
		t.Error("expected debug=false after pressing 'd' again")
	}
}

// TestUpdateKeyFullNumbers verifies the first press already changes what the
// dashboard shows, and the second brings it back.
func TestUpdateKeyFullNumbers(t *testing.T) {
	h := handlers.NewAlbionHandler()
	gainFame(h, 3_000_000, 4984)
	m := updateModel(modelWithHandler(h), BulkEventMsg{
		{Type: "fame", Data: &handlers.FameEventData{Gained: 4984}, Timestamp: time.Now()},
	})
	m.dungeonsPanel = m.dungeonsPanel.SetRuns([]*handlers.DungeonRun{{Fame: 4984, Status: handlers.RunStatusDone}}, nil)
	for press, want := range []string{"4984", "4.9k", "4984"} {
		if press > 0 {
			m = updateModel(m, tea.KeyPressMsg{Code: 'f'})
		}
		if got := statsSection(t, m, "This Session"); !strings.Contains(got, "Fame +"+want) {
			t.Errorf("after %d presses the stats show %q, want %s", press, got, want)
		}
		if got := m.eventLog.View(); !strings.Contains(got, "+"+want) {
			t.Errorf("after %d presses the log shows %q, want %s", press, got, want)
		}
		if got := m.dungeonsPanel.View(); !strings.Contains(got, " "+want+" ") {
			t.Errorf("after %d presses the dungeons show %q, want %s", press, got, want)
		}
	}
}

// ============================================
// Debug event filter tests
// ============================================

func TestDebugFilterHidesNoisyByDefault(t *testing.T) {
	m := readyModel()
	want := map[events.EventCode]bool{
		events.EventHealthUpdate: true, events.EventHealthUpdates: true, events.EventRegenerationHealthChanged: true,
	}
	if !maps.Equal(m.debugHidden, want) {
		t.Errorf("hidden by default = %v, want %v", m.debugHidden, want)
	}
}

func TestDebugFilterCountsAndSkipsHidden(t *testing.T) {
	m := readyModel()
	// HealthUpdate is hidden by default; SimpleFeedback is not.
	m = updateModel(m, BulkEventMsg{
		{Type: "debug", Timestamp: time.Now(), Data: events.EventHealthUpdate},
		{Type: "debug", Timestamp: time.Now(), Data: events.EventHealthUpdate},
		{Type: "debug", Timestamp: time.Now(), Data: events.EventSimpleFeedback},
	})

	if m.debugCounts[events.EventHealthUpdate] != 2 {
		t.Errorf("expected HealthUpdate counted 2, got %d", m.debugCounts[events.EventHealthUpdate])
	}
	if m.debugCounts[events.EventSimpleFeedback] != 1 {
		t.Errorf("expected SimpleFeedback counted 1, got %d", m.debugCounts[events.EventSimpleFeedback])
	}
	// The hidden HealthUpdate events must not appear in the rendered log view.
	view := m.View().Content
	if strings.Contains(view, "HealthUpdate") {
		t.Error("hidden HealthUpdate event leaked into the view")
	}
	if !strings.Contains(view, "SimpleFeedback") {
		t.Error("expected SimpleFeedback to be visible in the view")
	}
}

func TestDebugFilterToggleRevealsHidden(t *testing.T) {
	m := readyModel()
	m = updateModel(m, BulkEventMsg{
		{Type: "debug", Timestamp: time.Now(), Data: events.EventHealthUpdate},
	})
	// Open filter, move cursor onto HealthUpdate (first sorted code), toggle it visible.
	m = updateModel(m, tea.KeyPressMsg{Code: '/'})
	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeySpace}) // toggle cursor row

	if m.debugHidden[events.EventHealthUpdate] {
		t.Error("expected HealthUpdate to be revealed after toggling")
	}
}

func TestDebugFilterKeyOpensOverlay(t *testing.T) {
	m := readyModel()
	if m.filterOpen {
		t.Error("expected filter closed initially")
	}
	m = updateModel(m, tea.KeyPressMsg{Code: '/'})
	if !m.filterOpen {
		t.Error("expected filter open after pressing '/'")
	}
	// The overlay should render its title.
	if !strings.Contains(m.View().Content, "Debug Event Filter") {
		t.Error("expected filter overlay title in view")
	}
	// Closing restores the normal view.
	m = updateModel(m, tea.KeyPressMsg{Code: '/'})
	if m.filterOpen {
		t.Error("expected filter closed after pressing '/' again")
	}
}

func TestScrollWindow(t *testing.T) {
	tests := []struct {
		name     string
		cursor   int
		n        int
		maxItems int
		wantS    int
		wantE    int
	}{
		{"fits entirely", 2, 5, 10, 0, 5},
		{"cursor near top", 0, 20, 5, 0, 5},
		{"cursor centered", 10, 20, 5, 8, 13},
		{"cursor near bottom", 19, 20, 5, 15, 20},
		{"exact fit", 4, 5, 5, 0, 5},
		{"single item window", 3, 10, 1, 3, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, e := scrollWindow(tt.cursor, tt.n, tt.maxItems)
			if s != tt.wantS || e != tt.wantE {
				t.Errorf("scrollWindow(%d,%d,%d) = [%d,%d), want [%d,%d)",
					tt.cursor, tt.n, tt.maxItems, s, e, tt.wantS, tt.wantE)
			}
			// Cursor must always be within [start, end).
			if tt.cursor < s || tt.cursor >= e {
				t.Errorf("cursor %d outside window [%d,%d)", tt.cursor, s, e)
			}
			// Window must not exceed bounds.
			if s < 0 || e > tt.n {
				t.Errorf("window [%d,%d) out of bounds [0,%d)", s, e, tt.n)
			}
		})
	}
}

// ============================================
// Overlay tests
// ============================================

func TestOverlayPreservesBackground(t *testing.T) {
	// 5-line background, 1-line modal.
	bg := "aaaa\nbbbb\ncccc\ndddd\neeee"
	modal := "MOD"
	result := overlayText(bg, modal, 10, 5)

	lines := strings.Split(result, "\n")
	// Lines outside the modal row must be intact.
	if lines[0] != "aaaa" {
		t.Errorf("line 0 changed: %q", lines[0])
	}
	if lines[4] != "eeee" {
		t.Errorf("line 4 changed: %q", lines[4])
	}
	// The modal line must contain "MOD".
	merged := strings.Join(lines, "\n")
	if !strings.Contains(merged, "MOD") {
		t.Error("expected MOD in overlay result")
	}
	// Background content around the modal must still be visible.
	if !strings.Contains(merged, "bbb") {
		t.Error("expected background 'bbb' preserved around modal")
	}
}

func TestDisplayOffsetToByte(t *testing.T) {
	// Plain ASCII: byte offset == display offset.
	if got := displayOffsetToByte("abcdef", 3); got != 3 {
		t.Errorf("plain: got %d, want 3", got)
	}
	// With ANSI prefix: escape codes are zero-width.
	s := "\x1b[31mABC\x1b[0m"
	if got := displayOffsetToByte(s, 2); got != len("\x1b[31mAB") {
		t.Errorf("ansi: got %d, want %d", got, len("\x1b[31mAB"))
	}
	// Target beyond end: returns full length.
	if got := displayOffsetToByte("ab", 10); got != 2 {
		t.Errorf("overflow: got %d, want 2", got)
	}
	// Zero target: returns 0.
	if got := displayOffsetToByte("abc", 0); got != 0 {
		t.Errorf("zero: got %d, want 0", got)
	}
}

func TestUpdateKeyClear(t *testing.T) {
	m := readyModel()

	// Add an event first
	m = updateModel(m, BulkEventMsg{
		{Type: "info", Message: "test event", Timestamp: time.Now()},
	})

	// Press 'c' to clear
	m = updateModel(m, tea.KeyPressMsg{Code: 'c'})

	// View should not contain the event text after clear
	view := m.View().Content
	if strings.Contains(view, "test event") {
		t.Error("expected event log to be cleared after 'c'")
	}
}

// TestUpdateKeyReset verifies the session restarts from zero, stays there when
// the panel refreshes, counts new gains, and leaves the saved totals alone.
func TestUpdateKeyReset(t *testing.T) {
	h := handlers.NewAlbionHandler()
	m := modelWithHandler(h)
	gainFame(h, 3_000_000, 200) // not on screen yet when the key is pressed

	m = updateModel(m, tea.KeyPressMsg{Code: 'r'})
	m = updateModel(m, TickMsg(time.Now()))
	if got := statsSection(t, m, "This Session"); !strings.Contains(got, "Fame +0 ") {
		t.Errorf("session after reset = %q, want zero fame", got)
	}

	gainFame(h, 3_000_030, 30)
	m = updateModel(m, TickMsg(time.Now()))
	if got := statsSection(t, m, "This Session"); !strings.Contains(got, "Fame +30 ") {
		t.Errorf("session = %q, want only the fame gained after the reset", got)
	}
	if got := statsSection(t, m, "─ total ─"); !strings.Contains(got, "Fame +230 ") {
		t.Errorf("total = %q, want every gain", got)
	}
}

func TestUpdateKeyScroll(t *testing.T) {
	m := readyModel()

	// These should not panic
	updateModel(m, tea.KeyPressMsg{Code: tea.KeyUp})
	updateModel(m, tea.KeyPressMsg{Code: tea.KeyDown})
	updateModel(m, tea.KeyPressMsg{Code: 'k'})
	updateModel(m, tea.KeyPressMsg{Code: 'j'})
}

// ============================================
// Update: BulkEventMsg tests
// ============================================

// takeLoot takes everything from a bag, as the player being played.
func takeLoot(h *handlers.AlbionHandler, amount int32) {
	send := func(event events.EventCode, params photon.MapParams) {
		params[events.ParamEventCode] = int16(event)
		h.OnEvent(0, params)
	}
	bag := []byte("bag")
	send(events.EventNewLoot, photon.MapParams{0: int32(1), 3: "@MOB"})
	send(events.EventNewSimpleItem, photon.MapParams{0: int32(2), 1: int16(123), 2: amount})
	send(events.EventAttachItemContainer, photon.MapParams{0: int32(1), 1: bag, 3: []int32{2}})
	h.OnRequest(1, photon.MapParams{0: bag, 4: []int32{2}, 5: []int32{amount}, 253: int16(events.OperationInventoryMoveItems)})
	send(events.EventInventoryState, photon.MapParams{0: []int32{0}, 2: bag})
}

// TestUpdateBulkEventRefreshesStats verifies a batch of events is enough for the
// panel to show what the handler counted, without waiting for a tick.
func TestUpdateBulkEventRefreshesStats(t *testing.T) {
	grab := func(silver int64) photon.MapParams {
		return photon.MapParams{
			1: "Mob", 2: "Hero", 3: true, 5: silver,
			events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
		}
	}
	died := func(victim, killer string) photon.MapParams {
		return photon.MapParams{2: victim, 10: killer, events.ParamEventCode: int16(events.EventDied)}
	}
	for _, tt := range []struct {
		kind    string
		feed    func(h *handlers.AlbionHandler)
		session string
		today   string // empty when the section has no row for it
		total   string
	}{
		{"fame", func(h *handlers.AlbionHandler) { gainFame(h, 3_000_000, 105) }, "Fame +105 ", "Fame +125 ", "Fame +1105 "},
		{"silver", func(h *handlers.AlbionHandler) { h.OnEvent(0, grab(500*10_000)) }, "Silver +500 ", "Silver +530 ", "Silver +2500 "},
		{"kill", func(h *handlers.AlbionHandler) { h.OnEvent(0, died("Enemy", "Hero")) }, "Kills 1 ", "", "Kills 31 "},
		{"death", func(h *handlers.AlbionHandler) { h.OnEvent(0, died("Hero", "Enemy")) }, "Deaths 1 ", "", "Deaths 41 "},
		{"loot", func(h *handlers.AlbionHandler) { takeLoot(h, 1) }, "Loot 1 items", "", "Loot 51 items"},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			h := handlers.NewAlbionHandler()
			h.SetLocalPlayer("Hero")
			day := time.Now().Format("2006-01-02")
			loadStats(t, h, `{"version":2,"fame":1000,"silver":2000,"kills":30,"deaths":40,"loot":50,"daily":{"`+day+`":{"fame":20,"silver":30}}}`)
			m := modelWithHandler(h)
			tt.feed(h)

			m = updateModel(m, BulkEventMsg{{Type: tt.kind, Timestamp: time.Now()}})

			for heading, want := range map[string]string{
				"This Session": tt.session, "─ today ─": tt.today, "─ total ─": tt.total,
			} {
				if got := statsSection(t, m, heading); !strings.Contains(got, want) {
					t.Errorf("%s = %q, want %q in it", heading, got, want)
				}
			}
		})
	}
}

func TestUpdateBulkEventDungeonEnter(t *testing.T) {
	m := readyModel()

	bulkMsg := BulkEventMsg{
		{
			Type: "zone",
			Data: &handlers.ZoneEventData{
				MapType:  handlers.MapTypeRandomDungeon,
				Display:  "Random Dungeon",
				Previous: handlers.MapTypeUnknown,
			},
			Timestamp: time.Now(),
		},
	}

	m = updateModel(m, bulkMsg)

	// Zone events are passed to the zone panel; the transition should appear.
	zoneView := m.zonePanel.View()
	if !strings.Contains(zoneView, "Random Dungeon") {
		t.Error("expected 'Random Dungeon' in zone panel after zone event")
	}
}

// ============================================
// Update: StatsUpdateMsg tests
// ============================================

func TestUpdateStatsUpdate(t *testing.T) {
	m := New(nil, nil, nil)

	stats := photon.NewStats()
	stats.IncrPacketsReceived()
	stats.IncrEventsDecoded()

	m = updateModel(m, StatsUpdateMsg{Stats: stats})

	// StatsUpdateMsg should NOT change online status — that is owned by the
	// tick handler (polling svc.IsOnline()) and OnlineMsg.
	if m.statusBar.Online() {
		t.Error("expected online=false after stats update (online status is set by tick/OnlineMsg)")
	}
}

func TestUpdateOnlineMsg(t *testing.T) {
	m := New(nil, nil, nil)

	m = updateModel(m, OnlineMsg{Online: true})
	if !m.statusBar.Online() {
		t.Error("expected online=true after OnlineMsg")
	}

	m = updateModel(m, OnlineMsg{Online: false})
	if m.statusBar.Online() {
		t.Error("expected online=false after OnlineMsg{false}")
	}
}

func TestUpdateTickMsg(t *testing.T) {
	// TickMsg with a nil svc: must not panic, returns a TickCmd.
	m := readyModel()
	_, cmd := m.Update(TickMsg(time.Now()))
	if cmd == nil {
		t.Error("expected non-nil command from TickMsg (TickCmd)")
	}
}

func TestUpdateTickMsgWithService(t *testing.T) {
	// TickMsg with a non-nil svc exercises the zone-refresh path.
	// backend.New() has a nil handler, so CurrentZone() returns zero-value
	// ZoneInfo — but the code path must not panic.
	svc := backend.New()
	m := New(svc, nil, nil)
	m = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 24})

	_, cmd := m.Update(TickMsg(time.Now()))
	if cmd == nil {
		t.Error("expected non-nil command from TickMsg")
	}

	// Zone display should be empty (zero-value ZoneInfo.DisplayString() == ""),
	// so no zone indicator should appear in the status bar.
	view := m.View().Content
	if strings.Contains(view, "◎") {
		t.Error("expected no zone indicator with nil handler")
	}
}

// TestUpdateTickMsgWiresRegionToStatusBar is the integration test for the
// TickMsg → svc.CurrentServer() → StatusBar.SetRegion wiring. Without this
// test, removing the SetRegion line in the TickMsg handler would not fail any
// test (the existing TickMsg test uses backend.New() which has a nil detector
// and returns Unknown — identical to an empty region from the StatusBar guard).
func TestUpdateTickMsgWiresRegionToStatusBar(t *testing.T) {
	svc := backend.New()
	// Wire a detector with zero stability so two matching packets promote
	// instantly to a known region.
	d := serverdetect.NewDetector(serverdetect.WithStability(0))
	svc.SetDetectorForTest(d)

	americasIP := net.ParseIP("5.188.125.10")
	d.DetectFromIP(americasIP) // first packet: sets candidate
	d.DetectFromIP(americasIP) // second packet: confirms → promoted

	if got := svc.CurrentServer(); got != serverdetect.ServerLocationAmerica {
		t.Fatalf("precondition: CurrentServer = %v, want Americas", got)
	}

	m := New(svc, nil, nil)
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 24})

	// TickMsg refreshes region + online from the backend. svc.IsOnline()
	// returns false (no handler), so set online afterwards to exercise the
	// render guard.
	m = updateModel(m, TickMsg(time.Now()))
	m.statusBar = m.statusBar.SetOnline(true)

	view := m.View().Content
	if !strings.Contains(view, "Americas") {
		t.Errorf("expected region indicator 'Americas' in status bar view after TickMsg, got:\n%s", view)
	}
}

func TestUpdateWindowSizeMsg(t *testing.T) {
	m := New(nil, nil, nil)

	m = updateModel(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	if !m.ready {
		t.Error("expected ready=true after WindowSizeMsg")
	}
	if m.width != 100 {
		t.Errorf("expected width=100, got %d", m.width)
	}
	if m.height != 30 {
		t.Errorf("expected height=30, got %d", m.height)
	}
}

// ============================================
// View tests
// ============================================

func TestViewQuitting(t *testing.T) {
	m := New(nil, nil, nil)
	m.quitting = true

	view := m.View().Content
	if !strings.Contains(view, "Goodbye!") {
		t.Errorf("expected 'Goodbye!' in view, got %q", view)
	}
}

func TestViewNotReady(t *testing.T) {
	m := New(nil, nil, nil)

	view := m.View().Content
	if !strings.Contains(view, "Initializing") {
		t.Errorf("expected 'Initializing' in view, got %q", view)
	}
}

func TestViewReady(t *testing.T) {
	m := readyModel()

	view := m.View().Content
	if strings.Contains(view, "Initializing") {
		t.Error("expected view to be past 'Initializing' state")
	}
	if !strings.Contains(view, "Events") {
		t.Error("expected 'Events' section in ready view")
	}
	if !strings.Contains(view, "This Session") {
		t.Error("expected 'This Session' section in ready view")
	}
}

func TestViewZoneTab(t *testing.T) {
	m := readyModel()

	// Switch to Zone tab.
	m = updateModel(m, tea.KeyPressMsg{Code: '2'})

	view := m.View().Content
	if !strings.Contains(view, "Zone") {
		t.Error("expected 'Zone' panel in zone tab view")
	}
	if !strings.Contains(view, "Current:") {
		t.Error("expected 'Current:' label in zone tab view")
	}
	if !strings.Contains(view, "Time:") {
		t.Error("expected 'Time:' label in zone tab view")
	}
}

func TestViewHelpBarTabIndicator(t *testing.T) {
	m := readyModel()

	// Dashboard active.
	helpDash := m.renderHelpBar()
	if !strings.Contains(helpDash, "[DASH]") {
		t.Error("expected [DASH] indicator on dashboard tab")
	}

	// Switch to Zone.
	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab})
	helpZone := m.renderHelpBar()
	if !strings.Contains(helpZone, "[ZONE]") {
		t.Error("expected [ZONE] indicator on zone tab")
	}
}

// ============================================
// BulkEventMsg warning count tests
// ============================================

// TestBulkEventWarningCountIncrement verifies that warning events emitted by
// the backend (e.g. when a capture device fails to open) increment the model's
// warning counter, which is then forwarded to the status bar.
func TestBulkEventWarningCountIncrement(t *testing.T) {
	m := readyModel()

	if m.warningCount != 0 {
		t.Fatalf("expected initial warningCount=0, got %d", m.warningCount)
	}

	bulkMsg := BulkEventMsg{
		{Type: "warning", Message: "Could not capture on eth0", Timestamp: time.Now()},
		{Type: "warning", Message: "Could not capture on wlan0", Timestamp: time.Now()},
		{Type: "fame", Message: "ignored", Timestamp: time.Now()},
	}

	m = updateModel(m, bulkMsg)

	if m.warningCount != 2 {
		t.Errorf("expected warningCount=2 after batch with 2 warnings, got %d", m.warningCount)
	}

	// Forwarding to status bar is verified indirectly: setting the model
	// online and rendering the dashboard view must surface the warning badge.
	m = updateModel(m, OnlineMsg{Online: true})
	dashView := m.View().Content
	if !strings.Contains(dashView, "Warnings") {
		t.Error("expected 'Warnings' badge in dashboard view after forwarding count to status bar")
	}
}
