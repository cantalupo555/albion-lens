package gui

import (
	"context"
	"time"

	"github.com/cantalupo555/albion-lens/internal/market"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/items"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// Source is the read surface the gui Service consumes from a capture
// session. The real implementation delegates to the pre-start
// *backend.Service handle, whose channels exist before Start.
//
// ServerChanged is deliberately not exposed: that channel is
// point-to-point and already owned by the session's region watcher, so a
// second consumer would steal persistence transitions. Region changes
// reach the frontend through the periodic snapshot instead.
type Source interface {
	// Events returns the game-event channel. It exists before Start, so
	// subscribing before Start loses nothing.
	Events() <-chan backend.GameEvent
	// Stats returns the 1s parser-stats channel (nil packets pre-Start).
	Stats() <-chan *photon.Stats
	// OnlineStatus returns the online/offline transition channel.
	OnlineStatus() <-chan bool
	// Snapshot returns the current dashboard snapshot; handler/parser-derived
	// fields are zero before Start, while Debug reflects the
	// configured backend option.
	Snapshot() Snapshot
}

// SessionHandle is the session lifecycle surface the gui Service drives.
// The real adapter wraps *session.Manager.
type SessionHandle interface {
	// Start activates capture; Source must have been obtained first.
	Start() error
	// Stop tears the session down; safe after a failed Start.
	Stop()
	// Source returns the pre-start read surface. Call before Start.
	Source() Source
	// SetDebug forwards the debug toggle to the backend handler.
	SetDebug(bool)
	// StartPlaySession ends the current play session and starts a new one.
	StartPlaySession() error
	// ChooseGameFolder reads the game's data from folder and remembers it.
	ChooseGameFolder(folder string) error
	// GameFolder returns the folder with the data of the game in use, or nothing
	// without one.
	GameFolder() string
	// Characters returns the fame history of every character.
	Characters() ([]session.Character, error)
	// Gathering returns what every character gathered.
	Gathering() ([]session.CharacterGathering, error)
	// Loot returns what every character took from bags and chests.
	Loot() ([]session.CharacterLoot, error)
	// Fighters returns the damage meter, the most damage first.
	Fighters() []handlers.Fighter
	// PartyGear returns what the players of the party wear.
	PartyGear() []handlers.MemberGear
	// PartyUnknown tells that there is a party, but not yet who is in it.
	PartyUnknown() bool
	// DamageSetup returns what the damage meter still misses.
	DamageSetup() handlers.DamageSetup
	// ResetFighters starts the damage meter from zero.
	ResetFighters()
	// SetDamageResetOnMap chooses whether each map change does the same.
	SetDamageResetOnMap(on bool)
	// SetAskGoldPrice chooses whether to ask for the gold price of the server in use.
	SetAskGoldPrice(on bool)
	// RunChests returns the chests that the player opened in the dungeon run that began
	// at that time.
	RunChests(entered time.Time) []handlers.RunChest
	// SourceName returns the name that players know for the source of a loot.
	SourceName(from string) string
	// ItemName returns the name that players know for the unique name of an item.
	ItemName(unique string) string
	// MarketCategories returns the menu of the market.
	MarketCategories() []gamedata.Category
	// SearchItems returns up to limit items of the game.
	SearchItems(q items.Query, limit int) []items.ItemInfo
	// MarketPrices asks what an item costs in each city of a server.
	MarketPrices(ctx context.Context, server serverdetect.ServerLocation, item string) ([]market.Price, error)
	// LastPlaySession returns when the last play session started, or false
	// without one.
	LastPlaySession() (time.Time, bool)
	// Challenge returns the goals of the challenge that is on at now, or false
	// when they are not known.
	Challenge(now time.Time) (gamedata.Challenge, bool)
	// FactionRank returns the rank that a standing gives in a faction, or false
	// when the ranks are not known.
	FactionRank(faction handlers.Faction, standing int64) (handlers.Rank, bool)
	// StandingRank is like FactionRank, for one of handlers.Standings.
	StandingRank(kind handlers.PointKind, standing int64) (handlers.Rank, bool)
	// FactionDaily returns the faction points of one day that give a reward each,
	// or nothing when they are not known.
	FactionDaily() []int64
}

// maxSnapshotSessions bounds the play sessions in one snapshot, which is sent
// every second.
const maxSnapshotSessions = 500

type managerSource struct {
	mgr *session.Manager
}

func (s managerSource) Events() <-chan backend.GameEvent { return s.mgr.Service().Events }
func (s managerSource) Stats() <-chan *photon.Stats      { return s.mgr.Service().Stats }
func (s managerSource) OnlineStatus() <-chan bool        { return s.mgr.Service().OnlineStatus }
func (s managerSource) Snapshot() Snapshot {
	snap := BuildSnapshot(s.mgr.Service())
	snap.PlaySessions = toPlaySessionDTOs(s.mgr.PlaySessions(maxSnapshotSessions))
	var premium int64 // read once, since the user can choose another game meanwhile
	if handler := s.mgr.Service().Handler(); handler != nil {
		premium = handler.PremiumGold()
	}
	if price, ok := s.mgr.GoldPrice(); ok && premium > 0 {
		snap.Dollars = &DollarsDTO{
			PremiumUSD:    premiumUSD,
			PremiumSilver: premium * price.Silver,
			GoldPrice:     price.Silver,
			SeenAt:        price.At.Format(time.RFC3339),
		}
	}
	return snap
}

type managerHandle struct {
	mgr *session.Manager
}

func (h managerHandle) Start() error { return h.mgr.Start() }
func (h managerHandle) Stop()        { h.mgr.Stop() }
func (h managerHandle) Source() Source {
	return managerSource{mgr: h.mgr}
}
func (h managerHandle) SetDebug(enabled bool)   { h.mgr.Service().SetDebug(enabled) }
func (h managerHandle) StartPlaySession() error { return h.mgr.StartPlaySession() }
func (h managerHandle) ChooseGameFolder(folder string) error {
	return h.mgr.Service().ChooseGameFolder(folder)
}
func (h managerHandle) GameFolder() string                               { return h.mgr.Service().GameData().Folder }
func (h managerHandle) Characters() ([]session.Character, error)         { return h.mgr.Characters() }
func (h managerHandle) Gathering() ([]session.CharacterGathering, error) { return h.mgr.Gathering() }
func (h managerHandle) Loot() ([]session.CharacterLoot, error)           { return h.mgr.Loot() }
func (h managerHandle) Fighters() []handlers.Fighter {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return nil
	}
	return handler.Meter()
}
func (h managerHandle) PartyGear() []handlers.MemberGear {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return nil
	}
	return handler.PartyGear()
}

