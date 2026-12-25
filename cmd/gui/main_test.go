//go:build gui

package main

import (
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/cantalupo555/albion-lens/internal/gui"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// TestAppEmitterPassthrough verifies the adapter forwards name and payload
// unchanged to the wired emit func.
func TestAppEmitterPassthrough(t *testing.T) {
	var gotName string
	var gotData any
	e := &appEmitter{emit: func(name string, data any) {
		gotName = name
		gotData = data
	}}
	payload := []string{"evt"}
	e.Emit("sentinel:event", payload)
	if gotName != "sentinel:event" || !reflect.DeepEqual(gotData, payload) {
		t.Errorf("emit passthrough = (%q, %#v), want (sentinel:event, payload)", gotName, gotData)
	}
}

// TestAppEmitterWiredPassthrough drives the production wire path (the
// same call main makes once the app exists) and verifies delivery to a
// registered listener.
func TestAppEmitterWiredPassthrough(t *testing.T) {
	app := application.New(application.Options{Name: "Albion Lens Test"})
	delivered := make(chan *application.CustomEvent, 1)
	off := app.Event.On("sentinel:event", func(ev *application.CustomEvent) {
		delivered <- ev
	})
	defer off()
	e := &appEmitter{}
	e.wire(app)
	payload := []string{"evt"}
	e.Emit("sentinel:event", payload)
	select {
	case ev := <-delivered:
		if ev.Name != "sentinel:event" || !reflect.DeepEqual(ev.Data, payload) {
			t.Errorf("wired emit delivery = (%q, %#v), want (sentinel:event, payload)", ev.Name, ev.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wired emit did not deliver to the app listener within 2s")
	}
}

// TestAppEmitterCloseWaitsForInflightEmit pins check-and-call under the
// read lock: close (write lock) must wait for an in-flight emit, and no
// emit may enter the stub after close returns.
func TestAppEmitterCloseWaitsForInflightEmit(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var calls atomic.Int32
	e := &appEmitter{emit: func(string, any) {
		calls.Add(1)
		once.Do(func() { close(entered) })
		<-release
	}}
	go e.Emit("sentinel:event", nil)
	<-entered
	closed := make(chan struct{})
	go func() { e.close(); close(closed) }()
	select {
	case <-closed:
		t.Fatal("close returned while an emit was in flight, want it to wait for the read lock")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not return after the in-flight emit finished")
	}
	e.Emit("sentinel:event", nil)
	if got := calls.Load(); got != 1 {
		t.Errorf("emit stub calls = %d, want 1 (post-close emits dropped)", got)
	}
}

// TestAppEmitterClosedDrops verifies emits are dropped after the window
// exits (closed flag set), so shutdown cannot dispatch into a dead runtime.
func TestAppEmitterClosedDrops(t *testing.T) {
	called := false
	e := &appEmitter{emit: func(string, any) { called = true }}
	e.close()
	e.Emit("sentinel:event", nil)
	if called {
		t.Error("emit called after closed, want dropped")
	}
}

// TestAppEmitterUnwiredNoPanic verifies an unwired emitter drops safely
// instead of panicking before the host wires the emit func.
func TestAppEmitterUnwiredNoPanic(t *testing.T) {
	e := &appEmitter{}
	e.Emit("albion:snapshot", nil) // must not panic
}

// TestBackendOptionsCounts pins the conditional appends: device and items
// options are present only when their flags are set.
func TestBackendOptionsCounts(t *testing.T) {
	cases := []struct {
		device, items string
		want          int
	}{
		{"", "", 1},
		{"eth0", "", 2},
		{"", "/items", 2},
		{"eth0", "/items", 3},
	}
	for _, tc := range cases {
		if got := len(backendOptions(true, tc.device, tc.items)); got != tc.want {
			t.Errorf("backendOptions(device=%q, items=%q) len = %d, want %d", tc.device, tc.items, got, tc.want)
		}
	}
}

// TestShouldExport pins the discover flag gate in both directions.
func TestShouldExport(t *testing.T) {
	if !shouldExport(true) || shouldExport(false) {
		t.Error("shouldExport must mirror the discover flag")
	}
}

// TestAppEmitterConcurrentClose hammers Emit from many goroutines while
// close() lands: check-and-call under the read lock vs close under the
// write lock must be race-free, and emits after close are dropped.
func TestAppEmitterConcurrentClose(t *testing.T) {
	var calls atomic.Int32
	e := &appEmitter{emit: func(string, any) { calls.Add(1) }}
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 250; i++ {
				e.Emit("sentinel:event", nil)
			}
		}()
	}
	e.close()
	wg.Wait()

	before := calls.Load()
	e.Emit("sentinel:event", nil)
	if got := calls.Load(); got != before {
		t.Errorf("emit calls after close = %d, want unchanged %d (dropped)", got, before)
	}
}

// TestBackendOptionsDebugApplied verifies the debug flag actually reaches
// the backend (not hardcoded), via the exported IsDebug accessor.
func TestBackendOptionsDebugApplied(t *testing.T) {
	if svc := backend.New(backendOptions(false, "", "")...); svc.IsDebug() {
		t.Error("backendOptions(false) IsDebug = true, want false")
	}
	if svc := backend.New(backendOptions(true, "", "")...); !svc.IsDebug() {
		t.Error("backendOptions(true) IsDebug = false, want true")
	}
}

// TestBackendOptionsDeviceItemsApplied verifies the device and items
// flags land on the matching backend fields (not swapped, not dropped).
func TestBackendOptionsDeviceItemsApplied(t *testing.T) {
	cases := []struct {
		device, items string
		wantDevice    string
		wantItems     string
	}{
		{"", "", "", ""},
		{"eth0", "", "eth0", ""},
		{"", "/items", "", "/items"},
		{"eth0", "/items", "eth0", "/items"},
	}
	for _, tc := range cases {
		svc := backend.New(backendOptions(false, tc.device, tc.items)...)
		if got := backendField[string](svc, "device"); got != tc.wantDevice {
			t.Errorf("device=%q items=%q: device field = %q, want %q", tc.device, tc.items, got, tc.wantDevice)
		}
		if got := backendField[string](svc, "itemDBPath"); got != tc.wantItems {
			t.Errorf("device=%q items=%q: itemDBPath = %q, want %q", tc.device, tc.items, got, tc.wantItems)
		}
	}
}

func backendField[T any](svc *backend.Service, name string) T {
	v := reflect.ValueOf(svc).Elem().FieldByName(name)
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem().Interface().(T)
}

// TestAppOptionsServeTheFrontend verifies the application gets the service the
// frontend calls and the handler that serves its files.
func TestAppOptionsServeTheFrontend(t *testing.T) {
	svc := gui.NewService(gui.ServiceOptions{})
	opts := appOptions(svc)
	if len(opts.Services) != 1 || opts.Services[0].Instance() != any(svc) {
		t.Errorf("services = %v, want only the GUI service", opts.Services)
	}
	if opts.Assets.Handler == nil {
		t.Fatal("no handler serves the frontend files")
	}
	page := httptest.NewRecorder()
	opts.Assets.Handler.ServeHTTP(page, httptest.NewRequest("GET", "/", nil))
	if page.Code != 200 || !strings.Contains(page.Body.String(), "<title>Albion Lens</title>") {
		t.Errorf("frontend page: status %d, body %q", page.Code, page.Body)
	}
}

// TestLinuxPackageMatchesAppID verifies the package installs the launcher and
// icon under the id the window reports. Desktops pair a window with its
// launcher by that id, so a mismatch shows a generic taskbar icon.
func TestLinuxPackageMatchesAppID(t *testing.T) {
	if got := appOptions(gui.NewService(gui.ServiceOptions{})).Linux.ApplicationID; got != linuxAppID {
		t.Errorf("window id = %q, want %q", got, linuxAppID)
	}
	launcher := readTrimmedLines(t, "build/linux/"+linuxAppID+".desktop")
	if !slices.Contains(launcher, "Icon="+linuxAppID) {
		t.Errorf("launcher icon is not %q", linuxAppID)
	}
	nfpm := readTrimmedLines(t, "../../packaging/nfpm/albion-lens.yaml")
	for src, dst := range map[string]string{
		"linux/" + linuxAppID + ".desktop": "/usr/share/applications/" + linuxAppID + ".desktop",
		"appicon.svg":                      "/usr/share/icons/hicolor/scalable/apps/" + linuxAppID + ".svg",
		"linux/appicon-256.png":            "/usr/share/icons/hicolor/256x256/apps/" + linuxAppID + ".png",
	} {
		i := slices.Index(nfpm, "- src: ./cmd/gui/build/"+src)
		if i < 0 || i+1 >= len(nfpm) || nfpm[i+1] != "dst: "+dst {
			t.Errorf("package does not install %s as %s", src, dst)
		}
		if _, err := os.Stat("build/" + src); err != nil {
			t.Errorf("packaged file: %v", err)
		}
	}
}

// TestWindowsProgramsHaveTheIcon verifies both programs embed the icon file.
// The path is relative to the repository root, where the resource is built.
func TestWindowsProgramsHaveTheIcon(t *testing.T) {
	for _, name := range []string{"tui", "gui"} {
		info := readTrimmedLines(t, "../../packaging/windows/versioninfo."+name+".json")
		if !slices.Contains(info, `"IconPath": "packaging/windows/icon.ico"`) {
			t.Errorf("the %s executable has no icon", name)
		}
	}
	icon, err := os.ReadFile("../../packaging/windows/icon.ico")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(icon), "\x00\x00\x01\x00") {
		t.Error("icon.ico is not a Windows icon")
	}
}

