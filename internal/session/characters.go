package session

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// Character is the fame history of one character, as frontends show it.
type Character struct {
	Name   string
	Server serverdetect.ServerLocation
	// Current marks the character being played.
	Current bool
	handlers.CharacterFame
}

// Characters returns the fame history of every character of all servers: the
// current one first, then the last updated. A file that cannot be read leaves
// its server out and is reported, with the others still returned.
func (m *Manager) Characters() ([]Character, error) {
	m.mu.RLock()
	svc, paths := m.svc, m.paths
	m.mu.RUnlock()
	if svc == nil || paths == nil {
		return nil, nil
	}
	h := svc.Handler()
	if h == nil {
		return nil, nil
	}
	return paths.characters(h)
}

// characters reads the active region from h and the others from disk. The
// lock keeps a region switch from moving one between the two.
func (p *persistPaths) characters(h *handlers.AlbionHandler) ([]Character, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var all []Character
	var errs []error
	player := h.GetLocalPlayer()
	for _, server := range playSessionServers {
		region := server.DirName()
		active := region == p.region
		var histories map[string]handlers.CharacterFame
		switch {
		case active:
			histories = h.FameHistory()
		case p.enabled:
			root, err := storage.DataDir()
			if err == nil {
				// The region directory is not created: see playHistory.path.
				histories, err = handlers.ReadFameHistory(filepath.Join(root, region, fameHistoryFile))
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", server, err))
				continue
			}
		}
		for name, fame := range histories {
			all = append(all, Character{
				Name:          name,
				Server:        server,
				Current:       active && name == player,
				CharacterFame: fame,
			})
		}
	}
	// The first confirmed server got a copy of what was stored before it was
	// known, so the same character may be there twice.
	all = slices.DeleteFunc(all, func(c Character) bool {
		return !c.Server.IsKnown() && !c.Current && slices.ContainsFunc(all, func(o Character) bool {
			return o.Server.IsKnown() && o.Name == c.Name
		})
	})
	slices.SortFunc(all, func(a, b Character) int {
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.Name, b.Name))
	})
	return all, errors.Join(errs...)
}
