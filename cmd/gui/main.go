//go:build gui

package main

import (
	"embed"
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

func main() {
	listFlag := flag.Bool("list", false, "list capture devices and exit")
	deviceFlag := flag.String("device", "", "capture device name (empty = all available)")
	debugFlag := flag.Bool("debug", false, "enable handler debug output")
	discoverFlag := flag.Bool("discover", false, "dump discovered events to output/ on exit")
	itemsFlag := flag.String("items", "", "path to item database directory")
	console.Attach() // before anything prints, the flag errors included
	flag.CommandLine.SetOutput(os.Stderr)
	flag.Parse()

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
	// Quit does nothing before Run, so a request made while starting is queued.
	console.OnClose(func() { application.InvokeAsync(app.Quit) })

	if err := svc.Start(); err != nil {
		for _, entry := range svc.GetSnapshot().Logs {
			fmt.Fprintf(os.Stderr, "%s: %s\n", entry.Level, entry.Message)
		}
		fmt.Fprintln(os.Stderr, "Check capture permissions: run with sudo/admin, or grant the binary (see cmd/gui/README.md).")
		console.ShowError("Albion Lens", "Could not start the capture. Check that Npcap is installed.\n\n"+err.Error())
		log.Fatalf("start capture session: %v", err)
	}

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Albion Lens",
		Width:  1280,
		Height: 800,
	})

	runErr := app.Run()
	emitter.close()
	svc.SetLogFallback(os.Stderr)
	svc.Stop()

	if shouldExport(*discoverFlag) {
		if path, err := svc.ExportDiscoveredEvents(); err != nil {
			if runErr != nil {
				fmt.Fprintf(os.Stderr, "run gui: %v\n", runErr)
			}
			fmt.Fprintf(os.Stderr, "Error saving discovered events: %v\n", err)
			os.Exit(1)
		} else {
			fmt.Printf("Discovered events saved to %s\n", path)
		}
	}

	if runErr != nil {
		console.ShowError("Albion Lens", "The window could not open.\n\n"+runErr.Error())
		log.Fatalf("run gui: %v", runErr)
	}
}
