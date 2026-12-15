package capture

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/bsdbpf"
	"github.com/google/gopacket/layers"
)

func TestLinkTypeForDLT(t *testing.T) {
	tests := []struct {
		dlt     uint32
		want    layers.LinkType
		wantErr bool
	}{
		{0, layers.LinkTypeNull, false},
		{1, layers.LinkTypeEthernet, false},
		{12, layers.LinkTypeRaw, false},
		{108, layers.LinkTypeLoop, false},
		{999, 0, true},
	}
	for _, tc := range tests {
		got, err := linkTypeForDLT(tc.dlt)
		if tc.wantErr {
			if err == nil {
				t.Errorf("linkTypeForDLT(%d) = %v, want error", tc.dlt, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("linkTypeForDLT(%d): unexpected error: %v", tc.dlt, err)
		} else if got != tc.want {
			t.Errorf("linkTypeForDLT(%d) = %v, want %v", tc.dlt, got, tc.want)
		}
	}
}

func TestDarwinSource_LinkTypeReturnsProbedLink(t *testing.T) {
	s := &darwinSource{link: layers.LinkTypeEthernet}
	if got := s.LinkType(); got != layers.LinkTypeEthernet {
		t.Errorf("LinkType() = %v, want LinkTypeEthernet (non-zero probed value)", got)
	}
}

func TestProbeLinkType_BogusDeviceErrors(t *testing.T) {
	_, err := probeLinkType("definitely-not-a-device")
	if errors.Is(err, errNoBPFDevice) {
		t.Skip("no /dev/bpf device available in this environment")
	}
	if err == nil {
		t.Fatal("probeLinkType(bogus) = nil error, want set-interface error")
	}
	if !strings.Contains(err.Error(), "definitely-not-a-device") {
		t.Errorf("error should name the device, got: %v", err)
	}
	if !strings.Contains(err.Error(), "set BPF interface") {
		t.Errorf("error should identify the set-interface branch, got: %v", err)
	}
}

func TestProbeLinkType_LoopbackIsNull(t *testing.T) {
	link, err := probeLinkType("lo0")
	if errors.Is(err, errNoBPFDevice) {
		t.Skip("no /dev/bpf device available in this environment")
	}
	if err != nil {
		t.Fatalf("probeLinkType(lo0): %v", err)
	}
	if link != layers.LinkTypeNull {
		t.Errorf("probeLinkType(lo0) = %v, want LinkTypeNull (DLT_NULL)", link)
	}
}

func TestNewSniffer_RecoversPickerPanic(t *testing.T) {
	orig := bpfNewSniffer
	var captured *bsdbpf.Options
	bpfNewSniffer = func(_ string, opts *bsdbpf.Options) (*bsdbpf.BPFSniffer, error) {
		captured = opts
		panic("failed to acquire a BPF device for read-write access")
	}
	defer func() { bpfNewSniffer = orig }()
	_, err := newSniffer("en0")
	if !errors.Is(err, errNoBPFDevice) {
		t.Errorf("picker panic: err = %v, want errNoBPFDevice wrap", err)
	}
	if captured == nil {
		t.Fatal("sniffer stub never received options")
	}
	if captured.Timeout == nil || captured.Timeout.Usec != 250000 {
		t.Errorf("options.Timeout = %+v, want 250ms (250000us)", captured.Timeout)
	}
	if !captured.Immediate {
		t.Error("options.Immediate = false, want true (prompt delivery)")
	}
	if captured.Promisc != Promiscuous {
		t.Errorf("options.Promisc = %v, want Promiscuous (%v)", captured.Promisc, Promiscuous)
	}
}

func TestNewSniffer_OtherPanicWrapped(t *testing.T) {
	orig := bpfNewSniffer
	bpfNewSniffer = func(string, *bsdbpf.Options) (*bsdbpf.BPFSniffer, error) { panic("boom") }
	defer func() { bpfNewSniffer = orig }()
	_, err := newSniffer("en0")
	if err == nil {
		t.Fatal("other panic: expected error, got nil")
	}
	if errors.Is(err, errNoBPFDevice) {
		t.Errorf("other panic mapped to grant error: %v", err)
	}
	if !strings.Contains(err.Error(), "panic opening BPF device") {
		t.Errorf("other panic: err = %v, want panic wrap with device name", err)
	}
	if !strings.Contains(err.Error(), "en0") {
		t.Errorf("other panic: err should name the device en0, got: %v", err)
	}
	if !strings.Contains(err.Error(), "goroutine") {
		t.Errorf("other panic: err should include a stack trace, got: %v", err)
	}
}
func TestDarwinSource_ReadAfterClose(t *testing.T) {
	s := &darwinSource{closed: true}
	_, _, err := s.ReadPacketData()
	if !errors.Is(err, errCaptureClosed) {
		t.Errorf("ReadPacketData after close: err = %v, want errCaptureClosed", err)
	}
}

func TestDarwinSource_CloseIdempotentAndEAGAINAsTimeout(t *testing.T) {
	sniffer, err := newSniffer("lo0")
	if err != nil {
		t.Skipf("real lo0 sniffer unavailable here: %v", err)
	}
	s := &darwinSource{sniffer: sniffer, link: layers.LinkTypeNull}
	// An idle read must surface as errReadTimeout (EAGAIN conversion),
	// not a raw errno the core would report as a device failure. Retry
	// past any stray loopback traffic until the timeout or the deadline.
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, _, rerr := s.ReadPacketData()
		if errors.Is(rerr, errReadTimeout) {
			break
		}
		if rerr != nil {
			t.Fatalf("idle read: %v", rerr)
		}
		if time.Now().After(deadline) {
			t.Fatal("idle read never timed out")
		}
	}
	// Concurrent Close must wait for the in-flight read (mu held across
	// it, bounded by the 250ms BPF timeout), not close underneath it.
	readErr := make(chan error, 1)
	go func() {
		_, _, e := s.ReadPacketData()
		readErr <- e
	}()
	time.Sleep(50 * time.Millisecond)
	closeDone := make(chan struct{})
	go func() {
		s.Close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
		t.Fatal("Close returned while the read was still in flight")
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case <-readErr:
	case <-time.After(3 * time.Second):
		t.Fatal("read did not return")
	}
	select {
	case <-closeDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return after the read finished")
	}
	s.Close() // idempotent: must not double-close the fd
	// A new file likely reuses the just-closed BPF fd number; a further
	// Close must not close it underneath its owner.
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "reuse"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("open reuse file: %v", err)
	}
	defer f.Close()
	s.Close()
	if _, err := f.Stat(); err != nil {
		t.Errorf("double Close closed the reused fd: %v", err)
	}
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errCaptureClosed) {
		t.Errorf("read after close: %v, want errCaptureClosed", err)
	}
}