// TestLocalBuildUsesSharedPackage verifies the local packaging tasks fill the
// shared package config with both programs, under the names it expects.
func TestLocalBuildUsesSharedPackage(t *testing.T) {
	tasks := strings.Join(readTrimmedLines(t, "build/linux/Taskfile.yml"), "\n")
	const config = "packaging/nfpm/albion-lens.yaml"
	for _, format := range []string{"deb", "rpm", "archlinux"} {
		if want := `-name "{{.PACKAGE_NAME}}" -format ` + format + ` -config ./` + config + " "; !strings.Contains(tasks, want) {
			t.Errorf("the %s task does not use %s", format, config)
		}
	}
	for _, want := range []string{
		"PACKAGE_NAME: albion-lens\n",
		"-o bin/albion-lens ./cmd/tui\n",
		"- cp {{.ROOT_DIR}}/{{.BIN_DIR}}/{{.APP_NAME}} bin/{{.APP_NAME}}\n",
	} {
		if !strings.Contains(tasks, want) {
			t.Errorf("Linux tasks are missing %q", want)
		}
	}
	if !slices.Contains(readTrimmedLines(t, "Taskfile.yml"), `APP_NAME: "albion-lens-gui"`) {
		t.Error("the GUI is not built as albion-lens-gui")
	}
	nfpm := readTrimmedLines(t, "../../"+config)
	for _, src := range []string{"./bin/albion-lens", "./bin/albion-lens-gui"} {
		if !slices.Contains(nfpm, "- src: "+src) {
			t.Errorf("package does not take %s", src)
		}
	}
}

// readTrimmedLines returns the lines of path without surrounding space, which
// also drops the CR of a Windows checkout.
func readTrimmedLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return lines
}