func (h managerHandle) PartyUnknown() bool {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return false
	}
	return handler.PartyUnknown()
}
func (h managerHandle) DamageSetup() handlers.DamageSetup {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return handlers.DamageSetup{}
	}
	return handler.DamageSetup()
}
func (h managerHandle) ResetFighters() {
	if handler := h.mgr.Service().Handler(); handler != nil {
		handler.ResetFighters()
	}
}
func (h managerHandle) SetDamageResetOnMap(on bool) { h.mgr.Service().SetDamageResetOnMap(on) }
func (h managerHandle) SetAskGoldPrice(on bool)     { h.mgr.SetAskGoldPrice(on) }
func (h managerHandle) RunChests(entered time.Time) []handlers.RunChest {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return nil
	}
	return handler.RunChests(entered)
}
func (h managerHandle) SourceName(from string) string {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return from
	}
	return handler.SourceName(from)
}
func (h managerHandle) ItemName(unique string) string {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return unique
	}
	return handler.ItemName(unique)
}
func (h managerHandle) MarketCategories() []gamedata.Category {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return nil
	}
	return handler.MarketCategories()
}
func (h managerHandle) SearchItems(q items.Query, limit int) []items.ItemInfo {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return nil
	}
	return handler.SearchItems(q, limit)
}
func (h managerHandle) MarketPrices(ctx context.Context, server serverdetect.ServerLocation, item string) ([]market.Price, error) {
	return h.mgr.MarketPrices(ctx, server, item)
}
func (h managerHandle) LastPlaySession() (time.Time, bool) {
	last := h.mgr.PlaySessions(1)
	if len(last) == 0 {
		return time.Time{}, false
	}
	return last[0].StartedAt, true
}
func (h managerHandle) Challenge(now time.Time) (gamedata.Challenge, bool) {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return gamedata.Challenge{}, false
	}
	return handler.Challenge(now)
}
func (h managerHandle) FactionRank(faction handlers.Faction, standing int64) (handlers.Rank, bool) {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return handlers.Rank{}, false
	}
	return handler.FactionRank(faction, standing)
}
func (h managerHandle) StandingRank(kind handlers.PointKind, standing int64) (handlers.Rank, bool) {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return handlers.Rank{}, false
	}
	return handler.StandingRank(kind, standing)
}
func (h managerHandle) FactionDaily() []int64 {
	handler := h.mgr.Service().Handler()
	if handler == nil {
		return nil
	}
	return handler.FactionDaily()
}

// NewManagerHandle wraps a session Manager as the SessionHandle the gui
// Service drives.
func NewManagerHandle(mgr *session.Manager) SessionHandle {
	if mgr == nil || mgr.Service() == nil {
		return nil
	}
	return managerHandle{mgr: mgr}
}
