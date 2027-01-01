package gold

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/serverdetect"
)

const (
	america = serverdetect.ServerLocationAmerica
	europe  = serverdetect.ServerLocationEurope
)

var noon = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// serve returns prices that ask answer, and how often they did.
func serve(t *testing.T, answer http.HandlerFunc) (*Prices, *int, *time.Time) {
	t.Helper()
	asked, now := 0, noon
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; answer(w, r) }))
	t.Cleanup(server.Close)
	p := NewAt(map[serverdetect.ServerLocation]string{america: server.URL})
	p.now = func() time.Time { return now }
	return p, &asked, &now
}

func check(t *testing.T, p *Prices, step string, want int64) {
	t.Helper()
	if got, ok := p.Of(america); got.Silver != want || ok != (want > 0) {
		t.Errorf("%s: price = %+v, %v; want %d", step, got, ok, want)
	}
}

func TestServices(t *testing.T) {
	for server, want := range map[serverdetect.ServerLocation]string{
		america: "https://west.albion-online-data.com", europe: "https://europe.albion-online-data.com",
		serverdetect.ServerLocationAsia: "https://east.albion-online-data.com",
	} {
		if got := New().services[server]; got != want {
			t.Errorf("%s: %q, want %q", server, got, want)
		}
	}
}

func TestRefreshAsksOnceAnHour(t *testing.T) {
	price := 9870
	p, asked, now := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/api/v2/stats/gold.json?count=1" || r.Header.Get("Accept-Encoding") != "gzip" || r.Header.Get("User-Agent") != "albion-lens" {
			t.Errorf("asked %s with %v", r.URL, r.Header)
		}
		fmt.Fprintf(w, `[{"price":%d,"timestamp":"2027-01-01T%02d:00:00"}]`, price, noon.Hour()+price-9870)
	})
	refresh := func(step string, after time.Duration, wantAsked int, want int64) {
		t.Helper()
		*now = noon.Add(after)
		if err := p.Refresh(context.Background(), america); err != nil || *asked != wantAsked {
			t.Errorf("%s: asked %d times, %v; want %d", step, *asked, err, wantAsked)
		}
		check(t, p, step, want)
	}
	refresh("first", 0, 1, 9870)
	if got, _ := p.Of(america); !got.At.Equal(noon) {
		t.Errorf("price of %v, want %v", got.At, noon)
	}
	price++
	refresh("too soon", time.Hour-time.Second, 1, 9870)
	refresh("an hour later", time.Hour, 2, 9871)
	for _, server := range []serverdetect.ServerLocation{serverdetect.ServerLocationUnknown, europe} {
		if err := p.Refresh(context.Background(), server); err != nil || *asked != 2 {
			t.Errorf("%s: asked %d times, %v", server, *asked, err)
		}
		if got, ok := p.Of(server); ok {
			t.Errorf("%s has the price %+v of another server", server, got)
		}
	}
}

func TestRefreshWithoutAPrice(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"limit": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `[{"price":1,"timestamp":"2027-01-01T12:00:00"}]`)
		},
		"not JSON": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") },
		"empty":    func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) },
		"no time":  func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[{"price":1}]`) },
		"no price": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[{"timestamp":"2027-01-01T12:00:00"}]`) },
		"future": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `[{"price":1,"timestamp":"2027-01-02T12:00:00"}]`)
		},
		"elsewhere": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/other" {
				fmt.Fprint(w, `[{"price":1,"timestamp":"2027-01-01T12:00:00"}]`)
				return
			}
			http.Redirect(w, r, "/other", http.StatusFound)
		},
	} {
		p, asked, now := serve(t, answer)
		_ = p.Set(america, Price{Silver: 9887, At: noon.Add(-time.Hour)})
		for _, step := range []struct {
			after time.Duration
			asked int
		}{{0, 1}, {retryAfter - time.Second, 1}, {retryAfter, 2}} {
			*now = noon.Add(step.after)
			err := p.Refresh(context.Background(), america)
			if *asked != step.asked || (err == nil) == (step.after == 0 || step.after == retryAfter) {
				t.Errorf("%s after %v: asked %d times, %v", name, step.after, *asked, err)
			}
			check(t, p, name, 9887)
		}
	}
}

func TestTheNewestPriceStays(t *testing.T) {
	p, _, _ := serve(t, nil)
	set := func(step string, silver int64, at time.Time, want int64) {
		t.Helper()
		if err := p.Set(america, Price{Silver: silver, At: at}); err != nil {
			t.Fatal(err)
		}
		check(t, p, step, want)
	}
	check(t, p, "start", 0)
	set("game", 9887, noon.Add(-10*time.Minute), 9887)
	set("the hour before", 9870, noon.Add(-time.Hour), 9887)
	set("the next hour", 9880, noon, 9880)
	set("zero", 0, noon.Add(time.Minute), 9880)
	set("future", 1, noon.Add(2*time.Hour), 9880)
	if err := p.Set(serverdetect.ServerLocationUnknown, Price{Silver: 5, At: noon}); err != nil {
		t.Fatal(err)
	}
	if got, ok := p.Of(serverdetect.ServerLocationUnknown); ok {
		t.Errorf("price without a server = %+v", got)
	}
}

func TestPricesAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gold.json")
	p, _, _ := serve(t, nil)
	if err := p.Load(path); err != nil {
		t.Fatal(err)
	}
	if err := p.Set(america, Price{Silver: 9887, At: noon}); err != nil {
		t.Fatal(err)
	}
	again, _, _ := serve(t, nil)
	if err := again.Load(path); err != nil {
		t.Fatal(err)
	}
	check(t, again, "next run", 9887)
	// A price from the future would hide all the next ones.
	early, _, now := serve(t, nil)
	*now = noon.Add(-24 * time.Hour)
	if err := early.Load(path); err != nil {
		t.Fatal(err)
	}
	check(t, early, "clock set back", 0)

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken, _, _ := serve(t, nil)
	if broken.Load(path) == nil {
		t.Error("no error for a broken file")
	}
	if err := broken.Set(america, Price{Silver: 1, At: noon}); err != nil {
		t.Error(err)
	}
	check(t, broken, "after a broken file", 1)
}
