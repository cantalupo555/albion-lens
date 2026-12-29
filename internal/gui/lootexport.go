package gui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// lootLogColumns are those of the files of AO Loot Logger, which guilds already use
// and other programs read. StatisticsAnalysis begins its own with them.
var lootLogColumns = []string{
	"timestamp_utc",
	"looted_by__alliance", "looted_by__guild", "looted_by__name",
	"item_id", "item_name", "quantity",
	"looted_from__alliance", "looted_from__guild", "looted_from__name",
}

// ExportOthersLoot writes what the character name of server saw others take in period
// to a file that the user chooses. It returns the path, or nothing when they give up.
// The path does not come from the frontend, which must not reach the disk.
func (s *Service) ExportOthersLoot(name, server, period string) (string, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || s.pickNewFile == nil {
		return "", errors.New("gui: session not started")
	}
	characters, err := sess.Loot()
	i := slices.IndexFunc(characters, func(c session.CharacterLoot) bool {
		return c.Name == name && c.Server.String() == server
	})
	if i < 0 {
		return "", errors.Join(fmt.Errorf("no loot of %s on %s", name, server), err)
	}
	now := time.Now()
	started, played := sess.LastPlaySession()
	records := lootOfPeriod(sortedLoot(characters[i].Others), period, now, started, played)
	if len(records) == 0 {
		return "", errors.New("nothing to export in this period")
	}
	path, err := s.pickNewFile("loot-events-" + now.Format("2006-01-02-15-04-05") + ".txt")
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, []byte(lootLog(records, sess.ItemName)), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// lootLog has one line for each record, with the time it began. The format has no
// quotes, so nothing in it may look like a separator.
func lootLog(records []handlers.Loot, itemName func(string) string) string {
	var out strings.Builder
	clean := strings.NewReplacer(";", " ", "\n", " ", "\r", " ")
	line := func(fields ...string) {
		for i, field := range fields {
			if i > 0 {
				out.WriteByte(';')
			}
			_, _ = clean.WriteString(&out, field)
		}
		out.WriteByte('\n')
	}
	line(lootLogColumns...)
	for _, l := range records {
		line(l.First.UTC().Format("2006-01-02T15:04:05.000Z"),
			l.ByAlliance, l.ByGuild, l.By,
			l.Item, itemName(l.Item), strconv.FormatInt(l.Amount, 10),
			l.FromAlliance, l.FromGuild, l.From)
	}
	return out.String()
}
