package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

const america = serverdetect.ServerLocationAmerica

var noon = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// serve returns a market that answer serves, what it was asked and its clock.
func serve(t *testing.T, answer http.HandlerFunc) (*Market, *[]*http.Request, *time.Time) {
	t.Helper()
	var asked []*http.Request
	now := noon
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r)
		answer(w, r)
	}))
	t.Cleanup(server.Close)
	m := NewAt(map[serverdetect.ServerLocation]string{america: server.URL})
	m.now = func() time.Time { return now }
	return m, &asked, &now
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
	r := (*asked)[0]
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
		if err != nil || len(*asked) != want {
			t.Errorf("%s: asked %d times, want %d, %v", step, len(*asked), want, err)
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
	for i := range maxKept {
		_, _ = m.Of(context.Background(), america, fmt.Sprint(i))
	}
	if len(m.kept) > maxKept {
		t.Errorf("keeps %d answers", len(m.kept))
	}
}

func TestPricesThatFail(t *testing.T) {
	status, body := http.StatusOK, "{"
	m, asked, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if status == http.StatusFound {
			http.Redirect(w, r, "/other", status)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
	fails := func(step, want string) {
		t.Helper()
		if _, err := m.Of(context.Background(), america, "A"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", step, err, want)
		}
	}
	fails("not JSON", "could not get the prices")
	status = http.StatusTooManyRequests
	fails("too many", "try again in a few minutes")
	status = http.StatusFound
	fails("another address", "302")
	if len(*asked) != 3 {
		t.Errorf("asked %d times, want 3", len(*asked))
	}
	status, body = http.StatusOK, "[]"
	if got, err := m.Of(context.Background(), america, "A"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("after a failure = %v, %v", got, err)
	}
	if _, err := m.Of(context.Background(), serverdetect.ServerLocationUnknown, "A"); err == nil {
		t.Error("no error without a server")
	}
	if len(New().services) != 3 || New().client.Timeout <= 0 {
		t.Error("the real service is not set up")
	}
}
