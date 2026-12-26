//go:build windows

package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
	"unsafe"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"golang.org/x/sys/windows"
)

// Capture without Npcap: a raw socket in SIO_RCVALL mode receives the IPv4
// packets that enter and leave one interface. Windows has it built in, and
// asks for administrator rights.

const (
	sioRcvall = 0x98000001 // SIO_RCVALL
	// rcvallIPLevel is RCVALL_IPLEVEL: this computer's packets only, without
	// putting the adapter in promiscuous mode.
	rcvallIPLevel = 3
)

// rawSocket is what rawSource needs from Windows, so that tests can fake it.
type rawSocket interface {
	// Recv blocks for readTimeout at most.
	Recv(buf []byte) (int, error)
	Close() error
}

// Replaced in tests.
var openRawSocket = newRawSocket

type windowsRawSocket windows.Handle

func newRawSocket(ip net.IP) (rawSocket, error) {
	// Package net starts Winsock only for its own sockets. Windows counts the
	// starts, so each one needs a WSACleanup.
	var data windows.WSAData
	if err := windows.WSAStartup(0x202, &data); err != nil {
		return nil, fmt.Errorf("start Winsock: %w", err)
	}
	fd, err := windows.Socket(windows.AF_INET, windows.SOCK_RAW, windows.IPPROTO_IP)
	if err != nil {
		_ = windows.WSACleanup()
		return nil, fmt.Errorf("raw socket: %w", err)
	}
	socket := windowsRawSocket(fd)
	if err := receiveAll(fd, ip); err != nil {
		_ = socket.Close()
		return nil, err
	}
	return socket, nil
}

// receiveAll makes fd receive all packets of the interface that has ip.
func receiveAll(fd windows.Handle, ip net.IP) error {
	if err := windows.SetsockoptInt(fd, windows.SOL_SOCKET, windows.SO_RCVTIMEO, int(readTimeout.Milliseconds())); err != nil {
		return fmt.Errorf("read timeout: %w", err)
	}
	// Best effort: a larger buffer only loses fewer packets under load.
	_ = windows.SetsockoptInt(fd, windows.SOL_SOCKET, windows.SO_RCVBUF, 4*1024*1024)
	if err := windows.Bind(fd, &windows.SockaddrInet4{Addr: [4]byte(ip.To4())}); err != nil {
		return fmt.Errorf("bind %s: %w", ip, err)
	}
	mode := uint32(rcvallIPLevel)
	var returned uint32
	if err := windows.WSAIoctl(fd, sioRcvall, (*byte)(unsafe.Pointer(&mode)), uint32(unsafe.Sizeof(mode)), nil, 0, &returned, nil, 0); err != nil {
		return fmt.Errorf("receive all packets on %s: %w", ip, err)
	}
	return nil
}

func (s windowsRawSocket) Recv(buf []byte) (int, error) {
	n, _, err := windows.Recvfrom(windows.Handle(s), buf, 0)
	return n, err
}

func (s windowsRawSocket) Close() error {
	return errors.Join(windows.Closesocket(windows.Handle(s)), windows.WSACleanup())
}

// rawSource adapts a raw socket to packetSource. As in pcapSource, mu is held
// during a read, which the timeout bounds, so Close never runs under one.
type rawSource struct {
	mu     sync.Mutex
	socket rawSocket
	closed bool
	buf    []byte
	// ports are the accepted UDP ports; nil accepts all of them.
	ports map[uint16]struct{}
}

// openRawDevice captures on iface. One socket is enough for an interface with
// several addresses: each would receive the packets of all of them.
func openRawDevice(iface *net.Interface, filter string) (packetSource, error) {
	ports, err := parsePortFilter(filter)
	if err != nil {
		return nil, fmt.Errorf("bpf filter: %w", err)
	}
	addrs, err := interfaceAddrs(*iface)
	if err != nil {
		return nil, fmt.Errorf("addresses for %q: %w", iface.Name, err)
	}
	for _, addr := range addrs {
		if a, ok := addr.(*net.IPNet); ok && a.IP.To4() != nil {
			socket, err := openRawSocket(a.IP)
			if err != nil {
				return nil, err
			}
			return &rawSource{socket: socket, buf: make([]byte, SnapshotLen), ports: ports}, nil
		}
	}
	return nil, fmt.Errorf("%q has no IPv4 address", iface.Name)
}

// ReadPacketData returns the next game packet. The socket has no filter, so
// everything else that the computer receives is dropped here, before the copy.
func (s *rawSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Other traffic must not keep Close waiting.
	for start := time.Now(); time.Since(start) < readTimeout; {
		if s.closed {
			return nil, gopacket.CaptureInfo{}, errCaptureClosed
		}
		n, err := s.socket.Recv(s.buf)
		if isTransientRawErr(err) {
			break
		}
		if err != nil {
			return nil, gopacket.CaptureInfo{}, fmt.Errorf("raw socket: %w", err)
		}
		if !isUDPOnPorts(s.buf[:n], s.ports) {
			continue
		}
		data := make([]byte, n)
		copy(data, s.buf)
		return data, gopacket.CaptureInfo{Timestamp: time.Now(), CaptureLength: n, Length: n}, nil
	}
	return nil, gopacket.CaptureInfo{}, errReadTimeout
}

// isTransientRawErr reports whether the next read may work: nothing arrived in
// time, the read was interrupted or the buffers of Windows were full.
func isTransientRawErr(err error) bool {
	return errors.Is(err, windows.WSAETIMEDOUT) || errors.Is(err, windows.WSAEINTR) || errors.Is(err, windows.WSAENOBUFS)
}

// isUDPOnPorts reports whether packet, which starts at the IP header, is IPv4
// UDP from or to one of ports (nil accepts all). Later fragments carry no
// ports, so they are not.
func isUDPOnPorts(packet []byte, ports map[uint16]struct{}) bool {
	if len(packet) < 20 || packet[0]>>4 != 4 || packet[9] != windows.IPPROTO_UDP {
		return false
	}
	header := int(packet[0]&0x0f) * 4
	if header < 20 || len(packet) < header+8 || binary.BigEndian.Uint16(packet[6:])&0x1fff != 0 {
		return false
	}
	if ports == nil {
		return true
	}
	_, from := ports[binary.BigEndian.Uint16(packet[header:])]
	_, to := ports[binary.BigEndian.Uint16(packet[header+2:])]
	return from || to
}

// LinkType: the packets start at the IP header, as on Linux.
func (s *rawSource) LinkType() layers.LinkType { return layers.LinkTypeRaw }

func (s *rawSource) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		_ = s.socket.Close()
	}
}

// rawDevices lists the interfaces that openRawDevice can open: the ones with an
// IPv4 address that are up. Windows also reports the others, and binding to an
// address of an interface that is down fails.
func rawDevices() ([]Device, error) {
	ifaces, err := netInterfacesList()
	if err != nil {
		return nil, err
	}
	up := make(map[string]bool, len(ifaces))
	for _, iface := range ifaces {
		up[iface.Name] = iface.Flags&net.FlagUp != 0
	}
	all, err := netDevices()
	if err != nil {
		return nil, err
	}
	devices := make([]Device, 0, len(all))
	for _, device := range all {
		if up[device.Name] && len(selectDevices([]Device{device})) > 0 {
			devices = append(devices, device)
		}
	}
	return devices, nil
}
