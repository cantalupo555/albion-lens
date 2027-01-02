package icons

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/cantalupo555/albion-lens/pkg/gamedata"
)

// GamePath is where the interface asks for the pictures that the game has in its own
// windows, such as the one of silver: GamePath + "icon_silver.png".
const GamePath = "/game-icons/"

var pictureName = regexp.MustCompile(`^[A-Za-z0-9_]{1,100}$`)

// GameMiddleware answers the requests below GamePath and leaves the others to next. The
// pictures come only from the installed game, by way of game, and are never downloaded.
func GameMiddleware(game func(name string) ([]byte, error)) func(next http.Handler) http.Handler {
	slots := make(chan struct{}, maxDownloads)
	var logged sync.Map // one broken file fails for every picture
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			file, ok := strings.CutPrefix(r.URL.Path, GamePath)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			// Not stored by the interface: the game may be found later, or updated.
			w.Header().Set("Cache-Control", "no-store")
			name, ok := strings.CutSuffix(file, ".png")
			if !ok || !pictureName.MatchString(name) {
				http.NotFound(w, r)
				return
			}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-r.Context().Done():
			}
			if r.Context().Err() != nil {
				return // nobody waits for it anymore
			}
			picture, err := game(name)
			if errors.Is(err, gamedata.ErrNoPicture) || errors.Is(err, gamedata.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				if _, again := logged.LoadOrStore(err.Error(), true); !again {
					log.Printf("Could not read the pictures of the game: %v", err)
				}
				http.Error(w, "could not read the game", http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		})
	}
}