// probeStub records probeLinkType's open/set-interface/ioctl/close
// traffic through the seam variables, so the retry loop, the hard-error
// branches and the one-close-per-opened-fd rule are assertable without a
// real /dev/bpf descriptor.
type probeStub struct {
	opens     int
	closes    int
	paths     []string
	closedFDs []int
	setDevice string
	order     []string
	failFirst int // the first N opens fail, then opens succeed
	failAll   bool
	setErr    error
	dlt       uint32
	ioctlErr  error
}

func installProbeStub(t *testing.T, s *probeStub) {
	t.Helper()
	origOpen, origSet, origClose, origIoctl := bpfOpenFile, bpfSetInterface, bpfCloseFile, bpfIoctlLinkType
	t.Cleanup(func() {
		bpfOpenFile, bpfSetInterface, bpfCloseFile, bpfIoctlLinkType = origOpen, origSet, origClose, origIoctl
	})
	bpfOpenFile = func(path string, _ int, _ uint32) (int, error) {
		s.opens++
		s.order = append(s.order, "open")
		s.paths = append(s.paths, path)
		if s.failAll || s.opens <= s.failFirst {
			return -1, errors.New("no bpf device")
		}
		return 9999, nil
	}
	bpfSetInterface = func(_ int, device string) error {
		s.order = append(s.order, "set")
		s.setDevice = device
		return s.setErr
	}
	bpfCloseFile = func(fd int) error {
		s.order = append(s.order, "close")
		s.closes++
		s.closedFDs = append(s.closedFDs, fd)
		return nil
	}
	bpfIoctlLinkType = func(int) (uint32, error) {
		s.order = append(s.order, "ioctl")
		if s.ioctlErr != nil {
			return 0, s.ioctlErr
		}
		return s.dlt, nil
	}
}

