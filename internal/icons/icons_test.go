package icons

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const png = "\x89PNG\r\n\x1a\npicture"

// serve returns a Store whose downloads are answered by answer, and the number of
// requests so far.
func serve(t *testing.T, folder string, answer http.HandlerFunc) (*Store, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		answer(w, r)
	}))
	t.Cleanup(server.Close)
	return newStore(folder, server.URL+"/v1/item/"), &requests
}

func ok(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(png)) }

func TestGetDownloadsOnceAndStores(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "icons")
	asked := make(chan string, 10)
	store, requests := serve(t, folder, func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.String()
		ok(w, r)
	})
	for range 2 {
		if icon, err := store.Get(t.Context(), "T4_BAG@1"); err != nil || string(icon) != png {
			t.Fatalf("got %q, %v", icon, err)
		}
	}
	if got := <-asked; got != "/v1/item/T4_BAG@1.png?size=64" {
		t.Errorf("asked for %q", got)
	}
	// The next start reads the stored copy.
	next := newStore(folder, "http://127.0.0.1:0/")
	if icon, err := next.Get(t.Context(), "T4_BAG@1"); err != nil || string(icon) != png {
		t.Errorf("next start: %q, %v", icon, err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("%d requests, want 1", got)
	}
	if files, err := os.ReadDir(folder); err != nil || len(files) != 1 || files[0].Name() != "T4_BAG@1.png" {
		t.Errorf("stored %v, %v", files, err)
	}
}

func TestGetReplacesADamagedFile(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "T4_BAG.png"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	store, _ := serve(t, folder, ok)
	if icon, err := store.Get(t.Context(), "T4_BAG"); err != nil || string(icon) != png {
		t.Fatalf("got %q, %v", icon, err)
	}
	if stored, err := os.ReadFile(filepath.Join(folder, "T4_BAG.png")); err != nil || string(stored) != png {
		t.Errorf("stored %q, %v", stored, err)
	}
}

func TestGetWorksWithoutAFolder(t *testing.T) {
	taken := filepath.Join(t.TempDir(), "taken")
	if err := os.WriteFile(taken, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, folder := range []string{"", filepath.Join(taken, "icons")} {
		store, _ := serve(t, folder, ok)
		if icon, err := store.Get(t.Context(), "T4_BAG"); err != nil || string(icon) != png {
			t.Errorf("folder %q: %q, %v", folder, icon, err)
		}
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Errorf("left %v, %v", files, err)
	}
}

func TestGetLeavesNoPartOfAnIcon(t *testing.T) {
	for _, taken := range []string{"T4_BAG.png", "T4_BAG.png.tmp"} {
		folder := t.TempDir()
		// A folder that is not empty cannot be replaced by a file.
		if err := os.MkdirAll(filepath.Join(folder, taken, "inside"), 0o755); err != nil {
			t.Fatal(err)
		}
		store, _ := serve(t, folder, ok)
		if icon, err := store.Get(t.Context(), "T4_BAG"); err != nil || string(icon) != png {
			t.Errorf("%s: %q, %v", taken, icon, err)
		}
		if files, err := os.ReadDir(folder); err != nil || len(files) != 1 {
			t.Errorf("%s: left %v, %v", taken, files, err)
		}
	}
}

func TestGetAcceptsLongNames(t *testing.T) {
	store, _ := serve(t, t.TempDir(), ok)
	name := strings.Repeat("T", 74) + "@3" // the longest of the game has 74 in all
	if _, err := store.Get(t.Context(), name); err != nil {
		t.Error(err)
	}
}

func TestGetRefusesOtherNames(t *testing.T) {
	store, requests := serve(t, t.TempDir(), ok)
	for _, name := range []string{
		"", "../T4_BAG", "T4/BAG", `T4\BAG`, "T4_BAG?size=1", "T4_BAG@12", "T4_BAG@", "t4_bag", "T4_BAG.png", "T4_BAG\n", strings.Repeat("A", 101),
	} {
		if _, err := store.Get(t.Context(), name); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("%d requests, want none", got)
	}
}

func TestGetWaitsBeforeTryingAgain(t *testing.T) {
	var broken atomic.Bool
	broken.Store(true)
	store, requests := serve(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ok(w, r)
	})
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	for range 3 {
		if _, err := store.Get(t.Context(), "T4_BAG"); err == nil || errors.Is(err, ErrUnknown) {
			t.Fatalf("got %v", err)
		}
	}
	broken.Store(false)
	now = now.Add(retryAfter - time.Second)
	if _, err := store.Get(t.Context(), "T4_BAG"); err == nil || requests.Load() != 1 {
		t.Errorf("tried again too early: %v, %d requests", err, requests.Load())
	}
	now = now.Add(time.Second)
	if _, err := store.Get(t.Context(), "T4_BAG"); err != nil || requests.Load() != 2 {
		t.Errorf("not tried again: %v, %d requests", err, requests.Load())
	}
}

func TestGetWithoutAConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(ok))
	server.Close()
	store := newStore(t.TempDir(), server.URL+"/")
	if _, err := store.Get(t.Context(), "T4_BAG"); err == nil || errors.Is(err, ErrUnknown) {
		t.Fatalf("got %v", err)
	}
	if store.failed("T4_BAG") == nil {
		t.Error("it would be tried again at once")
	}
}

// transport answers without a network.
type transport func(*http.Request) (*http.Response, error)

func (answer transport) RoundTrip(r *http.Request) (*http.Response, error) { return answer(r) }

type body struct {
	io.Reader
	closed *atomic.Int32
}

func (b body) Close() error {
	b.closed.Add(1)
	return nil
}

func TestGetClosesEveryAnswer(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusFound, http.StatusBadGateway} {
		var closed atomic.Int32
		store := newStore("", "http://icons.test/")
		store.client.Transport = transport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: body{strings.NewReader(png), &closed}}, nil
		})
		_, _ = store.Get(t.Context(), "T4_BAG")
		if closed.Load() == 0 {
			t.Errorf("status %d: the answer was left open", status)
		}
	}
}

func TestGetAsksOnceForAnUnknownItem(t *testing.T) {
	store, requests := serve(t, t.TempDir(), http.NotFound)
	now := time.Now()
	store.now = func() time.Time { return now }
	for range 2 {
		if _, err := store.Get(t.Context(), "T4_NOTHING"); !errors.Is(err, ErrUnknown) {
			t.Errorf("got %v", err)
		}
		now = now.Add(24 * time.Hour)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("%d requests, want 1", got)
	}
}

func TestGetRefusesWhatIsNotAnIcon(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"page":  func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"empty": func(http.ResponseWriter, *http.Request) {},
		"huge": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(png + strings.Repeat("x", maxBytes)))
		},
		"cut": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte(png))
		},
	} {
		folder := t.TempDir()
		store, _ := serve(t, folder, answer)
		if icon, err := store.Get(t.Context(), "T4_BAG"); err == nil {
			t.Errorf("%s: got %d bytes", name, len(icon))
		}
		if files, _ := os.ReadDir(folder); len(files) != 0 {
			t.Errorf("%s: stored %v", name, files)
		}
	}
}

func TestGetDoesNotFollowRedirects(t *testing.T) {
	other, requests := serve(t, "", ok)
	store, _ := serve(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.service+"T4_BAG.png", http.StatusFound)
	})
	if _, err := store.Get(t.Context(), "T4_BAG"); err == nil || requests.Load() != 0 {
		t.Errorf("err %v, %d requests to the other address", err, requests.Load())
	}
}

