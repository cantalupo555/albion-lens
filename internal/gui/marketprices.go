package gui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

// OfferDTO is the best price of one side of a market, in silver, and when a player saw it.
type OfferDTO struct {
	Silver int64     `json:"silver"`
	At     time.Time `json:"at"`
}

// MarketPriceDTO is what an item of one quality costs in one place. An offer that is not
// known is null.
type MarketPriceDTO struct {
	Place   string    `json:"place"`
	Quality int64     `json:"quality"`
	Sell    *OfferDTO `json:"sell"` // the cheapest that someone sells it for
	Buy     *OfferDTO `json:"buy"`  // the most that someone pays for it
}

// GetMarketPrices returns what an item costs in each city of a server, by the name of the
// server as players know it.
func (s *Service) GetMarketPrices(ctx context.Context, server, item string) ([]MarketPriceDTO, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return nil, errors.New("gui: session not started")
	}
	location := serverdetect.ServerLocationUnknown
	for _, l := range []serverdetect.ServerLocation{
		serverdetect.ServerLocationAmerica, serverdetect.ServerLocationEurope, serverdetect.ServerLocationAsia,
	} {
		if l.String() == server {
			location = l
		}
	}
	if !location.IsKnown() {
		return nil, fmt.Errorf("gui: no server %q", server)
	}
	prices, err := sess.MarketPrices(ctx, location, item)
	if err != nil {
		return nil, err
	}
	offer := func(silver int64, at time.Time) *OfferDTO {
		if silver <= 0 {
			return nil
		}
		return &OfferDTO{Silver: silver, At: at}
	}
	dtos := make([]MarketPriceDTO, 0, len(prices))
	for _, p := range prices {
		dtos = append(dtos, MarketPriceDTO{
			Place: p.Place, Quality: p.Quality,
			Sell: offer(p.Sell.Silver, p.Sell.At), Buy: offer(p.Buy.Silver, p.Buy.At),
		})
	}
	return dtos, nil
}
