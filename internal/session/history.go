package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/storage"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

const (
	// playSessionGap is how long the game may send no traffic before the
	// play session is over.
	playSessionGap = 15 * time.Minute
	// maxPlaySessions caps the stored history of each server region, like the
	// dungeon run cap.
	maxPlaySessions = 500
	// playSessionPollInterval is how often the running session is updated.
	playSessionPollInterval = time.Second
	// briefSession bounds what counts as a session that only exists because
	// the server detector had not confirmed the new region yet.
	briefSession = time.Minute
)

// playSessionServers lists every server a history file can belong to. Unknown
// is the shared root, used until a region is confirmed.
var playSessionServers = []serverdetect.ServerLocation{
	serverdetect.ServerLocationUnknown,
	serverdetect.ServerLocationAmerica,
	serverdetect.ServerLocationAsia,
	serverdetect.ServerLocationEurope,
}

// PlaySession is one period of play on one server. The JSON tags pin the
// on-disk format, which is additive-only.
type PlaySession struct {
	StartedAt time.Time `json:"started_at"`
	// EndedAt is the last game traffic seen, so idle time after the player
	// leaves does not count.
	EndedAt time.Time `json:"ended_at"`
	handlers.StatValues
}

// PlaySessionInfo is a PlaySession as frontends show it.
type PlaySessionInfo struct {
	PlaySession
	Server serverdetect.ServerLocation
	// Active marks the session still being recorded.
	Active bool
}

// playSample is what the history reads from the running capture. gains must
// be read before traffic: then a gain is never newer than the traffic time
// that came with it.
type playSample struct {
	region  string // storage directory name, "" while unknown
	gains   handlers.StatValues
	traffic time.Time // last game packet, zero when none
}

// playHistory splits play time into sessions and stores them per region. A
// session ends after playSessionGap without traffic, when the server region
// changes, when the user starts another one, or when the app closes.
type playHistory struct {
	sample func() playSample
	now    func() time.Time

	// saveMu serializes saves, so an older copy never overwrites a newer one.
	// It is taken before mu.
	saveMu sync.Mutex

	mu    sync.Mutex
	root  string // "" keeps the history in memory only
	ended map[string][]PlaySession
	dirty map[string]bool
	// moved holds, per region, the regions its sessions went to and the start
	// of the first one that did, until both files are saved.
	moved   map[string]map[string]time.Time
	region  string
	active  *PlaySession
	base    handlers.StatValues // gains when the active session started
	gains   handlers.StatValues // gains at the last update
	traffic time.Time           // newest traffic already counted
}

func newPlayHistory(sample func() playSample) *playHistory {
	return &playHistory{
		sample: sample,
		now:    time.Now,
		ended:  make(map[string][]PlaySession),
		dirty:  make(map[string]bool),
		moved:  make(map[string]map[string]time.Time),
	}
}

// Load reads the stored history of every region and enables saving. A file
// that cannot be read leaves that region empty; the others still load.
func (p *playHistory) Load() error {
	root, err := storage.DataDir()
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.root = root
	var errs []error
	for _, server := range playSessionServers {
		region := server.DirName()
		sessions, err := storage.Load[[]PlaySession](p.path(region))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", server, err))
			continue
		}
		p.ended[region] = capSessions(sessions)
	}
	return errors.Join(errs...)
}

// path does not create the region directory: its existence would claim a
// server the player never visited.
func (p *playHistory) path(region string) string {
	return filepath.Join(p.root, region, storage.PlaySessionsFile)
}

// Update brings the running session up to date with the capture.
func (p *playHistory) Update() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.updateLocked()
}

func (p *playHistory) updateLocked() {
	s := p.sample()
	// Drop the monotonic reading: it stops while the computer sleeps, which
	// would hide the gap.
	traffic := s.traffic.Round(0)
	now := p.now().Round(0)

	if traffic.After(p.traffic) {
		if p.active != nil && traffic.Sub(p.active.EndedAt) >= playSessionGap {
			p.endLocked()
		}
		if p.active == nil {
			// The old server has no part in a session that starts now.
			p.region = s.region
			p.startLocked(traffic)
		}
		if traffic.After(p.active.EndedAt) {
			p.active.EndedAt = traffic
		}
		p.traffic = traffic
		p.dirty[p.region] = true
	}
	p.gains = s.gains
	if p.active != nil {
		if gained := subStats(p.gains, p.base); gained != p.active.StatValues {
			p.active.StatValues = gained
			p.dirty[p.region] = true
		}
		if now.Sub(p.active.EndedAt) >= playSessionGap {
			p.endLocked()
		}
	}
	if s.region != p.region {
		p.changeRegionLocked(s.region)
	}
}

// changeRegionLocked splits the active session at a server change. A session
// that began before the server was known, or that is brief and has no gains,
// moves to the new region instead: the detector needs a few seconds to
// confirm a region, so its first moments are filed under the previous one.
func (p *playHistory) changeRegionLocked(region string) {
	old := p.region
	if p.active == nil {
		p.region = region
		return
	}
	brief := p.active.EndedAt.Sub(p.active.StartedAt) < briefSession &&
		p.active.StatValues == (handlers.StatValues{})
	if old != "" && !brief {
		at := p.active.EndedAt
		p.endLocked()
		p.region = region
		p.startLocked(at)
		return
	}
	p.region = region
	p.dirty[old] = true
	p.dirty[region] = true
	// A session that moves back leaves nothing to wait for. Another session
	// may still wait for the same file.
	if at, ok := p.moved[region][old]; ok && at.Equal(p.active.StartedAt) {
		delete(p.moved[region], old)
	}
	p.addMoveLocked(old, region, p.active.StartedAt)
}

