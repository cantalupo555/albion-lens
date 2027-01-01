package gui

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// ChestKindDTO tells the chests of a dungeon run apart.
type ChestKindDTO struct {
	Name   string `json:"name"`   // that players know
	Rarity string `json:"rarity"` // empty when it is not known
	Boss   bool   `json:"boss"`
}

// ChestCountDTO is how many chests of one kind the player opened in a run.
type ChestCountDTO struct {
	ChestKindDTO
	Count int `json:"count"`
}

// RunChestDTO is one chest that the player opened, with what they took from it.
type RunChestDTO struct {
	ChestKindDTO
	OpenedAt time.Time    `json:"opened_at"`
	Items    []RunItemDTO `json:"items"` // never null, the most valuable first
}

// RunItemDTO is what the player took of one item.
type RunItemDTO struct {
	Item     string `json:"item"`
	ItemName string `json:"item_name"`
	Quality  int64  `json:"quality"` // from 1 on, 0 for items without one
	Amount   int64  `json:"amount"`
	Value    int64  `json:"value"` // of all, in silver
	Valued   bool   `json:"valued"`
	// BlackMarket is like Value, for a sale on the Black Market, 0 when it is not known.
	BlackMarket int64 `json:"black_market"`
}

var rarities = []string{"Common", "Uncommon", "Rare", "Legendary"}

func toChestKindDTO(c handlers.RunChest, sourceName func(string) string) ChestKindDTO {
	kind := ChestKindDTO{Name: sourceName(c.Name), Boss: c.Boss()}
	if c.Rarity >= 0 && c.Rarity < len(rarities) {
		kind.Rarity = rarities[c.Rarity]
	}
	return kind
}

// countChests has the kinds in the order that the first of each was opened.
func countChests(chests []handlers.RunChest, sourceName func(string) string) []ChestCountDTO {
	counts := []ChestCountDTO{}
	for _, c := range chests {
		kind := toChestKindDTO(c, sourceName)
		i := slices.IndexFunc(counts, func(c ChestCountDTO) bool { return c.ChestKindDTO == kind })
		if i < 0 {
			i = len(counts)
			counts = append(counts, ChestCountDTO{ChestKindDTO: kind})
		}
		counts[i].Count++
	}
	return counts
}

// GetRunChests returns the chests of the dungeon run that began at that time. The page
// asks for them when the player wants to see them, so the snapshot only has the counts.
func (s *Service) GetRunChests(entered time.Time) ([]RunChestDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return nil, errors.New("gui: session not started")
	}
	return toRunChestDTOs(sess.RunChests(entered), sess.ItemName, sess.SourceName), nil
}

func toRunChestDTOs(chests []handlers.RunChest, itemName, sourceName func(string) string) []RunChestDTO {
	out := make([]RunChestDTO, 0, len(chests))
	for _, c := range chests {
		dto := RunChestDTO{ChestKindDTO: toChestKindDTO(c, sourceName), OpenedAt: c.OpenedAt, Items: []RunItemDTO{}}
		for _, item := range c.Items {
			dto.Items = append(dto.Items, RunItemDTO{
				Item: item.Item, ItemName: itemName(item.Item), Quality: item.Quality,
				Amount: item.Amount, Value: item.Value / 10000, Valued: item.Value > 0,
				BlackMarket: item.BlackMarket / 10000,
			})
		}
		slices.SortStableFunc(dto.Items, func(a, b RunItemDTO) int { return cmp.Compare(b.Value, a.Value) })
		out = append(out, dto)
	}
	return out
}
