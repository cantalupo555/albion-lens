package gui

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// snapshotSource is the read surface BuildSnapshot needs from the backend.
// *backend.Service satisfies it; tests inject fakes.
type snapshotSource interface {
	Handler() *handlers.AlbionHandler
	ParserStats() *photon.Stats
	IsOnline() bool
	IsDebug() bool
	CurrentServer() serverdetect.ServerLocation
	CurrentZone() handlers.ZoneInfo
	LocalPlayerName() string
	GameData() backend.GameDataStatus
}

// StatValuesDTO carries one stats bucket on the wire. Field names mirror
// handlers.StatValues JSON tags.
type StatValuesDTO struct {
	Fame         int64 `json:"fame"`
	Silver       int64 `json:"silver"`
	Respec       int64 `json:"respec"`
	RespecSilver int64 `json:"respec_silver"`
	Kills        int64 `json:"kills"`
	Deaths       int64 `json:"deaths"`
	Loot         int64 `json:"loot"`
}

// BalanceDTO is what the character has.
type BalanceDTO struct {
	Silver int64 `json:"silver"`
	Gold   int64 `json:"gold"`
}

// PartyMemberDTO is one player of the party. Name is empty until the game told it.
type PartyMemberDTO struct {
	Name string `json:"name"`
	Self bool   `json:"self"` // the local player
}

// ServerDTO identifies the detected game server region.
type ServerDTO struct {
	Name  string `json:"name"`
	Known bool   `json:"known"`
}

// ZoneDTO describes the player's current map.
type ZoneDTO struct {
	Display        string `json:"display"`
	MapType        string `json:"map_type"`
	ClusterIndex   string `json:"cluster_index"`
	IslandName     string `json:"island_name"`
	HasDungeonInfo bool   `json:"has_dungeon_info"`
}

// GameDataDTO tells where item names come from. Folder is empty without any.
type GameDataDTO struct {
	Folder string `json:"folder"`
	Items  int    `json:"items"`
}

// ParserDTO summarizes photon parser counters.
type ParserDTO struct {
	PacketsReceived  uint64  `json:"packets_received"`
	PacketsProcessed uint64  `json:"packets_processed"`
	PacketsMalformed uint64  `json:"packets_malformed"`
	EventsDecoded    uint64  `json:"events_decoded"`
	EventsUsed       uint64  `json:"events_used"` // the decoded ones that the app uses
	EventsDropped    uint64  `json:"events_dropped"`
	PacketsPerSecond float64 `json:"packets_per_second"`
	UptimeSeconds    int64   `json:"uptime_seconds"`
}

// DungeonRunDTO mirrors handlers.DungeonRun on the wire (its JSON field
// names), with mode/status rendered as strings. Tier and Level carry -1
// for unknown, matching the handler source.
type DungeonRunDTO struct {
	EnteredAt    time.Time `json:"entered_at"`
	ExitedAt     time.Time `json:"exited_at"`
	Mode         string    `json:"mode"`
	Faction      string    `json:"faction"`
	Tier         int       `json:"tier"`
	Level        int       `json:"level"`
	Status       string    `json:"status"`
	CloseAt      time.Time `json:"close_at"`
	Fame         int64     `json:"fame"`
	Silver       int64     `json:"silver"`
	Respec       int64     `json:"respec"`
	RespecSilver int64     `json:"respec_silver"`
	Kills        int       `json:"kills"`
	Deaths       int       `json:"deaths"`
	Loot         int       `json:"loot"`
	LootValue    int64     `json:"loot_value"`    // in silver, of the items with a value
	LootUnvalued int64     `json:"loot_unvalued"` // items without one
	// BlackMarketGain is how much more some of the items are worth on the Black Market.
	BlackMarketGain int64 `json:"black_market_gain"`
	// PartyLoot is what the whole party took near the player, with the player's own. It is
	// null in the runs of older versions.
	PartyLoot *RunLootDTO `json:"party_loot"`
	Greater   bool        `json:"greater"` // the larger Mists
	Rarity    string      `json:"rarity"`  // of the Mists, empty when unknown
	// Difficulty is the one of a Corrupted Dungeon, or Duo or Trio in the Abyssal
	// Depths, empty when unknown.
	Difficulty string `json:"difficulty"`
	// Dungeon is the name of a static dungeon, empty when unknown and in other content.
	Dungeon string `json:"dungeon"`
	Map     string `json:"map"`    // with the entrance, empty when unknown
	Floors  int    `json:"floors"` // the player was on; 0 in the runs of older versions
	Party   int    `json:"party"`  // 0 in the runs of older versions
	// Points are never null, and have only the kinds that were gained.
	Points []RunPointsDTO `json:"points"`
	// Chests are never null, and only have the ones that the player opened.
	Chests []ChestCountDTO `json:"chests"`
}

