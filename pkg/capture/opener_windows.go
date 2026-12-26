//go:build windows

package capture

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"
)

// readTimeout bounds each libpcap read. BlockForever must not be used:
// Handle.Close waits on the read mutex, so a blocked infinite read would
// hang Stop indefinitely on an idle device. A finite timeout lets Close
// (serialized under mu below) proceed within one read window, and the
// timeout error maps to the shared errReadTimeout sentinel.
const readTimeout = 250 * time.Millisecond

// pcapHandle is the slice of *pcap.Handle pcapSource uses, indirected
// so tests can fake timeout mapping, Close delegation and the cached
// link type without a live Npcap handle.
type pcapHandle interface {
	ReadPacketData() ([]byte, gopacket.CaptureInfo, error)
	LinkType() layers.LinkType
	SetBPFFilter(filter string) error
	Close()
}

// pcapFindAllDevs is the enumeration seam (mirrors the net seams in
// capture.go): tests stub it to assert the NPF name/description/address
// mapping enumerateDevices performs.
var pcapFindAllDevs = pcap.FindAllDevs

// pcapOpenLive is the OpenLive seam: tests stub it to exercise
// openCaptureDevice's link caching and filter-failure cleanup without
// a live Npcap device (mirrors pcapFindAllDevs).
var pcapOpenLive = func(device string, snaplen int32, promisc bool, timeout time.Duration) (pcapHandle, error) {
	return pcap.OpenLive(device, snaplen, promisc, timeout)
}

// pcapSource adapts a libpcap handle to packetSource. Windows uses libpcap
// when Npcap is installed, and raw sockets otherwise (see raw_windows.go).
// mu serializes ReadPacketData against Close (held across the read, which
// the finite timeout bounds) and makes Close idempotent.
type pcapSource struct {
	mu     sync.Mutex
	handle pcapHandle
	// link caches handle.LinkType() at open: LinkType() is called from
	// the read goroutine without mu (between reads), so dereferencing
	// the handle there would race a concurrent Stop->Close teardown.
	link   layers.LinkType
	closed bool
}

func (s *pcapSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, gopacket.CaptureInfo{}, errCaptureClosed
	}
	data, ci, err := s.handle.ReadPacketData()
	if errors.Is(err, pcap.NextErrorTimeoutExpired) {
		err = errReadTimeout
	}
	return data, ci, err
}

func (s *pcapSource) LinkType() layers.LinkType {
	return s.link
}

func (s *pcapSource) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.handle.Close()
	}
}

// openCaptureDevice opens an interface by its Windows name, as listed without
// Npcap, with a raw socket. Any other name belongs to libpcap.
func openCaptureDevice(device string, filter string) (packetSource, error) {
	if iface, err := net.InterfaceByName(device); err == nil {
		return openRawDevice(iface, filter)
	}
	handle, err := pcapOpenLive(device, SnapshotLen, Promiscuous, readTimeout)
	if err != nil {
		// Without Npcap a wrong name would only say that wpcap.dll is missing.
		return nil, fmt.Errorf("%w (-list shows the available devices)", err)
	}
	if err := handle.SetBPFFilter(filter); err != nil {
		handle.Close()
		return nil, fmt.Errorf("bpf filter: %w", err)
	}
	return &pcapSource{handle: handle, link: handle.LinkType()}, nil
}

// compileFilter is a no-op on Windows: libpcap compiles the full BPF
// expression in openCaptureDevice, and rawSource checks the ports by itself,
// so the core's userspace check accepts every UDP packet (nil set).
func compileFilter(expr string) (map[uint16]struct{}, error) {
	return nil, nil
}

// enumerateDevices lists the devices of libpcap: OpenLive needs NPF device
// names (\Device\NPF_{...}), which net.Interfaces friendly names cannot
// provide, and pcap also supplies the device descriptions -list prints.
// Without Npcap it lists the interfaces for raw sockets instead. The same when
// libpcap finds no network, as its library without the driver still lists the
// loopback device.
func enumerateDevices() ([]Device, error) {
	ifaces, err := pcapFindAllDevs()
	if err != nil {
		return rawDevices()
	}
	network := false
	devices := make([]Device, 0, len(ifaces))
	for _, iface := range ifaces {
		device := Device{Name: iface.Name, Description: iface.Description}
		for _, addr := range iface.Addresses {
			device.Addresses = append(device.Addresses, addr.IP)
			network = network || addr.IP.To4() != nil && !addr.IP.IsLoopback()
		}
		devices = append(devices, device)
	}
	if !network {
		return rawDevices()
	}
	return devices, nil
}