func (p *playHistory) addMoveLocked(from, to string, startedAt time.Time) {
	if p.moved[from] == nil {
		p.moved[from] = make(map[string]time.Time)
	}
	if _, ok := p.moved[from][to]; !ok {
		p.moved[from][to] = startedAt
	}
}

// StartNew ends the active session and starts another one now. When no
// traffic follows, the new session is dropped instead of being recorded.
func (p *playHistory) StartNew() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.updateLocked()
	p.endLocked()
	p.startLocked(p.now().Round(0))
}

func (p *playHistory) startLocked(at time.Time) {
	p.active = &PlaySession{StartedAt: at, EndedAt: at}
	p.base = p.gains
	p.dirty[p.region] = true
}

func (p *playHistory) endLocked() {
	if p.active == nil {
		return
	}
	if !p.activeEmptyLocked() {
		p.ended[p.region] = capSessions(append(p.ended[p.region], *p.active))
	}
	p.active = nil
	p.dirty[p.region] = true
}

// activeEmptyLocked reports an active session in which nothing was seen. A
// gain without traffic since the start came from a packet before it.
func (p *playHistory) activeEmptyLocked() bool {
	return !p.active.EndedAt.After(p.active.StartedAt) &&
		(p.active.StatValues == (handlers.StatValues{}) || p.traffic.Before(p.active.StartedAt))
}

// Save updates the running session and writes the regions that changed. The
// running session is stored like a finished one, so a crash loses at most the
// time since the last save.
func (p *playHistory) Save() error {
	p.saveMu.Lock()
	defer p.saveMu.Unlock()

	p.mu.Lock()
	p.updateLocked()
	if p.root == "" {
		p.mu.Unlock()
		return nil
	}
	pending := make(map[string][]PlaySession, len(p.dirty))
	for region := range p.dirty {
		sessions := slices.Clone(p.ended[region])
		if p.active != nil && region == p.region && !p.activeEmptyLocked() {
			sessions = append(sessions, *p.active)
		}
		pending[region] = capSessions(sessions)
	}
	// This save now owns the moves, so it can read them without the lock.
	moved := p.moved
	p.moved = make(map[string]map[string]time.Time)
	clear(p.dirty)
	p.mu.Unlock()

	var errs []error
	failed := make(map[string]bool)
	var write func(region string)
	write = func(region string) {
		sessions, ok := pending[region]
		if !ok {
			return
		}
		delete(pending, region)
		// A moved session is removed from its old file only once the new one
		// has it, so a failure in between cannot lose it.
		blocked := false
		for to := range moved[region] {
			write(to)
			blocked = blocked || failed[to]
		}
		if !blocked {
			err := p.write(region, sessions)
			if err == nil {
				return
			}
			errs = append(errs, err)
		}
		failed[region] = true
		p.mu.Lock()
		p.dirty[region] = true
		for to, startedAt := range moved[region] {
			p.addMoveLocked(region, to, startedAt)
		}
		p.mu.Unlock()
	}
	for _, server := range playSessionServers {
		write(server.DirName())
	}
	return errors.Join(errs...)
}

// write stores the sessions of one region. It creates no file for a region
// that has none.
func (p *playHistory) write(region string, sessions []PlaySession) error {
	path := p.path(region)
	if len(sessions) == 0 {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return nil
		}
		sessions = []PlaySession{} // write [], not null
	}
	return storage.Save(path, sessions)
}

// Recent returns up to limit sessions of all regions, newest first. A limit
// below one returns none.
func (p *playHistory) Recent(limit int) []PlaySessionInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	var all []PlaySessionInfo
	for _, server := range playSessionServers {
		region := server.DirName()
		for _, s := range p.ended[region] {
			all = append(all, PlaySessionInfo{PlaySession: s, Server: server})
		}
		if p.active != nil && region == p.region {
			all = append(all, PlaySessionInfo{PlaySession: *p.active, Server: server, Active: true})
		}
	}
	slices.SortStableFunc(all, func(a, b PlaySessionInfo) int {
		if a.Active != b.Active {
			if a.Active {
				return -1
			}
			return 1
		}
		return b.StartedAt.Compare(a.StartedAt)
	})
	return all[:max(0, min(limit, len(all)))]
}

// capSessions drops the oldest sessions over the retention limit.
func capSessions(s []PlaySession) []PlaySession {
	return s[max(0, len(s)-maxPlaySessions):]
}

func subStats(a, b handlers.StatValues) handlers.StatValues {
	return handlers.StatValues{
		Fame:         a.Fame - b.Fame,
		Silver:       a.Silver - b.Silver,
		Respec:       a.Respec - b.Respec,
		RespecSilver: a.RespecSilver - b.RespecSilver,
		Kills:        a.Kills - b.Kills,
		Deaths:       a.Deaths - b.Deaths,
		Loot:         a.Loot - b.Loot,
	}
}
