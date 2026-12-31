//go:build gui

package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/cantalupo555/albion-lens/internal/console"
	"github.com/cantalupo555/albion-lens/internal/gui"
	"github.com/cantalupo555/albion-lens/internal/icons"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/internal/update"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/capture"
	"github.com/cantalupo555/albion-lens/pkg/gamedata"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// linuxAppID identifies the window to Linux desktops. It must equal the base
// name of the installed .desktop file, or the taskbar shows a generic icon.
const linuxAppID = "io.github.cantalupo555.albionlens"

// appVersion is stamped by release builds via -ldflags "-X main.appVersion=<version>".
// Without it the app does not look for new versions.
var appVersion string

//go:embed all:frontend/dist
var assets embed.FS

// appEmitter adapts the Wails application event bus to gui.Emitter. The
// emit func is wired after the app exists; once closed is set (window
// exited), further emits are dropped instead of dispatching into a
// terminated runtime while the session drains during Stop.
type appEmitter struct {
	mu     sync.RWMutex
	emit   func(name string, data any)
	closed bool
}

func (e *appEmitter) Emit(name string, data any) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.closed || e.emit == nil {
		return
	}
	e.emit(name, data)
}

// close drops all further emits; called after the window exits and
// before the session drains during Stop.
func (e *appEmitter) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
}

// wire connects the adapter to the running application's event bus. main
// calls it once the app exists; tests drive the same path.
func (e *appEmitter) wire(app *application.App) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.emit = func(name string, data any) { app.Event.Emit(name, data) }
}

// backendOptions builds the capture backend options from the CLI flags,
// mirroring the TUI wiring (debug always, device/items conditional).
func backendOptions(debug bool, device, items string) []backend.Option {
	opts := []backend.Option{backend.WithDebug(debug), backend.WithInstalledGame()}
	if device != "" {
		opts = append(opts, backend.WithDevice(device))
	}
	if items != "" {
		opts = append(opts, backend.WithGameFolder(items))
	}
	return opts
}

// shouldExport reports whether discovered events are exported on exit.
func shouldExport(discover bool) bool {
	return discover
}

// serviceOptions has the parts of the service that need no window.
func serviceOptions(backendOpts []backend.Option, discover bool, emitter gui.Emitter) gui.ServiceOptions {
	return gui.ServiceOptions{
		NewSession: func(notify func(level, message string)) gui.SessionHandle {
			mgr := session.New(session.Options{
				BackendOptions: backendOpts,
				Discovery:      discover,
				Notify:         notify,
			})
			return gui.NewManagerHandle(mgr)
		},
		Emitter: emitter,
		Updates: update.New(appVersion),
	}
}

// windowsWebviewFolder returns where Windows keeps the preferences of the page.
// The default follows the name of the program, which was albion-lens-gui.exe up
// to 0.9.0, so another folder would lose them.
func windowsWebviewFolder() string {
	return filepath.Join(os.Getenv("AppData"), "albion-lens-gui.exe")
}

// appOptions configures the desktop application around svc.
func appOptions(svc *gui.Service) application.Options {
	return application.Options{
		Name: title,
		// The default starts too late: a request during startup would end the
		// program without saving. runApp handles them all.
		DisableDefaultSignalHandler: true,
		Linux:                       application.LinuxOptions{ApplicationID: linuxAppID},
		Windows:                     application.WindowsOptions{WebviewUserDataPath: windowsWebviewFolder()},
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: application.ChainMiddleware(icons.New(gamePicture(svc)).Middleware, icons.NewSpells().Middleware),
		},
	}
}

// gamePicture returns the pictures of the game that svc uses.
func gamePicture(svc *gui.Service) func(name string) ([]byte, error) {
	var pictures gamedata.Pictures
	return func(name string) ([]byte, error) {
		folder := svc.GameFolder()
		if folder == "" {
			return nil, gamedata.ErrNotFound
		}
		return pictures.PNG(folder, name)
	}
}

// title names the app in its window and dialogs.
const title = "Albion Lens"

// captureHint goes with every capture error, printed or in a dialog.
const captureHint = "Check that you may capture: run with sudo/admin, or grant the binary (see cmd/gui/README.md)."

// terminal is what the program needs from package console.
type terminal struct {
	attach    func()
	onClose   func(quit func())
	showError func(title, message string)
}

// Replaced in tests, to see main using them.
var (
	term        = terminal{attach: console.Attach, onClose: console.OnClose, showError: console.ShowError}
	listDevices = capture.PrintDevices
)

// parseFlags joins the terminal first, since a wrong flag is reported there, or
// in a dialog without one.
func parseFlags(term terminal, flags *flag.FlagSet, args []string) error {
	term.attach()
	var message strings.Builder
	flags.Init(flags.Name(), flag.ContinueOnError) // exiting would skip the dialog
	flags.SetOutput(&message)
	defer flags.SetOutput(nil)
	err := flags.Parse(args)
	if err != nil {
		fmt.Fprint(os.Stderr, message.String())
		term.showError(title, message.String())
	}
	return err
}

// quitWhenRunning returns a function that closes app. Quit does nothing before
// Run, so a request made earlier is queued until then.
func quitWhenRunning(app *application.App) func() {
	return func() { application.InvokeAsync(app.Quit) }
}

