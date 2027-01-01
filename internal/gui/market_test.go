package gui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/market"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/items"
)

func TestSearchItems(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.SearchItems("bag", "", 0, -1); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if got, err := json.Marshal(must(svc.SearchItems("x", "", 0, -1))); err != nil || string(got) != `{"items":[],"more":false}` {
		t.Errorf("nothing found = %s, %v", got, err)
	}
	for i := range maxFoundItems {
		sess.found = append(sess.found, items.ItemInfo{UniqueName: fmt.Sprintf("T4_%d", i)})
	}
	got := must(svc.SearchItems("bag", "bags", 4, 1))
	if len(got.Items) != maxFoundItems || got.More || got.Items[1] != (FoundItemDTO{"T4_1", "item T4_1"}) {
		t.Errorf("found = %+v", got)
	}
	if want := (items.Query{Text: "bag", Category: "bags", Tier: 4, Enchantment: 1}); sess.searched != want {
		t.Errorf("searched %+v, want %+v", sess.searched, want)
	}
	sess.found = append(sess.found, items.ItemInfo{UniqueName: "T5_BAG"})
	if got := must(svc.SearchItems("bag", "", 0, -1)); len(got.Items) != maxFoundItems || !got.More {
		t.Errorf("%d items, more %v", len(got.Items), got.More)
	}
}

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
}

func TestGetMarketCategories(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	if _, err := svc.GetMarketCategories(); err == nil {
		t.Error("no error before the session exists")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	check := func(want string) {
		t.Helper()
		if got, err := json.Marshal(must(svc.GetMarketCategories())); err != nil || string(got) != want {
			t.Errorf("categories = %s, %v, want %s", got, err, want)
		}
	}
	check("[]")
	sess.categories = []gamedata.Category{{ID: "a", Name: "A", Subs: []gamedata.Category{{ID: "a/b", Name: "B"}}}}
	check(`[{"id":"a","name":"A","subs":[{"id":"a/b","name":"B","subs":[]}]}]`)
}
