package components

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/charmbracelet/x/ansi"
)

type (
	stats   = handlers.StatValues
	current = handlers.CurrentStats
)

// requireInOrder fails unless every text is in the panel, in this order.
func requireInOrder(t *testing.T, s StatsPanel, texts ...string) {
	t.Helper()
	rest := strings.Join(panelRows(s), " ")
	for _, text := range texts {
		_, after, found := strings.Cut(rest, text)
		if !found {
			t.Fatalf("%q is missing or out of order:\n%s", text, s.View())
		}
		rest = after
	}
}

// panelRows returns the text lines inside the border, without the blank ones
// that fill the panel.
func panelRows(s StatsPanel) []string {
	var rows []string
	lines := strings.Split(ansi.Strip(s.View()), "\n")
	for _, line := range lines[1 : len(lines)-1] {
		if text := strings.Join(strings.Fields(strings.Trim(line, "│")), " "); text != "" {
			rows = append(rows, text)
		}
	}
	return rows
}

// panelText returns the panel without colors or repeated spaces.
func panelText(s StatsPanel) string {
	return strings.Join(strings.Fields(ansi.Strip(s.View())), " ")
}

func TestStatsPanelShowsEverySessionStat(t *testing.T) {
	s := NewStatsPanel().SetSize(40, 40).SetStats(current{
		Session: stats{Fame: 11, Silver: 22, Respec: 33, RespecSilver: 44, Kills: 55, Deaths: 66, Loot: 77},
	})
	requireInOrder(t, s, "This Session", "Fame +11", "Respec +33 (-44 silver)", "Silver +22", "Kills 55", "Deaths 66", "Loot 77 items")
	got := panelText(s)
	for _, absent := range []string{"today", "total"} {
		if strings.Contains(got, absent) {
			t.Errorf("panel shows an empty %q section:\n%s", absent, s.View())
		}
	}
}

func TestStatsPanelHidesRespecSilverWhenNoneWasSpent(t *testing.T) {
	s := NewStatsPanel().SetSize(40, 40).SetStats(current{Session: stats{Respec: 7500}})
	if got := panelText(s); !strings.Contains(got, "Respec +7500") || strings.Contains(got, "silver)") {
		t.Errorf("want respec without a silver cost:\n%s", s.View())
	}
}

// TestStatsPanelShowsRespecSilverWithoutFame verifies the cost depends only on
// the silver spent.
func TestStatsPanelShowsRespecSilverWithoutFame(t *testing.T) {
	s := NewStatsPanel().SetSize(40, 40).SetStats(current{Session: stats{RespecSilver: 44}})
	requireInOrder(t, s, "Fame +0", "Respec +0 (-44 silver)")
}

// TestStatsPanelShowsTodayAndTotal also covers a panel without a size yet,
// which has no height to run out of.
func TestStatsPanelShowsTodayAndTotal(t *testing.T) {
	values := current{
		Today: stats{Fame: 1, Silver: 2, Respec: 3},
		Total: stats{Fame: 4, Silver: 5, Respec: 6, Kills: 7, Deaths: 8, Loot: 9},
	}
	sized := NewStatsPanel().SetSize(40, 40).SetStats(values)
	requireInOrder(t, sized,
		"─ today ─", "Fame +1", "Silver +2", "Respec +3",
		"─ total ─", "Fame +4", "Silver +5", "Respec +6", "Kills 7", "Deaths 8", "Loot 9 items")
	if !NewStatsPanel().SetStats(values).fits("title", make([]string, 100)) {
		t.Error("a panel without a size limits its rows")
	}
}

// TestStatsPanelShowsSectionForAnyValue verifies one value is enough for its
// section to appear.
func TestStatsPanelShowsSectionForAnyValue(t *testing.T) {
	for _, tt := range []struct {
		values current
		want   string
	}{
		{current{Today: stats{Fame: 5}}, "─ today ─ Fame +5"},
		{current{Today: stats{Silver: 5}}, "─ today ─ Fame +0 Silver +5"},
		{current{Today: stats{Respec: 5}}, "─ today ─ Fame +0 Silver +0 Respec +5"},
		{current{Total: stats{Fame: 5}}, "─ total ─ Fame +5"},
		{current{Total: stats{Silver: 5}}, "─ total ─ Fame +0 Silver +5"},
		{current{Total: stats{Respec: 5}}, "─ total ─ Fame +0 Silver +0 Respec +5"},
		{current{Total: stats{Kills: 5}}, "Respec +0 Kills 5"},
		{current{Total: stats{Deaths: 5}}, "Kills 0 Deaths 5"},
		{current{Total: stats{Loot: 5}}, "Deaths 0 Loot 5 items"},
	} {
		s := NewStatsPanel().SetSize(40, 40).SetStats(tt.values)
		if got := strings.Join(panelRows(s), " "); !strings.Contains(got, tt.want) {
			t.Errorf("%+v: panel is missing %q:\n%s", tt.values, tt.want, s.View())
		}
	}
}

// TestStatsPanelHidesSectionWithoutItsRows verifies values a section does not
// list never leave it showing only zeros.
func TestStatsPanelHidesSectionWithoutItsRows(t *testing.T) {
	for _, today := range []stats{{Kills: 5}, {Deaths: 5}, {Loot: 5}, {RespecSilver: 5}} {
		s := NewStatsPanel().SetSize(40, 40).SetStats(current{Today: today})
		if strings.Contains(panelText(s), "today") {
			t.Errorf("%+v: panel shows an empty today section:\n%s", today, s.View())
		}
	}
	s := NewStatsPanel().SetSize(40, 40).SetStats(current{Total: stats{RespecSilver: 5}})
	if strings.Contains(panelText(s), "total") {
		t.Errorf("panel shows an empty total section:\n%s", s.View())
	}
}

