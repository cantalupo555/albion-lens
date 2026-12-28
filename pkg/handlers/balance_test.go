package handlers

import (
	"testing"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The values are those of a real recording.
func TestBalance(t *testing.T) {
	h := NewAlbionHandler()
	check := func(silver, gold int64) {
		t.Helper()
		if got, ok := h.Balance(); !ok || got != (Balance{silver, gold}) {
			t.Errorf("balance = %+v, %v; want %d and %d", got, ok, silver, gold)
		}
	}
	unknown := func(when string) {
		t.Helper()
		if got, ok := h.Balance(); ok {
			t.Errorf("balance %s = %+v, want none", when, got)
		}
	}
	unknown("before the game told")
	h.OnEvent(byte(events.EventUpdateMoney), nil)
	sendEvent(h, events.EventUpdateMoney, photon.MapParams{0: int32(109)})
	unknown("without values")

	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero", 33: int64(39734829271), 34: int32(1500000)})
	check(3973482, 150)
	sendEvent(h, events.EventUpdateMoney, photon.MapParams{0: int32(109), 1: int64(39736212646), 2: int32(1500000)})
	check(3973621, 150)
	sendEvent(h, events.EventUpdateMoney, photon.MapParams{0: int32(109), 1: int64(39602172321)})
	check(3960217, 0)
	sendEvent(h, events.EventUpdateMoney, photon.MapParams{0: int32(109), 2: int32(1500000)})
	check(0, 150)

	// It stays until the game tells another one, or another character plays.
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Hero"})
	check(0, 150)
	h.OnResponse(events.OperationJoin, 0, "", photon.MapParams{2: "Other"})
	unknown("of another character")
}
