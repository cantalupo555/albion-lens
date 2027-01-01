package session

import (
	"context"

	"github.com/cantalupo555/albion-lens/internal/market"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

// MarketPrices asks the Albion Online Data Project what an item costs in each city of a
// server. It only runs when the user looks for an item.
func (m *Manager) MarketPrices(ctx context.Context, server serverdetect.ServerLocation, item string) ([]market.Price, error) {
	return m.market.Of(ctx, server, item)
}