func TestGetSharesAndLimitsDownloads(t *testing.T) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var running, requests atomic.Int32
		release := make(chan struct{})
		store := newStore(folder, "http://icons.test/")
		store.client.Transport = transport(func(*http.Request) (*http.Response, error) {
			running.Add(1)
			defer running.Add(-1)
			requests.Add(1)
			<-release
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(png))}, nil
		})
		names := []string{"A", "B", "C", "D", "E", "F", "G", "H"}
		var group sync.WaitGroup
		for _, name := range names {
			for range 3 {
				group.Go(func() {
					if _, err := store.Get(t.Context(), name); err != nil {
						t.Errorf("%s: %v", name, err)
					}
				})
			}
		}
		synctest.Wait() // until every call waits for an answer or for its turn
		if got := running.Load(); got != maxDownloads {
			t.Errorf("%d downloads at once, want %d", got, maxDownloads)
		}
		close(release)
		group.Wait()
		if got := requests.Load(); int(got) != len(names) {
			t.Errorf("%d requests, want %d", got, len(names))
		}
	})
}

func TestGetStoresAnIconNobodyWaitsFor(t *testing.T) {
	folder := t.TempDir()
	started, release := make(chan struct{}, 10), make(chan struct{})
	store, requests := serve(t, folder, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
		ok(w, r)
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.Get(ctx, "T4_BAG"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the download did not go on")
	}
	close(release)
	if icon, err := store.Get(t.Context(), "T4_BAG"); err != nil || string(icon) != png {
		t.Errorf("got %q, %v", icon, err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("%d requests, want 1", got)
	}
	if stored, err := os.ReadFile(filepath.Join(folder, "T4_BAG.png")); err != nil || string(stored) != png {
		t.Errorf("stored %q, %v", stored, err)
	}
}

func TestMiddleware(t *testing.T) {
	store, _ := serve(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "UNKNOWN"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "BROKEN"):
			w.WriteHeader(http.StatusInternalServerError)
		default:
			ok(w, r)
		}
	})
	handler := store.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("the app"))
	}))
	for _, tt := range []struct {
		path, body, cache string
		status            int
	}{
		{"/", "the app", "", http.StatusOK},
		{"/assets/icons/T4_BAG.png", "the app", "", http.StatusOK},
		{"/icons/T4_BAG@1.png", png, "max-age=86400", http.StatusOK},
		{"/icons/T4_BAG%401.png", png, "max-age=86400", http.StatusOK},
		{"/icons/UNKNOWN.png", "", "no-store", http.StatusNotFound},
		{"/icons/BROKEN.png", "", "no-store", http.StatusBadGateway},
		{"/icons/..%2FT4_BAG.png", "", "no-store", http.StatusNotFound},
		{"/icons/T4_BAG", "", "", http.StatusNotFound},
		{"/icons/", "", "", http.StatusNotFound},
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if recorder.Code != tt.status || recorder.Header().Get("Cache-Control") != tt.cache {
			t.Errorf("%s: %d, cache %q", tt.path, recorder.Code, recorder.Header().Get("Cache-Control"))
		}
		if tt.body != "" && recorder.Body.String() != tt.body {
			t.Errorf("%s: %q", tt.path, recorder.Body)
		}
		if tt.body == png && recorder.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s: type %q", tt.path, recorder.Header().Get("Content-Type"))
		}
	}
}

// Without a folder nothing is kept on the disk, instead of in the working directory.
func TestNewWithoutACacheFolder(t *testing.T) {
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, "")
	}
	if store := New(nil); store.folder != "" {
		t.Errorf("folder of items %q, want none", store.folder)
	}
	if store := NewSpells(); store.folder != "" {
		t.Errorf("folder of spells %q, want none", store.folder)
	}
}

func TestNewUsesTheCacheFolder(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, home)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	store := New(func(string) ([]byte, error) { return []byte(png), nil })
	if want := filepath.Join(cache, "albion-lens", "icons"); store.folder != want {
		t.Errorf("folder %q, want %q", store.folder, want)
	}
	if store.service != "https://render.albiononline.com/v1/item/" {
		t.Errorf("service %q", store.service)
	}
	if store.game == nil {
		t.Error("the game is not used")
	}
}

