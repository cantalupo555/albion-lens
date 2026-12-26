// Package capture handles network packet capture. Linux uses a pure-Go
// AF_PACKET reader, macOS uses BSD BPF, and Windows uses libpcap when Npcap
// is installed and raw sockets otherwise (see the opener_*.go files). It
// filters for Albion Online traffic on UDP ports 5055, 5056, and 5058.
package capture

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
)

const (
	// Albion Online uses these ports for game traffic
	PortMaster    = 5055 // Master/Login Server (UDP)
	PortGame      = 5056 // Game Server (UDP)
	PortPhotonAlt = 5058 // Alternative Photon Server (UDP)

	// BPF filter for Albion Online traffic
	BPFFilter = "udp and (port 5055 or port 5056 or port 5058)"

	// Capture settings
	// Large enough to capture full UDP datagrams regardless of MTU/VPN/tunneling.
	// gopacket only allocates ci.CaptureLength bytes (actual packet size), not SnapshotLen.
	SnapshotLen = 65536
	Promiscuous = false
)

// PacketHandler is a callback function for received packets
type PacketHandler func(payload []byte, srcIP, dstIP net.IP, srcPort, dstPort uint16)

// errReadTimeout is returned by pure-Go backends when a bounded read
// expires with no packet. It is expected idle behavior: the read loop
// re-checks the running flag and retries without reporting it.
var errReadTimeout = errors.New("capture read timeout")

// errCaptureClosed is returned by a backend whose device was closed
// (Stop in progress). Also expected: the read loop is shutting down.
var errCaptureClosed = errors.New("capture device closed")

// packetSource is one opened capture device: a packet stream the gopacket
// decoder can read, the link type its frames carry, and Close. Each
// platform backend wraps its native handle to satisfy it; only Windows with
// Npcap is backed by libpcap.
type packetSource interface {
	ReadPacketData() ([]byte, gopacket.CaptureInfo, error)
	LinkType() layers.LinkType
	Close()
}

// deviceOpener opens one capture device and applies whatever filtering the
// platform supports: Windows compiles the full BPF expression in the
// kernel via libpcap, or checks the ports itself without Npcap; Linux attaches a best-effort generated kernel
// pre-filter for the accepted ports (attachUDPFilter) while the core's
// userspace port check stays authoritative; the macOS backend exposes
// no filter hook, so
// only the userspace check applies. The indirection lets capture startup
// logic be tested without raw-socket privileges or a real device.
type deviceOpener func(device string, filter string) (packetSource, error)

// Device is one network interface capture can be opened on. Description is
// only populated on Windows (libpcap device descriptions); the pure-Go
// backends enumerate via net.Interfaces, which has no descriptions.
type Device struct {
	Name        string
	Description string
	Addresses   []net.IP
}

// Capture handles Albion Online network traffic capture
type Capture struct {
	handles []packetSource
	handler PacketHandler

	// bpfFilter is the BPF expression applied to each opened device.
	// Defaults to BPFFilter; overridable via NewCaptureWithFilter so that
	// the backend can forward WithBPFFilter() options down to the capture.
	bpfFilter string

	// acceptedPorts is the compiled userspace port filter (nil accepts all
	// UDP). Written exactly once by Start/StartOnDevice, before any read
	// goroutine launches, and read-only afterwards.
	acceptedPorts map[uint16]struct{}

	// opener is used by openDevice. Defaults to the platform backend;
	// injectable for tests.
	opener deviceOpener

	// Hot path: checked on every packet
	running atomic.Bool

	// Handles slice protection (append at startup, read at shutdown)
	handlesMu sync.Mutex

	// stopCheck ends checkOnlineStatus at once; nil when it is not running.
	// Protected by handlesMu.
	stopCheck chan struct{}

	// WaitGroup for all goroutines
	wg sync.WaitGroup

	// Status tracking (updated per-packet, protected by mutex)
	mu                  sync.Mutex
	lastPacketTime      time.Time
	isOnline            bool
	OnlineCallback      func(online bool)
	DeviceErrorCallback func(deviceName string, err error)
}

// NewCapture creates a new network capture instance
func NewCapture(handler PacketHandler) *Capture {
	return &Capture{
		handler:   handler,
		handles:   make([]packetSource, 0),
		opener:    openCaptureDevice,
		bpfFilter: BPFFilter,
	}
}

// newCaptureWithOpener creates a capture instance with a custom device
// opener. It is unexported: the opener type and the packetSource it
// returns are package-private, so only in-package tests can supply one
// (to simulate open failures or feed crafted packets without privileges).
func newCaptureWithOpener(handler PacketHandler, opener deviceOpener) *Capture {
	c := NewCapture(handler)
	if opener != nil {
		c.opener = opener
	}
	return c
}

