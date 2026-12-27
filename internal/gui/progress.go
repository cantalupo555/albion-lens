package gui

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/internal/session"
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
}

// FameDayDTO is the total fame of one day, a local date like "2026-12-27".
type FameDayDTO struct {
	Date   string `json:"date"`
	Total  int64  `json:"total"`
	Gained int64  `json:"gained"`
	Away   int64  `json:"away"`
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
	return toProgressDTO(characters, err), nil
}

func toProgressDTO(characters []session.Character, err error) ProgressDTO {
	out := ProgressDTO{Characters: make([]CharacterDTO, 0, len(characters))}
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
		}
		for _, date := range slices.Sorted(maps.Keys(c.Days)) {
			d := c.Days[date]
			dto.Days = append(dto.Days, FameDayDTO{Date: date, Total: d.Total, Gained: d.Gained, Away: d.Away})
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
