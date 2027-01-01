package session

import (
	"context"
	"errors"
	"testing"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

func TestMarketPrices(t *testing.T) {
	m := New(Options{})
	if _, err := m.MarketPrices(context.Background(), serverdetect.ServerLocationUnknown, "T4_BAG"); err == nil {
		t.Error("no error for an unknown server")
	}
	ctx, cancel := context.WithCancel(context.Background()) // so that nothing is asked
	cancel()
	if _, err := m.MarketPrices(ctx, serverdetect.ServerLocationAmerica, "T4_BAG"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
}
