package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/cantalupo555/albion-lens/internal/market"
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

	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		item := strings.TrimSuffix(path.Base(r.URL.Path), ".json")
		fmt.Fprintf(w, `[{"item_id":%q,"city":"Lymhurst","quality":1,"sell_price_min":%d,"sell_price_min_date":"2026-01-01T00:00:00"}]`, item, len(item))
	}))
	defer service.Close()
	m.market = market.NewAt(map[serverdetect.ServerLocation]string{serverdetect.ServerLocationAsia: service.URL})
	for _, item := range []string{"T4_BAG", "T5_CAPE"} {
		if got, err := m.MarketPrices(context.Background(), serverdetect.ServerLocationAsia, item); err != nil || len(got) != 1 || got[0].Sell.Silver != int64(len(item)) {
			t.Errorf("%s = %+v, %v", item, got, err)
		}
	}
}
