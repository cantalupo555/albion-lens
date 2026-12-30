package gui

import (
	"errors"

	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// DamageDTO carries the damage meter: the local player and the party since the last
// reset, the most damage first.
type DamageDTO struct {
	Fighters []FighterDTO `json:"fighters"`
	Error    string       `json:"error"` // always empty, like the pages that read files have it
}

// FighterDTO is what one player did.
type FighterDTO struct {
	Name        string `json:"name"` // empty until it is known
	Self        bool   `json:"self"`
	Damage      int64  `json:"damage"`
	Healing     int64  `json:"healing"`
	Overhealing int64  `json:"overhealing"`
	CombatMs    int64  `json:"combat_ms"`
	// DPS and HPS are per second of combat, 0 without any.
	DPS int64 `json:"dps"`
	HPS int64 `json:"hps"`
	// Weapon is the unique name of the item, empty until it is known, and WeaponName the
	// one that players know.
	Weapon     string `json:"weapon"`
	WeaponName string `json:"weapon_name"`
}

// GetDamage returns the damage meter. The page asks for it while it is open, so it is
// not part of the snapshot.
func (s *Service) GetDamage() (DamageDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return DamageDTO{}, errors.New("gui: session not started")
	}
	return toDamageDTO(sess.Fighters(), sess.ItemName), nil
}

// ResetDamage starts the damage meter from zero.
func (s *Service) ResetDamage() error {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return errors.New("gui: session not started")
	}
	sess.ResetFighters()
	return nil
}

// SetDamageResetOnMap chooses whether each map change starts the damage meter from zero.
func (s *Service) SetDamageResetOnMap(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.damagePerMap = on
	if s.session != nil {
		s.session.SetDamageResetOnMap(on)
	}
}

func toDamageDTO(fighters []handlers.Fighter, itemName func(string) string) DamageDTO {
	out := DamageDTO{Fighters: make([]FighterDTO, 0, len(fighters))}
	for _, f := range fighters {
		// Less than a second would only tell how hard the first hit was.
		perSecond := func(n int64) int64 {
			if f.Combat <= 0 {
				return 0
			}
			return int64(float64(n)/max(1, f.Combat.Seconds()) + 0.5)
		}
		weapon, weaponName := "", ""
		if f.Weapon != "" && f.Weapon[0] != '#' { // a number is an item that the files do not have
			weapon, weaponName = f.Weapon, itemName(f.Weapon)
		}
		out.Fighters = append(out.Fighters, FighterDTO{
			Name: f.Name, Self: f.Self, Damage: f.Damage, Healing: f.Healing, Overhealing: f.Overhealing,
			CombatMs: f.Combat.Milliseconds(), DPS: perSecond(f.Damage), HPS: perSecond(f.Healing),
			Weapon: weapon, WeaponName: weaponName,
		})
	}
	return out
}
