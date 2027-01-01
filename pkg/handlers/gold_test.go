package handlers

import (
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The values are those of a real recording, in which the game showed 9,887.
func TestGoldPrice(t *testing.T) {
	h := NewAlbionHandler()
	market := photon.MapParams{0: int64(98870000), 1: int64(2690600000), 2: int64(98790000), 3: int64(59190000), 253: int16(248)}
	premium := photon.MapParams{0: int64(370762500000), 1: int64(98870000), 253: int16(240)}
	h.OnResponse(1, 0, "", market) // must not panic without a callback

	var seen []int64
	h.SetGoldPriceCallback(func(silver int64) { seen = append(seen, silver) })
	for name, tc := range map[string]struct {
		code   int16
		params photon.MapParams
		want   int64
	}{
		"market":     {0, market, 9887},
		"premium":    {0, premium, 9887},
		"refused":    {1, market, 0},
		"no price":   {0, photon.MapParams{253: int16(248)}, 0},
		"price of 0": {0, photon.MapParams{1: int64(0), 253: int16(240)}, 0},
		"to sell":    {0, photon.MapParams{0: int64(98790000), 1: int64(98790000), 253: int16(242)}, 0},
	} {
		seen = nil
		h.OnResponse(1, tc.code, "", tc.params)
		if got := len(seen); got > 1 || (got == 1) != (tc.want > 0) || got == 1 && seen[0] != tc.want {
			t.Errorf("%s: seen %v, want %d", name, seen, tc.want)
		}
	}
	h.OnResponse(events.OperationGoldMarket, 0, "", nil) // must not panic
	seen = nil
	h.SetGoldPriceCallback(nil)
	h.OnResponse(1, 0, "", market) // neither
	if len(seen) != 0 {
		t.Errorf("seen %v after the callback was removed", seen)
	}
}
