//go:build darwin

package capture

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/google/gopacket"
	"github.com/google/gopacket/bsdbpf"
	"github.com/google/gopacket/layers"
)

// biocgLinkT is the BIOCGLINKT ioctl (_IOR('B', 16, u_int)): it returns the
// DLT link-layer type of the interface bound to a BPF descriptor.
// golang.org/x/sys/unix does not export the constant for darwin.
const biocgLinkT = 0x40044210

// readTimeout bounds how long a BPF read blocks, so Stop() stays
// responsive: the read loop must re-check running promptly.
const readTimeout = 250 * time.Millisecond

// errNoBPFDevice is the shared missing-grant error: the probe returns it
// when no /dev/bpfN opens, and the picker-panic recovery wraps it with the
// panic detail — one message for the one failure.
var errNoBPFDevice = fmt.Errorf("no /dev/bpf device available: grant the capture permission (run install-access-bpf.sh)")

// bpfSniffer is the slice of *bsdbpf.BPFSniffer darwinSource uses,
// indirected so tests can fake read errnos (transient overflow mapping)
// without direct BPF access (mirrors the pcapHandle seam on Windows).
type bpfSniffer interface {
	ReadPacketData() ([]byte, gopacket.CaptureInfo, error)
	Close() error
}

// darwinSource adapts a bsdbpf sniffer: Close drops its error (the core
// Close contract has none) and LinkType reports the DLT probed for the
// device, which varies (Ethernet on en*, NULL on lo0, RAW on utun*).
// mu serializes ReadPacketData against Close (held across the read, which
// the 250ms BPF timeout bounds) and makes Close idempotent — the bsdbpf
// Close is a bare syscall.Close with neither property.
type darwinSource struct {
	mu      sync.Mutex
	sniffer bpfSniffer
	link    layers.LinkType
	closed  bool
}

// isBPFIdleErr reports whether a BPF read errno is a transient idle
// condition — would-block (the read timeout elapsed), interrupted, or a
// momentary kernel buffer overflow (ENOBUFS) — rather than a dead
// device. Transient errors map to errReadTimeout so the read loop retries
// silently instead of stopping the sole device with running still true.
func isBPFIdleErr(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) || errors.Is(err, syscall.ENOBUFS)
}

func (s *darwinSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, gopacket.CaptureInfo{}, errCaptureClosed
	}
	data, ci, err := s.sniffer.ReadPacketData()
	if isBPFIdleErr(err) {
		// BPF read timed out idle, or a transient overflow the kernel
		// recovers from: expected, the core read loop retries silently.
		err = errReadTimeout
	}
	return data, ci, err
}

func (s *darwinSource) LinkType() layers.LinkType {
	return s.link
}

func (s *darwinSource) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		_ = s.sniffer.Close()
	}
}

// linkTypeForDLT maps a BSD DLT value to the gopacket link type with a
// registered decoder. Unknown values are an error, never a silent
// Ethernet guess: decoding with the wrong link type drops every packet
// invisibly, and the maintainer's real-hardware smoke test is the gate
// for trusting the exotic mappings.
func linkTypeForDLT(dlt uint32) (layers.LinkType, error) {
	switch dlt {
	case 0: // DLT_NULL
		return layers.LinkTypeNull, nil
	case 1: // DLT_EN10MB
		return layers.LinkTypeEthernet, nil
	case 12: // DLT_RAW
		return layers.LinkTypeRaw, nil
	case 108: // DLT_LOOP
		return layers.LinkTypeLoop, nil
	default:
		return 0, fmt.Errorf("unsupported link type DLT %d", dlt)
	}
}

// Open/bind seams so probe tests can run the ioctl and DLT paths without
// a real /dev/bpf descriptor (mirrors the bpfNewSniffer seam).
var bpfOpenFile = syscall.Open
var bpfSetInterface = syscall.SetBpfInterface
var bpfCloseFile = syscall.Close

// bpfIoctlLinkType issues BIOCGLINKT on a bound BPF descriptor and
// returns the device DLT. Indirected so tests can force ioctl failure
// and unknown-DLT paths without hardware (mirrors the bpfNewSniffer seam).
var bpfIoctlLinkType = func(fd int) (uint32, error) {
	var dlt uint32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), biocgLinkT, uintptr(unsafe.Pointer(&dlt)))
	if errno != 0 {
		return 0, errno
	}
	return dlt, nil
}

// probeLinkType opens a /dev/bpf descriptor, binds it to device, and reads
// back its DLT. It doubles as the availability probe: when no descriptor
// opens, the access_bpf grant is missing and the returned error says so.
// Every other failure is a hard error with context — silently falling
// back to Ethernet would decode the wrong link type and drop all traffic
// invisibly, and proceeding into the sniffer after a failed bind would
// leak the descriptor bsdbpf picks on its own failure paths.
func probeLinkType(device string) (layers.LinkType, error) {
	for i := 0; i < 99; i++ {
		fd, err := bpfOpenFile(fmt.Sprintf("/dev/bpf%d", i), syscall.O_RDWR, 0)
		if err != nil {
			continue
		}
		if err := bpfSetInterface(fd, device); err != nil {
			bpfCloseFile(fd)
			return 0, fmt.Errorf("set BPF interface %q: %w", device, err)
		}
		dlt, ioctlErr := bpfIoctlLinkType(fd)
		bpfCloseFile(fd)
		if ioctlErr != nil {
			return 0, fmt.Errorf("probe link type for %q: %w", device, ioctlErr)
		}
		link, err := linkTypeForDLT(dlt)
		if err != nil {
			return 0, fmt.Errorf("probe link type for %q: %w", device, err)
		}
		return link, nil
	}
	return 0, errNoBPFDevice
}

// bpfNewSniffer is the bsdbpf constructor, indirected so tests can force
// its picker panic (which otherwise needs all /dev/bpfN exhausted).
var bpfNewSniffer = bsdbpf.NewBPFSniffer

// newSniffer opens the bsdbpf sniffer, converting the library's
// device-picker panic (no /dev/bpfN free when it looks) into the same
// grant-hinting error the probe returns. The recover — not the probe —
// is what closes the probe/open race. Only the known picker panic is
// mapped to the grant error; any other panic is wrapped with its stack
// so it is not misdiagnosed as a missing grant.
func newSniffer(device string) (sniffer *bsdbpf.BPFSniffer, err error) {
	defer func() {
		if r := recover(); r != nil {
			sniffer = nil
			if strings.Contains(fmt.Sprint(r), "failed to acquire a BPF device") {
				err = fmt.Errorf("%w: %v", errNoBPFDevice, r)
			} else {
				err = fmt.Errorf("panic opening BPF device %q: %v\n%s", device, r, debug.Stack())
			}
		}
	}()
	timeout := syscall.Timeval{Sec: 0, Usec: int32(readTimeout / time.Microsecond)}
	return bpfNewSniffer(device, &bsdbpf.Options{
		ReadBufLen: 32767,
		Promisc:    Promiscuous,
		Immediate:  true,
		Timeout:    &timeout,
	})
}

func openCaptureDevice(device string, filter string) (packetSource, error) {
	// The filter parameter is unused here: bsdbpf has no filter-attach
	// API, so the core enforces the accepted-port set in processPacket
	// (see compileFilter in opener_unix.go).
	link, err := probeLinkType(device)
	if err != nil {
		return nil, err
	}
	sniffer, err := newSniffer(device)
	if err != nil {
		return nil, err
	}
	return &darwinSource{sniffer: sniffer, link: link}, nil
}