// stubProbeOpenBind replaces the open/bind seams so the ioctl and DLT
// paths run without a real /dev/bpf descriptor. It returns a pointer to
// the close counter so tests can assert the opened fd was closed once.
func stubProbeOpenBind(t *testing.T) *int {
	t.Helper()
	s := &probeStub{}
	installProbeStub(t, s)
	return &s.closes
}

func TestProbeLinkType_IoctlErrorIsHardError(t *testing.T) {
	closes := stubProbeOpenBind(t)
	orig := bpfIoctlLinkType
	bpfIoctlLinkType = func(int) (uint32, error) { return 0, errors.New("ioctl boom") }
	defer func() { bpfIoctlLinkType = orig }()
	_, err := probeLinkType("lo0")
	if err == nil || !strings.Contains(err.Error(), "probe link type") || !strings.Contains(err.Error(), "ioctl boom") {
		t.Errorf("probeLinkType with failing ioctl: err = %v, want wrapped probe error naming the failure", err)
	}
	if *closes != 1 {
		t.Errorf("ioctl failure path closed the fd %d times, want exactly 1", *closes)
	}
}

func TestProbeLinkType_UnknownDLTIsHardError(t *testing.T) {
	closes := stubProbeOpenBind(t)
	orig := bpfIoctlLinkType
	bpfIoctlLinkType = func(int) (uint32, error) { return 999, nil }
	defer func() { bpfIoctlLinkType = orig }()
	_, err := probeLinkType("lo0")
	if err == nil || !strings.Contains(err.Error(), "unsupported link type DLT 999") || !strings.Contains(err.Error(), "lo0") {
		t.Errorf("probeLinkType with DLT 999: err = %v, want unsupported DLT error naming device and value", err)
	}
	if *closes != 1 {
		t.Errorf("unknown-DLT path closed the fd %d times, want exactly 1", *closes)
	}
}

func TestProbeLinkType_OpenRetriesUntilSuccess(t *testing.T) {
	s := &probeStub{failFirst: 2, dlt: 12} // DLT_RAW after two failed opens
	installProbeStub(t, s)
	link, err := probeLinkType("en0")
	if err != nil {
		t.Fatalf("probeLinkType after retries: %v", err)
	}
	if link != layers.LinkTypeRaw {
		t.Errorf("link = %v, want LinkTypeRaw for DLT_RAW", link)
	}
	if s.opens != 3 {
		t.Errorf("open attempts = %d, want 3 (2 failures + 1 success)", s.opens)
	}
	if s.closes != 1 {
		t.Errorf("closes = %d, want exactly 1 (only the opened fd)", s.closes)
	}
	wantPaths := []string{"/dev/bpf0", "/dev/bpf1", "/dev/bpf2"}
	if len(s.paths) != len(wantPaths) {
		t.Fatalf("open paths = %v, want %v", s.paths, wantPaths)
	}
	for i, want := range wantPaths {
		if s.paths[i] != want {
			t.Errorf("open path[%d] = %q, want %q", i, s.paths[i], want)
		}
	}
	if len(s.closedFDs) != 1 || s.closedFDs[0] != 9999 {
		t.Errorf("closed fds = %v, want exactly [9999] (the opened fd)", s.closedFDs)
	}
	if s.setDevice != "en0" {
		t.Errorf("set-interface device = %q, want en0 (forwarded probe device)", s.setDevice)
	}
	wantOrder := []string{"open", "open", "open", "set", "ioctl", "close"}
	if len(s.order) != len(wantOrder) {
		t.Fatalf("probe call order = %v, want %v (open retries, then set-interface, ioctl, close last)", s.order, wantOrder)
	}
	for i, want := range wantOrder {
		if s.order[i] != want {
			t.Errorf("probe call order[%d] = %q, want %q (full order %v)", i, s.order[i], want, s.order)
		}
	}
}

