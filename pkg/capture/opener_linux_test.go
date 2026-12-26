package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/gopacket/layers"
	"golang.org/x/sys/unix"
)

func TestLinuxSource_LinkType(t *testing.T) {
	s := &linuxSource{fd: -1}
	if got := s.LinkType(); got != layers.LinkTypeRaw {
		t.Errorf("LinkType() = %v, want LinkTypeRaw (SOCK_DGRAM cooked delivery)", got)
	}
}

func TestLinuxSource_ReadAfterClose(t *testing.T) {
	s := &linuxSource{fd: -1}
	_, _, err := s.ReadPacketData()
	if !errors.Is(err, errCaptureClosed) {
		t.Errorf("ReadPacketData on closed source: err = %v, want errCaptureClosed", err)
	}
}

func TestLinuxSource_PollTimeout(t *testing.T) {
	fds := make([]int, 2)
	if err := unix.Pipe(fds); err != nil {
		t.Fatalf("unix.Pipe: %v", err)
	}
	defer unix.Close(fds[1])
	defer unix.Close(fds[0])
	s := &linuxSource{fd: fds[0], buf: make([]byte, 1024)}
	_, _, err := s.ReadPacketData()
	if !errors.Is(err, errReadTimeout) {
		t.Errorf("ReadPacketData with no data: err = %v, want errReadTimeout", err)
	}
}

func TestLinuxSource_RecvError(t *testing.T) {
	fds := make([]int, 2)
	if err := unix.Pipe(fds); err != nil {
		t.Fatalf("unix.Pipe: %v", err)
	}
	defer unix.Close(fds[1])
	fd := fds[0]
	unix.Close(fd) // fd now closed but >= 0: Poll reports POLLNVAL
	s := &linuxSource{fd: fd, buf: make([]byte, 1024)}
	_, _, err := s.ReadPacketData()
	if err == nil {
		t.Fatal("ReadPacketData on closed fd: expected error, got nil")
	}
	if errors.Is(err, errReadTimeout) || errors.Is(err, errCaptureClosed) {
		t.Errorf("ReadPacketData on closed fd: err = %v, want a poll/recv error, not a sentinel", err)
	}
	if !strings.Contains(err.Error(), "revents=") {
		t.Errorf("ReadPacketData on closed fd: err = %v, want the revents branch error", err)
	}
}

func TestLinuxSource_PollHupReventsError(t *testing.T) {
	fds := make([]int, 2)
	if err := unix.Pipe(fds); err != nil {
		t.Fatalf("unix.Pipe: %v", err)
	}
	unix.Close(fds[1]) // writer gone: read end polls POLLHUP
	defer unix.Close(fds[0])
	s := &linuxSource{fd: fds[0], buf: make([]byte, 1024)}
	_, _, err := s.ReadPacketData()
	if err == nil || !strings.Contains(err.Error(), "revents=") {
		t.Errorf("ReadPacketData on hung-up pipe: err = %v, want revents error", err)
	}
}

func TestLinuxSource_ReadPacketDataDeliversDatagram(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatalf("unix.Socketpair: %v", err)
	}
	defer unix.Close(fds[0])
	defer unix.Close(fds[1])
	frame := rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello"))
	second := rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("world!"))
	if _, err := unix.Write(fds[1], frame); err != nil {
		t.Fatalf("write datagram: %v", err)
	}
	if _, err := unix.Write(fds[1], second); err != nil {
		t.Fatalf("write second datagram: %v", err)
	}
	s := &linuxSource{fd: fds[0], buf: make([]byte, SnapshotLen)}
	data, ci, err := s.ReadPacketData()
	if err != nil {
		t.Fatalf("ReadPacketData: %v", err)
	}
	if string(data) != string(frame) {
		t.Errorf("payload = %q, want %q", data, frame)
	}
	if ci.CaptureLength != len(frame) || ci.Length != len(frame) {
		t.Errorf("CaptureInfo = %+v, want CaptureLength/Length = %d", ci, len(frame))
	}
	// The returned slice must be a copy (the core's uniquely-owned
	// contract): a second read must not overwrite the first packet's
	// bytes through the reused receive buffer.
	data2, _, err := s.ReadPacketData()
	if err != nil {
		t.Fatalf("second ReadPacketData: %v", err)
	}
	if string(data2) != string(second) {
		t.Errorf("second payload = %q, want %q", data2, second)
	}
	if string(data) != string(frame) {
		t.Errorf("first packet overwritten by second read: %q, want %q", data, frame)
	}
}

