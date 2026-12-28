package handlers

import "github.com/cantalupo555/albion-lens/pkg/photon"

// Balance is what the local player has, in whole silver and gold.
type Balance struct {
	Silver int64
	Gold   int64
}

// Balance returns what the local player has. It reports false until the game
// told, which it does when a map loads and when the silver changes.
func (h *AlbionHandler) Balance() (Balance, bool) {
	if b := h.balance.Load(); b != nil {
		return *b, true
	}
	return Balance{}, false
}

// updateBalance reads the silver and the gold from two parameters, in FixPoint.
// The game leaves out a value of zero, so one of them is enough.
func (h *AlbionHandler) updateBalance(params photon.Params, silver, gold byte) {
	if params == nil {
		return
	}
	_, hasSilver := params.GetAny(silver)
	_, hasGold := params.GetAny(gold)
	if hasSilver || hasGold {
		h.balance.Store(&Balance{Silver: number(params, silver) / 10000, Gold: number(params, gold) / 10000})
	}
}