// NewCaptureWithFilter creates a capture instance with a custom BPF filter
// expression. Intended for callers (e.g. the backend Service) that need to
// override the default Albion port set. If filter is empty, the default
// BPFFilter is used, preserving backward compatibility.
func NewCaptureWithFilter(handler PacketHandler, filter string) *Capture {
	c := NewCapture(handler)
	if filter != "" {
		c.bpfFilter = filter
	}
	return c
}

// ListDevices returns all available network devices
func ListDevices() ([]Device, error) {
	return enumerateDevices()
}

// netDevices enumerates interfaces via net.Interfaces, for the platforms
// whose capture backends bind by kernel interface name (Linux/macOS and
// the unsupported-platform fallback). Windows enumerates through libpcap
// instead: its device names are NPF identifiers OpenLive requires.
// Enumeration seams, indirected so tests can force Errors and address
// shapes (net.Interface methods cannot be stubbed directly).
var netInterfacesList = net.Interfaces

var interfaceAddrs = func(iface net.Interface) ([]net.Addr, error) { return iface.Addrs() }

func netDevices() ([]Device, error) {
	ifaces, err := netInterfacesList()
	if err != nil {
		return nil, err
	}
	devices := make([]Device, 0, len(ifaces))
	for _, iface := range ifaces {
		device := Device{Name: iface.Name}
		addrs, err := interfaceAddrs(iface)
		if err != nil {
			return nil, fmt.Errorf("addresses for %q: %w", iface.Name, err)
		}
		for _, addr := range addrs {
			switch a := addr.(type) {
			case *net.IPNet:
				device.Addresses = append(device.Addresses, a.IP)
			case *net.IPAddr:
				device.Addresses = append(device.Addresses, a.IP)
			}
		}
		devices = append(devices, device)
	}
	return devices, nil
}

// PrintDevices prints all available network devices
func PrintDevices() error {
	devices, err := ListDevices()
	if err != nil {
		return fmt.Errorf("failed to list devices: %w", err)
	}

	fmt.Println("Available network devices:")
	for i, device := range devices {
		fmt.Printf("  %d. %s\n", i+1, device.Name)
		if device.Description != "" {
			fmt.Printf("     Description: %s\n", device.Description)
		}
		for _, ip := range device.Addresses {
			if ip.To4() != nil {
				fmt.Printf("     IPv4: %s\n", ip)
			}
		}
	}
	return nil
}

// allDevicesFailedError builds the fatal Start error when no device could
// be opened. The zero-device case carries no per-device failures, so it
// must not format an empty errors.Join (which renders %!w(<nil>)).
func allDevicesFailedError(deviceCount int, openErrors []error) error {
	const hint = "Common cause: insufficient permissions — try running with sudo, or grant the binary the capture permission for your platform (Linux: sudo setcap cap_net_raw+ep <binary>; macOS: run install-access-bpf.sh; Windows: run as administrator; see BUILD.md troubleshooting)"
	if len(openErrors) == 0 {
		return fmt.Errorf("failed to open any capture device: no IPv4 devices found. %s", hint)
	}
	return fmt.Errorf("failed to open any capture device: tried %d device(s), all failed (errors: %w). %s",
		deviceCount, errors.Join(openErrors...), hint)
}

// compileAcceptedPorts compiles the configured filter exactly once,
// before any device is opened or read goroutine launched, so the stored
// port set is read-only for the lifetime of the capture.
func (s *Capture) compileAcceptedPorts() error {
	ports, err := compileFilter(s.bpfFilter)
	if err != nil {
		return fmt.Errorf("bpf filter: %w", err)
	}
	s.acceptedPorts = ports
	return nil
}

// Start begins capturing packets on all available interfaces.
//
// Devices are opened synchronously so that an honest error can be returned
// when none of them can be captured (e.g. missing privileges). Each device
// that fails to open is reported via DeviceErrorCallback (when set); only the
// "all failed" case returns an error, since partial failures still leave the
// capture functional.
//
// The returned error aggregates every per-device failure so callers can
// surface the full diagnostic context (which device failed and why) even
// when the TUI — the usual consumer of DeviceErrorCallback — has not started
// yet (e.g. when main.go exits immediately on Start error).
func (s *Capture) Start() error {
	if err := s.compileAcceptedPorts(); err != nil {
		return err
	}

	devices, err := ListDevices()
	if err != nil {
		return fmt.Errorf("failed to list devices: %w", err)
	}

	s.running.Store(true)

	// Deduplicate by device name. The previous implementation spawned one
	// goroutine per IPv4 address, opening the same device multiple times when
	// it had several IPv4 addresses (causing duplicate packets or EBUSY).
	deviceNames := selectDevices(devices)

	// Collect per-device errors so the fatal "all failed" return value can
	// carry the full diagnostic context, not just a generic hint. The callback
	// still fires for each failure so partial-success callers stay informed.
	var openErrors []error
	for _, name := range deviceNames {
		handle, err := s.openDevice(name)
		if err != nil {
			openErrors = append(openErrors, fmt.Errorf("%s: %w", name, err))
			if s.DeviceErrorCallback != nil {
				s.DeviceErrorCallback(name, err)
			}
			continue
		}
		s.launchDevice(handle, name)
	}

	if len(s.handles) == 0 {
		s.running.Store(false)
		return allDevicesFailedError(len(deviceNames), openErrors)
	}

	// Start online status checker only when at least one device is capturing.
	s.startOnlineCheck()

	return nil
}

