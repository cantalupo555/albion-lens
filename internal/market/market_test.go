package market

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

const america = serverdetect.ServerLocationAmerica

var noon = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// service is a server that answers as the test wants, and what it was asked.
type service struct {
	mu     sync.Mutex
	asked  []*http.Request
	answer http.HandlerFunc
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.asked = append(s.asked, r)
	answer := s.answer
	s.mu.Unlock()
	answer(w, r)
}

func (s *service) answers(answer http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = answer
}

func (s *service) requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

// serve returns a market that answer serves, and its clock.
func serve(t *testing.T, answer http.HandlerFunc) (*Market, *service, *time.Time) {
	t.Helper()
	s, now := &service{answer: answer}, noon
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	m := NewAt(map[serverdetect.ServerLocation]string{america: server.URL})
	m.now = func() time.Time { return now }
	return m, s, &now
}

func row(item, city string, quality, sell int, sellDate string, buy int, buyDate string) string {
	return fmt.Sprintf(`{"item_id":%q,"city":%q,"quality":%d,"sell_price_min":%d,"sell_price_min_date":%q,"buy_price_max":%d,"buy_price_max_date":%q}`,
		item, city, quality, sell, sellDate, buy, buyDate)
}

func TestPrices(t *testing.T) {
	const at, never = "2027-01-01T11:00:00", "0001-01-01T00:00:00"
	m, asked, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "[%s]", strings.Join([]string{
			row("T4_BAG@1", "Black Market", 1, 0, never, 70, at),
			row("T4_BAG@1", "Caerleon", 1, 0, never, 0, never),
			row("T4_BAG@1", "Lymhurst", 1, 30, at, 20, "2027-01-01T12:59:00"),
			row("T4_BAG@1", "Lymhurst", 2, 31, at, 20, "2027-01-01T13:01:00"), // in the future
			row("T4_BAG@1", "Nowhere", 1, 5, at, 5, at),
			row("T5_BAG", "Lymhurst", 1, 5, at, 5, at),
			row("T4_BAG@1", "Martlock", 1, 9, "soon", 0, never),
		}, ","))
	})
	got, err := m.Of(context.Background(), america, "T4_BAG@1")
	seen := noon.Add(-time.Hour)
	want := []Price{
		{Place: "Lymhurst", Quality: 1, Sell: Offer{30, seen}, Buy: Offer{20, noon.Add(59 * time.Minute)}},
		{Place: "Lymhurst", Quality: 2, Sell: Offer{31, seen}},
		{Place: "Black Market", Quality: 1, Buy: Offer{70, seen}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("prices = %+v, %v\nwant %+v", got, err, want)
	}
	r := asked.requests()[0]
	if r.URL.Path != "/api/v2/stats/prices/T4_BAG@1.json" || r.URL.Query().Get("qualities") != "1,2,3,4,5" ||
		r.URL.Query().Get("locations") != strings.Join(Places, ",") || r.UserAgent() != "albion-lens" {
		t.Errorf("asked %s as %q", r.URL, r.UserAgent())
	}
}

func TestPricesAreKeptForSomeMinutes(t *testing.T) {
	m, asked, now := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "[%s]", row("A", "Lymhurst", 1, 30, "2027-01-01T11:00:00", 0, ""))
	})
	check := func(step, item string, want int) {
		t.Helper()
		prices, err := m.Of(context.Background(), america, item)
		if err != nil || len(asked.requests()) != want {
			t.Errorf("%s: asked %d times, want %d, %v", step, len(asked.requests()), want, err)
		}
		if item == "A" {
			if len(prices) != 1 || prices[0].Place != "Lymhurst" {
				t.Fatalf("%s: %+v", step, prices)
			}
			prices[0].Place = "changed by the caller"
		}
	}
	check("first", "A", 1)
	*now = noon.Add(keepFor - time.Second)
	check("again", "A", 1)
	check("another item", "B", 2)
	*now = noon.Add(keepFor)
	check("later", "A", 3)
	// A new answer takes the place of the oldest one.
	for i := range maxKept {
		*now = now.Add(time.Millisecond)
		_, _ = m.Of(context.Background(), america, fmt.Sprint(i))
	}
	if len(m.kept) != maxKept {
		t.Errorf("keeps %d answers, want %d", len(m.kept), maxKept)
	}
	before := len(asked.requests())
	check("the first of the last ones", "0", before)
	check("the oldest", "A", before+1)
	check("the one after it", "0", before+2)
	check("the last", fmt.Sprint(maxKept-1), before+2)
}

