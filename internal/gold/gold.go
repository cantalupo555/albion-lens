// Package gold keeps what one gold costs in silver on each server. The game tells
// it when the player opens the gold market or the Premium window, and the Albion
// Online Data Project, where players share it, tells it every hour.
package gold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/internal/storage"
)

const (
	timeout  = 10 * time.Second
	maxBytes = 1 << 16 // the answer has about 50 bytes

	// The service has a new price every hour, and refuses who asks too much.
	askEvery   = time.Hour
	retryAfter = 10 * time.Minute

	// maxAhead is how much the clock of the computer may be behind.
	maxAhead = time.Hour
)

var services = map[serverdetect.ServerLocation]string{
	serverdetect.ServerLocationAmerica: "https://west.albion-online-data.com",
	serverdetect.ServerLocationEurope:  "https://europe.albion-online-data.com",
	serverdetect.ServerLocationAsia:    "https://east.albion-online-data.com",
}

// Services returns the address of the Albion Online Data Project for each server.
func Services() map[serverdetect.ServerLocation]string { return maps.Clone(services) }

// Price is what one gold cost at some moment.
type Price struct {
	Silver int64     `json:"silver"`
	At     time.Time `json:"at"`
}

// valid leaves out the ones without a time by being newer than none, so the caller must
// compare it with the known one.
func (p Price) valid(now time.Time) bool {
	return p.Silver > 0 && p.At.Before(now.Add(maxAhead))
}

// Prices has the last price of each server. It is safe for concurrent use.
type Prices struct {
	services map[serverdetect.ServerLocation]string
	client   *http.Client
	now      func() time.Time

	mu    sync.Mutex
	path  string // empty when nothing is kept
	known map[string]Price
	dirty bool                                      // known has a price that is not in path
	next  map[serverdetect.ServerLocation]time.Time // when the service may be asked again
}

// New returns no prices. Load reads the ones of the last time.
func New() *Prices { return NewAt(services) }

// NewAt is like New, with other addresses for tests.
func NewAt(services map[serverdetect.ServerLocation]string) *Prices {
	return &Prices{
		services: services,
		client: &http.Client{
			Timeout: timeout,
			// The app must not contact any other address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:   time.Now,
		known: make(map[string]Price),
		next:  make(map[serverdetect.ServerLocation]time.Time),
	}
}

// Load reads the prices kept in path, and keeps the next ones there.
func (p *Prices) Load(path string) error {
	kept, err := storage.Load[map[string]Price](path)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path = path
	for server, price := range kept {
		if price.valid(p.now()) && price.At.After(p.known[server].At) {
			p.known[server] = price
		}
	}
	return err
}

// Of returns the last price of a server, or false without one.
func (p *Prices) Of(server serverdetect.ServerLocation) (Price, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	price, ok := p.known[server.DirName()]
	return price, ok && server.IsKnown()
}

// Set takes a price, unless a newer one is known. It writes nothing, so the capture
// may call it: Save does that.
func (p *Prices) Set(server serverdetect.ServerLocation, price Price) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !server.IsKnown() || !price.valid(p.now()) || !price.At.After(p.known[server.DirName()].At) {
		return
	}
	p.known[server.DirName()] = price
	p.dirty = true
}

// Save writes the prices that came since the last time. After a failure the next price
// tries again.
func (p *Prices) Save() error {
	p.mu.Lock()
	path, known, dirty := p.path, maps.Clone(p.known), p.dirty
	p.dirty = false
	p.mu.Unlock()
	if path == "" || !dirty {
		return nil
	}
	return storage.Save(path, known)
}

// Refresh asks the service for the price of a server when it is time to. It sends
// nothing about the player.
func (p *Prices) Refresh(ctx context.Context, server serverdetect.ServerLocation) error {
	address, ok := p.services[server]
	if !ok {
		return nil
	}
	p.mu.Lock()
	now := p.now()
	if now.Before(p.next[server]) {
		p.mu.Unlock()
		return nil
	}
	p.next[server] = now.Add(retryAfter)
	p.mu.Unlock()

	price, err := p.ask(ctx, address)
	if err != nil {
		return fmt.Errorf("could not get the gold price: %w", err)
	}
	p.mu.Lock()
	p.next[server] = now.Add(askEvery)
	p.mu.Unlock()
	p.Set(server, price)
	return nil
}

func (p *Prices) ask(ctx context.Context, address string) (Price, error) {
	// The client asks for a compressed answer by itself, which the service wants.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/api/v2/stats/gold.json?count=1", nil)
	if err != nil {
		return Price{}, err
	}
	request.Header.Set("User-Agent", "albion-lens")
	response, err := p.client.Do(request)
	if err != nil {
		return Price{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Price{}, fmt.Errorf("the answer was %s", response.Status)
	}
	var prices []struct {
		Price     int64  `json:"price"`
		Timestamp string `json:"timestamp"` // in UTC, without saying so
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBytes)).Decode(&prices); err != nil {
		return Price{}, err
	}
	if len(prices) == 0 {
		return Price{}, errors.New("the answer had no price")
	}
	at, err := time.Parse("2006-01-02T15:04:05", prices[0].Timestamp)
	if err != nil {
		return Price{}, err
	}
	price := Price{Silver: prices[0].Price, At: at}
	if !price.valid(p.now()) {
		return Price{}, fmt.Errorf("unexpected price %d of %s", price.Silver, prices[0].Timestamp)
	}
	return price, nil
}