func TestGetAsksTheGameForWhatTheServiceLacks(t *testing.T) {
	var picture []byte // the game is found only later
	var asked []string
	game := func(name string) ([]byte, error) {
		asked = append(asked, name)
		if picture == nil {
			return nil, errors.New("no game")
		}
		return picture, nil
	}
	folder := t.TempDir()
	store, requests := serve(t, folder, http.NotFound)
	store.game = game
	if _, err := store.Get(t.Context(), "COIN"); !errors.Is(err, ErrUnknown) {
		t.Errorf("without the game: %v", err)
	}
	for _, version := range []string{"old", "new"} { // an update of the game
		picture = []byte(png + version)
		if icon, err := store.Get(t.Context(), "COIN"); err != nil || string(icon) != string(picture) {
			t.Errorf("got %q, %v", icon, err)
		}
	}
	if len(asked) != 3 || requests.Load() != 1 {
		t.Errorf("asked the game for %v and the service %d times", asked, requests.Load())
	}
	if files, _ := os.ReadDir(folder); len(files) != 0 {
		t.Errorf("stored %v, which would never change", files)
	}
}

// The icons of the service have the frame of the tier, so a failure of the
// connection must not store the ones of the game instead.
func TestGetPrefersTheService(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"works": ok,
		"fails": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
	} {
		store, _ := serve(t, t.TempDir(), answer)
		store.game = func(string) ([]byte, error) {
			t.Errorf("%s: asked the game", name)
			return []byte(png), nil
		}
		_, _ = store.Get(t.Context(), "T4_BAG")
	}
}

func TestGetLimitsWhatItReadsFromTheGame(t *testing.T) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var running atomic.Int32
		release := make(chan struct{})
		store := newStore(folder, "http://icons.test/")
		store.client.Transport = transport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		})
		store.game = func(string) ([]byte, error) {
			running.Add(1)
			defer running.Add(-1)
			<-release
			return []byte(png), nil
		}
		var group sync.WaitGroup
		for i := range 3 * maxDownloads {
			group.Go(func() {
				if _, err := store.Get(t.Context(), "COIN_"+string(rune('A'+i))); err != nil {
					t.Error(err)
				}
			})
		}
		synctest.Wait()
		if got := running.Load(); got != maxDownloads {
			t.Errorf("%d at the same time, want %d", got, maxDownloads)
		}
		close(release)
		group.Wait()
	})
}

func TestMiddlewareKeepsOnlyTheIconsOfTheService(t *testing.T) {
	for want, answer := range map[string]http.HandlerFunc{"max-age=86400": ok, "no-store": http.NotFound} {
		store, _ := serve(t, t.TempDir(), answer)
		store.game = func(string) ([]byte, error) { return []byte(png), nil }
		recorder := httptest.NewRecorder()
		store.Middleware(http.NotFoundHandler()).ServeHTTP(recorder, httptest.NewRequest("GET", Path+"COIN.png", nil))
		if got := recorder.Header().Get("Cache-Control"); got != want || recorder.Code != 200 || recorder.Body.String() != png {
			t.Errorf("status %d, %q; want %q", recorder.Code, got, want)
		}
	}
}

func TestSpellsHaveTheirOwnFolderAndAddress(t *testing.T) {
	cache := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, cache)
	}
	items, spells := New(nil), NewSpells()
	if items.folder == spells.folder || !strings.HasPrefix(spells.folder, cache) {
		t.Errorf("folders %q and %q", items.folder, spells.folder)
	}
	if spells.service != "https://render.albiononline.com/v1/spell/" || items.service != "https://render.albiononline.com/v1/item/" {
		t.Errorf("addresses %q and %q", items.service, spells.service)
	}
	if err := spells.save("BLOCK", []byte(png)); err != nil {
		t.Fatal(err)
	}
	ask := func(path string) int {
		recorder := httptest.NewRecorder()
		spells.Middleware(http.NotFoundHandler()).ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		return recorder.Code
	}
	if found, other := ask("/spell-icons/BLOCK.png"), ask("/icons/BLOCK.png"); found != 200 || other != 404 {
		t.Errorf("status %d, and %d for an item", found, other)
	}
}
