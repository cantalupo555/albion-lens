package gui

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// CharacterDTO is the fame history of one character.
type CharacterDTO struct {
	Name       string           `json:"name"`
	Server     string           `json:"server"`
	Current    bool             `json:"current"`
	StartedAt  time.Time        `json:"started_at"`
	StartTotal int64            `json:"start_total"`
	Total      int64            `json:"total"`
	Days       []FameDayDTO     `json:"days"`     // oldest first
	Profiles   []FameProfileDTO `json:"profiles"` // oldest first
	// Types is null until a profile was read.
	Types *FameTypesDTO `json:"types"`
	// Untyped is fame earned since the profile that has no type yet.
	Untyped int64 `json:"untyped"`
	// TypesSince is when the app began to type gains; null before that.
	TypesSince *time.Time `json:"types_since"`
	// ReSpec is null until the game reported it.
	ReSpec *ReSpecDTO `json:"respec"`
	// Faction is the city of the character's faction, empty without one.
	Faction string `json:"faction"`
	// Rank is null when the standing or the ranks of the game are not known.
	Rank *RankDTO `json:"rank"`
	// StandingRanks has the ranks of the standings outside the factions. One is
	// missing when the standing or the ranks of the game are not known.
	StandingRanks map[handlers.PointKind]RankDTO `json:"standing_ranks"`
	// Points has the kinds that were seen, such as Might. Of the factions, it
	// has only the current one.
	Points map[handlers.PointKind]PointsDTO `json:"points"`
}

// RankDTO is the rank that a standing gives. NextAt is 0 for the highest one.
// Next is also empty when the game has no title for the next one.
type RankDTO struct {
	Title  string `json:"title"`
	Next   string `json:"next"`
	NextAt int64  `json:"next_at"`
}

// ReSpecDTO is what a character has in ReSpec and how it changed.
type ReSpecDTO struct {
	Since time.Time      `json:"since"`
	Total int64          `json:"total"`
	Days  []ReSpecDayDTO `json:"days"` // oldest first
}

// ReSpecDayDTO is one day. Total can fall, since ReSpec is there to be spent.
type ReSpecDayDTO struct {
	Date   string `json:"date"`
	Total  int64  `json:"total"`
	Gained int64  `json:"gained"`
	Silver int64  `json:"silver"`
}

// PointsDTO is one kind of points of a character. Unlike fame, points have
// fractions.
type PointsDTO struct {
	Since time.Time `json:"since"`
	// Total is what the character has, null when the game did not tell.
	Total *float64       `json:"total"`
	Days  []PointsDayDTO `json:"days"` // oldest first
	// Daily is the progress of the daily bonus, for the challenge and the points
	// of the faction.
	Daily *DailyPointsDTO `json:"daily"`
}

// DailyPointsDTO is what was gained on one day of the game, which is in UTC.
type DailyPointsDTO struct {
	Day    string  `json:"day"`
	Points float64 `json:"points"`
	// Checked is false when points of the faction may be missing.
	Checked bool `json:"checked"`
}

// ChallengeDTO has the goals of the challenge of the month, in points.
type ChallengeDTO struct {
	Daily int64 `json:"daily"`
	Total int64 `json:"total"`
}

// PointsDayDTO is one day. Total can fall, since some points can be spent.
type PointsDayDTO struct {
	Date   string   `json:"date"`
	Total  *float64 `json:"total"`
	Gained float64  `json:"gained"`
}

// FameTypesDTO is the total fame of each type the game's profile shows.
type FameTypesDTO struct {
	PvP       int64 `json:"pvp"`
	PvE       int64 `json:"pve"`
	Gathering int64 `json:"gathering"`
	Crafting  int64 `json:"crafting"`
}

