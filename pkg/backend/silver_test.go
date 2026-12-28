package backend

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/cantalupo555/albion-lens/pkg/events"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// The game went quiet right after the silver, so no event says that its source
// will not come.
func TestSilverIsReportedWhenTheGameGoesQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New()
		s.handler = handlers.NewAlbionHandler()
		s.handler.SetEventCallback(func(kind, _ string, _ any) { s.emitEvent(GameEvent{Type: EventType(kind)}) })
		s.running = true
		s.wg.Add(1)
		go s.statsUpdater()
		defer s.Stop()

		time.Sleep(500 * time.Millisecond)
		s.handler.OnEvent(0, photon.MapParams{
			0: int32(109), 2: "Hero", 3: true, 5: int32(920000),
			events.ParamEventCode: int16(events.EventOtherGrabbedLoot),
		})
		if got := len(s.Events); got != 0 {
			t.Errorf("%d events before the wait, want none", got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := len(s.Events); got != 1 {
			t.Errorf("%d events after the wait, want the silver", got)
		}
	})
}
