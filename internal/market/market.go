// Package market asks the Albion Online Data Project, where players share what they see
// in the markets, for the prices of an item in each city.
package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gold"
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

const (
	timeout  = 10 * time.Second
	maxBytes = 1 << 20 // an item has about 10 KB

	// The service keeps its answers for some minutes, and refuses who asks too much.
	keepFor = 5 * time.Minute
	restFor = time.Minute // after it refused
	maxKept = 500

	// maxAhead is how much the clock of the computer may be behind.
	maxAhead = time.Hour
)

// BlackMarket is the place that buys only for the loot of mobs.
const BlackMarket = "Black Market"

// Places are where the prices are from, in the order that they are shown.
var Places = []string{
	"Bridgewatch", "Fort Sterling", "Lymhurst", "Martlock", "Thetford", "Caerleon", "Brecilien", BlackMarket,
}

// Offer is the best price of one side of a market, in silver, and when a player saw it.
type Offer struct {
	Silver int64
	At     time.Time
}

// Price is what an item of one quality costs in one place. An offer without silver is not
// known.
type Price struct {
	Place   string
	Quality int64
	Sell    Offer // the cheapest that someone sells it for
	Buy     Offer // the most that someone pays for it
}

type question struct {
	server serverdetect.ServerLocation
	item   string
}

type answer struct {
	prices []Price
	at     time.Time
}

// Market has the last answers. It is safe for concurrent use.
type Market struct {
	services map[serverdetect.ServerLocation]string
	client   *http.Client
	now      func() time.Time

	mu    sync.Mutex
	kept  map[question]answer
	asked map[question]chan struct{}                // closed once the answer came
	rest  map[serverdetect.ServerLocation]time.Time // until when nothing is asked, after too many questions
}

// New returns a market that has asked nothing yet.
func New() *Market { return NewAt(gold.Services()) }

// NewAt is like New, with other addresses for tests.
func NewAt(services map[serverdetect.ServerLocation]string) *Market {
	return &Market{
		services: services,
		client: &http.Client{
			Timeout: timeout,
			// The app must not contact any other address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:   time.Now,
		kept:  make(map[question]answer),
		asked: make(map[question]chan struct{}),
		rest:  make(map[serverdetect.ServerLocation]time.Time),
	}
}

var errTooMany = errors.New("the service had too many questions, try again in a few minutes")

// Of returns the known prices of an item, by its unique name, in all qualities. It sends
// only that name.
func (m *Market) Of(ctx context.Context, server serverdetect.ServerLocation, item string) ([]Price, error) {
	address, ok := m.services[server]
	if !ok || item == "" {
		return nil, fmt.Errorf("no prices for %q on %s", item, server)
	}
	q := question{server, item}
	m.mu.Lock()
	for {
		if known, ok := m.kept[q]; ok && m.now().Sub(known.at) < keepFor {
			m.mu.Unlock()
			return slices.Clone(known.prices), nil
		}
		answered, ok := m.asked[q]
		if !ok {
			break
		}
		// Who asked first may fail, and then this one asks.
		m.mu.Unlock()
		select {
		case <-answered:
		case <-ctx.Done():
			return nil, fmt.Errorf("could not get the prices: %w", ctx.Err())
		}
		m.mu.Lock()
	}
	if m.now().Before(m.rest[server]) {
		m.mu.Unlock()
		return nil, fmt.Errorf("could not get the prices: %w", errTooMany)
	}
	answered := make(chan struct{})
	m.asked[q] = answered
	m.mu.Unlock()

	prices, err := m.ask(ctx, address, item)

	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.asked, q)
	close(answered)
	if errors.Is(err, errTooMany) {
		m.rest[server] = m.now().Add(restFor)
	}
	if err != nil {
		return nil, fmt.Errorf("could not get the prices: %w", err)
	}
	m.keep(q, answer{prices, m.now()})
	return slices.Clone(prices), nil
}

// keep takes the place of the oldest answer when there are too many. An answer is renewed
// only when it is too old, and then the oldest one is too. The caller holds mu.
func (m *Market) keep(q question, a answer) {
	if len(m.kept) >= maxKept {
		var oldest question
		var at time.Time
		for other, kept := range m.kept {
			if oldest == (question{}) || kept.at.Before(at) {
				oldest, at = other, kept.at
			}
		}
		delete(m.kept, oldest)
	}
	m.kept[q] = a
}

func (m *Market) ask(ctx context.Context, address, item string) ([]Price, error) {
	// The client asks for a compressed answer by itself, which the service wants.
	target := address + "/api/v2/stats/prices/" + url.PathEscape(item) + ".json?qualities=1,2,3,4,5&locations=" +
		url.QueryEscape(strings.Join(Places, ","))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "albion-lens")
	response, err := m.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return nil, errTooMany
	default:
		return nil, fmt.Errorf("the answer was %s", response.Status)
	}
	var rows []struct {
		Item     string `json:"item_id"`
		City     string `json:"city"`
		Quality  int64  `json:"quality"`
		Sell     int64  `json:"sell_price_min"`
		SellDate string `json:"sell_price_min_date"` // in UTC, without saying so
		Buy      int64  `json:"buy_price_max"`
		BuyDate  string `json:"buy_price_max_date"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBytes)).Decode(&rows); err != nil {
		return nil, err
	}
	latest := m.now().Add(maxAhead)
	offer := func(silver int64, date string) Offer {
		at, err := time.Parse("2006-01-02T15:04:05", date)
		if err != nil || silver <= 0 || at.After(latest) {
			return Offer{}
		}
		return Offer{silver, at}
	}
	prices := make([]Price, 0, len(rows))
	for _, r := range rows {
		p := Price{Place: r.City, Quality: r.Quality, Sell: offer(r.Sell, r.SellDate), Buy: offer(r.Buy, r.BuyDate)}
		if r.Item == item && slices.Contains(Places, p.Place) && (p.Sell.Silver > 0 || p.Buy.Silver > 0) {
			prices = append(prices, p)
		}
	}
	slices.SortStableFunc(prices, func(a, b Price) int {
		return slices.Index(Places, a.Place) - slices.Index(Places, b.Place)
	})
	return prices, nil
}