// FameDayDTO is the total fame of one day, a local date like "2026-12-27".
type FameDayDTO struct {
	Date   string `json:"date"`
	Total  int64  `json:"total"`
	Gained int64  `json:"gained"`
	Away   int64  `json:"away"`
	// What the app saw being gained in each type. Fishing includes the fish
	// eaten, which the game leaves out of the total.
	PvE       int64 `json:"pve"`
	Gathering int64 `json:"gathering"`
	Crafting  int64 `json:"crafting"`
	Fishing   int64 `json:"fishing"`
	// Types is the total of each type at the end of the day, null when unknown.
	Types *FameTypesDTO `json:"types"`
}

// FameProfileDTO is the last profile read on one day.
type FameProfileDTO struct {
	Date          string    `json:"date"`
	ReadAt        time.Time `json:"read_at"`
	PvP           int64     `json:"pvp"`
	PvE           int64     `json:"pve"`
	Gathering     int64     `json:"gathering"`
	Crafting      int64     `json:"crafting"`
	PlayersKilled int64     `json:"players_killed"`
}

// ProgressDTO carries every character. Error tells which histories could not
// be read; the others are still there.
type ProgressDTO struct {
	Characters []CharacterDTO `json:"characters"`
	Error      string         `json:"error"`
	// Challenge is null when the installed game did not tell the goals.
	Challenge *ChallengeDTO `json:"challenge"`
	// FactionDaily has the faction points of one day that give a reward each,
	// from the lowest. It is empty when the installed game did not tell them.
	FactionDaily []int64 `json:"faction_daily"`
}

// GetProgress returns the fame history of every character. It grows with
// time and reads files, so it is not part of the snapshot sent every second.
func (s *Service) GetProgress() (ProgressDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return ProgressDTO{}, errors.New("gui: session not started")
	}
	characters, err := sess.Characters()
	progress := toProgressDTO(characters, err)
	for i, c := range characters {
		for _, kind := range handlers.Standings {
			if total := c.Points[kind].Total; total != nil {
				if rank, ok := sess.StandingRank(kind, *total); ok {
					progress.Characters[i].StandingRanks[kind] = toRankDTO(rank)
				}
			}
		}
		standing := c.Points[c.Faction.Standing()].Total
		if standing == nil {
			continue
		}
		if rank, ok := sess.FactionRank(c.Faction, *standing); ok {
			progress.Characters[i].Rank = new(toRankDTO(rank))
		}
	}
	if goals, ok := sess.Challenge(time.Now()); ok {
		progress.Challenge = &ChallengeDTO{Daily: goals.Daily, Total: goals.Total}
	}
	progress.FactionDaily = append(progress.FactionDaily, sess.FactionDaily()...)
	return progress, nil
}

func toRankDTO(rank handlers.Rank) RankDTO {
	return RankDTO{Title: rank.Title, Next: rank.Next, NextAt: rank.NextAt}
}