// StartOnDevice begins capturing packets on a specific device.
//
// The device is opened synchronously so callers learn immediately whether
// capture actually started.
func (s *Capture) StartOnDevice(deviceName string) error {
	if err := s.compileAcceptedPorts(); err != nil {
		return err
	}

	s.running.Store(true)

	handle, err := s.openDevice(deviceName)
	if err != nil {
		s.running.Store(false)
		if s.DeviceErrorCallback != nil {
			s.DeviceErrorCallback(deviceName, err)
		}
		return fmt.Errorf("failed to open device %q: %w", deviceName, err)
	}

	s.launchDevice(handle, deviceName)

	s.startOnlineCheck()

	return nil
}

// selectDevices returns the unique device names that have at least one IPv4
// address. It is a pure function so it can be unit-tested without capture
// privileges.
func selectDevices(devices []Device) []string {
	seen := make(map[string]bool, len(devices))
	names := make([]string, 0, len(devices))
	for _, device := range devices {
		if seen[device.Name] {
			continue
		}
		for _, ip := range device.Addresses {
			if ip.To4() != nil {
				names = append(names, device.Name)
				seen[device.Name] = true
				break
			}
		}
	}
	return names
}

// openDevice opens a packet source on deviceName. Filtering is the
// opener's job where the platform supports it in the kernel (Windows
// expression filter; Linux best-effort generated pre-filter); the core's
// userspace port check in processPacket is authoritative on the pure-Go
// backends and a backstop elsewhere.
func (s *Capture) openDevice(deviceName string) (packetSource, error) {
	source, err := s.opener(deviceName, s.bpfFilter)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	return source, nil
}

// launchDevice registers an already-opened source and starts its packet-read
// goroutine. Centralized so the source/WaitGroup/goroutine sequence stays in
// sync between Start and StartOnDevice.
func (s *Capture) launchDevice(source packetSource, deviceName string) {
	s.handlesMu.Lock()
	s.handles = append(s.handles, source)
	s.handlesMu.Unlock()

	s.wg.Add(1)
	go s.readPackets(source, deviceName)
}

// newPacketSourceFor builds the decoding packet source for a backend.
// Every backend returns a uniquely-owned slice per ReadPacketData call
// (Linux/Windows allocate per packet; the macOS BPF batch buffer is
// replaced, never rewritten, between batches), and packets are consumed
// synchronously in processPacket, so NoCopy is safe and halves the
// per-packet copy gopacket would otherwise make.
func newPacketSourceFor(source packetSource) *gopacket.PacketSource {
	ps := gopacket.NewPacketSource(source, source.LinkType())
	ps.DecodeOptions.NoCopy = true
	return ps
}

// isExpectedReadErr reports whether an expected idle/shutdown backend
// error should stay silent instead of being reported once per device.
func isExpectedReadErr(err error) bool {
	return errors.Is(err, errReadTimeout) || errors.Is(err, errCaptureClosed)
}

