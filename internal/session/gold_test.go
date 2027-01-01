package session

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	m.SetAskGoldPrice(true)
	m.SetAskGoldPrice(false)
	time.Sleep(goldPollInterval + 500*time.Millisecond)
	if asked.Load() != 0 || price(m) != 0 {
		t.Errorf("asked %d times while it is off", asked.Load())
	}
	m.SetAskGoldPrice(true)
	for end := time.Now().Add(3 * goldPollInterval); price(m) == 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if asked.Load() != 1 || price(m) != 10040 {
		t.Errorf("asked %d times, price %d; want once and 10040", asked.Load(), price(m))
	}
	// Written while it runs, since the app may not get to close.
	var kept []byte
	for end := time.Now().Add(goldPollInterval); !strings.Contains(string(kept), "10040") && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
		kept, _ = os.ReadFile(filepath.Join(folder, goldPricesFile))
	}
	if !strings.Contains(string(kept), "10040") {
		t.Errorf("the file has %q", kept)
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

func TestManagerWarnsAboutTheGoldPrices(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	path := filepath.Join(root, "albion-lens", goldPricesFile)
	// A folder in the place of the file can be neither read nor replaced.
	if err := os.MkdirAll(filepath.Join(path, "full"), 0o755); err != nil {
		t.Fatal(err)
	}
	var notes []string
	m := New(Options{Notify: func(level, message string) { notes = append(notes, level+": "+message) }})
	m.hint = serverdetect.ServerLocationEurope
	m.loadGoldPrices()
	m.seeGoldPrice(9887)
	m.saveGoldPrices()
	if len(notes) != 2 || !strings.HasPrefix(notes[0], "warning: Warning: could not load") || !strings.HasPrefix(notes[1], "warning: Warning: could not save") {
		t.Errorf("notes = %q", notes)
	}
}

func TestManagerGoldPriceOfTheDetectedServer(t *testing.T) {
	now := time.Now()
	detector := serverdetect.NewDetector(serverdetect.WithNowFunc(func() time.Time { return now }))
	m := New(Options{})
	m.Service().SetDetectorForTest(detector)
	m.seeGoldPrice(1)
	if got, ok := m.GoldPrice(); ok {
		t.Errorf("price %+v without a server", got)
	}
	for range 2 {
		detector.DetectFromIP(net.ParseIP("5.45.187.1"))
		now = now.Add(time.Minute)
	}
	m.seeGoldPrice(15176)
	if got, ok := m.gold.Of(serverdetect.ServerLocationAsia); !ok || got.Silver != 15176 {
		t.Errorf("price of Asia = %+v, %v", got, ok)
	}
	if got, _ := m.GoldPrice(); got.Silver != 15176 {
		t.Errorf("price %+v, want the one of Asia", got)
	}
}

// Closing the app must not wait for an answer.
func TestManagerStopsWhileAsking(t *testing.T) {
	asked, done := make(chan struct{}), make(chan struct{})
	service := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(asked)
		<-done
	}))
	defer service.Close()
	defer close(done)
	m := New(Options{})
	m.hint = serverdetect.ServerLocationEurope
	m.gold = gold.NewAt(map[serverdetect.ServerLocation]string{serverdetect.ServerLocationEurope: service.URL})
	m.SetAskGoldPrice(true)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { m.trackGold(ctx); close(stopped) }()
	<-asked
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Error("still waiting for the answer")
	}
}
