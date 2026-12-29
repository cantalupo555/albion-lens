package gui

import (
	"context"
	"errors"

	"github.com/cantalupo555/albion-lens/internal/update"
)

// UpdateChecker tells whether there is a newer release.
type UpdateChecker interface {
	// Current is the running version.
	Current() string
	// Newer returns the newest version, or nothing when it is the running one.
	Newer(ctx context.Context) (string, error)
}

// UpdateDTO is a release newer than the running version.
type UpdateDTO struct {
	Version string `json:"version"`
	Current string `json:"current"`
}

// version returns the running version, or "dev" in a build that is not a release.
func (s *Service) version() string {
	if s.updates == nil || s.updates.Current() == "" {
		return "dev"
	}
	return s.updates.Current()
}

// CheckUpdate returns nil when there is no newer release.
func (s *Service) CheckUpdate(ctx context.Context) (*UpdateDTO, error) {
	if s.updates == nil {
		return nil, nil
	}
	version, err := s.updates.Newer(ctx)
	if err != nil || version == "" {
		return nil, err
	}
	return &UpdateDTO{Version: version, Current: s.updates.Current()}, nil
}

// OpenUpdatePage shows the newest release in the browser. The address does not
// come from the frontend, which must not open others.
func (s *Service) OpenUpdatePage() error {
	if s.openURL == nil {
		return errors.New("gui: no browser")
	}
	return s.openURL(update.Page)
}
