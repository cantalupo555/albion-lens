package gui

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/cantalupo555/albion-lens/internal/update"
)

type contextKey struct{}

type fakeUpdates struct {
	version string
	err     error
}

func (fakeUpdates) Current() string { return "0.10.0" }
func (f fakeUpdates) Newer(ctx context.Context) (string, error) {
	if ctx.Value(contextKey{}) == nil {
		return "", errors.New("not the context of the call")
	}
	return f.version, f.err
}

func TestCheckUpdate(t *testing.T) {
	offline := errors.New("offline")
	for _, tc := range []struct {
		name    string
		updates UpdateChecker
		want    string
		err     error
	}{
		{"newer", fakeUpdates{version: "0.11.0"}, `{"version":"0.11.0","current":"0.10.0"}`, nil},
		{"newest", fakeUpdates{}, "null", nil},
		{"offline", fakeUpdates{err: offline}, "null", offline},
		{"nothing to ask", nil, "null", nil},
	} {
		got, err := NewService(ServiceOptions{Updates: tc.updates}).CheckUpdate(context.WithValue(context.Background(), contextKey{}, true))
		sent, _ := json.Marshal(got)
		if string(sent) != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("%s: %s, %v; want %s, %v", tc.name, sent, err, tc.want, tc.err)
		}
	}
}

func TestOpenUpdatePage(t *testing.T) {
	failed := errors.New("no browser")
	opened := ""
	svc := NewService(ServiceOptions{OpenURL: func(url string) error { opened = url; return failed }})
	if err := svc.OpenUpdatePage(); !errors.Is(err, failed) {
		t.Errorf("error = %v", err)
	}
	if opened != "https://github.com/cantalupo555/albion-lens/releases/latest" {
		t.Errorf("opened %q", opened)
	}
	if NewService(ServiceOptions{}).OpenUpdatePage() == nil {
		t.Error("no error without a browser")
	}
}

func TestSnapshotHasTheVersion(t *testing.T) {
	for want, updates := range map[string]UpdateChecker{"0.10.0": fakeUpdates{}, "dev": update.New("")} {
		if got := NewService(ServiceOptions{Updates: updates}).GetSnapshot().Version; got != want {
			t.Errorf("version = %q, want %q", got, want)
		}
	}
}