func TestLinuxSource_CloseIdempotent(t *testing.T) {
	fds := make([]int, 2)
	if err := unix.Pipe(fds); err != nil {
		t.Fatalf("unix.Pipe: %v", err)
	}
	defer unix.Close(fds[1])
	s := &linuxSource{fd: fds[0]}
	s.Close()
	if s.fd != -1 {
		t.Errorf("after Close: fd = %d, want -1", s.fd)
	}
	if _, err := unix.FcntlInt(uintptr(fds[0]), unix.F_GETFD, 0); err == nil {
		t.Error("expected fd to be closed after Close (F_GETFD should fail)")
	}
	s.Close() // must be a no-op, not a double close of a reused fd
	if s.fd != -1 {
		t.Errorf("after second Close: fd = %d, want -1", s.fd)
	}
}

func TestLinuxSource_ConcurrentCloseDuringRead(t *testing.T) {
	fds := make([]int, 2)
	if err := unix.Pipe(fds); err != nil {
		t.Fatalf("unix.Pipe: %v", err)
	}
	defer unix.Close(fds[1])

	// The poll lasts until the test releases it, so the read is in flight
	// for sure, however slow the computer is.
	origPoll := linuxPoll
	defer func() { linuxPoll = origPoll }()
	polling, release := make(chan struct{}), make(chan struct{})
	linuxPoll = func([]unix.PollFd, int) (int, error) {
		close(polling)
		<-release
		return 0, nil
	}

	s := &linuxSource{fd: fds[0], buf: make([]byte, 1024)}
	readErr := make(chan error, 1)
	go func() {
		_, _, err := s.ReadPacketData()
		readErr <- err
	}()
	select {
	case <-polling:
	case <-time.After(10 * time.Second):
		t.Fatal("the read never started")
	}

	closeDone := make(chan struct{})
	go func() {
		s.Close()
		close(closeDone)
	}()
	// Close must wait for the in-flight read, not return immediately by
	// closing the fd underneath it.
	select {
	case <-closeDone:
		t.Error("Close returned while the read was still in flight")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := unix.FcntlInt(uintptr(fds[0]), unix.F_GETFD, 0); err != nil {
		t.Errorf("the fd was closed under the read: %v", err)
	}
	close(release)
	select {
	case err := <-readErr:
		if !errors.Is(err, errReadTimeout) {
			t.Errorf("read: err = %v, want errReadTimeout", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the read did not return")
	}
	select {
	case <-closeDone:
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return after the read finished")
	}
	s.Close() // idempotent
	if s.fd != -1 {
		t.Errorf("after Close: fd = %d, want -1", s.fd)
	}
}

// runUDPFilter interprets the classic-BPF subset udpPortFilterProgram
// emits (LD B ABS, JEQ, AND, LSH, TAX, LD H IND, RET) over a cooked IPv4
// frame, so the generated jumps are verified without a socket.
func runUDPFilter(prog []unix.SockFilter, pkt []byte) uint32 {
	var a, x uint32
	for pc := 0; pc >= 0 && pc < len(prog); {
		ins := prog[pc]
		switch ins.Code {
		case unix.BPF_LD | unix.BPF_B | unix.BPF_ABS:
			a = uint32(pkt[ins.K])
			pc++
		case unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K:
			if a == ins.K {
				pc += 1 + int(ins.Jt)
			} else {
				pc += 1 + int(ins.Jf)
			}
		case unix.BPF_ALU | unix.BPF_AND | unix.BPF_K:
			a &= ins.K
			pc++
		case unix.BPF_ALU | unix.BPF_LSH | unix.BPF_K:
			a <<= ins.K
			pc++
		case unix.BPF_MISC | unix.BPF_TAX:
			x = a
			pc++
		case unix.BPF_LD | unix.BPF_H | unix.BPF_IND:
			idx := int(x) + int(ins.K)
			a = uint32(binary.BigEndian.Uint16(pkt[idx : idx+2]))
			pc++
		case unix.BPF_RET | unix.BPF_K:
			return ins.K
		default:
			panic("unexpected BPF opcode in generated program")
		}
	}
	panic("BPF program fell off the end without RET")
}

func bpfPacket(proto byte, srcPort, dstPort uint16) []byte {
	return bpfPacketIHL(proto, srcPort, dstPort, 5)
}

// bpfPacketIHL builds an IPv4 packet with the given IHL (in 32-bit words):
// ports live at ihl*4 and ihl*4+2, past any IP options.
func bpfPacketIHL(proto byte, srcPort, dstPort uint16, ihl int) []byte {
	pkt := make([]byte, ihl*4+4)
	pkt[0] = 0x40 | byte(ihl)
	pkt[9] = proto
	binary.BigEndian.PutUint16(pkt[ihl*4:], srcPort)
	binary.BigEndian.PutUint16(pkt[ihl*4+2:], dstPort)
	return pkt
}

func TestUDPFilterProgram_Behavior(t *testing.T) {
	const (
		acceptAll = 0xffffffff
		reject    = 0
	)
	prog := udpPortFilterProgram([]uint16{5055, 5056})
	if prog == nil {
		t.Fatal("udpPortFilterProgram returned nil for 2 ports")
	}
	tests := []struct {
		name string
		pkt  []byte
		want uint32
	}{
		{"tcp src-port match rejected", bpfPacket(6, 5056, 40000), reject},
		{"tcp dst-port match rejected", bpfPacket(6, 40000, 5055), reject},
		{"udp neither port rejected", bpfPacket(17, 40000, 9999), reject},
		{"udp src-first-port accepted", bpfPacket(17, 5055, 40000), acceptAll},
		{"udp src-port match accepted", bpfPacket(17, 5056, 40000), acceptAll},
		{"udp IHL6 src match accepted", bpfPacketIHL(17, 5056, 40000, 6), acceptAll},
		{"udp IHL6 neither rejected", bpfPacketIHL(17, 40000, 9999, 6), reject},
		{"udp dst-port match (last) accepted", bpfPacket(17, 40000, 5056), acceptAll},
		{"udp dst-port first accepted", bpfPacket(17, 40000, 5055), acceptAll},
	}
	for _, tc := range tests {
		if got := runUDPFilter(prog, tc.pkt); got != tc.want {
			t.Errorf("%s: verdict = %#x, want %#x", tc.name, got, tc.want)
		}
	}
	// Single-port program: the only dst check is also the last one, so a
	// non-match must reach RET 0, not fall through to accept.
	single := udpPortFilterProgram([]uint16{5056})
	if got := runUDPFilter(single, bpfPacket(17, 40000, 9999)); got != reject {
		t.Errorf("single-port non-match: verdict = %#x, want reject", got)
	}
	// Empty set admits all UDP but still rejects non-UDP.
	empty := udpPortFilterProgram(nil)
	if got := runUDPFilter(empty, bpfPacket(17, 1111, 2222)); got != acceptAll {
		t.Errorf("empty set UDP: verdict = %#x, want accept", got)
	}
	if got := runUDPFilter(empty, bpfPacket(6, 5056, 40000)); got != reject {
		t.Errorf("empty set TCP: verdict = %#x, want reject (protocol check must not accept)", got)
	}
	// Oversized sets refuse to generate (uint8 jump offsets).
	many := make([]uint16, 101)
	for i := range many {
		many[i] = uint16(i + 1)
	}
	if got := udpPortFilterProgram(many); got != nil {
		t.Errorf("101 ports: program = %v, want nil (too large for uint8 jumps)", got)
	}
	// Exactly at the cap the program still generates (uint8-safe) and
	// classifies correctly at the boundary ports.
	hundred := make([]uint16, 100)
	for i := range hundred {
		hundred[i] = uint16(i + 1)
	}
	prog100 := udpPortFilterProgram(hundred)
	if prog100 == nil {
		t.Fatal("100 ports: program = nil, want generated (boundary is >100)")
	}
	if got := runUDPFilter(prog100, bpfPacket(17, 100, 40000)); got != acceptAll {
		t.Errorf("100 ports src=100: verdict = %#x, want accept", got)
	}
	if got := runUDPFilter(prog100, bpfPacket(17, 40000, 9999)); got != reject {
		t.Errorf("100 ports neither: verdict = %#x, want reject", got)
	}
}

func TestIsTransientRecvErr(t *testing.T) {
	tests := []struct {
		err  error
		want bool
	}{
		{unix.EINTR, true},
		{unix.EAGAIN, true},
		{unix.ENOBUFS, true},
		{fmt.Errorf("recvfrom: %w", unix.ENOBUFS), true},
		{unix.EINVAL, false},
		{unix.EPERM, false},
		{nil, false},
	}
	for _, tc := range tests {
		if got := isTransientRecvErr(tc.err); got != tc.want {
			t.Errorf("isTransientRecvErr(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestLinuxSource_TransientErrnosMapToTimeout(t *testing.T) {
	origPoll, origRecv := linuxPoll, linuxRecvfrom
	t.Cleanup(func() { linuxPoll, linuxRecvfrom = origPoll, origRecv })
	s := &linuxSource{fd: 9999, buf: make([]byte, 64)}

	// Poll EINTR (interrupted wait) retries silently as a timeout.
	linuxPoll = func([]unix.PollFd, int) (int, error) { return 0, unix.EINTR }
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
		t.Errorf("poll EINTR: err = %v, want errReadTimeout", err)
	}
	// Poll EAGAIN/ENOBUFS also retry as timeouts; a non-transient poll
	// errno surfaces as a fatal poll error, never a silent retry loop.
	for _, tc := range []error{unix.EAGAIN, unix.ENOBUFS} {
		pollErr := tc
		linuxPoll = func([]unix.PollFd, int) (int, error) { return 0, pollErr }
		if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
			t.Errorf("poll %v: err = %v, want errReadTimeout", tc, err)
		}
	}
	linuxPoll = func([]unix.PollFd, int) (int, error) { return 0, unix.EINVAL }
	if _, _, err := s.ReadPacketData(); err == nil || errors.Is(err, errReadTimeout) || !strings.Contains(err.Error(), "poll:") {
		t.Errorf("poll EINVAL: err = %v, want fatal poll error, not a timeout", err)
	}

	// Recvfrom transient errnos after a readable poll retry silently
	// instead of escaping as fatal recvfrom errors.
	linuxPoll = func(fds []unix.PollFd, _ int) (int, error) {
		fds[0].Revents = unix.POLLIN
		return 1, nil
	}
	for _, tc := range []error{unix.EINTR, unix.EAGAIN, unix.ENOBUFS} {
		recvErr := tc
		linuxRecvfrom = func(int, []byte, int) (int, unix.Sockaddr, error) {
			return 0, nil, recvErr
		}
		if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
			t.Errorf("recvfrom %v: err = %v, want errReadTimeout", tc, err)
		}
	}
	// A non-transient recvfrom errno still surfaces as a fatal error.
	linuxRecvfrom = func(int, []byte, int) (int, unix.Sockaddr, error) {
		return 0, nil, unix.EINVAL
	}
	if _, _, err := s.ReadPacketData(); err == nil || errors.Is(err, errReadTimeout) || !strings.Contains(err.Error(), "recvfrom:") {
		t.Errorf("recvfrom EINVAL: err = %v, want fatal recvfrom error, not a timeout", err)
	}
}

func TestLinuxSource_PollErrFallsThroughToRecvfrom(t *testing.T) {
	origPoll, origRecv := linuxPoll, linuxRecvfrom
	t.Cleanup(func() { linuxPoll, linuxRecvfrom = origPoll, origRecv })
	s := &linuxSource{fd: 9999, buf: make([]byte, SnapshotLen)}

	// POLLERR alone: a pending ENOBUFS socket error survives successful
	// receives and is delivered only after the queue empties. Falling
	// through to Recvfrom surfaces it as ENOBUFS, which the transient
	// mapping retries silently instead of stopping the sole device.
	linuxPoll = func(fds []unix.PollFd, _ int) (int, error) {
		fds[0].Revents = unix.POLLERR
		return 1, nil
	}
	recvCalls := 0
	linuxRecvfrom = func(int, []byte, int) (int, unix.Sockaddr, error) {
		recvCalls++
		return 0, nil, unix.ENOBUFS
	}
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
		t.Errorf("POLLERR-alone + ENOBUFS recv: err = %v, want errReadTimeout (fall through to recvfrom)", err)
	}
	if recvCalls != 1 {
		t.Errorf("POLLERR-alone recvfrom calls = %d, want exactly 1 (fall-through must reach the receive that delivers/clears the pending error, not swallow it as idle)", recvCalls)
	}

	// POLLIN|POLLERR with a queued packet drains the packet normally.
	frame := rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello"))
	linuxPoll = func(fds []unix.PollFd, _ int) (int, error) {
		fds[0].Revents = unix.POLLIN | unix.POLLERR
		return 1, nil
	}
	linuxRecvfrom = func(_ int, p []byte, _ int) (int, unix.Sockaddr, error) {
		recvCalls++
		return copy(p, frame), nil, nil
	}
	data, ci, err := s.ReadPacketData()
	if err != nil {
		t.Fatalf("POLLIN|POLLERR drain: %v", err)
	}
	if string(data) != string(frame) || ci.CaptureLength != len(frame) {
		t.Errorf("drained packet = %q (%+v), want the queued frame", data, ci)
	}
	if recvCalls != 2 {
		t.Errorf("POLLIN|POLLERR recvfrom calls = %d, want 2 total (one per read)", recvCalls)
	}
}
