package icons

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestGameMiddleware(t *testing.T) {
	var asked []string
	handler := GameMiddleware(func(name string) ([]byte, error) {
		asked = append(asked, name)
		if name != "icon_silver" {
			return nil, errors.New("no such picture")
		}
		return []byte("picture"), nil
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, test := range []struct {
		path   string
		status int
		body   string
	}{
		{GamePath + "icon_silver.png", 200, "picture"},
		{GamePath + "HEADLINE_FAME_2.png", 404, "no such picture"},
		{GamePath + "icon_silver", 404, "404"},
		{GamePath + "../icon.png", 404, "404"},
		{GamePath + ".png", 404, "404"},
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
	if want := []string{"icon_silver", "HEADLINE_FAME_2"}; !slices.Equal(asked, want) {
		t.Errorf("asked the game for %v, want %v", asked, want)
	}
}