func TestProbeLinkType_AllOpensFailExhausts(t *testing.T) {
	s := &probeStub{failAll: true}
	installProbeStub(t, s)
	_, err := probeLinkType("en0")
	if !errors.Is(err, errNoBPFDevice) {
		t.Fatalf("all opens failing: err = %v, want errNoBPFDevice", err)
	}
	if s.opens != 99 {
		t.Errorf("open attempts = %d, want the full 99-descriptor scan", s.opens)
	}
	if s.closes != 0 {
		t.Errorf("closes = %d, want 0 (no fd ever opened)", s.closes)
	}
}

func TestProbeLinkType_SetInterfaceFailsHard(t *testing.T) {
	errBindBoom := errors.New("bind boom")
	s := &probeStub{setErr: errBindBoom}
	installProbeStub(t, s)
	_, err := probeLinkType("en0")
	if err == nil || !strings.Contains(err.Error(), "set BPF interface") || !strings.Contains(err.Error(), "bind boom") {
		t.Fatalf("set-interface failure: err = %v, want wrapped set-interface error", err)
	}
	if !errors.Is(err, errBindBoom) {
		t.Errorf("set-interface failure: err = %v, want errors.Is(errBindBoom) (the %%w wrap must survive)", err)
	}
	if errors.Is(err, errNoBPFDevice) {
		t.Errorf("set-interface failure mapped to the grant error: %v", err)
	}
	if s.opens != 1 {
		t.Errorf("open attempts = %d, want 1 (hard error, no retry scan)", s.opens)
	}
	if s.closes != 1 {
		t.Errorf("closes = %d, want exactly 1 (fd closed on the error path)", s.closes)
	}
}

func TestBpfIoctlLinkType_InvalidFD(t *testing.T) {
	// The real (unstubbed) ioctl must surface the errno: returning
	// (0, nil) on failure would read as DLT_NULL and silently pass the
	// loopback expectation.
	if _, err := bpfIoctlLinkType(-1); err == nil {
		t.Fatal("bpfIoctlLinkType(-1) = nil error, want the ioctl errno surfaced")
	}
}

func TestOpenCaptureDevice_SnifferFailurePropagates(t *testing.T) {
	s := &probeStub{dlt: 1} // probe succeeds with DLT_EN10MB
	installProbeStub(t, s)
	errSniffer := errors.New("sniffer boom")
	orig := bpfNewSniffer
	bpfNewSniffer = func(string, *bsdbpf.Options) (*bsdbpf.BPFSniffer, error) {
		return nil, errSniffer
	}
	defer func() { bpfNewSniffer = orig }()

	src, err := openCaptureDevice("en9", "udp")
	if src != nil {
		t.Errorf("source = %v, want nil when the sniffer fails", src)
	}
	if !errors.Is(err, errSniffer) {
		t.Errorf("err = %v, want the sniffer error propagated", err)
	}
	if s.closes != 1 {
		t.Errorf("probe fd closes = %d, want exactly 1 (probe descriptor released)", s.closes)
	}
}

