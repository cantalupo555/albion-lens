package components

import (
	"fmt"
	"math"
	"slices"

	"charm.land/lipgloss/v2"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// StatsPanel displays what was gained this session, with today's gains and the
// totals saved across launches below it.
type StatsPanel struct {
	stats handlers.CurrentStats
	// resetAt is the session at the last Reset; the panel shows gains after it.
	resetAt     handlers.StatValues
	width       int
	height      int
	fullNumbers bool
}

// NewStatsPanel creates a new StatsPanel component
func NewStatsPanel() StatsPanel {
	return StatsPanel{
		fullNumbers: true, // Default: show full numbers
	}
}

// SetFullNumbers sets whether to display full or abbreviated numbers
func (s StatsPanel) SetFullNumbers(full bool) StatsPanel {
	s.fullNumbers = full
	return s
}

// SetSize updates the dimensions of the stats panel
func (s StatsPanel) SetSize(width, height int) StatsPanel {
	s.width = width
	s.height = height
	return s
}

// SetStats replaces every value the panel shows.
func (s StatsPanel) SetStats(stats handlers.CurrentStats) StatsPanel {
	s.stats = stats
	return s
}

// Reset restarts the session values from zero. Today and the saved totals
// describe more than this session, so they stay.
func (s StatsPanel) Reset() StatsPanel {
	s.resetAt = s.stats.Session
	return s
}

// sinceReset returns the session gains after the last Reset.
func (s StatsPanel) sinceReset() handlers.StatValues {
	return handlers.StatValues{
		Fame:         s.stats.Session.Fame - s.resetAt.Fame,
		Silver:       s.stats.Session.Silver - s.resetAt.Silver,
		Respec:       s.stats.Session.Respec - s.resetAt.Respec,
		RespecSilver: s.stats.Session.RespecSilver - s.resetAt.RespecSilver,
		Kills:        s.stats.Session.Kills - s.resetAt.Kills,
		Deaths:       s.stats.Session.Deaths - s.resetAt.Deaths,
		Loot:         s.stats.Session.Loot - s.resetAt.Loot,
	}
}

// View renders the stats panel
func (s StatsPanel) View() string {
	labelStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("255")).
		Width(8)

	fameValueStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("42")).
		Bold(true)

	silverValueStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("214")).
		Bold(true)

	respecValueStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("220")).
		Bold(true)

	respecSilverStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("214"))

	killsValueStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("196")).
		Bold(true)

	deathsValueStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("241")).
		Bold(true)

	lootValueStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("205")).
		Bold(true)

	// Format numbers with + sign for positive values
	formatNum := func(n int64) string {
		if s.fullNumbers {
			if n >= 0 {
				return fmt.Sprintf("+%d", n)
			}
			return fmt.Sprintf("%d", n)
		}
		// Abbreviated format with truncation
		sign := "+"
		if n < 0 {
			sign = "-"
		}
		return sign + formatAbbreviated(n)
	}

	row := func(label lipgloss.Style, name string, value lipgloss.Style, text string) string {
		return fmt.Sprintf("%s %s", label.Render(name), value.Render(text))
	}

	session := s.sinceReset()
	respecRow := row(labelStyle, "Respec", respecValueStyle, formatNum(session.Respec))
	if session.RespecSilver > 0 {
		respecRow += " " + respecSilverStyle.Render(fmt.Sprintf("(%s silver)", formatNum(-session.RespecSilver)))
	}
	sessionRows := []string{
		row(labelStyle, "Fame", fameValueStyle, formatNum(session.Fame)),
		respecRow,
		row(labelStyle, "Silver", silverValueStyle, formatNum(session.Silver)),
		row(labelStyle, "Kills", killsValueStyle, fmt.Sprintf("%d", session.Kills)),
		row(labelStyle, "Deaths", deathsValueStyle, fmt.Sprintf("%d", session.Deaths)),
		row(labelStyle, "Loot", lootValueStyle, fmt.Sprintf("%d items", session.Loot)),
	}

	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("62")).
		MarginBottom(1)
	title := titleStyle.Render("This Session")
	if !s.fits(title, sessionRows[:1]) {
		// Too short for the blank line: a value is worth more.
		title = titleStyle.UnsetMarginBottom().Render("This Session")
	}

	// Rows go in from most to least useful until one would push the panel past
	// its height on a small terminal.
	var rows []string
	full := false
	add := func(pending ...string) {
		if next := append(slices.Clone(rows), pending...); !full && s.fits(title, next) {
			rows = next
		} else {
			full = true
		}
	}
	for _, r := range sessionRows {
		add(r)
	}

	// Today and the saved totals follow. An empty section is left out.
	mutedLabelStyle := labelStyle.Foreground(lipgloss.Color("241"))
	dividerStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	addSection := func(name string, values ...string) {
		// The divider is not a data label: render it plain so it is not
		// squeezed into the label width. It needs a value under it.
		add(dividerStyle.Render("─ "+name+" ─"), values[0])
		for _, r := range values[1:] {
			add(r)
		}
	}
	headline := func(v handlers.StatValues) []string {
		return []string{
			row(mutedLabelStyle, "Fame", fameValueStyle, formatNum(v.Fame)),
			row(mutedLabelStyle, "Silver", silverValueStyle, formatNum(v.Silver)),
			row(mutedLabelStyle, "Respec", respecValueStyle, formatNum(v.Respec)),
		}
	}
	if t := s.stats.Today; t.Fame != 0 || t.Silver != 0 || t.Respec != 0 {
		addSection("today", headline(t)...)
	}
	t := s.stats.Total
	t.RespecSilver = 0 // has no row in this section
	if t != (handlers.StatValues{}) {
		addSection("total", append(headline(t),
			row(mutedLabelStyle, "Kills", killsValueStyle, fmt.Sprintf("%d", t.Kills)),
			row(mutedLabelStyle, "Deaths", deathsValueStyle, fmt.Sprintf("%d", t.Deaths)),
			row(mutedLabelStyle, "Loot", lootValueStyle, fmt.Sprintf("%d items", t.Loot)),
		)...)
	}

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("62")).
		Width(s.width).
		Height(s.height).
		Padding(0, 1)

	return boxStyle.Render(
		lipgloss.JoinVertical(lipgloss.Left, append([]string{title}, rows...)...),
	)
}

// fits reports whether title and rows fit the panel once long rows wrap.
// Before the first SetSize there is no limit.
func (s StatsPanel) fits(title string, rows []string) bool {
	if s.width == 0 || s.height == 0 {
		return true
	}
	// Outside the text: two cells of border on each axis, plus two of
	// horizontal padding.
	text := lipgloss.NewStyle().Width(max(s.width-4, 1)).
		Render(lipgloss.JoinVertical(lipgloss.Left, append([]string{title}, rows...)...))
	return lipgloss.Height(text) <= s.height-2
}

// formatAbbreviated formats a number in abbreviated form (e.g., 4.9k, 1.3M)
func formatAbbreviated(amount int64) string {
	absAmount := amount
	if absAmount < 0 {
		absAmount = -absAmount
	}
	if absAmount >= 1000000 {
		val := math.Floor(float64(absAmount)/100000.0) / 10.0
		return fmt.Sprintf("%.1fM", val)
	} else if absAmount >= 1000 {
		val := math.Floor(float64(absAmount)/100.0) / 10.0
		return fmt.Sprintf("%.1fk", val)
	}
	return fmt.Sprintf("%d", absAmount)
}
