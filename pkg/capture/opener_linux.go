//go:build linux

package capture

import (
	"errors"
	"fmt"
	"math/bits"
	"net"
	"sort"
	"sync"
	"time"
	"unsafe"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"golang.org/x/sys/unix"
)

// pollTimeout bounds how long a read blocks, so Stop() stays responsive:
// the read loop re-checks the running flag at least this often.
const pollTimeout = 250 * time.Millisecond

// Socket/bind protocols in network byte order (htons values). The split
// is deliberate and empirical (loopback smoke): ETH_P_IP on the socket
// keeps non-IP frames (ARP and friends) out of the cooked stream at the
// kernel, while ETH_P_ALL on the bind address is required for outgoing
// copies to be delivered — ETH_P_IP on bind silently drops them.
var ethPIPHTONS = bits.ReverseBytes16(unix.ETH_P_IP)

var ethPAllHTONS = bits.ReverseBytes16(unix.ETH_P_ALL)

// linuxSource is a minimal pure-Go AF_PACKET reader: a SOCK_DGRAM packet
// socket bound to one interface, polled with a timeout and drained with
// Recvfrom into a reused buffer (each returned packet is a copy).
// SOCK_DGRAM delivers cooked IP datagrams with the link layer stripped by
// the kernel, so decoding is uniformly LinkTypeRaw (IPv4 or IPv6) on
// every device type — Ethernet, Wi-Fi, loopback and tunnels alike, VLAN
// tags included. SOCK_RAW was rejected empirically: frames arrive with
// each device's own link header (14-byte Ethernet even on loopback),
// which SLL/Raw decoding misreads.
//
// gopacket's own afpacket package is deliberately not used: it is a cgo
// TPacket-ring implementation and would keep a C toolchain (and the
// CGO_ENABLED=0 build) in the Linux path.
type linuxSource struct {
	mu  sync.Mutex
	fd  int
	buf []byte
}

func openCaptureDevice(device string, filter string) (packetSource, error) {
	iface, err := net.InterfaceByName(device)
	if err != nil {
		return nil, fmt.Errorf("lookup interface %q: %w", device, err)
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM, int(ethPIPHTONS))
	if err != nil {
		return nil, fmt.Errorf("socket: %w (hint: grant cap_net_raw+ep to the binary, see BUILD.md)", err)
	}
	addr := &unix.SockaddrLinklayer{
		Protocol: ethPAllHTONS,
		Ifindex:  iface.Index,
	}
	if err := unix.Bind(fd, addr); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("bind %q: %w", device, err)
	}
	// Best-effort kernel pre-filter and larger receive buffer: both only
	// reduce userspace decode/drop risk under load. The core's accepted-
	// port check remains the authority, so failures here never fail the
	// open. (The filter was already validated by compileFilter before
	// any opener runs; re-parsing here only feeds program generation.)
	ports, _ := parsePortFilter(filter)
	attachUDPFilter(fd, ports)
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4*1024*1024)
	return &linuxSource{fd: fd, buf: make([]byte, SnapshotLen)}, nil
}

// Poll/recvfrom seams so tests can inject errnos (transient EINTR/
// EAGAIN/ENOBUFS) without a live packet socket (mirrors the other
// in-package seams).
var linuxPoll = unix.Poll
var linuxRecvfrom = unix.Recvfrom

// isTransientRecvErr reports whether a poll/recvfrom errno is a transient
// backend condition — interrupted syscall, would-block, or a momentary
// kernel queue overflow (ENOBUFS; the error queue drains on the next
// receive) — rather than a dead device. Transient errors map to
// errReadTimeout so the read loop retries silently; treating one as fatal
// would stop the sole device with running still true and no restart.
func isTransientRecvErr(err error) bool {
	return errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.ENOBUFS)
}

// ReadPacketData holds mu across Poll+Recvfrom so a concurrent Close
// (from Stop) can neither close the fd mid-read nor race a reused fd
// number; Close simply waits out the current poll (≤ pollTimeout), the
// same bound that already limited shutdown latency.

