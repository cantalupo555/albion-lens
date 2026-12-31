//go:build gui

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/cantalupo555/albion-lens/internal/gametest"
	"github.com/cantalupo555/albion-lens/internal/gui"
	"github.com/cantalupo555/albion-lens/internal/icons"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/photon"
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
		{"", "", 2},
		{"eth0", "", 3},
		{"", "/items", 3},
		{"eth0", "/items", 4},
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
		if got := backendField[string](svc, "gameFolder"); got != tc.wantItems {
			t.Errorf("device=%q items=%q: gameFolder = %q, want %q", tc.device, tc.items, got, tc.wantItems)
		}
		if !backendField[bool](svc, "installedGame") {
			t.Error("the installed game is not read")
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
	if !opts.DisableDefaultSignalHandler {
		t.Error("two signal handlers would quit the app twice")
	}
	if opts.Assets.Handler == nil {
		t.Fatal("no handler serves the frontend files")
	}
	for _, path := range []string{icons.Path, icons.SpellPath} {
		icon := httptest.NewRecorder() // a wrong name, which is answered without a download
		opts.Assets.Middleware(opts.Assets.Handler).ServeHTTP(icon, httptest.NewRequest("GET", path+"wrong.png", nil))
		if icon.Code != 404 || !strings.Contains(icon.Body.String(), icons.ErrUnknown.Error()) {
			t.Errorf("%s: status %d, body %q", path, icon.Code, icon.Body)
		}
	}
	// A fresh clone has no built frontend to embed. CI always builds it first,
	// so there a missing one is a failure.
	if _, err := assets.Open("frontend/dist/index.html"); err != nil && os.Getenv("CI") == "" {
		t.Skip("frontend not built: run pnpm --dir cmd/gui/frontend run build")
	}
	page := httptest.NewRecorder()
	opts.Assets.Handler.ServeHTTP(page, httptest.NewRequest("GET", "/", nil))
	if page.Code != 200 || !strings.Contains(page.Body.String(), "<title>Albion Lens</title>") {
		t.Errorf("frontend page: status %d, body %q", page.Code, page.Body)
	}
}

