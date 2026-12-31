package gui

import (
	"cmp"
	"errors"
	"strings"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// PartyDTO carries the players of the party and what they wear.
type PartyDTO struct {
	Members []MemberGearDTO `json:"members"` // the local player first; empty without a party
	// Unknown tells that there is a party, but the game did not tell yet who is in it.
	Unknown bool   `json:"unknown"`
	Error   string `json:"error"` // always empty, like the pages that read files have it
}

// MemberGearDTO is what one player wears.
type MemberGearDTO struct {
	Name string `json:"name"` // empty until it is known
	Self bool   `json:"self"`
	// ItemPower is the average of the player when the game told it, at ItemPowerAt. It is 0
	// until then, and ItemPowerAt is not a time.
	ItemPower   int64     `json:"item_power"`
	ItemPowerAt time.Time `json:"item_power_at"`
	// Gear has the main hand, off hand, head, chest, shoes, bag, cape, mount, potion and
	// food. It is empty until the game described the player.
	Gear []GearItemDTO `json:"gear"`
}

// GearItemDTO is the item of one slot. Item is its unique name, empty for an empty slot,
// or "#" and a number when the game's files do not have it. Name is the one that players
// know.
type GearItemDTO struct {
	Item   string     `json:"item"`
	Name   string     `json:"name"`
	Spells []SpellDTO `json:"spells"` // empty until they are known, and where there is no choice
}

// SpellDTO is a spell that the player chose. Spell is its unique name, and Name the one
// that players know, or the unique one when the game has none.
type SpellDTO struct {
	Spell string `json:"spell"`
	Name  string `json:"name"`
}

// GetParty returns the players of the party and what they wear. The page asks for it
// while it is open, so it is not part of the snapshot.
func (s *Service) GetParty() (PartyDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return PartyDTO{}, errors.New("gui: session not started")
	}
	out := toPartyDTO(sess.PartyGear(), sess.ItemName)
	out.Unknown = sess.PartyUnknown()
	return out, nil
}

func toPartyDTO(members []handlers.MemberGear, itemName func(string) string) PartyDTO {
	out := PartyDTO{Members: make([]MemberGearDTO, 0, len(members))}
	for _, m := range members {
		dto := MemberGearDTO{
			Name: m.Name, Self: m.Self, ItemPower: int64(m.Power.Value), ItemPowerAt: m.Power.ReadAt,
			Gear: make([]GearItemDTO, 0, len(m.Items)),
		}
		for slot, item := range m.Items {
			name := ""
			if item != "" && !strings.HasPrefix(item, "#") {
				name = itemName(item)
			}
			gear := GearItemDTO{Item: item, Name: name, Spells: []SpellDTO{}}
			if slot < len(m.Spells) {
				for _, s := range m.Spells[slot] {
					gear.Spells = append(gear.Spells, SpellDTO{Spell: s.UniqueName, Name: cmp.Or(s.Name, s.UniqueName)})
				}
			}
			dto.Gear = append(dto.Gear, gear)
		}
		out.Members = append(out.Members, dto)
	}
	return out
}