// RunLootDTO adds up items.
type RunLootDTO struct {
	Items    int64 `json:"items"`
	Value    int64 `json:"value"`    // in silver, of the items with a value
	Unvalued int64 `json:"unvalued"` // items without one
}

// RunPointsDTO is what a run gave of one kind of points.
type RunPointsDTO struct {
	Name   string  `json:"name"`
	Gained float64 `json:"gained"`
}

// PlaySessionDTO is one period of play on one server. EndedAt is the last game
// traffic seen, also while the session is active.
type PlaySessionDTO struct {
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Active    bool      `json:"active"`
	Server    string    `json:"server"`
	StatValuesDTO
}

// LogDTO is one session diagnostic delivered to the frontend.
type LogDTO struct {
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

// Snapshot is the full dashboard state. RecentRuns holds the retained
// completed runs (at most 500, oldest first; the active run is exposed
// separately as ActiveDungeon) and Logs carries diagnostics buffered
// before the frontend was ready. Session counts
// gains since launch, Totals is cumulative across launches, and Today is
// the local-calendar-day bucket.
// PlaySessions holds the newest play sessions of all servers, newest first.
// Party, RecentRuns, PlaySessions, Logs, and DebugFilter are always non-nil so the frontend
// never sees JSON null for them.
type Snapshot struct {
	Version       string           `json:"version"` // of the app; "dev" in a build that is not a release
	Player        string           `json:"player"`
	Online        bool             `json:"online"`
	Debug         bool             `json:"debug"`
	Server        ServerDTO        `json:"server"`
	Zone          ZoneDTO          `json:"zone"`
	GameData      GameDataDTO      `json:"game_data"`
	Session       StatValuesDTO    `json:"session"`
	Totals        StatValuesDTO    `json:"totals"`
	TotalsSince   string           `json:"totals_since"` // local day; empty when unknown
	Today         StatValuesDTO    `json:"today"`
	Balance       *BalanceDTO      `json:"balance"` // null until the game told
	Dollars       *DollarsDTO      `json:"dollars"` // null while a price is not known
	Party         []PartyMemberDTO `json:"party"`   // the local player first; empty without a party
	Parser        ParserDTO        `json:"parser"`
	ActiveDungeon *DungeonRunDTO   `json:"active_dungeon,omitempty"`
	RecentRuns    []DungeonRunDTO  `json:"recent_runs"`
	PlaySessions  []PlaySessionDTO `json:"play_sessions"`
	Logs          []LogDTO         `json:"logs"`
	DebugFilter   []DebugCodeDTO   `json:"debug_filter"`
}

// DebugCodeDTO is one counted debug event code with its filter state
// (TUI debug-filter overlay parity; counted codes only).
type DebugCodeDTO struct {
	Code   int    `json:"code"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Hidden bool   `json:"hidden"`
}

// EventDTO is one backend game event on the wire.
type EventDTO struct {
	Type      string        `json:"type"`
	Message   string        `json:"message"`
	Timestamp time.Time     `json:"timestamp"`
	Data      *EventDataDTO `json:"data,omitempty"`
}

// EventDataDTO carries the structured payload for one event kind. At most
// one kind field is set; DebugName/DebugCode cover the debug payloads.
type EventDataDTO struct {
	Fame      *FameDataDTO   `json:"fame,omitempty"`
	Silver    *SilverDataDTO `json:"silver,omitempty"`
	Loot      *LootDataDTO   `json:"loot,omitempty"`
	Kill      *KillDataDTO   `json:"kill,omitempty"`
	Death     *DeathDataDTO  `json:"death,omitempty"`
	Respec    *RespecDataDTO `json:"respec,omitempty"`
	Zone      *ZoneDataDTO   `json:"zone,omitempty"`
	DebugName string         `json:"debug_name,omitempty"`
	DebugCode *int           `json:"debug_code,omitempty"`
}

// FameDataDTO carries the fame-gain payload for one fame event.
type FameDataDTO struct {
	Gained  int64 `json:"gained"`
	Total   int64 `json:"total"`
	AllTime int64 `json:"all_time"`
	Daily   int64 `json:"daily"`
}

// SilverDataDTO carries the silver-gain payload for one silver event.
type SilverDataDTO struct {
	Amount     int64  `json:"amount"`
	Total      int64  `json:"total"`
	Daily      int64  `json:"daily"`
	Counted    bool   `json:"counted"`
	LootedBy   string `json:"looted_by"`
	LootedFrom string `json:"looted_from"`
}

// LootDataDTO carries the loot payload for one loot event.
type LootDataDTO struct {
	ItemName   string `json:"item_name"`
	UniqueName string `json:"unique_name"` // for the icon; empty when unknown
	Quantity   int32  `json:"quantity"`
	LootedBy   string `json:"looted_by"`
	LootedFrom string `json:"looted_from"`
}

// KillDataDTO carries the cumulative kill count for one kill event.
type KillDataDTO struct {
	TotalKills int `json:"total_kills"`
}

// DeathDataDTO carries victim/killer for one death event.
type DeathDataDTO struct {
	Victim      string `json:"victim"`
	Killer      string `json:"killer"`
	TotalDeaths int    `json:"total_deaths"`
}

// RespecDataDTO carries the respec-gain payload for one respec event.
type RespecDataDTO struct {
	Gained      int64 `json:"gained"`
	PaidSilver  int64 `json:"paid_silver"`
	Total       int64 `json:"total"`
	TotalSilver int64 `json:"total_silver"`
	Daily       int64 `json:"daily"`
}

// ZoneDataDTO carries the destination zone for one zone-transition event.
type ZoneDataDTO struct {
	MapType      string `json:"map_type"`
	Display      string `json:"display"`
	IslandName   string `json:"island_name"`
	ClusterIndex string `json:"cluster_index"`
	Previous     string `json:"previous"`
}

// BuildSnapshot assembles the dashboard snapshot from the backend accessors.
// svc must be untyped nil or a valid snapshotSource; a typed-nil
// implementation is not detected. A nil source, handler, or parser yields
// the corresponding zero values.
func BuildSnapshot(svc snapshotSource) Snapshot {
	snap := Snapshot{
		Party:        []PartyMemberDTO{},
		RecentRuns:   []DungeonRunDTO{},
		PlaySessions: []PlaySessionDTO{},
		Logs:         []LogDTO{},
		DebugFilter:  []DebugCodeDTO{},
	}
	if svc == nil {
		return snap
	}

	snap.Player = svc.LocalPlayerName()
	snap.Online = svc.IsOnline()
	snap.Debug = svc.IsDebug()

	loc := svc.CurrentServer()
	snap.Server = ServerDTO{Name: loc.String(), Known: loc.IsKnown()}

	data := svc.GameData()
	snap.GameData = GameDataDTO{Folder: data.Folder, Items: data.Items}

	zone := svc.CurrentZone()
	snap.Zone = ZoneDTO{
		Display:        zone.DisplayString(),
		MapType:        zone.MapType.String(),
		ClusterIndex:   zone.ClusterIndex,
		IslandName:     zone.IslandName,
		HasDungeonInfo: zone.HasDungeonInfo,
	}

	if p := svc.ParserStats(); p != nil {
		snap.Parser = ParserDTO{
			PacketsReceived:  p.GetPacketsReceived(),
			PacketsProcessed: p.GetPacketsProcessed(),
			PacketsMalformed: p.GetPacketsMalformed(),
			EventsDecoded:    p.GetEventsDecoded(),
			EventsDropped:    p.GetEventsDropped(),
			PacketsPerSecond: p.PacketsPerSecond(),
			UptimeSeconds:    int64(p.Uptime().Seconds()),
		}
	}

	h := svc.Handler()
	if h == nil {
		return snap
	}
	snap.Parser.EventsUsed = h.UsedEvents()

	stats := h.CurrentStats(time.Now())
	snap.Session = StatValuesDTO(stats.Session)
	snap.Totals = StatValuesDTO(stats.Total)
	snap.TotalsSince = stats.Since
	snap.Today = StatValuesDTO(stats.Today)
	if b, ok := h.Balance(); ok {
		snap.Balance = &BalanceDTO{Silver: b.Silver, Gold: b.Gold}
	}

	for _, m := range h.Party() {
		snap.Party = append(snap.Party, PartyMemberDTO(m))
	}

	recent, active := h.RecentDungeonRuns(500)
	if active != nil {
		dto := toDungeonRunDTO(*active, h.SourceName)
		snap.ActiveDungeon = &dto
	}
	for _, r := range recent {
		snap.RecentRuns = append(snap.RecentRuns, toDungeonRunDTO(r, h.SourceName))
	}
	return snap
}

func toPlaySessionDTOs(sessions []session.PlaySessionInfo) []PlaySessionDTO {
	dtos := make([]PlaySessionDTO, 0, len(sessions))
	for _, s := range sessions {
		dtos = append(dtos, PlaySessionDTO{
			StartedAt:     s.StartedAt,
			EndedAt:       s.EndedAt,
			Active:        s.Active,
			Server:        s.Server.String(),
			StatValuesDTO: StatValuesDTO(s.StatValues),
		})
	}
	return dtos
}

func toDungeonRunDTO(r handlers.DungeonRun, sourceName func(string) string) DungeonRunDTO {
	if r.LootValue == 0 && r.LootUnvalued == 0 {
		r.LootUnvalued = int64(r.Loot) // a run from before the value was kept
	}
	dto := DungeonRunDTO{
		EnteredAt:       r.EnteredAt,
		ExitedAt:        r.ExitedAt,
		Mode:            r.Mode.String(),
		Faction:         r.Faction,
		Tier:            r.Tier,
		Level:           r.Level,
		Status:          r.Status.String(),
		CloseAt:         r.CloseAt,
		Fame:            r.Fame,
		Silver:          r.Silver,
		Respec:          r.Respec,
		RespecSilver:    r.RespecSilver,
		Kills:           r.Kills,
		Deaths:          r.Deaths,
		Loot:            r.Loot,
		LootValue:       r.LootValue / 10000,
		LootUnvalued:    r.LootUnvalued,
		BlackMarketGain: r.BlackMarketGain / 10000,
		Greater:         r.Greater,
		Rarity:          r.Rarity,
		Difficulty:      r.Difficulty,
		Floors:          r.Floors,
		Party:           r.Party,
		Points:          []RunPointsDTO{},
		Chests:          countChests(r.Chests, sourceName),
	}
	if o := r.OthersLoot; o != nil {
		dto.PartyLoot = &RunLootDTO{
			Items: int64(r.Loot) + o.Items, Value: (r.LootValue + o.Value) / 10000, Unvalued: r.LootUnvalued + o.Unvalued,
		}
	}
	if name := handlers.ClusterName(r.Dungeon); name != r.Dungeon {
		dto.Dungeon = name
	}
	if r.Map != "" {
		dto.Map = handlers.MapDisplay(r.Map)
	}
	for _, kind := range runPoints {
		if gained := r.Points[kind.kind]; gained != 0 { // infamy can be lost
			dto.Points = append(dto.Points, RunPointsDTO{Name: kind.name, Gained: float64(gained) / 10000})
		}
	}
	return dto
}

type namedPoints struct {
	kind handlers.PointKind
	name string
}

// runPoints are the points of a run in the order they are shown.
var runPoints = func() []namedPoints {
	points := []namedPoints{
		{handlers.PointsMight, "Might"},
		{handlers.PointsFavor, "Favor"},
		{handlers.PointsChallenge, "Challenge Points"},
		{handlers.PointsInfamy, "Infamy"},
		{handlers.StandingBrecilien, "Brecilien Standing"},
		{handlers.StandingSmugglers, "Smuggler Standing"},
		{handlers.StandingAntiquarian, "Antiquarian Standing"},
		{handlers.StandingDragons, "Draconic Insight"},
	}
	for _, faction := range slices.Sorted(maps.Keys(factionCities)) {
		city := factionCities[faction]
		points = append(points,
			namedPoints{faction.Points(), city + " Points"},
			namedPoints{faction.Standing(), city + " Standing"})
	}
	return points
}()

// ConvertEvent maps a backend game event to its wire DTO, formatting the
// display message from the payload when the handler left it empty, using
// GUI-side wording in the TUI style (the TUI renders its own variants of
// these strings). A non-empty backend message always wins.
func ConvertEvent(ev backend.GameEvent) EventDTO {
	dto := EventDTO{
		Type:      string(ev.Type),
		Message:   ev.Message,
		Timestamp: ev.Timestamp,
	}
	if ev.Data == nil {
		return dto
	}

	data := &EventDataDTO{}
	switch d := ev.Data.(type) {
	case *handlers.FameEventData:
		if d == nil {
			return dto
		}
		data.Fame = &FameDataDTO{Gained: d.Gained, Total: d.Total, AllTime: d.AllTime, Daily: d.Daily}
		if dto.Message == "" {
			dto.Message = fmt.Sprintf("⭐ FAME: +%d | Pool: %d | Total: %d", d.Gained, d.Total, d.AllTime)
		}
	case *handlers.SilverEventData:
		if d == nil {
			return dto
		}
		data.Silver = &SilverDataDTO{Amount: d.Amount, Total: d.Total, Daily: d.Daily, Counted: d.Counted, LootedBy: d.LootedBy, LootedFrom: d.LootedFrom}
		if dto.Message == "" {
			dto.Message = fmt.Sprintf("💰 %s looted silver (%d)%s | Total: %d", d.LootedBy, d.Amount, d.From(), d.Total)
		}
	case *handlers.RespecEventData:
		if d == nil {
			return dto
		}
		data.Respec = &RespecDataDTO{Gained: d.Gained, PaidSilver: d.PaidSilver, Total: d.Total, TotalSilver: d.TotalSilver, Daily: d.Daily}
		if dto.Message == "" {
			if d.PaidSilver > 0 {
				dto.Message = fmt.Sprintf("🏆 RESPEC: +%d credits | Silver cost: -%d | Total: %d", d.Gained, d.PaidSilver, d.Total)
			} else {
				dto.Message = fmt.Sprintf("🏆 RESPEC: +%d credits | Total: %d", d.Gained, d.Total)
			}
		}
	case *handlers.LootEventData:
		if d == nil {
			return dto
		}
		data.Loot = &LootDataDTO{ItemName: d.ItemName, UniqueName: d.UniqueName, Quantity: d.Quantity, LootedBy: d.LootedBy, LootedFrom: d.LootedFrom}
		if dto.Message == "" {
			dto.Message = fmt.Sprintf("🎒 %s x%d looted by %s from %s", d.ItemName, d.Quantity, d.LootedBy, d.LootedFrom)
		}
	case *handlers.KillEventData:
		if d == nil {
			return dto
		}
		data.Kill = &KillDataDTO{TotalKills: d.TotalKills}
		if dto.Message == "" {
			dto.Message = fmt.Sprintf("⚔️ Kill recorded (total kills: %d)", d.TotalKills)
		}
	case *handlers.DeathEventData:
		if d == nil {
			return dto
		}
		data.Death = &DeathDataDTO{Victim: d.Victim, Killer: d.Killer, TotalDeaths: d.TotalDeaths}
		if dto.Message == "" {
			if d.Killer != "" {
				dto.Message = fmt.Sprintf("💀 %s killed by %s (total deaths: %d)", d.Victim, d.Killer, d.TotalDeaths)
			} else {
				dto.Message = fmt.Sprintf("💀 %s died! (total deaths: %d)", d.Victim, d.TotalDeaths)
			}
		}
	case *handlers.ZoneEventData:
		if d == nil {
			return dto
		}
		data.Zone = &ZoneDataDTO{
			MapType:      d.MapType.String(),
			Display:      d.Display,
			IslandName:   d.IslandName,
			ClusterIndex: d.ClusterIndex,
			Previous:     d.Previous.String(),
		}
		if dto.Message == "" {
			dto.Message = d.Display
			if dto.Message == "" {
				dto.Message = handlers.ZoneInfo{
					MapType:      d.MapType,
					ClusterIndex: d.ClusterIndex,
					IslandName:   d.IslandName,
				}.DisplayString()
			}
		}
	case string:
		data.DebugName = d
	case events.EventCode:
		code := int(d)
		data.DebugCode = &code
		if dto.Message == "" {
			dto.Message = fmt.Sprintf("🔍 %v (%d)", d, code)
		}
	default:
		return dto
	}
	dto.Data = data
	return dto
}
