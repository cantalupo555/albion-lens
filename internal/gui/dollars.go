package gui

// premiumUSD is the price of 30 days of Premium in the shop of the game, in US
// dollars, seen on 2027-01-01. The game does not tell it.
const premiumUSD = 14.95

// DollarsDTO has what it takes to tell how many dollars some silver would cost in
// the shop: 30 days of Premium cost dollars there, or gold in the game, and gold
// has a price in silver.
type DollarsDTO struct {
	PremiumUSD    float64 `json:"premium_usd"`
	PremiumSilver int64   `json:"premium_silver"`
	GoldPrice     int64   `json:"gold_price"` // of one gold, in silver
	SeenAt        string  `json:"seen_at"`    // when it had that price, in RFC 3339
}

// SetDollars chooses whether the page shows dollars, for which the app asks for the
// gold price of the server in use. Without it nothing is asked.
func (s *Service) SetDollars(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dollars = on
	if s.session != nil {
		s.session.SetAskGoldPrice(on)
	}
}
