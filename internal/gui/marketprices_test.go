package gui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/market"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/session"
)

func TestGetMarketPrices(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	ctx := context.Background()
	if _, err := svc.GetMarketPrices(ctx, "Europe", "T4_BAG"); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	sess.prices = []market.Price{
		{Place: "Lymhurst", Quality: 2, Sell: market.Offer{Silver: 30, At: at}},
		{Place: "Black Market", Quality: 1, Buy: market.Offer{Silver: 40, At: at}},
	}
	want := `[{"place":"Lymhurst","quality":2,"sell":{"silver":30,"at":"2027-01-01T12:00:00Z"},"buy":null},` +
		`{"place":"Black Market","quality":1,"sell":null,"buy":{"silver":40,"at":"2027-01-01T12:00:00Z"}}]`
	for _, server := range []string{"Americas", "Europe", "Asia"} {
		got, err := json.Marshal(must(svc.GetMarketPrices(ctx, server, "T4_BAG")))
		if err != nil || string(got) != want || sess.pricesOf != server+" T4_BAG" {
			t.Errorf("prices of %q = %s, %v", sess.pricesOf, got, err)
		}
	}
	sess.prices = nil
	if must(svc.GetMarketPrices(ctx, "Asia", "T4_BAG")) == nil {
		t.Error("null without prices")
	}
	if _, err := svc.GetMarketPrices(ctx, "Unknown", "T4_BAG"); err == nil {
		t.Error("no error for an unknown server")
	}
	sess.pricesErr = errors.New("offline")
	if _, err := svc.GetMarketPrices(ctx, "Asia", "T4_BAG"); !errors.Is(err, sess.pricesErr) {
		t.Errorf("error = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.GetMarketPrices(cancelled, "Asia", "T4_BAG"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
	// The real session must get all of it too. Cancelled, it asks nothing.
	handle := NewManagerHandle(session.New(session.Options{}))
	if _, err := handle.MarketPrices(cancelled, serverdetect.ServerLocationAsia, "T4_BAG"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled in the session = %v", err)
	}
	if _, err := handle.MarketPrices(ctx, serverdetect.ServerLocationUnknown, "T4_BAG"); err == nil || !strings.Contains(err.Error(), "T4_BAG") {
		t.Errorf("unknown server in the session = %v", err)
	}
}