func TestPricesThatFail(t *testing.T) {
	writes := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}
	}
	m, asked, now := serve(t, writes(http.StatusOK, "{"))
	fails := func(step, want string) {
		t.Helper()
		if _, err := m.Of(context.Background(), america, "A"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", step, err, want)
		}
	}
	fails("not JSON", "could not get the prices")
	asked.answers(writes(http.StatusTooManyRequests, ""))
	fails("too many", "try again in a few minutes")
	*now = now.Add(restFor - time.Second)
	fails("still resting", "try again in a few minutes")
	if got := len(asked.requests()); got != 2 {
		t.Errorf("asked %d times while the service rests, want 2", got)
	}
	*now = now.Add(time.Second)
	asked.answers(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/other", http.StatusFound) })
	fails("another address", "302")
	asked.answers(writes(http.StatusOK, strings.Repeat(" ", maxBytes)+"[]"))
	fails("too large", "could not get the prices")
	if got := len(asked.requests()); got != 4 {
		t.Errorf("asked %d times, want 4", got)
	}
	asked.answers(writes(http.StatusOK, "[]"))
	if got, err := m.Of(context.Background(), america, "A"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("after a failure = %v, %v", got, err)
	}

	before := len(asked.requests())
	if _, err := m.Of(context.Background(), serverdetect.ServerLocationUnknown, "A"); err == nil {
		t.Error("no error without a server")
	}
	if _, err := m.Of(context.Background(), america, ""); err == nil {
		t.Error("no error without an item")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Of(ctx, america, "B"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
	if got := len(asked.requests()); got != before {
		t.Errorf("asked %d times more", got-before)
	}
	if len(New().services) != 3 || New().client.Timeout <= 0 {
		t.Error("the real service is not set up")
	}
}

func TestPricesEscapeTheItem(t *testing.T) {
	m, asked, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "[]") })
	if _, err := m.Of(context.Background(), america, "A/../B?c=%d"); err != nil {
		t.Fatal(err)
	}
	if got, want := asked.requests()[0].URL.EscapedPath(), "/api/v2/stats/prices/A%2F..%2FB%3Fc=%25d.json"; got != want {
		t.Errorf("asked %s, want %s", got, want)
	}
}

// Two that want the same at once share one answer, and its age counts from when it came.
func TestPricesAreAskedOnceAtATime(t *testing.T) {
	for _, fail := range []bool{false, true} {
		arrived, release := make(chan struct{}, 2), make(chan struct{})
		m, asked, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			arrived <- struct{}{}
			<-release
			if fail {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			fmt.Fprint(w, "[]")
		})
		var clock atomic.Int64
		m.now = func() time.Time { return noon.Add(time.Duration(clock.Load())) }
		results := make(chan error, 2)
		of := func() { _, err := m.Of(context.Background(), america, "A"); results <- err }
		go of()
		<-arrived
		go of()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		if _, err := m.Of(ctx, america, "A"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("gave up waiting = %v", err)
		}
		cancel()
		if got := len(asked.requests()); got != 1 {
			t.Errorf("asked %d times at once", got)
		}
		clock.Store(int64(time.Minute))
		close(release)
		for range 2 {
			if err := <-results; (err != nil) != fail {
				t.Errorf("fail %v: %v", fail, err)
			}
		}
		want := 1
		if fail {
			want = 2
		}
		if got := len(asked.requests()); got != want {
			t.Errorf("fail %v: asked %d times, want %d", fail, got, want)
		}
		if at := m.kept[question{america, "A"}].at; !fail && !at.Equal(noon.Add(time.Minute)) {
			t.Errorf("kept as of %v", at)
		}
	}
}

// A newer answer for an item that is kept takes its own place, also when there is no other.
func TestPricesRenewedWhenFull(t *testing.T) {
	m, asked, now := serve(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "[]") })
	of := func(item string) {
		t.Helper()
		if _, err := m.Of(context.Background(), america, item); err != nil {
			t.Fatal(err)
		}
	}
	of("renewed")
	*now = now.Add(time.Minute)
	of("oldest of the others")
	for i := range maxKept - 2 {
		of(fmt.Sprint(i))
	}
	*now = now.Add(keepFor - time.Minute)
	of("renewed")
	if got := len(asked.requests()); got != maxKept+1 || len(m.kept) != maxKept {
		t.Fatalf("asked %d times and keeps %d", got, len(m.kept))
	}
	if _, ok := m.kept[question{america, "oldest of the others"}]; !ok {
		t.Error("another answer was dropped")
	}
}

func TestPricesOfEachServer(t *testing.T) {
	services := map[serverdetect.ServerLocation]string{}
	silver := map[serverdetect.ServerLocation]int64{america: 100, serverdetect.ServerLocationEurope: 200}
	for server, price := range silver {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `[{"item_id":"A","city":"Lymhurst","quality":1,"sell_price_min":%d,"sell_price_min_date":"2026-01-01T00:00:00"}]`, price)
		}))
		t.Cleanup(s.Close)
		services[server] = s.URL
	}
	m := NewAt(services)
	for range 2 { // the second time it is the kept answer
		for server, price := range silver {
			if got, err := m.Of(context.Background(), server, "A"); err != nil || len(got) != 1 || got[0].Sell.Silver != price {
				t.Errorf("%s = %+v, %v, want %d", server, got, err, price)
			}
		}
	}
}

func TestPricesKeptAtTheSameTime(t *testing.T) {
	m, _, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "[]") })
	for i := range maxKept + 5 {
		if _, err := m.Of(context.Background(), america, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.kept) != maxKept {
		t.Errorf("keeps %d answers, want %d", len(m.kept), maxKept)
	}
}