// readPackets runs the packet read loop on source until s.running becomes
// false. Uses NextPacket() instead of Packets() channel to avoid the
// 1000-packet channel buffer and background goroutine that leaks on
// shutdown when full.
//
// Persistent (non-timeout) read errors and decode failures are reported
// once per device via DeviceErrorCallback: without that, a backend that
// opens successfully but never yields a decodable packet looks exactly
// like an idle-but-healthy capture. Expected timeout/closed errors stay
// silent.
//
// The caller must balance the WaitGroup: wg.Add(1) before launching the
// goroutine, this function calls wg.Done() on return.
func (s *Capture) readPackets(source packetSource, deviceName string) {
	defer s.wg.Done()

	packetSource := newPacketSourceFor(source)

	reportedDecodeErr := false
	for {
		if !s.running.Load() {
			return
		}

		packet, err := packetSource.NextPacket()
		if err != nil {
			if isExpectedReadErr(err) {
				continue
			}
			// Persistent read failure: report once and stop reading this
			// device instead of spinning on instant errors forever. Other
			// devices keep capturing; Stop still drains via wg.
			if s.running.Load() && s.DeviceErrorCallback != nil {
				s.DeviceErrorCallback(deviceName, err)
			}
			return
		}

		// Only report decode failures on game-shaped traffic (IPv4/UDP):
		// with no kernel filter, the pure-Go backends decode every frame
		// on the interface, and unregistered ethertypes or non-IP frames
		// are healthy capture, not a broken device. A UDP packet that
		// fails to decode is the failure worth surfacing once.
		ipLayer, _ := packet.Layer(layers.LayerTypeIPv4).(*layers.IPv4)
		decodeFailed := packet.ErrorLayer() != nil && ipLayer != nil && ipLayer.Protocol == layers.IPProtocolUDP
		if decodeFailed && !reportedDecodeErr && s.running.Load() {
			reportedDecodeErr = true
			if s.DeviceErrorCallback != nil {
				s.DeviceErrorCallback(deviceName, fmt.Errorf("packet decode failed (%s link type): %v", source.LinkType(), packet.ErrorLayer()))
			}
		}

		s.processPacket(packet)
	}
}

// processPacket extracts UDP payload and passes it to the handler
func (s *Capture) processPacket(packet gopacket.Packet) {
	// Get IP layer
	ipLayer := packet.Layer(layers.LayerTypeIPv4)
	if ipLayer == nil {
		return
	}
	ip, _ := ipLayer.(*layers.IPv4)

	// Get UDP layer
	udpLayer := packet.Layer(layers.LayerTypeUDP)
	if udpLayer == nil {
		return
	}
	udp, _ := udpLayer.(*layers.UDP)

	// Userspace port filter (pure-Go backends; nil accepts all UDP, which
	// is also the Windows case where the kernel already filtered). Mirrors
	// BPF "port N" semantics: either direction matching is accepted.
	if s.acceptedPorts != nil {
		_, srcOK := s.acceptedPorts[uint16(udp.SrcPort)]
		_, dstOK := s.acceptedPorts[uint16(udp.DstPort)]
		if !srcOK && !dstOK {
			return
		}
	}

	// Get application layer (payload)
	appLayer := packet.ApplicationLayer()
	if appLayer == nil {
		return
	}

	payload := appLayer.Payload()
	if len(payload) == 0 {
		return
	}

	// Update last packet time
	s.mu.Lock()
	s.lastPacketTime = time.Now()
	if !s.isOnline {
		s.isOnline = true
		s.mu.Unlock()
		if s.OnlineCallback != nil {
			s.OnlineCallback(true)
		}
	} else {
		s.mu.Unlock()
	}

	// Call handler
	if s.handler != nil {
		s.handler(
			payload,
			ip.SrcIP,
			ip.DstIP,
			uint16(udp.SrcPort),
			uint16(udp.DstPort),
		)
	}
}

// startOnlineCheck runs checkOnlineStatus until Stop.
func (s *Capture) startOnlineCheck() {
	stop := make(chan struct{})
	s.handlesMu.Lock()
	s.stopCheck = stop
	s.handlesMu.Unlock()

	s.wg.Add(1)
	go s.checkOnlineStatus(stop)
}

// checkOnlineStatus periodically checks if the game is still sending packets
func (s *Capture) checkOnlineStatus(stop <-chan struct{}) {
	defer s.wg.Done()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}

		s.mu.Lock()
		if s.isOnline && time.Since(s.lastPacketTime) > 5*time.Second {
			s.isOnline = false
			s.mu.Unlock()
			if s.OnlineCallback != nil {
				s.OnlineCallback(false)
			}
		} else {
			s.mu.Unlock()
		}
	}
}

// Stop stops all packet capture
func (s *Capture) Stop() {
	s.running.Store(false)

	s.handlesMu.Lock()
	for _, handle := range s.handles {
		handle.Close()
	}
	if s.stopCheck != nil {
		close(s.stopCheck)
		s.stopCheck = nil
	}
	s.handlesMu.Unlock()

	s.wg.Wait()
}

// IsOnline returns whether the game is currently sending packets
func (s *Capture) IsOnline() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isOnline
}

// LastPacketTime returns when the last game packet arrived, zero when none did.
func (s *Capture) LastPacketTime() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastPacketTime
}

// SetLastPacketTimeForTest replaces the last packet time. Intended only for
// tests that need known game traffic without live packet capture.
func (s *Capture) SetLastPacketTimeForTest(t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastPacketTime = t
}

// BPFFilter returns the BPF expression currently applied when opening devices.
func (s *Capture) BPFFilter() string {
	return s.bpfFilter
}
