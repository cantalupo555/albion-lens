package session

import (
	"context"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gold"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/storage"
)

// goldPricesFile has the prices of all servers, so it is not in the folder of one.
const goldPricesFile = "gold-prices.json"

// goldPollInterval is how often to look whether it is time to ask for a price.
const goldPollInterval = 2 * time.Second

// SetAskGoldPrice chooses whether to ask the Albion Online Data Project for the
// gold price of the server in use. It is off at first. What the game tells is kept
// either way.
func (m *Manager) SetAskGoldPrice(on bool) { m.askGold.Store(on) }

// GoldPrice returns the last gold price of the server in use, or false without one.
func (m *Manager) GoldPrice() (gold.Price, bool) { return m.gold.Of(m.server()) }

// server returns the server in use, which the user may have fixed with a hint.
func (m *Manager) server() serverdetect.ServerLocation {
	m.mu.RLock()
	hint, svc := m.hint, m.svc
	m.mu.RUnlock()
	if hint.IsKnown() {
		return hint
	}
	return svc.CurrentServer()
}

func (m *Manager) loadGoldPrices() {
	path, err := storage.DataFile(goldPricesFile)
	if err == nil {
		err = m.gold.Load(path)
	}
	if err != nil {
		m.warnf("Warning: could not load the gold prices: %v", err)
	}
}

// seeGoldPrice keeps the price that the game told.
func (m *Manager) seeGoldPrice(silver int64) {
	if err := m.gold.Set(m.server(), gold.Price{Silver: silver, At: time.Now()}); err != nil {
		m.warnf("Warning: could not save the gold price: %v", err)
	}
}

// trackGold keeps the gold price up to date until ctx is cancelled. It says nothing
// when that fails, as without internet: the last price shows how old it is.
func (m *Manager) trackGold(ctx context.Context) {
	ticker := time.NewTicker(goldPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if m.askGold.Load() {
				_ = m.gold.Refresh(ctx, m.server())
			}
		}
	}
}
