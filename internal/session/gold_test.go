package session

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gold"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

func TestManagerGoldPrice(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	folder := filepath.Join(root, "albion-lens")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, serverHintFile), []byte("Europe"), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		// Older than what the game tells below.
		fmt.Fprintf(w, `[{"price":10040,"timestamp":%q}]`, time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04:05"))
	}))
	defer service.Close()

	start := func() *Manager {
		m := New(Options{BackendOptions: []backend.Option{backend.WithDevice("albion-lens-nonexistent-device")}})
		m.gold = gold.NewAt(map[serverdetect.ServerLocation]string{serverdetect.ServerLocationEurope: service.URL})
		m.startService = func() error {
			_ = m.Service().Start()
			return nil
		}
		if err := m.Start(); err != nil {
			t.Fatal(err)
		}
		return m
	}
	price := func(m *Manager) int64 {
		got, _ := m.GoldPrice()
		return got.Silver
	}

	m := start()
	time.Sleep(goldPollInterval + 500*time.Millisecond)
	if asked.Load() != 0 || price(m) != 0 {
		t.Errorf("asked %d times without being told to", asked.Load())
	}
	m.SetAskGoldPrice(true)
	for end := time.Now().Add(3 * goldPollInterval); price(m) == 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if asked.Load() != 1 || price(m) != 10040 {
		t.Errorf("asked %d times, price %d; want once and 10040", asked.Load(), price(m))
	}
	m.Service().Handler().OnResponse(1, 0, "", photon.MapParams{0: int64(98870000), 253: int16(248)})
	if got := price(m); got != 9887 {
		t.Errorf("price %d, want the 9887 of the game", got)
	}
	m.Stop()

	m = start()
	defer m.Stop()
	if got := price(m); got != 9887 {
		t.Errorf("price %d in the next run, want 9887", got)
	}
}
