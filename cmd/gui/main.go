//go:build gui

package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/cantalupo555/albion-lens/internal/console"
	"github.com/cantalupo555/albion-lens/internal/gui"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/capture"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// linuxAppID identifies the window to Linux desktops. It must equal the base
// name of the installed .desktop file, or the taskbar shows a generic icon.
const linuxAppID = "io.github.cantalupo555.albionlens"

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
	opts := []backend.Option{backend.WithDebug(debug)}
	if device != "" {
		opts = append(opts, backend.WithDevice(device))
	}
	if items != "" {
		opts = append(opts, backend.WithItemDatabasePath(items))
	}
	return opts
}

// shouldExport reports whether discovered events are exported on exit.
func shouldExport(discover bool) bool {
	return discover
}

// appOptions configures the desktop application around svc.
func appOptions(svc *gui.Service) application.Options {
	return application.Options{
		Name:  "Albion Lens",
		Linux: application.LinuxOptions{ApplicationID: linuxAppID},
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	}
}

// terminal is what the program needs from package console, so that tests can
// see it being used.
type terminal struct {
	attach    func()
	onClose   func(quit func())
	showError func(title, message string)
}

// parseFlags joins the terminal first, since a wrong flag is reported there.
func parseFlags(term terminal, flags *flag.FlagSet, args []string) error {
	term.attach()
	return flags.Parse(args)
}

// appSteps are the parts of a run, in the order they happen.
type appSteps struct {
	start  func() error // begins the capture
	run    func() error // shows the window until it closes
	finish func() error // saves the data, also when run failed
}

// runApp goes through steps with Ctrl+C handled from the start. Quitting does
// nothing before the app runs, so queue holds a request made earlier. Errors
// are shown last: a dialog waits for a click, and data must be saved by then.
func runApp(term terminal, queue func(func()), quit func(), steps appSteps) error {
	term.onClose(func() { queue(quit) })
	if err := steps.start(); err != nil {
		term.showError("Albion Lens", "Could not start the capture. Check that Npcap is installed.\n\n"+err.Error())
		return fmt.Errorf("start capture session: %w", err)
	}
	runErr, finishErr := steps.run(), steps.finish()
	if runErr != nil {
		term.showError("Albion Lens", "The window could not open.\n\n"+runErr.Error())
		runErr = fmt.Errorf("run gui: %w", runErr)
	}
	if finishErr != nil {
		term.showError("Albion Lens", "Could not save the discovered events.\n\n"+finishErr.Error())
		finishErr = fmt.Errorf("save discovered events: %w", finishErr)
	}
	return errors.Join(runErr, finishErr)
}

func main() {
	term := terminal{attach: console.Attach, onClose: console.OnClose, showError: console.ShowError}
	listFlag := flag.Bool("list", false, "list capture devices and exit")
	deviceFlag := flag.String("device", "", "capture device name (empty = all available)")
	debugFlag := flag.Bool("debug", false, "enable handler debug output")
	discoverFlag := flag.Bool("discover", false, "dump discovered events to output/ on exit")
	itemsFlag := flag.String("items", "", "path to item database directory")
	_ = parseFlags(term, flag.CommandLine, os.Args[1:]) // exits on an error

	if *listFlag {
		if err := capture.PrintDevices(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	backendOpts := backendOptions(*debugFlag, *deviceFlag, *itemsFlag)

	emitter := &appEmitter{}
	svc := gui.NewService(gui.ServiceOptions{
		NewSession: func(notify func(level, message string)) gui.SessionHandle {
			mgr := session.New(session.Options{
				BackendOptions: backendOpts,
				Discovery:      *discoverFlag,
				Notify:         notify,
			})
			return gui.NewManagerHandle(mgr)
		},
		Emitter: emitter,
	})

	app := application.New(appOptions(svc))
	emitter.wire(app)

	err := runApp(term, application.InvokeAsync, app.Quit, appSteps{
		start: func() error {
			err := svc.Start()
			if err != nil {
				for _, entry := range svc.GetSnapshot().Logs {
					fmt.Fprintf(os.Stderr, "%s: %s\n", entry.Level, entry.Message)
				}
				fmt.Fprintln(os.Stderr, "Check capture permissions: run with sudo/admin, or grant the binary (see cmd/gui/README.md).")
			}
			return err
		},
		run: func() error {
			app.Window.NewWithOptions(application.WebviewWindowOptions{
				Title:  "Albion Lens",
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
