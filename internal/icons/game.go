package icons

import (
	"net/http"
	"regexp"
	"strings"
)

// GamePath is where the interface asks for the pictures that the game has in its own
// windows, such as the one of silver: GamePath + "icon_silver.png".
const GamePath = "/game-icons/"

var pictureName = regexp.MustCompile(`^[A-Za-z0-9_]{1,100}$`)

// GameMiddleware answers the requests below GamePath and leaves the others to next. The
// pictures come only from the installed game, by way of game, and are never downloaded.
func GameMiddleware(game func(name string) ([]byte, error)) func(next http.Handler) http.Handler {
	slots := make(chan struct{}, maxDownloads)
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
			slots <- struct{}{}
			defer func() { <-slots }()
			picture, err := game(name)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		})
	}
}