func TestStatsPanelAbbreviatesNumbers(t *testing.T) {
	s := NewStatsPanel().SetFullNumbers(false).SetSize(40, 40).SetStats(current{
		Session: stats{Fame: 1500000, Respec: 7500, RespecSilver: 2500},
		Today:   stats{Fame: 6764, Silver: 1200, Respec: 3400},
		Total:   stats{Fame: 2600000, Silver: 5600, Respec: 7800},
	})
	requireInOrder(t, s, "Fame +1.5M", "Respec +7.5k (-2.5k silver)", "Silver +0",
		"─ today ─ Fame +6.7k Silver +1.2k Respec +3.4k",
		"─ total ─ Fame +2.6M Silver +5.6k Respec +7.8k")
}

// TestStatsPanelResetRestartsOnlyTheSession verifies the session counts only
// what came after the reset, while today and the total keep everything.
func TestStatsPanelResetRestartsOnlyTheSession(t *testing.T) {
	s := NewStatsPanel().SetSize(40, 40).SetStats(current{
		Session: stats{Fame: 100, Silver: 200, Respec: 300, RespecSilver: 400, Kills: 500, Deaths: 600, Loot: 700},
		Today:   stats{Fame: 1000, Silver: 2000, Respec: 3000},
		Total:   stats{Fame: 10000, Silver: 20000, Respec: 30000, Kills: 50000, Deaths: 60000, Loot: 70000},
	}).Reset()
	requireInOrder(t, s, "Fame +0 Respec +0 Silver +0 Kills 0 Deaths 0 Loot 0 items",
		"─ today ─", "Fame +1000", "─ total ─", "Fame +10000")

	s = s.SetStats(current{
		Session: stats{Fame: 101, Silver: 202, Respec: 303, RespecSilver: 404, Kills: 505, Deaths: 606, Loot: 707},
		Today:   stats{Fame: 1001, Silver: 2002, Respec: 3003},
		Total:   stats{Fame: 10001, Silver: 20002, Respec: 30003, Kills: 50005, Deaths: 60006, Loot: 70007},
	})
	requireInOrder(t, s, "Fame +1 Respec +3 (-4 silver) Silver +2 Kills 5 Deaths 6 Loot 7 items",
		"─ today ─", "Fame +1001", "Silver +2002", "Respec +3003",
		"─ total ─", "Fame +10001", "Silver +20002", "Respec +30003", "Kills 50005", "Deaths 60006", "Loot 70007 items")
}

// TestStatsPanelFitsItsSize verifies the panel has the requested width, that
// rows give way on small terminals instead of pushing the rest of the screen
// out, that every row with room is shown and none after the first without it,
// and that no section is left as a bare divider.
func TestStatsPanelFitsItsSize(t *testing.T) {
	big := stats{Fame: 1234567, Silver: 1234567, Respec: 1234567, Kills: 12, Deaths: 12, Loot: 1234}
	all := current{Session: big, Today: big, Total: big}
	all.Session.RespecSilver = 1234567 // the only row that wraps at 23 and 30
	for _, width := range []int{20, 21, 22, 23, 30, 40} {
		full := panelRows(NewStatsPanel().SetSize(width, 60).SetStats(all))
		for height := 5; height < 45; height++ { // 5 is the least the layout gives
			s := NewStatsPanel().SetSize(width, height).SetStats(all)
			if got := lipgloss.Height(s.View()); got != height {
				t.Errorf("%dx%d panel is %d rows tall:\n%s", width, height, got, s.View())
			}
			if got := lipgloss.Width(s.View()); got != width {
				t.Errorf("%dx%d panel is %d columns wide:\n%s", width, height, got, s.View())
			}
			if got, want := panelRows(s), rowsThatFit(full, height); !slices.Equal(got, want) {
				t.Errorf("%dx%d panel rows = %q, want %q", width, height, got, want)
			}
		}
	}
}

// rowsThatFit returns the first lines of full that a panel of this height has
// room for. A wrapped row stays whole, and a divider goes with the row under it.
func rowsThatFit(full []string, height int) []string {
	room := height - 2 // the border
	// A row starts with its name, and what wraps from it never does.
	startsRow := func(line string) bool {
		return strings.HasPrefix(line, "─") || line[0] >= 'A' && line[0] <= 'Z'
	}
	kept := 1 // the title
	for end := 2; end <= len(full); end++ {
		if end < len(full) && !startsRow(full[end]) || strings.HasPrefix(full[end-1], "─") {
			continue
		}
		lines := end + 1 // with the blank line under the title
		if kept == 1 && lines > room {
			lines = end // which gives way to the first row
		}
		if lines > room {
			break
		}
		kept = end
	}
	return full[:kept]
}

func TestFormatAbbreviatedPreservesSign(t *testing.T) {
	cases := []struct {
		input int64
		want  string
	}{
		{2500, "2.5k"},
		{-2500, "2.5k"},
		{2500000, "2.5M"},
		{-2500000, "2.5M"},
		{500, "500"},
		{-500, "500"},
	}
	for _, c := range cases {
		got := formatAbbreviated(c.input)
		if got != c.want {
			t.Errorf("formatAbbreviated(%d) = %q, want %q", c.input, got, c.want)
		}
	}
}
