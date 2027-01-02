package icons

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

func TestGameMiddleware(t *testing.T) {
	var logged bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logged)
	var asked []string
	handler := GameMiddleware(func(name string) ([]byte, error) {
		asked = append(asked, name)
		switch name {
		case "icon_silver", strings.Repeat("a", 100):
			return []byte("picture"), nil
		case "NO_GAME":
			return nil, gamedata.ErrNotFound
		case "BROKEN", "BROKEN_2":
			return nil, errors.New("open /home/someone/game: denied")
		}
		return nil, gamedata.ErrNoPicture
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, test := range []struct {
		path   string
		status int
		body   string
	}{
		{GamePath + "icon_silver.png", 200, "picture"},
		{GamePath + "HEADLINE_FAME_2.png", 404, "404"},
		{GamePath + "NO_GAME.png", 404, "404"},
		{GamePath + "BROKEN.png", 502, "could not read the game\n"},
		{GamePath + "BROKEN_2.png", 502, "could not read the game\n"},
		{GamePath + "icon_silver", 404, "404"},
		{GamePath + "../icon.png", 404, "404"},
		{GamePath + ".png", 404, "404"},
		{GamePath + strings.Repeat("a", 100) + ".png", 200, "picture"},
		{GamePath + strings.Repeat("a", 101) + ".png", 404, "404"},
		{"/icons/icon_silver.png", http.StatusTeapot, ""},
	} {
		got := httptest.NewRecorder()
		request := httptest.NewRequest("GET", "/", nil)
		request.URL.Path = test.path
		handler.ServeHTTP(got, request)
		if got.Code != test.status || !strings.HasPrefix(got.Body.String(), test.body) {
			t.Errorf("%s: status %d, body %q", test.path, got.Code, got.Body)
		}
		if ours := strings.HasPrefix(test.path, GamePath); ours != (got.Header().Get("Cache-Control") == "no-store") {
			t.Errorf("%s: headers %v", test.path, got.Header())
		}
		if got.Code == 200 && got.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s: headers %v", test.path, got.Header())
		}
	}
	if want := []string{"icon_silver", "HEADLINE_FAME_2", "NO_GAME", "BROKEN", "BROKEN_2", strings.Repeat("a", 100)}; !slices.Equal(asked, want) {
		t.Errorf("asked the game for %v, want %v", asked, want)
	}
	if got := logged.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "/home/someone/game: denied") {
		t.Errorf("logged %q, want the broken file once", got)
	}
}

func TestGameMiddlewareLimitsWhatItReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var running atomic.Int32
		release := make(chan struct{})
		handler := GameMiddleware(func(string) ([]byte, error) {
			running.Add(1)
			defer running.Add(-1)
			<-release
			return []byte("picture"), nil
		})(http.NotFoundHandler())
		var group sync.WaitGroup
		for range 3 * maxDownloads {
			group.Go(func() {
				got := httptest.NewRecorder()
				handler.ServeHTTP(got, httptest.NewRequest("GET", GamePath+"icon_silver.png", nil))
				if got.Code != 200 {
					t.Errorf("status %d", got.Code)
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

func TestGameMiddlewareGoesOnAfterFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer log.SetOutput(log.Writer())
		log.SetOutput(io.Discard)
		failures := []error{gamedata.ErrNoPicture, gamedata.ErrNotFound, errors.New("denied")}
		handler := GameMiddleware(func(string) ([]byte, error) { return nil, failures[0] })(http.NotFoundHandler())
		for range maxDownloads + 1 { // a slot that is not given back blocks the last one
			for range failures {
				handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", GamePath+"icon_silver.png", nil))
				failures = append(failures[1:], failures[0])
			}
		}
	})
}

func TestGameMiddlewareForgetsAbandonedRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		release := make(chan struct{})
		handler := GameMiddleware(func(string) ([]byte, error) {
			asked.Add(1)
			<-release
			return []byte("picture"), nil
		})(http.NotFoundHandler())
		var group sync.WaitGroup
		var answered atomic.Int32
		ask := func(ctx context.Context) {
			group.Go(func() {
				defer answered.Add(1)
				handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", GamePath+"icon_silver.png", nil))
			})
		}
		gone, leave := context.WithCancel(t.Context())
		leave()
		ask(gone) // while there is a free slot
		synctest.Wait()
		for range maxDownloads {
			ask(t.Context())
		}
		synctest.Wait()
		waiting, leave := context.WithCancel(t.Context())
		ask(waiting)
		synctest.Wait()
		leave()
		synctest.Wait()
		if got := answered.Load(); got != 2 {
			t.Errorf("%d requests ended, want the two that were abandoned", got)
		}
		close(release)
		group.Wait()
		if got := asked.Load(); got != maxDownloads {
			t.Errorf("read %d pictures, want %d", got, maxDownloads)
		}
	})
}
