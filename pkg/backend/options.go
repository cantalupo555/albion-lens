// Package backend provides a unified service layer for Albion Online packet capture and event processing.
package backend

import (
	"github.com/cantalupo555/albion-lens/internal/serverdetect"
	"github.com/cantalupo555/albion-lens/pkg/handlers"
)

// Option configures the Service using functional options pattern
type Option func(*Service)

// WithDevice sets the network device to capture from
func WithDevice(device string) Option {
	return func(s *Service) {
		s.device = device
	}
}

// WithDebug enables debug output in the handler
func WithDebug(debug bool) Option {
	return func(s *Service) {
		s.debug = debug
	}
}

// WithDiscovery enables discovery mode in the handler
func WithDiscovery(discovery bool) Option {
	return func(s *Service) {
		s.discovery = discovery
	}
}

// WithInstalledGame reads items, mobs and zones from the installed game when
// WithGameFolder is not given.
func WithInstalledGame() Option {
	return func(s *Service) {
		s.installedGame = true
	}
}

// WithGameFolder sets the folder of the game to read items, mobs and zones from.
func WithGameFolder(folder string) Option {
	return func(s *Service) {
		s.gameFolder = folder
	}
}

// WithBPFFilter sets a custom BPF filter for packet capture. A device that
// Npcap opens on Windows takes any libpcap BPF expression. All others (Linux,
// macOS and raw sockets on Windows) have no BPF compiler and take only these
// exact forms: "udp";
// "port N [or port M ...]"; "udp port N [or port M ...]";
// "udp and port N [or port M ...]"; "(port N [or port M ...])" and
// "udp and (port N [or port M ...])" (the default form) — every port
// number in 1..65535. Anything else fails capture startup with a
// "bpf filter" error. Empty selects the default Albion port set.
func WithBPFFilter(filter string) Option {
	return func(s *Service) {
		s.bpfFilter = filter
	}
}

// WithEventBufferSize sets the buffer size for the events channel
func WithEventBufferSize(size int) Option {
	return func(s *Service) {
		s.eventBufferSize = size
	}
}

// WithStatsBufferSize sets the buffer size for the stats channel
func WithStatsBufferSize(size int) Option {
	return func(s *Service) {
		s.statsBufferSize = size
	}
}

// WithPreCaptureHook registers a hook that Start invokes after the
// handler and the other components are published, but before the stats
// goroutine and packet capture start. The hook runs synchronously on
// the Start goroutine while Start holds the service lifecycle lock: it
// must not call Start or Stop synchronously, and a slow hook delays
// capture startup.
// Frontends use it to load persisted state into the fresh handler and
// wire handler callbacks before any packet can be processed.
func WithPreCaptureHook(hook func(*handlers.AlbionHandler)) Option {
	return func(s *Service) {
		s.preCaptureHook = hook
	}
}

// WithDetectorOptions configures the server-region detector. The service still
// appends its own OnChange callback (which forwards to ServerChanged), so
// callers should not set their own OnChange here. Useful for tests that need a
// shorter stability window or a custom nowFunc.
func WithDetectorOptions(opts ...serverdetect.Option) Option {
	return func(s *Service) {
		s.detectorOpts = append(s.detectorOpts, opts...)
	}
}
