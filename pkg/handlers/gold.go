package handlers

import "github.com/cantalupo555/albion-lens/pkg/photon"

// SetGoldPriceCallback chooses who is told what one gold costs in silver, which
// the game tells when the player opens the gold market or the Premium window.
func (h *AlbionHandler) SetGoldPriceCallback(seen func(silver int64)) {
	h.goldPrice.Store(&seen)
}

// handleGoldPrice reads the price to buy one gold, in FixPoint.
func (h *AlbionHandler) handleGoldPrice(returnCode int16, params photon.Params, key byte) {
	if returnCode != 0 || params == nil {
		return
	}
	silver := number(params, key) / 10000
	if seen := h.goldPrice.Load(); seen != nil && *seen != nil && silver > 0 {
		(*seen)(silver)
	}
}

// PremiumGold returns how much gold 30 days of Premium cost, or zero when the
// installed game did not tell.
func (h *AlbionHandler) PremiumGold() int64 { return h.premiumGold.Load() }
