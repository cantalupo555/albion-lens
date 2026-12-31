// Package icons gives the interface the pictures of the game's items and spells. Each one is
// downloaded from the game's official image service the first time it is needed,
// and read from the disk afterwards. The items that the service does not have are read
// from the installed game each time, and the spells that it does not have get no picture.
package icons

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Path is where the interface asks for icons: Path + "T4_BAG@1.png".
const Path = "/icons/"

// SpellPath is where the interface asks for the icons of spells: SpellPath + "BLOCK.png".
const SpellPath = "/spell-icons/"

const (
	service      = "https://render.albiononline.com/v1/item/"
	spellService = "https://render.albiononline.com/v1/spell/"
	size         = "64"
	maxDownloads = 4       // and icons read from the game
	maxBytes     = 1 << 20 // an icon has about 8 KB
	timeout      = 10 * time.Second
	retryAfter   = time.Minute // so that being offline does not mean endless requests
)

// ErrUnknown means that there is no icon with this name.
var ErrUnknown = errors.New("unknown item")

// itemName matches every item and spell of the game, and nothing that could leave the
// folder or change the address.
var itemName = regexp.MustCompile(`^[A-Z0-9_]{1,100}(@[0-9])?$`)

var pngHeader = []byte("\x89PNG\r\n\x1a\n")

// failure is a download that must not be tried again until a moment, or never
// while the app runs when it is zero.
type failure struct {
	err   error
	until time.Time
}

// Store gives icons by the unique name of the item or spell. It is safe for concurrent use.
type Store struct {
	path    string // where the interface asks for them
	folder  string // empty when icons cannot be stored
	service string
	client  *http.Client
	game    func(name string) ([]byte, error) // for what the service does not have
	now     func() time.Time
	slots   chan struct{}
	flights singleflight.Group

	mu       sync.Mutex
	failures map[string]failure
}

// New returns a Store that keeps the icons in the user's cache folder. Without
// one, the icons are downloaded again at each start. Game returns the picture of an
// item as a PNG from the installed game.
func New(game func(name string) ([]byte, error)) *Store {
	store := newStore(cacheFolder("icons"), service)
	store.game = game
	return store
}

// NewSpells returns a Store for the icons of spells.
func NewSpells() *Store {
	store := newStore(cacheFolder("spell-icons"), spellService)
	store.path = SpellPath
	return store
}

func cacheFolder(name string) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "albion-lens", name)
}

func newStore(folder, service string) *Store {
	return &Store{
		path:    Path,
		folder:  folder,
		service: service,
		client: &http.Client{
			Timeout: timeout,
			// The app must not contact any other address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:      time.Now,
		slots:    make(chan struct{}, maxDownloads),
		failures: map[string]failure{},
	}
}

// Get returns the icon of an item as a PNG. Several calls for the same icon share
// one download, which goes on when ctx ends: the icon will be needed again.
func (s *Store) Get(ctx context.Context, name string) ([]byte, error) {
	found, err := s.get(ctx, name)
	return found.png, err
}

// icon is a PNG. One that is fresh comes from the installed game, and may be another
// the next time.
type icon struct {
	png   []byte
	fresh bool
}

func (s *Store) get(ctx context.Context, name string) (icon, error) {
	if !itemName.MatchString(name) {
		return icon{}, ErrUnknown
	}
	result := s.flights.DoChan(name, func() (any, error) { return s.load(name) })
	select {
	case <-ctx.Done():
		return icon{}, ctx.Err()
	case got := <-result:
		return got.Val.(icon), got.Err
	}
}

func (s *Store) load(name string) (icon, error) {
	if s.folder != "" {
		// A damaged file is simply downloaded again.
		if stored, err := os.ReadFile(s.file(name)); err == nil && bytes.HasPrefix(stored, pngHeader) {
			return icon{png: stored}, nil
		}
	}
	downloaded, err := s.fromService(name)
	if errors.Is(err, ErrUnknown) && s.game != nil {
		// Neither the answer nor the picture is kept: the game may be found later,
		// updated or replaced by another one.
		if picture, gameErr := s.fromGame(name); gameErr == nil {
			return icon{png: picture, fresh: true}, nil
		}
	}
	if err != nil {
		return icon{}, err
	}
	// Without a stored copy the next start only downloads it again.
	_ = s.save(name, downloaded)
	return icon{png: downloaded}, nil
}

func (s *Store) fromService(name string) ([]byte, error) {
	if err := s.failed(name); err != nil {
		return nil, err
	}
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	icon, err := s.download(name)
	if err != nil {
		s.remember(name, err)
	}
	return icon, err
}

func (s *Store) fromGame(name string) ([]byte, error) {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	return s.game(name)
}

func (s *Store) failed(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.failures[name]
	if !ok {
		return nil
	}
	if !last.until.IsZero() && !s.now().Before(last.until) {
		delete(s.failures, name)
		return nil
	}
	return last.err
}

func (s *Store) remember(name string, err error) {
	last := failure{err: err}
	if !errors.Is(err, ErrUnknown) {
		last.until = s.now().Add(retryAfter)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[name] = last
}

func (s *Store) download(name string) ([]byte, error) {
	response, err := s.client.Get(s.service + url.PathEscape(name) + ".png?size=" + size)
	if err != nil {
		return nil, fmt.Errorf("could not download the icon: %w", err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrUnknown
	default:
		return nil, fmt.Errorf("could not download the icon: %s", response.Status)
	}
	icon, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("could not download the icon: %w", err)
	}
	if len(icon) > maxBytes || !bytes.HasPrefix(icon, pngHeader) {
		return nil, errors.New("could not download the icon: the answer is not a small PNG")
	}
	return icon, nil
}

func (s *Store) file(name string) string {
	return filepath.Join(s.folder, name+".png")
}

// save writes to another file first, so that an icon is never half stored.
func (s *Store) save(name string, icon []byte) error {
	if s.folder == "" {
		return nil
	}
	if err := os.MkdirAll(s.folder, 0o755); err != nil {
		return err
	}
	temporary := s.file(name) + ".tmp"
	if err := os.WriteFile(temporary, icon, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temporary, s.file(name)); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

// Middleware answers the requests below the path of the store and leaves the others to next.
func (s *Store) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, ok := strings.CutPrefix(r.URL.Path, s.path)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		name, ok := strings.CutSuffix(file, ".png")
		if !ok {
			http.NotFound(w, r)
			return
		}
		found, err := s.get(r.Context(), name)
		if err != nil {
			// Not stored by the interface, which may ask again later.
			w.Header().Set("Cache-Control", "no-store")
			status := http.StatusBadGateway
			if errors.Is(err, ErrUnknown) {
				status = http.StatusNotFound
			}
			http.Error(w, err.Error(), status)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		keep := "max-age=86400"
		if found.fresh {
			keep = "no-store"
		}
		w.Header().Set("Cache-Control", keep)
		_, _ = w.Write(found.png)
	})
}
