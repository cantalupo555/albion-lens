package session

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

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

func (p *persistPaths) characters(h *handlers.AlbionHandler) ([]Character, error) {
	found, err := readServers(p, h, fameHistoryFile, h.FameHistory, handlers.ReadFameHistory)
	all := make([]Character, 0, len(found))
	for _, c := range found {
		all = append(all, Character{Name: c.name, Server: c.server, Current: c.current, CharacterFame: c.data})
	}
	slices.SortFunc(all, func(a, b Character) int {
		return cmp.Or(currentFirst(a.Current, b.Current), b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.Name, b.Name))
	})
	return all, err
}

// CharacterGathering is what one character gathered, as frontends show it.
type CharacterGathering struct {
	Name   string
	Server serverdetect.ServerLocation
	// Current marks the character being played.
	Current bool
	Records []handlers.Gathering // in the order they began
}

// Gathering returns what every character of all servers gathered: the current
// one first, then the last that gathered. Errors are as in Characters.
func (m *Manager) Gathering() ([]CharacterGathering, error) {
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
	return paths.gathering(h)
}

func (p *persistPaths) gathering(h *handlers.AlbionHandler) ([]CharacterGathering, error) {
	found, err := readServers(p, h, gatheringFile, h.GatheringHistory, handlers.ReadGathering)
	all := make([]CharacterGathering, 0, len(found))
	for _, c := range found {
		if len(c.data) > 0 {
			all = append(all, CharacterGathering{Name: c.name, Server: c.server, Current: c.current, Records: c.data})
		}
	}
	last := func(c CharacterGathering) time.Time { return c.Records[len(c.Records)-1].Last }
	slices.SortFunc(all, func(a, b CharacterGathering) int {
		return cmp.Or(currentFirst(a.Current, b.Current), last(b).Compare(last(a)), cmp.Compare(a.Name, b.Name))
	})
	return all, err
}

// CharacterLoot is what one character took, as frontends show it.
type CharacterLoot struct {
	Name   string
	Server serverdetect.ServerLocation
	// Current marks the character being played.
	Current bool
	Records []handlers.Loot // in the order they began
	Others  []handlers.Loot // what the character saw others take, in the same order
}

// Loot returns what every character of all servers took from bags and chests, and saw
// others take: the current one first, then the last with something new. Errors are as
// in Characters.
func (m *Manager) Loot() ([]CharacterLoot, error) {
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
	return paths.lootOf(h)
}

func (p *persistPaths) lootOf(h *handlers.AlbionHandler) ([]CharacterLoot, error) {
	live := func() map[string]CharacterLoot { return joinLoot(h.LootHistory(), h.OthersLootHistory()) }
	read := func(path string) (map[string]CharacterLoot, error) {
		own, others, err := handlers.ReadLoot(path)
		return joinLoot(own, others), err
	}
	found, err := readServers(p, h, lootFile, live, read)
	all := make([]CharacterLoot, 0, len(found))
	for _, c := range found {
		if len(c.data.Records)+len(c.data.Others) > 0 {
			c.data.Name, c.data.Server, c.data.Current = c.name, c.server, c.current
			all = append(all, c.data)
		}
	}
	// The record that began last is not always the one with the last item.
	last := func(c CharacterLoot) (t time.Time) {
		for _, records := range [][]handlers.Loot{c.Records, c.Others} {
			for _, l := range records {
				if l.Last.After(t) {
					t = l.Last
				}
			}
		}
		return t
	}
	slices.SortFunc(all, func(a, b CharacterLoot) int {
		return cmp.Or(currentFirst(a.Current, b.Current), last(b).Compare(last(a)), cmp.Compare(a.Name, b.Name))
	})
	return all, err
}

// joinLoot puts both kinds of loot of each character of one server together, and changes
// the values that own and others do not have. A character may have only one of them.
func joinLoot(own, others map[string][]handlers.Loot) map[string]CharacterLoot {
	all := make(map[string]CharacterLoot, len(own))
	for name, records := range own {
		all[name] = CharacterLoot{Records: records}
	}
	for name, records := range others {
		all[name] = CharacterLoot{Records: all[name].Records, Others: records}
	}
	estimateLoot(all)
	return all
}

// estimateLoot gives the loot without a value the one that the same item had closest in
// time, for any character. The game does not tell the value of what others take, and the
// last one seen is forgotten when the app closes. The files keep only what was known then.
// Items with a quality are left out: it changes the value, and is not known for others.
func estimateLoot(all map[string]CharacterLoot) {
	type price struct {
		at   time.Time
		each int64
	}
	known := make(map[string][]price)
	var missing []*handlers.Loot
	for _, c := range all {
		for _, records := range [][]handlers.Loot{c.Records, c.Others} {
			for i := range records {
				l := &records[i]
				// The number of an item without a name changes with the game's updates.
				if l.Quality != 0 || l.Amount <= 0 || strings.HasPrefix(l.Item, "#") {
					continue
				}
				if l.Value > 0 {
					known[l.Item] = append(known[l.Item], price{l.First, l.Value / l.Amount})
				} else {
					missing = append(missing, l)
				}
			}
		}
	}
	for _, prices := range known {
		// By value too, since the order of characters is random.
		slices.SortFunc(prices, func(a, b price) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.each, b.each)) })
	}
	for _, l := range missing {
		prices := known[l.Item]
		if len(prices) == 0 {
			continue
		}
		i, _ := slices.BinarySearchFunc(prices, l.First, func(p price, at time.Time) int { return p.at.Compare(at) })
		closest := prices[min(i, len(prices)-1)]
		if i > 0 {
			before := prices[i-1]
			if cmp.Or(cmp.Compare(l.First.Sub(before.at), closest.at.Sub(l.First)), cmp.Compare(before.each, closest.each)) < 0 {
				closest = before
			}
		}
		l.Value = l.Amount * closest.each
	}
}

func currentFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// stored is the history of one character, of any kind.
type stored[T any] struct {
	name    string
	server  serverdetect.ServerLocation
	current bool
	data    T
}

// readServers takes the active region from live and reads the file of the others
// from disk. The lock keeps a region switch from moving one between the two.
func readServers[T any](p *persistPaths, h *handlers.AlbionHandler, file string,
	live func() map[string]T, read func(path string) (map[string]T, error),
) ([]stored[T], error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var all []stored[T]
	var errs []error
	player := h.GetLocalPlayer()
	for _, server := range playSessionServers {
		region := server.DirName()
		active := region == p.region
		var histories map[string]T
		switch {
		case active:
			histories = live()
		case p.enabled:
			root, err := storage.DataDir()
			if err == nil {
				// The region directory is not created: see playHistory.path.
				histories, err = read(filepath.Join(root, region, file))
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", server, err))
				continue
			}
		}
		for name, data := range histories {
			all = append(all, stored[T]{name: name, server: server, current: active && name == player, data: data})
		}
	}
	// The first confirmed server got a copy of what was stored before it was
	// known, so the same character may be there twice.
	all = slices.DeleteFunc(all, func(c stored[T]) bool {
		return !c.server.IsKnown() && !c.current && slices.ContainsFunc(all, func(o stored[T]) bool {
			return o.server.IsKnown() && o.name == c.name
		})
	})
	return all, errors.Join(errs...)
}