func toProgressDTO(characters []session.Character, err error) ProgressDTO {
	out := ProgressDTO{Characters: make([]CharacterDTO, 0, len(characters)), FactionDaily: []int64{}}
	if err != nil {
		out.Error = err.Error()
	}
	for _, c := range characters {
		dto := CharacterDTO{
			Name:       c.Name,
			Server:     c.Server.String(),
			Current:    c.Current,
			StartedAt:  c.StartedAt,
			StartTotal: c.StartTotal,
			Total:      c.Total,
			Days:       make([]FameDayDTO, 0, len(c.Days)),
			Profiles:   make([]FameProfileDTO, 0, len(c.Profiles)),
			Faction:    factionCities[c.Faction],
			Points:     toPointsDTO(c.Points, c.Faction),

			StandingRanks: make(map[handlers.PointKind]RankDTO), // filled by GetProgress
		}
		if types := c.CurrentTypes(); types != nil {
			dto.Types = toTypesDTO(types)
			dto.Untyped = max(0, c.Total-types.Accounted)
		}
		if !c.TypesSince.IsZero() {
			dto.TypesSince = &c.TypesSince
		}
		if r := c.ReSpec; r != nil {
			dto.ReSpec = &ReSpecDTO{Since: r.Since, Total: r.Total, Days: make([]ReSpecDayDTO, 0, len(r.Days))}
			for _, date := range slices.Sorted(maps.Keys(r.Days)) {
				d := r.Days[date]
				dto.ReSpec.Days = append(dto.ReSpec.Days, ReSpecDayDTO{Date: date, Total: d.Total, Gained: d.Gained, Silver: d.Silver})
			}
		}
		for _, date := range slices.Sorted(maps.Keys(c.Days)) {
			d := c.Days[date]
			day := FameDayDTO{
				Date: date, Total: d.Total, Gained: d.Gained, Away: d.Away,
				PvE: d.PvE, Gathering: d.Gathering, Crafting: d.Crafting, Fishing: d.Fishing + d.FishEaten,
				Types: toTypesDTO(d.Types),
			}
			if p, ok := c.Profiles[date]; ok && d.Types == nil { // older history
				day.Types = toTypesDTO(p.Types())
			}
			dto.Days = append(dto.Days, day)
		}
		for _, date := range slices.Sorted(maps.Keys(c.Profiles)) {
			p := c.Profiles[date]
			dto.Profiles = append(dto.Profiles, FameProfileDTO{
				Date:          date,
				ReadAt:        p.ReadAt,
				PvP:           p.PvP,
				PvE:           p.PvE,
				Gathering:     p.Gathering,
				Crafting:      p.Crafting,
				PlayersKilled: p.PlayersKilled,
			})
		}
		out.Characters = append(out.Characters, dto)
	}
	return out
}

var factionCities = map[handlers.Faction]string{
	handlers.FactionMartlock:     "Martlock",
	handlers.FactionBridgewatch:  "Bridgewatch",
	handlers.FactionLymhurst:     "Lymhurst",
	handlers.FactionFortSterling: "Fort Sterling",
	handlers.FactionThetford:     "Thetford",
	handlers.FactionCaerleon:     "Caerleon",
}

// The frontend names the points of the current faction the same for every city.
const (
	pointsFaction  handlers.PointKind = "faction_points"
	pointsStanding handlers.PointKind = "faction_standing"
)

func toPointsDTO(points map[handlers.PointKind]handlers.PointsHistory, faction handlers.Faction) map[handlers.PointKind]PointsDTO {
	names := map[handlers.PointKind]handlers.PointKind{
		handlers.PointsMight:     handlers.PointsMight,
		handlers.PointsFavor:     handlers.PointsFavor,
		handlers.PointsChallenge: handlers.PointsChallenge,
		handlers.PointsInfamy:    handlers.PointsInfamy,
	}
	for _, kind := range handlers.Standings {
		names[kind] = kind
	}
	if faction != "" {
		names[faction.Points()], names[faction.Standing()] = pointsFaction, pointsStanding
	}
	whole := func(total *int64) *float64 {
		if total == nil {
			return nil
		}
		return new(float64(*total) / 10000)
	}
	out := make(map[handlers.PointKind]PointsDTO, len(names))
	for kind, p := range points {
		name, shown := names[kind]
		if !shown {
			continue
		}
		dto := PointsDTO{Since: p.Since, Total: whole(p.Total), Days: make([]PointsDayDTO, 0, len(p.Days))}
		if p.Daily != nil {
			dto.Daily = &DailyPointsDTO{Day: p.Daily.Day, Points: float64(p.Daily.Points) / 10000, Checked: p.Daily.Checked}
		}
		for _, date := range slices.Sorted(maps.Keys(p.Days)) {
			d := p.Days[date]
			dto.Days = append(dto.Days, PointsDayDTO{Date: date, Total: whole(d.Total), Gained: float64(d.Gained) / 10000})
		}
		out[name] = dto
	}
	return out
}

func toTypesDTO(t *handlers.FameTypes) *FameTypesDTO {
	if t == nil {
		return nil
	}
	return &FameTypesDTO{PvP: t.PvP, PvE: t.PvE, Gathering: t.Gathering, Crafting: t.Crafting}
}
