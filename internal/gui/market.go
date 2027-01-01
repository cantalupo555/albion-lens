package gui

import (
	"errors"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/items"
)

// maxFoundItems bounds the items that one search returns.
const maxFoundItems = 60

// FoundItemDTO is an item that a search found.
type FoundItemDTO struct {
	Item string `json:"item"` // unique name
	Name string `json:"name"` // as players know it, with the tier
}

// FoundItemsDTO is the answer to a search. More tells that some were left out.
type FoundItemsDTO struct {
	Items []FoundItemDTO `json:"items"`
	More  bool           `json:"more"`
}

// CategoryDTO is a part of the menu of the market.
type CategoryDTO struct {
	ID   string        `json:"id"`
	Name string        `json:"name"`
	Subs []CategoryDTO `json:"subs"`
}

// GetMarketCategories returns the menu of the market, as the installed game has it.
func (s *Service) GetMarketCategories() ([]CategoryDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return nil, errors.New("gui: session not started")
	}
	return toCategoryDTOs(sess.MarketCategories()), nil
}

func toCategoryDTOs(categories []gamedata.Category) []CategoryDTO {
	dtos := make([]CategoryDTO, 0, len(categories))
	for _, c := range categories {
		dtos = append(dtos, CategoryDTO{ID: c.ID, Name: c.Name, Subs: toCategoryDTOs(c.Subs)})
	}
	return dtos
}

// SearchItems finds items of the market by the words of their name, in a category or, when
// it is empty, in all. tier 0 and a negative enchantment are for all.
func (s *Service) SearchItems(text, category string, tier, enchantment int) (FoundItemsDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return FoundItemsDTO{}, errors.New("gui: session not started")
	}
	found := sess.SearchItems(items.Query{Text: text, Category: category, Tier: tier, Enchantment: enchantment}, maxFoundItems+1)
	dto := FoundItemsDTO{Items: make([]FoundItemDTO, 0, len(found)), More: len(found) > maxFoundItems}
	for _, item := range found[:min(len(found), maxFoundItems)] {
		dto.Items = append(dto.Items, FoundItemDTO{Item: item.UniqueName, Name: sess.ItemName(item.UniqueName)})
	}
	return dto, nil
}