func (s *linuxSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.fd < 0 {
		return nil, gopacket.CaptureInfo{}, errCaptureClosed
	}

	pollfds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLIN}}
	n, err := linuxPoll(pollfds, int(pollTimeout.Milliseconds()))
	if isTransientRecvErr(err) {
		return nil, gopacket.CaptureInfo{}, errReadTimeout
	}
	if err != nil {
		return nil, gopacket.CaptureInfo{}, fmt.Errorf("poll: %w", err)
	}
	if n == 0 {
		return nil, gopacket.CaptureInfo{}, errReadTimeout
	}
	// POLLERR falls through to Recvfrom like POLLIN: a pending socket
	// error (e.g. an ENOBUFS sk_err) is delivered by the receive itself,
	// which clears it — erroring here would bypass the transient-errno
	// mapping below and stop the sole device on a momentary overflow.
	// Terminal errnos surface as recvfrom errors, wrapped fatal.
	// HUP/NVAL are terminal at poll time.
	if revents := pollfds[0].Revents; revents&(unix.POLLHUP|unix.POLLNVAL) != 0 {
		return nil, gopacket.CaptureInfo{}, fmt.Errorf("poll: revents=%d", revents)
	}

	m, _, err := linuxRecvfrom(s.fd, s.buf, 0)
	if isTransientRecvErr(err) {
		return nil, gopacket.CaptureInfo{}, errReadTimeout
	}
	if err != nil {
		return nil, gopacket.CaptureInfo{}, fmt.Errorf("recvfrom: %w", err)
	}
	data := make([]byte, m)
	copy(data, s.buf[:m])
	return data, gopacket.CaptureInfo{CaptureLength: m, Length: m}, nil
}

func (s *linuxSource) LinkType() layers.LinkType {
	// SOCK_DGRAM strips the link layer; frames start at the IP header.
	// (LinkTypeIPv4 has no registered decoder in gopacket v1.1.19 —
	// LinkTypeRaw is the IPv4/IPv6 decoder.)
	return layers.LinkTypeRaw
}

func (s *linuxSource) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fd >= 0 {
		unix.Close(s.fd)
		s.fd = -1
	}
}

// udpPortFilterProgram assembles a classic-BPF program for cooked
// (SOCK_DGRAM) frames, which start at the IP header: admit only IPv4/UDP
// packets whose source or destination port is in ports (nil admits all
// UDP). Returns nil when the set is too large for uint8 jump offsets.
func udpPortFilterProgram(ports []uint16) []unix.SockFilter {
	const maxPorts = 100
	if len(ports) > maxPorts {
		return nil
	}
	accept := 8 + 2*len(ports)
	prog := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_B | unix.BPF_ABS, K: 9},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 0, Jf: uint8(accept - 1), K: 17},
		{Code: unix.BPF_LD | unix.BPF_B | unix.BPF_ABS, K: 0},
		{Code: unix.BPF_ALU | unix.BPF_AND | unix.BPF_K, K: 0x0f},
		{Code: unix.BPF_ALU | unix.BPF_LSH | unix.BPF_K, K: 2},
		{Code: unix.BPF_MISC | unix.BPF_TAX},
		{Code: unix.BPF_LD | unix.BPF_H | unix.BPF_IND, K: 0},
	}
	for i, p := range ports {
		prog = append(prog, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: uint8(2*len(ports) - i), K: uint32(p)})
	}
	prog = append(prog, unix.SockFilter{Code: unix.BPF_LD | unix.BPF_H | unix.BPF_IND, K: 2})
	for j, p := range ports {
		// Jf 0 falls through to the next dst check; the last dst check
		// must skip the accept RET and land on the reject RET.
		jf := uint8(0)
		if j == len(ports)-1 {
			jf = 1
		}
		prog = append(prog, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: uint8(len(ports) - j - 1), Jf: jf, K: uint32(p)})
	}
	prog = append(prog,
		unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: 0xffffffff},
		unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: 0},
	)
	return prog
}

// attachUDPFilter best-effort attaches the generated program. Failures are
// ignored: the userspace port check enforces the same set regardless.
func attachUDPFilter(fd int, ports map[uint16]struct{}) {
	sorted := make([]uint16, 0, len(ports))
	for p := range ports {
		sorted = append(sorted, p)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	prog := udpPortFilterProgram(sorted)
	if prog == nil {
		return
	}
	fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	_, _, _ = unix.Syscall6(unix.SYS_SETSOCKOPT, uintptr(fd), uintptr(unix.SOL_SOCKET), uintptr(unix.SO_ATTACH_FILTER), uintptr(unsafe.Pointer(&fprog)), uintptr(unsafe.Sizeof(fprog)), 0)
}
