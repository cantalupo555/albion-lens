package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func serve(t *testing.T, current string, answer http.HandlerFunc) *Checker {
	t.Helper()
	server := httptest.NewServer(answer)
	t.Cleanup(server.Close)
	checker := New(current)
	checker.service = server.URL
	return checker
}

func TestNewer(t *testing.T) {
	for _, tc := range []struct{ current, tag, want string }{
		{"0.10.0", "v0.11.0", "0.11.0"},
		{"v0.10.0", "0.11.0", "0.11.0"},
		{"0.9.0", "v0.10.0", "0.10.0"}, // by number, not by letter
		{"0.10.9", "v0.11.0", "0.11.0"},
		{"0.10.0", "v0.10.1", "0.10.1"},
		{"0.99.99", "v1.0.0", "1.0.0"},
		{"0.10.0", "v0.10.0", ""},
		{"0.11.0", "v0.10.9", ""},
		{"1.0.0", "v0.99.99", ""},
	} {
		checker := serve(t, tc.current, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Header.Get("User-Agent") != "albion-lens" ||
				r.Header.Get("Accept") != "application/vnd.github+json" || r.URL.RawQuery != "" {
				t.Errorf("asked with %s %q, %v", r.Method, r.URL.RawQuery, r.Header)
			}
			fmt.Fprintf(w, `{"tag_name": %q}`, tc.tag)
		})
		if got, err := checker.Newer(context.Background()); err != nil || got != tc.want {
			t.Errorf("Newer() of %s with %s = %q, %v; want %q", tc.current, tc.tag, got, err, tc.want)
		}
		if checker.Current() != tc.current {
			t.Errorf("Current() = %q, want %q", checker.Current(), tc.current)
		}
	}
}

func TestOnlyReleasesAsk(t *testing.T) {
	for _, current := range []string{"", "dev", "0.10", "1.0.0-rc.1", "9999999.0.0"} {
		checker := serve(t, current, func(http.ResponseWriter, *http.Request) {
			t.Errorf("version %q asked", current)
		})
		if got, err := checker.Newer(context.Background()); got != "" || err != nil {
			t.Errorf("Newer() of %q = %q, %v", current, got, err)
		}
	}
}

func TestNewerWithoutAnAnswer(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"limit": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"tag_name":"v9.0.0"}`)
		},
		"not JSON": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") },
		"no tag":   func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{}`) },
		"preview":  func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"tag_name":"v9.0.0-rc.1"}`) },
		"too big": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `{"body":%q,"tag_name":"v9.0.0"}`, strings.Repeat("a", maxBytes))
		},
	} {
		var asked atomic.Int32
		checker := serve(t, "0.10.0", func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			answer(w, r)
		})
		if got, err := checker.Newer(context.Background()); err == nil || got != "" {
			t.Errorf("%s: Newer() = %q, %v; want an error", name, got, err)
		}
		if asked.Load() != 1 {
			t.Errorf("%s: asked %d times", name, asked.Load())
		}
	}
}

func TestNewerStopsWithItsContext(t *testing.T) {
	checker := serve(t, "0.10.0", func(http.ResponseWriter, *http.Request) { t.Error("asked") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := checker.Newer(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
}

func TestRedirects(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("another host was asked") }))
	defer other.Close()
	var asked atomic.Int32
	target := ""
	checker := serve(t, "0.10.0", func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path == "/renamed" {
			fmt.Fprint(w, `{"tag_name":"v0.11.0"}`)
			return
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	})
	for _, tc := range []struct {
		target, want string
		asked        int32
	}{
		{"/renamed", "0.11.0", 2}, // as after a change of the project's name
		{other.URL, "", 1},
		{"/again", "", 1 + maxRedirects},
	} {
		target = tc.target
		asked.Store(0)
		got, err := checker.Newer(context.Background())
		if got != tc.want || (err == nil) != (tc.want != "") || asked.Load() != tc.asked {
			t.Errorf("redirect to %s: %q, %v after %d requests", tc.target, got, err, asked.Load())
		}
	}
}

func TestStayOnHostKeepsTheEncryption(t *testing.T) {
	secure, plain := httptest.NewRequest("GET", "https://a.test/1", nil), httptest.NewRequest("GET", "http://a.test/2", nil)
	if stayOnHost(plain, []*http.Request{secure}) == nil {
		t.Error("left https")
	}
}

func TestGivesUpWithoutAnAnswer(t *testing.T) {
	if got := New("0.10.0").client.Timeout; got != 10*time.Second {
		t.Errorf("waits %v", got)
	}
}

func TestAsksTheOfficialRepository(t *testing.T) {
	if got := New("0.10.0").service; got != "https://api.github.com/repos/cantalupo555/albion-lens/releases/latest" {
		t.Errorf("asks %s", got)
	}
}