// withoutPortals returns value, that of GDK_DEBUG, with the file dialogs of the desktop
// turned off. Linux keeps other programs away from one that may capture, so the
// desktop refuses to show a dialog for it, and GTK would wait for an answer without
// showing its own. A choice that the user made stays.
func withoutPortals(value string) string {
	switch {
	case strings.Contains(value, "portals"):
		return value
	case value == "":
		return "no-portals"
	}
	return value + ",no-portals"
}

// pickGameFolder asks for the game's folder. It returns nothing when the user
// gives up. The dialog stays in front of window.
func pickGameFolder(app *application.App, window application.Window) (string, error) {
	return withoutCancelError(app.Dialog.OpenFile().
		AttachToWindow(window).
		SetTitle("Choose the Albion Online folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		ShowHiddenFiles(true). // Steam is in one on Linux
		TreatsFilePackagesAsDirectories(true).
		PromptForSingleSelection())
}

// pickNewFile asks where to save a file. It returns nothing when the user gives up.
// The dialog stays in front of window.
func pickNewFile(app *application.App, window application.Window, name string) (string, error) {
	return withoutCancelError(app.Dialog.SaveFile().
		AttachToWindow(window).
		SetFilename(name).
		CanCreateDirectories(true).
		PromptForSingleSelection())
}

// withoutCancelError hides that Wails reports a closed dialog as an error on
// Windows.
func withoutCancelError(path string, err error) (string, error) {
	if err != nil && strings.Contains(err.Error(), "cancelled by user") {
		return "", nil
	}
	return path, err
}

// appSteps are the parts of a run, in the order they happen.
type appSteps struct {
	start  func() error // begins the capture
	run    func() error // shows the window until it closes
	finish func() error // saves the data, also when run failed
}

// runApp goes through steps with Ctrl+C handled from the start. Errors are shown
// last: a dialog waits for a click, and data must be saved by then.
func runApp(term terminal, quit func(), steps appSteps) error {
	term.onClose(quit)
	if err := steps.start(); err != nil {
		term.showError(title, "Could not start the capture. "+captureHint+"\n\n"+err.Error())
		return fmt.Errorf("start capture session: %w", err)
	}
	runErr, finishErr := steps.run(), steps.finish()
	if runErr != nil {
		term.showError(title, "The window could not open.\n\n"+runErr.Error())
		runErr = fmt.Errorf("run gui: %w", runErr)
	}
	if finishErr != nil {
		term.showError(title, "Could not save the discovered events.\n\n"+finishErr.Error())
		finishErr = fmt.Errorf("save discovered events: %w", finishErr)
	}
	return errors.Join(runErr, finishErr)
}

func main() {
	listFlag := flag.Bool("list", false, "list capture devices and exit")
	deviceFlag := flag.String("device", "", "capture device name (empty = all available)")
	debugFlag := flag.Bool("debug", false, "enable handler debug output")
	discoverFlag := flag.Bool("discover", false, "dump discovered events to output/ on exit")
	itemsFlag := flag.String("items", "", "folder of the game, for item names, dungeon tiers and maps (default: found by itself)")
	switch err := parseFlags(term, flag.CommandLine, os.Args[1:]); {
	case errors.Is(err, flag.ErrHelp):
		return
	case err != nil:
		os.Exit(2)
	}

	if *listFlag {
		if err := listDevices(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			term.showError(title, "Could not list the capture devices. "+captureHint+"\n\n"+err.Error())
			os.Exit(1)
		}
		return
	}

	if runtime.GOOS == "linux" { // before GTK starts
		if err := os.Setenv("GDK_DEBUG", withoutPortals(os.Getenv("GDK_DEBUG"))); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}

	backendOpts := backendOptions(*debugFlag, *deviceFlag, *itemsFlag)

	emitter := &appEmitter{}
	var app *application.App // set before the window, and so any click, exists
	var window application.Window
	options := serviceOptions(backendOpts, *discoverFlag, emitter)
	options.PickFolder = func() (string, error) { return pickGameFolder(app, window) }
	options.PickNewFile = func(name string) (string, error) { return pickNewFile(app, window, name) }
	options.OpenURL = func(url string) error { return app.Browser.OpenURL(url) }
	svc := gui.NewService(options)

	app = application.New(appOptions(svc))
	emitter.wire(app)

	err := runApp(term, quitWhenRunning(app), appSteps{
		start: func() error {
			err := svc.Start()
			if err != nil {
				for _, entry := range svc.GetSnapshot().Logs {
					fmt.Fprintf(os.Stderr, "%s: %s\n", entry.Level, entry.Message)
				}
				fmt.Fprintln(os.Stderr, captureHint)
			}
			return err
		},
		run: func() error {
			window = app.Window.NewWithOptions(application.WebviewWindowOptions{
				Title:  title,
				Width:  1280,
				Height: 800,
			})
			return app.Run()
		},
		finish: func() error {
			emitter.close()
			svc.SetLogFallback(os.Stderr)
			svc.Stop()
			if !shouldExport(*discoverFlag) {
				return nil
			}
			path, err := svc.ExportDiscoveredEvents()
			if err != nil {
				return err
			}
			fmt.Printf("Discovered events saved to %s\n", path)
			return nil
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
