package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cantalupo555/albion-lens/internal/session"
	"github.com/cantalupo555/albion-lens/internal/tui"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/capture"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// appVersion is stamped by release builds via -ldflags "-X main.appVersion=<tag>".
var appVersion string

const (
	bulkEventChannelSize = 5 // 5 batches × eventBatchSize = 250 events buffered
	statsChannelSize     = 10
	eventBatchSize       = 50
	eventFlushInterval   = 50 * time.Millisecond
)

// writeVersionBanner prints the stamped release version to w when set;
// unstamped dev builds stay silent. Referencing appVersion here also
// keeps it reachable so the linker does not deadcode-eliminate the
// -X stamp.
func writeVersionBanner(w io.Writer, version string) {
	if version != "" {
		fmt.Fprintf(w, "albion-lens %s\n", version)
	}
}

func main() {
	// Parse command line flags
	listDevices := flag.Bool("list", false, "List available network devices")
	deviceName := flag.String("device", "", "Specific device to capture on (captures all if not specified)")
	debug := flag.Bool("debug", false, "Enable debug output")
	discover := flag.Bool("discover", false, "Enable discovery mode to log all events (dumps JSON to output/ on exit)")
	itemsPath := flag.String("items", "", "Folder of the game, for item names, dungeon tiers and maps (default: found by itself)")
	gui := flag.Bool(guiFlagName, false, "Open the desktop GUI instead of the terminal UI")
	flag.Parse()

	if *gui {
		os.Exit(launchGUI(os.Executable, guiArgs(flag.CommandLine), os.Stdout, os.Stderr))
	}
	writeVersionBanner(os.Stderr, appVersion)

	// List devices if requested
	if *listDevices {
		if err := capture.PrintDevices(); err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Create backend options from the CLI flags.
	opts := []backend.Option{
		backend.WithDebug(*debug),
		backend.WithInstalledGame(),
	}
	if *deviceName != "" {
		opts = append(opts, backend.WithDevice(*deviceName))
	}
	if *itemsPath != "" {
		opts = append(opts, backend.WithGameFolder(*itemsPath))
	}

	// Channels for TUI communication.
	bulkEventChan := make(chan tui.BulkEventMsg, bulkEventChannelSize)
	statsChan := make(chan *photon.Stats, statsChannelSize)

	var uiDone atomic.Bool
	notify := newNotifier(bulkEventChan, &uiDone, os.Stdout)

	// The shared session owns capture startup, persistence, region switching,
	// periodic/cluster saves, and shutdown. The backend is constructed eagerly
	// by New, so the bridges subscribe before Start exactly like the
	// pre-extraction TUI; startup events are drained instead of filling the
	// backend buffer.
	mgr := session.New(session.Options{
		BackendOptions: opts,
		Discovery:      *discover,
		Notify:         notify,
	})
	svc := mgr.Service()

	// Bridge backend events to TUI with batching.
	go bridgeEvents(svc.Events, bulkEventChan, svc.ParserStats)

	// Bridge backend stats to TUI.
	go func() {
		for stats := range svc.Stats {
			select {
			case statsChan <- stats:
			default:
				// Stats channel full - not critical
			}
		}
	}()

	if err := mgr.Start(); err != nil {
		fmt.Printf("Error starting capture: %v\n", err)
		fmt.Println("Try running with sudo or as administrator.")
		os.Exit(1)
	}

	// Send the initial status event without blocking: startup diagnostics may
	// already have filled the channel, and the TUI has not started consuming
	// yet. The initial status is informational and can be dropped.
	enqueueInitialStatus(bulkEventChan, time.Now())

	// Create and run TUI.
	model := tui.New(svc, bulkEventChan, statsChan)
	p := tea.NewProgram(model)

	if _, err := p.Run(); err != nil {
		fmt.Printf("Error running TUI: %v\n", err)
		uiDone.Store(true)
		mgr.Stop()
		os.Exit(1)
	}

	// Shutdown: the session gates cluster saves, drains in-flight writes,
	// performs the final save, stops capture, and drains the region watcher.
	// Mark the UI loop as finished first so shutdown diagnostics are visible
	// on stdout instead of being queued to a channel with no consumer.
	uiDone.Store(true)
	mgr.Stop()

	// In discovery mode, persist the captured event map so unmapped events
	// (e.g. the dungeon-closure notification) can be identified offline.
	if *discover {
		if path, err := mgr.ExportDiscoveredEvents("output"); err != nil {
			fmt.Printf("Error saving discovered events: %v\n", err)
		} else {
			fmt.Printf("Discovered events saved to %s\n", path)
		}
	}
}

// enqueueInitialStatus sends the startup info batch without blocking. The
// channel may already be full of startup diagnostics; dropping this
// informational event is preferable to deadlocking before the TUI starts.
func enqueueInitialStatus(ch chan<- tui.BulkEventMsg, now time.Time) bool {
	select {
	case ch <- tui.BulkEventMsg{{
		Type:      "info",
		Message:   "Waiting for Albion Online traffic...",
		Timestamp: now,
	}}:
		return true
	default:
		return false
	}
}

// newNotifier returns the session diagnostic sink used by the TUI. It writes
// to the event-log channel so diagnostics are visible during operation. When
// the channel is full, or after the TUI loop has exited (uiDone), it falls
// back to out. The channel-full fallback is an accepted trade-off: warnings
// are rare and the buffer is sized to absorb bursts; after the loop exits,
// queueing would lose the message because no consumer remains.
func newNotifier(bulkEventChan chan<- tui.BulkEventMsg, uiDone *atomic.Bool, out io.Writer) func(level, message string) {
	return func(level, message string) {
		if uiDone != nil && uiDone.Load() {
			fmt.Fprintln(out, message)
			return
		}
		select {
		case bulkEventChan <- tui.BulkEventMsg{{
			Type:      level,
			Message:   message,
			Timestamp: time.Now(),
		}}:
		default:
			fmt.Fprintln(out, message)
		}
	}
}

// bridgeEvents reads game events from eventsCh, batches them, and forwards
// them as BulkEventMsg to bulkEventChan. When the channel is full, dropped
// events are counted via statsFn.
func bridgeEvents(
	eventsCh <-chan backend.GameEvent,
	bulkEventChan chan<- tui.BulkEventMsg,
	statsFn func() *photon.Stats,
) {
	buffer := make([]tui.EventMsg, 0, eventBatchSize)
	ticker := time.NewTicker(eventFlushInterval)
	defer ticker.Stop()

	flush := func() {
		if len(buffer) == 0 {
			return
		}
		// Create a copy of the buffer to send
		msg := make(tui.BulkEventMsg, len(buffer))
		copy(msg, buffer)

		select {
		case bulkEventChan <- msg:
			// Success
		default:
			// Channel full, drop ENTIRE batch
			if stats := statsFn(); stats != nil {
				// Increment dropped count for each event in the batch
				for i := 0; i < len(buffer); i++ {
					stats.IncrEventsDropped()
				}
			}
		}
		// Reset buffer
		buffer = buffer[:0]
	}

	for {
		select {
		case event, ok := <-eventsCh:
			if !ok {
				// Channel closed
				flush()
				return
			}

			// Add to buffer
			buffer = append(buffer, tui.EventMsg{
				Type:      string(event.Type),
				Message:   event.Message,
				Timestamp: event.Timestamp,
				Data:      event.Data,
			})

			// Flush if full
			if len(buffer) >= eventBatchSize {
				flush()
				// Reset ticker to avoid double flushing
				ticker.Reset(eventFlushInterval)
			}

		case <-ticker.C:
			flush()
		}
	}
}
