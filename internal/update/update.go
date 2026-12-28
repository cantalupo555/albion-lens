// Package update tells whether a newer version of Albion Lens was released. It
// only asks; nothing is downloaded or installed.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// Page shows the newest release, with its files.
const Page = "https://github.com/cantalupo555/albion-lens/releases/latest"

const (
	service = "https://api.github.com/repos/cantalupo555/albion-lens/releases/latest"
	timeout = 10 * time.Second

	maxRedirects = 3
	maxBytes     = 1 << 20 // the answer has about 30 KB
)

// versionFormat matches the versions of releases. Previews such as 1.0.0-rc.1
// have no place in the order, so they are never announced nor compared.
var versionFormat = regexp.MustCompile(`^v?([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})$`)

// Checker compares the running version with the newest release.
type Checker struct {
	current string
	service string
	client  *http.Client
}

// New returns a Checker for the running version, which is empty in a build that
// is not a release.
func New(current string) *Checker {
	return &Checker{
		current: current,
		service: service,
		client: &http.Client{
			Timeout:       timeout,
			CheckRedirect: stayOnHost,
		},
	}
}

// stayOnHost follows a redirect only within the same service, as after a change
// of the project's name. The app must not contact any other.
func stayOnHost(next *http.Request, before []*http.Request) error {
	first := before[0].URL
	if len(before) > maxRedirects || next.URL.Scheme != first.Scheme || next.URL.Host != first.Host {
		return http.ErrUseLastResponse
	}
	return nil
}

// Current is the running version, empty in a build that is not a release.
func (c *Checker) Current() string { return c.current }

// Newer returns the version of the newest release, such as "0.11.0", or nothing
// when the running one is not older. A build that is not a release asks nothing.
func (c *Checker) Newer(ctx context.Context) (string, error) {
	current, ok := parse(c.current)
	if !ok {
		return "", nil
	}
	tag, err := c.latest(ctx)
	if err != nil {
		return "", fmt.Errorf("could not check for a new version: %w", err)
	}
	latest, ok := parse(tag)
	if !ok {
		return "", fmt.Errorf("could not check for a new version: unexpected name %q", tag)
	}
	for i := range latest {
		if latest[i] != current[i] {
			if latest[i] < current[i] {
				return "", nil
			}
			return fmt.Sprintf("%d.%d.%d", latest[0], latest[1], latest[2]), nil
		}
	}
	return "", nil
}

func (c *Checker) latest(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.service, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "albion-lens") // GitHub refuses requests without one
	response, err := c.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the answer was %s", response.Status)
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBytes)).Decode(&release); err != nil {
		return "", err
	}
	return release.Tag, nil
}

func parse(version string) (numbers [3]int, ok bool) {
	parts := versionFormat.FindStringSubmatch(version)
	if parts == nil {
		return numbers, false
	}
	for i := range numbers {
		numbers[i], _ = strconv.Atoi(parts[i+1]) // only digits, and few
	}
	return numbers, true
}