// TestWindowsKeepsThePreferencesFolder verifies that the new name of the program
// does not lose the preferences saved by 0.9.0.
func TestWindowsKeepsThePreferencesFolder(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("AppData", folder)
	got := appOptions(gui.NewService(gui.ServiceOptions{})).Windows.WebviewUserDataPath
	if want := filepath.Join(folder, "albion-lens-gui.exe"); got != want {
		t.Errorf("preferences are in %q, want %q, where 0.9.0 has them", got, want)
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
	if !strings.HasPrefix(string(icon), "\x00\x00\x01\x00") || len(icon) < 6 {
		t.Fatal("icon.ico is not a Windows icon")
	}
	count := int(binary.LittleEndian.Uint16(icon[4:]))
	if count == 0 || len(icon) < 6+16*count {
		t.Fatalf("icon.ico lists %d images in %d bytes", count, len(icon))
	}
	for i := range count {
		entry := icon[6+16*i:]
		size, offset := uint64(binary.LittleEndian.Uint32(entry[8:])), uint64(binary.LittleEndian.Uint32(entry[12:]))
		if offset < uint64(6+16*count) || size < 8 || offset+size > uint64(len(icon)) {
			t.Errorf("image %d is outside the file: offset %d, size %d", i, offset, size)
			continue
		}
		// Each image is a PNG or a bitmap, which starts with its header size.
		if data := string(icon[offset:]); !strings.HasPrefix(data, "\x89PNG\r\n\x1a\n") && !strings.HasPrefix(data, "\x28\x00\x00\x00") {
			t.Errorf("image %d has no image data", i)
		}
	}
}

// TestLocalBuildUsesSharedPackage verifies the local packaging tasks fill the
// shared package config with both programs, under the names it expects.
func TestLocalBuildUsesSharedPackage(t *testing.T) {
	tasks := strings.Join(readTrimmedLines(t, "build/linux/Taskfile.yml"), "\n")
	const config = "packaging/nfpm/albion-lens.yaml"
	for name, format := range map[string]string{"deb": "deb", "rpm": "rpm", "aur": "archlinux"} {
		_, task, _ := strings.Cut(tasks, "\ngenerate:"+name+":\n")
		task, _, _ = strings.Cut(task, "\n\n")
		// The config names its files from the repository root.
		want := "dir: '{{.REPO_DIR}}'\ncmds:\n- task: stage:package\n" +
			`- wails3 tool package -name "{{.PACKAGE_NAME}}" -format ` + format + " -config ./" + config + " -out {{.ROOT_DIR}}/bin"
		if !strings.Contains(task, want) {
			t.Errorf("generate:%s = %q, want %q in it", name, task, want)
		}
	}
	for _, want := range []string{
		"PACKAGE_NAME: albion-lens\n",
		"REPO_DIR: '{{.ROOT_DIR}}/../..'\n",
		// The env keeps the names Go uses: the rpm and Arch tasks export others.
		"stage:package:\nsummary: Puts the TUI and the GUI where the shared package config expects them\ninternal: true\ndir: '{{.REPO_DIR}}'\ncmds:\n- mkdir -p bin\n" +
			`- go build -trimpath -buildvcs=false -ldflags="-w -s -X main.appVersion={{.APP_VERSION}}" -o bin/albion-lens ./cmd/tui` + "\n" +
			"- cp {{.ROOT_DIR}}/{{.BIN_DIR}}/{{.APP_NAME}} bin/{{.APP_NAME}}\nenv:\nGOOS: linux\nGOARCH: '{{.ARCH | default ARCH}}'\n",
		// An exact name leaves out old albion-lens-gui packages.
		`sign --input "{{.BIN_DIR}}/{{.PACKAGE_NAME}}.deb" `,
		`sign --input "{{.BIN_DIR}}/{{.PACKAGE_NAME}}.rpm" `,
	} {
		if !strings.Contains(tasks, want) {
			t.Errorf("Linux tasks are missing %q", want)
		}
	}
	if !slices.Contains(readTrimmedLines(t, "Taskfile.yml"), `APP_NAME: "albion-lens-gui"`) {
		t.Error("the GUI is not built as albion-lens-gui")
	}
	nfpm := readTrimmedLines(t, "../../"+config)
	for _, name := range []string{"albion-lens", "albion-lens-gui"} {
		i := slices.Index(nfpm, "- src: ./bin/"+name)
		if i < 0 || i+1 >= len(nfpm) || nfpm[i+1] != "dst: /usr/bin/"+name {
			t.Errorf("package does not install ./bin/%s as /usr/bin/%s", name, name)
		}
	}
}

// TestLinuxPackageDependencyNames pins the library names, which differ on each
// distribution. A wrong one leaves the GUI without its libraries, or both
// programs without the tool that lets them capture.
func TestLinuxPackageDependencyNames(t *testing.T) {
	nfpm := strings.Join(readTrimmedLines(t, "../../packaging/nfpm/albion-lens.yaml"), "\n")
	common, overrides, _ := strings.Cut(nfpm, "\noverrides:\n")
	deb, rest, _ := strings.Cut(overrides, "\nrpm:\n")
	rpm, arch, _ := strings.Cut(rest, "\narchlinux:\n")
	for format, c := range map[string]struct{ section, want string }{
		"deb capture": {common, "\ndepends:\n- libcap2-bin\n"},
		"rpm capture": {rpm, "\ndepends:\n- /usr/sbin/setcap\n"},
		"deb":         {deb, "\nrecommends:\n- libgtk-4-1\n- libwebkitgtk-6.0-4\n- desktop-file-utils"},
		"rpm":         {rpm, "\nrecommends:\n- libgtk-4.so.1()(64bit)\n- libwebkitgtk-6.0.so.4()(64bit)\n- desktop-file-utils"},
		"archlinux":   {arch, "\ndepends:\n- libcap\n- gtk4\n- webkitgtk-6.0\n- desktop-file-utils\nscripts:"},
	} {
		if !strings.Contains(c.section, c.want) {
			t.Errorf("%s dependencies are not %q", format, c.want)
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

// TestParseFlagsJoinsTheTerminalFirst verifies a wrong flag is reported on the
// stderr that attaching puts in place.
func TestParseFlagsJoinsTheTerminalFirst(t *testing.T) {
	original := os.Stderr
	defer func() { os.Stderr = original }()
	attached, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer attached.Close()
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	dialog := ""
	term := terminal{
		attach:    func() { os.Stderr = attached },
		showError: func(_, message string) { dialog = message },
	}
	if err := parseFlags(term, flags, []string{"-wrong"}); err == nil {
		t.Error("a wrong flag was accepted")
	}
	if got, err := os.ReadFile(attached.Name()); err != nil || !strings.Contains(string(got), "-wrong") {
		t.Errorf("the terminal shows %q, %v", got, err)
	} else if dialog != string(got) {
		t.Errorf("the dialog shows %q, want %q", dialog, got)
	}
}

// TestRunApp verifies the order of a run: Ctrl+C is handled before the capture
// starts, and every error is shown, but only after the data was saved.
func TestRunApp(t *testing.T) {
	failed := errors.New("failed")
	for _, tc := range []struct {
		name                        string
		startErr, runErr, finishErr error
		want                        []string
	}{
		{"closes normally", nil, nil, nil, []string{"handle Ctrl+C", "start", "run", "finish"}},
		{"no capture", failed, nil, nil, []string{"handle Ctrl+C", "start", "show: Could not start the capture"}},
		{"no window", nil, failed, nil, []string{"handle Ctrl+C", "start", "run", "finish", "show: The window could not open"}},
		{"events not saved", nil, nil, failed, []string{"handle Ctrl+C", "start", "run", "finish", "show: Could not save the discovered events"}},
		{"neither", nil, failed, errors.New("full disk: failed"), []string{
			"handle Ctrl+C", "start", "run", "finish", "show: The window could not open", "show: Could not save the discovered events",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			step := func(name string) { got = append(got, name) }
			term := terminal{
				onClose: func(func()) { step("handle Ctrl+C") },
				showError: func(_, message string) {
					if !strings.HasSuffix(message, "failed") {
						t.Errorf("message %q lacks the cause", message)
					}
					summary, _, _ := strings.Cut(message, ".")
					step("show: " + summary)
				},
			}
			err := runApp(term, nil, appSteps{
				start:  func() error { step("start"); return tc.startErr },
				run:    func() error { step("run"); return tc.runErr },
				finish: func() error { step("finish"); return tc.finishErr },
			})
			if !slices.Equal(got, tc.want) {
				t.Errorf("steps = %q, want %q", got, tc.want)
			}
			for _, want := range []error{tc.startErr, tc.runErr, tc.finishErr} {
				if want != nil && !errors.Is(err, want) {
					t.Errorf("err = %v, want it to include %v", err, want)
				}
			}
			if tc.name == "closes normally" && err != nil {
				t.Errorf("err = %v, want none", err)
			}
		})
	}
}

// mainArgs makes TestMainAsProgram run main with these arguments.
const mainArgs = "ALBION_GUI_TEST_ARGS"

// TestMainAsProgram is not a test: TestMainUsesTheTerminal runs it on its own.
func TestMainAsProgram(t *testing.T) {
	args, ok := os.LookupEnv(mainArgs)
	if !ok {
		t.Skip("run by TestMainUsesTheTerminal")
	}
	term = terminal{
		attach: func() { fmt.Println("attach") },
		onClose: func(quit func()) {
			quit()
			// Wails keeps here what waits for Run.
			waiting := reflect.ValueOf(application.Get()).Elem().FieldByName("earlyDispatch")
			fmt.Println("quit requests waiting:", waiting.Len())
			fmt.Println("GDK_DEBUG:", os.Getenv("GDK_DEBUG"))
		},
		showError: func(_, message string) {
			summary, _, _ := strings.Cut(message, "\n")
			fmt.Println("dialog:", summary)
		},
	}
	listDevices = func() error { return errors.New("no driver") }
	os.Args = append(os.Args[:1], strings.Fields(args)...)
	main()
}

// TestMainUsesTheTerminal verifies main joins the terminal, reports errors in a
// dialog too, and keeps a quit request made while the capture starts.
func TestMainUsesTheTerminal(t *testing.T) {
	gametest.Isolate(t) // the program looks for the game and stores what it reads
	t.Setenv("GDK_DEBUG", "frames")
	gdkDebug := "GDK_DEBUG: frames\n"
	if runtime.GOOS == "linux" {
		gdkDebug = "GDK_DEBUG: frames,no-portals\n"
	}
	for _, tc := range []struct {
		args string
		exit int
		want []string
	}{
		{"-wrong", 2, []string{"attach", "dialog: flag provided but not defined: -wrong"}},
		{"-help", 0, []string{"attach", "dialog: Usage of "}},
		{"-list", 1, []string{"attach", "no driver", "dialog: Could not list the capture devices. " + captureHint}},
		{"-device albion-lens-no-such-device", 1, []string{
			"attach", "quit requests waiting: 1", gdkDebug, captureHint, "dialog: Could not start the capture. " + captureHint,
		}},
	} {
		t.Run(tc.args, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainAsProgram$")
			cmd.Env = append(os.Environ(), mainArgs+"="+tc.args)
			out, _ := cmd.CombinedOutput()
			if got := cmd.ProcessState.ExitCode(); got != tc.exit {
				t.Errorf("exit = %d, want %d", got, tc.exit)
			}
			rest := string(out)
			for _, want := range tc.want {
				_, after, found := strings.Cut(rest, want)
				if !found {
					t.Fatalf("missing %q, in this order, in:\n%s", want, out)
				}
				rest = after
			}
		})
	}
}

func TestWithoutCancelError(t *testing.T) {
	failed := errors.New("no dialog")
	for _, tc := range []struct {
		folder       string
		err, wantErr error
	}{
		{"/games", nil, nil},
		{"", nil, nil},
		{"", errors.New("cancelled by user"), nil},
		{"", failed, failed},
	} {
		if folder, err := withoutCancelError(tc.folder, tc.err); folder != tc.folder || err != tc.wantErr {
			t.Errorf("%q, %v: got %q, %v", tc.folder, tc.err, folder, err)
		}
	}
}

// Without the version the app never tells about new ones, and nothing else shows it.
func TestReleasesStampTheVersion(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	builds := regexp.MustCompile(`go build -tags production,gui .*`).FindAllString(string(workflow), -1)
	if len(builds) != 3 {
		t.Errorf("%d builds of the desktop app, want 3", len(builds))
	}
	for _, build := range builds {
		if !strings.Contains(build, "-X main.appVersion=${{ steps.version.outputs.VERSION }}") {
			t.Errorf("no version in %s", build)
		}
	}
	if appVersion != "" {
		t.Errorf("version %q in a build that is not a release", appVersion)
	}
	defer func() { appVersion = "" }()
	appVersion = "1.2.3"
	if got := serviceOptions(nil, false, nil).Updates.Current(); got != "1.2.3" {
		t.Errorf("looks for versions newer than %q", got)
	}
}

func TestServiceOptions(t *testing.T) {
	gametest.Isolate(t)
	emitter := &appEmitter{}
	for _, on := range []bool{true, false} {
		options := serviceOptions([]backend.Option{backend.WithDebug(on)}, on, emitter)
		if options.Emitter != gui.Emitter(emitter) {
			t.Error("another emitter")
		}
		snap := options.NewSession(func(string, string) {}).Source().Snapshot()
		if snap.Discovery != on || snap.Debug != on {
			t.Errorf("discovery %v and debug %v, want %v", snap.Discovery, snap.Debug, on)
		}
	}

	// A history that cannot be read gives a warning, before the capture fails.
	path := filepath.Join(os.Getenv("XDG_DATA_HOME"), "albion-lens", "fame-history.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	var warnings []string
	options := serviceOptions([]backend.Option{backend.WithDevice("albion-lens-no-such-device")}, false, emitter)
	_ = options.NewSession(func(_, message string) { warnings = append(warnings, message) }).Start()
	if !strings.Contains(strings.Join(warnings, "\n"), "could not load persisted state") {
		t.Errorf("warnings = %q", warnings)
	}
}

type gameSource struct{ gui.Source }

func (gameSource) Events() <-chan backend.GameEvent { return nil }
func (gameSource) Stats() <-chan *photon.Stats      { return nil }
func (gameSource) OnlineStatus() <-chan bool        { return nil }

type gameSession struct {
	gui.SessionHandle
	folder *string
}

func (gameSession) SetDamageResetOnMap(bool) {}

func (s gameSession) Start() error       { return nil }
func (s gameSession) Stop()              {}
func (s gameSession) Source() gui.Source { return gameSource{} }
func (s gameSession) GameFolder() string { return *s.folder }

type unknownItems struct{}

func (unknownItems) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
}

// TestAppOptionsUseTheGamePictures asks the application for icons that the image
// service does not have.
func TestAppOptionsUseTheGamePictures(t *testing.T) {
	gametest.Isolate(t)
	network := http.DefaultTransport
	http.DefaultTransport = unknownItems{}
	t.Cleanup(func() { http.DefaultTransport = network })
	game := func(picture string) string {
		folder := filepath.Join(t.TempDir(), "StreamingAssets", "GameData")
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		gametest.WritePictures(t, folder, gametest.Sheet{Pictures: map[string][4]int32{picture: {0, 0, 2, 2}}})
		return folder
	}
	folder := ""
	svc := gui.NewService(gui.ServiceOptions{
		NewSession: func(func(string, string)) gui.SessionHandle { return gameSession{folder: &folder} },
		Emitter:    &appEmitter{},
	})
	assets := appOptions(svc).Assets
	ask := func(name string, want int) {
		t.Helper()
		icon := httptest.NewRecorder()
		assets.Middleware(assets.Handler).ServeHTTP(icon, httptest.NewRequest("GET", icons.Path+name+".png", nil))
		if icon.Code != want || (want == 200) != strings.HasPrefix(icon.Body.String(), "\x89PNG") {
			t.Errorf("%s: status %d with %d bytes, want %d", name, icon.Code, icon.Body.Len(), want)
		}
	}
	ask("COIN", 404) // before the start
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	ask("COIN", 404) // no game yet
	folder = game("COIN")
	ask("COIN", 200)
	ask("BONE", 404)
	folder = game("BONE") // the user chose another one
	ask("BONE", 200)
}

func TestWithoutPortals(t *testing.T) {
	for value, want := range map[string]string{
		"":                  "no-portals",
		"frames":            "frames,no-portals",
		"portals":           "portals",
		"no-portals":        "no-portals",
		"frames,portals":    "frames,portals",
		"no-portals,frames": "no-portals,frames",
	} {
		if got := withoutPortals(value); got != want {
			t.Errorf("withoutPortals(%q) = %q, want %q", value, got, want)
		}
	}
}
