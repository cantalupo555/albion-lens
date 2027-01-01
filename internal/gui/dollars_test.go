package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func TestSetDollars(t *testing.T) {
	sess := newFakeSession(new([]string))
	svc, _, _ := newTestService(t, sess)
	svc.SetDollars(true) // the page may be faster than the session
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()
	if !sess.askGold {
		t.Error("the choice from before the start was lost")
	}
	if svc.SetDollars(false); sess.askGold {
		t.Error("the choice did not reach the session")
	}
}

// The values are those of the game on 2027-01-01.
func TestSnapshotDollars(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	if err := os.MkdirAll(filepath.Join(root, "albion-lens"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "albion-lens", "server-hint.txt"), []byte("Americas"), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr := session.New(session.Options{
		BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device-xyz")},
	})
	handle := NewManagerHandle(mgr)
	dollars := func() *DollarsDTO { return handle.Source().Snapshot().Dollars }
	if got := dollars(); got != nil {
		t.Errorf("dollars before the start = %+v", got)
	}
	_ = handle.Start() // capture fails, but the handler is there
	h := mgr.Service().Handler()
	h.LoadGameData(&gamedata.Data{PremiumGold: 3750})
	if got := dollars(); got != nil {
		t.Errorf("dollars without a gold price = %+v", got)
	}
	h.OnResponse(1, 0, "", photon.MapParams{0: int64(98870000), 253: int16(248)})
	got := dollars()
	if got == nil || got.PremiumUSD != 14.95 || got.PremiumSilver != 37076250 || got.GoldPrice != 9887 {
		t.Fatalf("dollars = %+v", got)
	}
	if at, err := time.Parse(time.RFC3339, got.SeenAt); err != nil || time.Since(at) > time.Minute {
		t.Errorf("seen at %q, %v", got.SeenAt, err)
	}
	h.LoadGameData(&gamedata.Data{})
	if got := dollars(); got != nil {
		t.Errorf("dollars without the price of Premium = %+v", got)
	}
}
