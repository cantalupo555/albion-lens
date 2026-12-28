package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
			if r.Header.Get("User-Agent") != "albion-lens" || r.URL.RawQuery != "" {
				t.Errorf("asked with %q, %q", r.Header.Get("User-Agent"), r.URL.RawQuery)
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
		"redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/other", http.StatusFound) },
		"not JSON": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") },
		"no tag":   func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{}`) },
		"preview":  func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"tag_name":"v9.0.0-rc.1"}`) },
		"too big": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `{"body":%q,"tag_name":"v9.0.0"}`, strings.Repeat("a", maxBytes))
		},
	} {
		paths := []string{}
		checker := serve(t, "0.10.0", func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			answer(w, r)
		})
		if got, err := checker.Newer(context.Background()); err == nil || got != "" {
			t.Errorf("%s: Newer() = %q, %v; want an error", name, got, err)
		}
		if len(paths) != 1 {
			t.Errorf("%s: asked %v", name, paths)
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