func TestIsBPFIdleErr(t *testing.T) {
	tests := []struct {
		err  error
		want bool
	}{
		{syscall.EAGAIN, true},
		{syscall.EINTR, true},
		{syscall.ENOBUFS, true},
		{fmt.Errorf("bpf read: %w", syscall.ENOBUFS), true},
		{syscall.EINVAL, false},
		{syscall.EPERM, false},
		{nil, false},
	}
	for _, tc := range tests {
		if got := isBPFIdleErr(tc.err); got != tc.want {
			t.Errorf("isBPFIdleErr(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

// fakeBPFIdleSniffer returns a canned read error so the transient-errno
// mapping in darwinSource.ReadPacketData is exercised through the read
// site, not only in the isBPFIdleErr helper table.
type fakeBPFIdleSniffer struct {
	err  error
	data []byte
	ci   gopacket.CaptureInfo
}

func (f fakeBPFIdleSniffer) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	return f.data, f.ci, f.err
}

func (fakeBPFIdleSniffer) Close() error { return nil }

func TestDarwinSource_TransientErrnoMapsToTimeout(t *testing.T) {
	for _, tc := range []error{syscall.EAGAIN, syscall.EINTR, syscall.ENOBUFS} {
		s := &darwinSource{sniffer: fakeBPFIdleSniffer{err: tc}}
		if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
			t.Errorf("read %v: err = %v, want errReadTimeout", tc, err)
		}
	}
	s := &darwinSource{sniffer: fakeBPFIdleSniffer{err: syscall.EINVAL}}
	if _, _, err := s.ReadPacketData(); errors.Is(err, errReadTimeout) || !errors.Is(err, syscall.EINVAL) {
		t.Errorf("read EINVAL: err = %v, want the raw errno passthrough, not a timeout", err)
	}
	// Success passthrough: data and CaptureInfo reach the caller untouched.
	okFake := fakeBPFIdleSniffer{data: []byte{0x45, 0x01, 0x02}, ci: gopacket.CaptureInfo{CaptureLength: 3, Length: 60}}
	sOK := &darwinSource{sniffer: okFake}
	data, ci, err := sOK.ReadPacketData()
	if err != nil {
		t.Fatalf("success read: %v", err)
	}
	if string(data) != string(okFake.data) || ci.CaptureLength != 3 || ci.Length != 60 {
		t.Errorf("success read = (%q, %+v), want exact data/CI passthrough", data, ci)
	}
}

func TestOpenCaptureDevice_ProbeSuccessCachesLink(t *testing.T) {
	s := &probeStub{dlt: 12} // DLT_RAW
	installProbeStub(t, s)
	var sniffDevice string
	orig := bpfNewSniffer
	bpfNewSniffer = func(device string, _ *bsdbpf.Options) (*bsdbpf.BPFSniffer, error) {
		sniffDevice = device
		return nil, nil
	}
	defer func() { bpfNewSniffer = orig }()

	src, err := openCaptureDevice("en7", "udp")
	if err != nil {
		t.Fatalf("openCaptureDevice: %v", err)
	}
	if src == nil {
		t.Fatal("source = nil, want darwinSource on probe+sniffer success")
	}
	if got := src.LinkType(); got != layers.LinkTypeRaw {
		t.Errorf("LinkType() = %v, want LinkTypeRaw (the probed DLT_RAW, not a hardcoded Ethernet)", got)
	}
	if s.setDevice != "en7" {
		t.Errorf("probe set-interface device = %q, want en7 (forwarded device)", s.setDevice)
	}
	if sniffDevice != "en7" {
		t.Errorf("sniffer device = %q, want en7 (forwarded device)", sniffDevice)
	}
	if s.closes != 1 || len(s.closedFDs) != 1 || s.closedFDs[0] != 9999 {
		t.Errorf("probe fd closes = %d %v, want exactly [9999] released", s.closes, s.closedFDs)
	}
	// Deliberately no src.Close(): the stubbed bpfNewSniffer returned a
	// typed-nil *bsdbpf.BPFSniffer with (nil, nil), and closing it would
	// dispatch to the real Close on a nil receiver. The stub holds no
	// real descriptor; probe-fd release is asserted above.
}

func TestOpenCaptureDevice_ProbeFailureSkipsSniffer(t *testing.T) {
	s := &probeStub{ioctlErr: errors.New("ioctl boom")}
	installProbeStub(t, s)
	snifferCalled := false
	orig := bpfNewSniffer
	bpfNewSniffer = func(string, *bsdbpf.Options) (*bsdbpf.BPFSniffer, error) {
		snifferCalled = true
		return nil, nil
	}
	defer func() { bpfNewSniffer = orig }()

	src, err := openCaptureDevice("en9", "udp")
	if src != nil {
		t.Errorf("source = %v, want nil on probe failure", src)
	}
	if err == nil || !strings.Contains(err.Error(), "probe link type") {
		t.Errorf("probe failure: err = %v, want wrapped probe error", err)
	}
	if snifferCalled {
		t.Error("sniffer constructor called after probe failure, want not called")
	}
}
