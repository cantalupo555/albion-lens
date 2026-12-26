package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
)

// failingOpener always returns an error, simulating a device that cannot be
// opened (e.g. insufficient permissions).
func failingOpener(_ string, _ string) (packetSource, error) {
	return nil, errors.New("permission denied")
}

// loopbackDeviceName returns the platform loopback interface name, or ""
// where the test does not apply (Windows pcap names loopback devices by
// NPF GUID, not a stable name).
func loopbackDeviceName() string {
	switch runtime.GOOS {
	case "linux":
		return "lo"
	case "darwin":
		return "lo0"
	default:
		return ""
	}
}

// noopHandler is a PacketHandler that discards every packet.
func noopHandler(_ []byte, _, _ net.IP, _, _ uint16) {}

// ============================================
// selectDevices tests (pure function, no pcap required)
// ============================================

// TestBPFFilter_IncludesAllPhotonUdpPorts guarantees the default filter
// captures every Photon UDP port used by Albion Online and never regresses
// to the legacy state (missing 5058, or mentioning the non-existent 4535).
func TestBPFFilter_IncludesAllPhotonUdpPorts(t *testing.T) {
	for _, port := range []string{"5055", "5056", "5058"} {
		if !strings.Contains(BPFFilter, port) {
			t.Errorf("BPFFilter must include port %s, got: %s", port, BPFFilter)
		}
	}
	// TCP 4535 was a documentation artifact; it must never come back.
	if strings.Contains(BPFFilter, "4535") {
		t.Errorf("BPFFilter must not include legacy TCP port 4535, got: %s", BPFFilter)
	}
	// Filter must remain UDP-only — TCP parsing is not implemented.
	if !strings.HasPrefix(BPFFilter, "udp") {
		t.Errorf("BPFFilter must be UDP-only, got: %s", BPFFilter)
	}
}

// TestPortConstants_NoLegacyPortChat documents the removal of the PortChat
// constant (which referenced a non-existent Albion service port) and guards
// against accidental reintroduction.
func TestPortConstants_NoLegacyPortChat(t *testing.T) {
	for _, p := range []int{PortMaster, PortGame, PortPhotonAlt} {
		if p == 4535 {
			t.Error("no Photon port constant should equal the legacy 4535 value")
		}
	}
	if PortPhotonAlt != 5058 {
		t.Errorf("PortPhotonAlt must be 5058, got %d", PortPhotonAlt)
	}
}

func TestSelectDevices_EmptyInput(t *testing.T) {
	got := selectDevices(nil)
	if len(got) != 0 {
		t.Errorf("expected empty slice for nil input, got %v", got)
	}
}

func TestSelectDevices_FiltersNonIPv4(t *testing.T) {
	devices := []Device{
		{
			Name:      "ipv6only",
			Addresses: []net.IP{net.ParseIP("::1")},
		},
	}
	got := selectDevices(devices)
	if len(got) != 0 {
		t.Errorf("expected no device for IPv6-only interface, got %v", got)
	}
}

// TestSelectDevices_DeduplicatesMultipleIPv4 verifies the bug fix: previously
// Start opened one handle per IPv4 address, so a device with several IPv4
// addresses was opened multiple times. selectDevices must return the device
// name only once.
func TestSelectDevices_DeduplicatesMultipleIPv4(t *testing.T) {
	devices := []Device{
		{
			Name:      "eth0",
			Addresses: []net.IP{net.ParseIP("192.168.1.10"), net.ParseIP("10.0.0.5")},
		},
	}
	got := selectDevices(devices)
	if len(got) != 1 {
		t.Fatalf("expected 1 device (deduped), got %d: %v", len(got), got)
	}
	if got[0] != "eth0" {
		t.Errorf("expected 'eth0', got %q", got[0])
	}
}

func TestSelectDevices_MultipleDevicesEachOnce(t *testing.T) {
	devices := []Device{
		{Name: "eth0", Addresses: []net.IP{net.ParseIP("10.0.0.1")}},
		{Name: "wlan0", Addresses: []net.IP{net.ParseIP("192.168.0.2")}},
		// duplicate eth0 entry from a second Device (shouldn't normally
		// happen but selectDevices must be defensive)
		{Name: "eth0", Addresses: []net.IP{net.ParseIP("10.0.0.9")}},
	}
	got := selectDevices(devices)
	if len(got) != 2 {
		t.Fatalf("expected 2 unique devices, got %d: %v", len(got), got)
	}
}

// ============================================
// StartOnDevice tests with injected failing opener
// ============================================

func TestStartOnDevice_OpenerFails_ReturnsError(t *testing.T) {
	c := newCaptureWithOpener(noopHandler, failingOpener)
	err := c.StartOnDevice("fake0")
	if err == nil {
		t.Fatal("expected error when opener fails, got nil")
	}
	if !strings.Contains(err.Error(), "fake0") {
		t.Errorf("expected error to mention device name 'fake0', got: %v", err)
	}
	if c.running.Load() {
		t.Error("expected running=false after StartOnDevice failure")
	}
}

func TestStartOnDevice_OpenerFails_InvokesCallback(t *testing.T) {
	var (
		mu        sync.Mutex
		calls     []struct{ name string }
		callbacks int
	)

	c := newCaptureWithOpener(noopHandler, failingOpener)
	c.DeviceErrorCallback = func(deviceName string, _ error) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, struct{ name string }{deviceName})
		callbacks++
	}

	_ = c.StartOnDevice("fake0")

	mu.Lock()
	defer mu.Unlock()
	if callbacks != 1 {
		t.Errorf("expected DeviceErrorCallback called once, got %d", callbacks)
	}
	if len(calls) != 1 || calls[0].name != "fake0" {
		t.Errorf("expected callback called with 'fake0', got %+v", calls)
	}
}

func TestStartOnDevice_NoCallback_DoesNotPanic(t *testing.T) {
	c := newCaptureWithOpener(noopHandler, failingOpener)
	// DeviceErrorCallback left nil; StartOnDevice must not panic.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("StartOnDevice panicked with nil callback: %v", r)
		}
	}()
	_ = c.StartOnDevice("fake0")
}

// ============================================
// Start tests with injected failing opener
// ============================================

// TestStart_AllOpenersFail_ReturnsError exercises the synchronous open path
// when every selected device fails. It depends on ListDevices returning
// at least one IPv4 device (the loopback interface qualifies on most CI
// runners); if none is present, the test is skipped.
//
// (Originally planned as TestStart_NoRealDevices_ReturnsError — same intent,
// renamed to reflect the actual mechanism: failing opens rather than missing
// devices, since the latter is rare on dev/CI machines.)
func TestStart_AllOpenersFail_ReturnsError(t *testing.T) {
	devices, err := ListDevices()
	if err != nil {
		t.Skipf("ListDevices unavailable in this environment: %v", err)
	}
	if len(selectDevices(devices)) == 0 {
		t.Skip("no IPv4 devices available; cannot exercise Start() failure path")
	}

	c := newCaptureWithOpener(noopHandler, failingOpener)
	err = c.Start()
	if err == nil {
		// Cleanup: stop any goroutines that may have started if a device
		// unexpectedly succeeded.
		c.Stop()
		t.Fatal("expected error when all device opens fail, got nil")
	}
	if !strings.Contains(err.Error(), "sudo") {
		t.Errorf("expected error to mention 'sudo' hint, got: %v", err)
	}
	if strings.Contains(err.Error(), "%!w") {
		t.Errorf("expected no unformatted %%!w verb in error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "grant the binary") {
		t.Errorf("expected error to mention the platform grant guidance, got: %v", err)
	}
	// The aggregated error must carry the per-device diagnostic context so
	// that callers (main.go) can surface which interface failed even though
	// the TUI never starts to consume DeviceErrorCallback events.
	if !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("expected aggregated error to include per-device failure reason, got: %v", err)
	}
	wantTried := fmt.Sprintf("tried %d device(s)", len(selectDevices(devices)))
	if !strings.Contains(err.Error(), wantTried) {
		t.Errorf("expected aggregated error to mention %q, got: %v", wantTried, err)
	}
	for _, devName := range selectDevices(devices) {
		if !strings.Contains(err.Error(), devName) {
			t.Errorf("expected aggregated error to include device %q, got: %v", devName, err)
		}
	}
	if c.running.Load() {
		t.Error("expected running=false after Start() total failure")
	}
}

// TestStart_NoDevicesAvailable exercises the corner case where enumeration
// reports no IPv4 device at all. In that scenario Start() must still fail
// honestly (with a descriptive error) rather than silently starting zero
// goroutines. The test is skipped on hosts that do have IPv4 devices, since
// that is the realistic production environment.
func TestStart_NoDevicesAvailable(t *testing.T) {
	devices, err := ListDevices()
	if err != nil {
		t.Skipf("ListDevices unavailable: %v", err)
	}
	if len(selectDevices(devices)) > 0 {
		t.Skip("host has IPv4 devices; cannot exercise the no-devices path")
	}

	c := NewCapture(noopHandler)
	err = c.Start()
	if err == nil {
		c.Stop()
		t.Fatal("expected error when no IPv4 devices are available, got nil")
	}
}

// TestStart_AllOpenersFail_InvokesCallbackPerDevice verifies that partial
// failure reporting fires for each device that fails to open.
func TestStart_AllOpenersFail_InvokesCallbackPerDevice(t *testing.T) {
	devices, err := ListDevices()
	if err != nil {
		t.Skipf("ListDevices unavailable: %v", err)
	}
	names := selectDevices(devices)
	if len(names) == 0 {
		t.Skip("no IPv4 devices available")
	}

	var (
		mu    sync.Mutex
		count int
	)
	c := newCaptureWithOpener(noopHandler, failingOpener)
	c.DeviceErrorCallback = func(_ string, _ error) {
		mu.Lock()
		count++
		mu.Unlock()
	}

	_ = c.Start()

	mu.Lock()
	defer mu.Unlock()
	if count != len(names) {
		t.Errorf("expected callback called %d times (one per device), got %d", len(names), count)
	}
}

// ============================================
// Constructor tests
// ============================================

func TestNewCapture_DefaultOpenerRejectsBogusDevice(t *testing.T) {
	c := NewCapture(noopHandler)
	if c.opener == nil {
		t.Fatal("expected default opener to be non-nil")
	}
	// We cannot compare function pointers portably, but invoking it with a
	// bogus device must fail on every platform backend.
	_, err := c.opener("definitely-not-a-device", BPFFilter)
	if err == nil {
		t.Error("expected default opener to fail for a non-existent device")
	}
}

func TestNewCaptureWithOpener_NilOpenerFallsBackToDefault(t *testing.T) {
	c := newCaptureWithOpener(noopHandler, nil)
	if c.opener == nil {
		t.Fatal("expected fallback to default opener when nil is injected")
	}
}

func TestNewCaptureWithOpener_UsesInjectedOpener(t *testing.T) {
	called := false
	injected := func(_ string, _ string) (packetSource, error) {
		called = true
		return nil, errors.New("injected failure")
	}
	c := newCaptureWithOpener(noopHandler, injected)
	_ = c.StartOnDevice("any")

	if !called {
		t.Error("expected injected opener to be called")
	}
}

// TestNewCapture_DefaultFilterMatchesConstant verifies that a capture created
// via NewCapture uses the package-level BPFFilter as its default.
func TestNewCapture_DefaultFilterMatchesConstant(t *testing.T) {
	c := NewCapture(noopHandler)
	if c.BPFFilter() != BPFFilter {
		t.Errorf("default bpfFilter = %q, want %q", c.BPFFilter(), BPFFilter)
	}
}

// TestNewCaptureWithFilter_OverridesDefault verifies that a non-empty custom
// filter reaches the Capture instance and is exposed via BPFFilter().
func TestNewCaptureWithFilter_OverridesDefault(t *testing.T) {
	const custom = "udp port 9999"
	c := NewCaptureWithFilter(noopHandler, custom)
	if c.BPFFilter() != custom {
		t.Errorf("bpfFilter = %q, want %q", c.BPFFilter(), custom)
	}
}

// TestNewCaptureWithFilter_EmptyFallsBackToDefault verifies that an empty
// filter string preserves backward compatibility by falling back to BPFFilter.
func TestNewCaptureWithFilter_EmptyFallsBackToDefault(t *testing.T) {
	c := NewCaptureWithFilter(noopHandler, "")
	if c.BPFFilter() != BPFFilter {
		t.Errorf("empty filter should fall back to BPFFilter; got %q", c.BPFFilter())
	}
}

// TestStartOnDevice_OpenerSucceeds_ReturnsNil exercises the happy path with a
// real device: StartOnDevice must return nil and leave the Capture in the
// running state. Uses the loopback interface ("lo" on Linux, "lo0" on
// macOS) which is usually openable without elevated privileges; skipped
// when not available or not applicable (Windows).
func TestStartOnDevice_OpenerSucceeds_ReturnsNil(t *testing.T) {
	loopback := loopbackDeviceName()
	if loopback == "" {
		t.Skipf("no stable loopback device name on %s", runtime.GOOS)
	}
	// Probe whether loopback can actually be opened in this environment.
	probeCapture := NewCapture(noopHandler)
	probe, err := probeCapture.opener(loopback, BPFFilter)
	if err != nil {
		t.Skipf("cannot open loopback device %q without privileges: %v", loopback, err)
	}
	probe.Close()

	var hits atomic.Int32
	c := NewCapture(func(_ []byte, _, _ net.IP, _, _ uint16) { hits.Add(1) })
	if err := c.StartOnDevice(loopback); err != nil {
		t.Fatalf("expected nil error opening %s, got: %v", loopback, err)
	}
	if !c.running.Load() {
		t.Error("expected running=true after successful StartOnDevice")
	}
	if len(c.handles) != 1 {
		t.Errorf("expected 1 registered handle, got %d", len(c.handles))
	}

	// The opened device must actually deliver loopback traffic through
	// the real decode path: send UDP to a game port and require the
	// handler to fire. (Mutant guarded: socket/link-type changes that
	// open fine but decode nothing.)
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: PortGame})
	if err != nil {
		t.Fatalf("dial loopback: %v", err)
	}
	if _, err := conn.Write([]byte("probe")); err != nil {
		conn.Close()
		t.Fatalf("write loopback UDP: %v", err)
	}
	conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hits.Load() == 0 {
		t.Error("expected loopback UDP packet to reach the handler")
	}

	// Cleanup must drain the readPackets goroutine and close the handle.
	c.Stop()
	if c.running.Load() {
		t.Error("expected running=false after Stop()")
	}
}

// TestStartOnDevice_InvalidCustomFilter_Fails verifies that StartOnDevice
// compiles the per-instance bpfFilter (not the package-level BPFFilter
// constant) and fails before any device is opened when it is outside the
// supported subset. An invalid expression must therefore error with
// "bpf filter" and never reach the opener — if the configured filter were
// ignored in favor of the valid default, the opener would be called and
// this test would fail.
//
// Windows is skipped: there the kernel compiles arbitrary expressions in
// the real opener, so the userspace compile-once step accepts everything
// and the stub opener would be called by design.
func TestStartOnDevice_InvalidCustomFilter_Fails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("userspace filter compilation does not apply on Windows (kernel BPF via libpcap)")
	}

	openerCalled := false
	stubOpener := func(_ string, _ string) (packetSource, error) {
		openerCalled = true
		return nil, errors.New("stub opener reached")
	}
	c := newCaptureWithOpener(noopHandler, stubOpener)
	c.bpfFilter = "this is not a valid bpf expression !!!"

	err := c.StartOnDevice("lo")
	if err == nil {
		c.Stop()
		t.Fatal("expected StartOnDevice to fail for an invalid custom BPF filter, got nil")
	}
	if !strings.Contains(err.Error(), "bpf filter") {
		t.Errorf("expected error to mention 'bpf filter', got: %v", err)
	}
	if openerCalled {
		t.Error("expected opener not to be called when filter compilation fails")
	}
	if c.running.Load() {
		t.Error("expected running=false after StartOnDevice failure")
	}
}

func TestAllDevicesFailedErrorAggregates(t *testing.T) {
	errAlpha := errors.New("alpha0: permission denied")
	errBeta := errors.New("beta0: permission denied")
	err := allDevicesFailedError(2, []error{errAlpha, errBeta})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, errAlpha) {
		t.Errorf("aggregated error does not wrap alpha sentinel: %v", err)
	}
	if !errors.Is(err, errBeta) {
		t.Errorf("aggregated error does not wrap beta sentinel: %v", err)
	}
	for _, want := range []string{"tried 2 device(s)", "alpha0", "beta0", "grant the binary", "setcap", "install-access-bpf.sh", "administrator"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("aggregated error missing %q, got: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "%!w") {
		t.Errorf("expected no unformatted %%!w verb in error, got: %v", err)
	}
}

func TestAllDevicesFailedErrorSingle(t *testing.T) {
	errSolo := errors.New("solo0: permission denied")
	err := allDevicesFailedError(1, []error{errSolo})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, errSolo) {
		t.Errorf("single-device error does not wrap sentinel: %v", err)
	}
	for _, want := range []string{"tried 1 device(s)", "solo0", "grant the binary", "setcap", "install-access-bpf.sh", "administrator"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("single-device error missing %q, got: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "%!w") {
		t.Errorf("expected no unformatted %%!w verb in error, got: %v", err)
	}
}

func TestAllDevicesFailedErrorZeroDevices(t *testing.T) {
	err := allDevicesFailedError(0, nil)
	if err == nil {
		t.Fatal("expected error for zero devices, got nil")
	}
	if !strings.Contains(err.Error(), "no IPv4 devices found") {
		t.Errorf("expected zero-device message, got: %v", err)
	}
	if strings.Contains(err.Error(), "%!w") {
		t.Errorf("expected no unformatted %%!w verb in error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "grant the binary") {
		t.Errorf("expected grant guidance in zero-device error, got: %v", err)
	}
}

// fakeSource is an in-memory packetSource for tests: it returns queued
// errors first, then queued frames, then blocks until Close.
type fakeSource struct {
	link    layers.LinkType
	frames  [][]byte
	errs    []error
	mu      sync.Mutex
	idx     int
	errIdx  int
	closeCh chan struct{}
	once    sync.Once
	closed  atomic.Bool
}

func newFakeSource(link layers.LinkType, frames ...[]byte) *fakeSource {
	return &fakeSource{link: link, frames: frames, closeCh: make(chan struct{})}
}

func (s *fakeSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	s.mu.Lock()
	if s.errIdx < len(s.errs) {
		err := s.errs[s.errIdx]
		s.errIdx++
		s.mu.Unlock()
		return nil, gopacket.CaptureInfo{}, err
	}
	if s.idx < len(s.frames) {
		frame := s.frames[s.idx]
		s.idx++
		s.mu.Unlock()
		data := make([]byte, len(frame))
		copy(data, frame)
		return data, gopacket.CaptureInfo{CaptureLength: len(data), Length: len(data)}, nil
	}
	s.mu.Unlock()
	<-s.closeCh
	return nil, gopacket.CaptureInfo{}, errCaptureClosed
}

func (s *fakeSource) LinkType() layers.LinkType { return s.link }

func (s *fakeSource) Close() {
	s.closed.Store(true)
	s.once.Do(func() { close(s.closeCh) })
}

func fakeOpener(src packetSource) deviceOpener {
	return func(_ string, _ string) (packetSource, error) { return src, nil }
}

// rawUDPFrame returns the IP packet inside udpFrame (drops the 14-byte
// Ethernet header) for LinkTypeRaw sources.
func rawUDPFrame(srcIP, dstIP string, srcPort, dstPort uint16, payload []byte) []byte {
	return udpFrame(srcIP, dstIP, srcPort, dstPort, payload)[14:]
}

type packetResult struct {
	payload []byte
	srcPort uint16
	dstPort uint16
}

func packetResultHandler(ch chan<- packetResult) PacketHandler {
	return func(payload []byte, _ net.IP, _ net.IP, srcPort, dstPort uint16) {
		cp := make([]byte, len(payload))
		copy(cp, payload)
		select {
		case ch <- packetResult{payload: cp, srcPort: srcPort, dstPort: dstPort}:
		default:
		}
	}
}

func TestStartOnDevice_FakeSourceDeliversPacket(t *testing.T) {
	src := newFakeSource(layers.LinkTypeRaw, rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello")))
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), fakeOpener(src))
	if got := c.LastPacketTime(); !got.IsZero() {
		t.Errorf("LastPacketTime before any packet = %v, want zero", got)
	}
	before := time.Now()
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice with fake source: %v", err)
	}
	select {
	case r := <-ch:
		if string(r.payload) != "hello" || r.dstPort != 5056 {
			t.Errorf("unexpected delivered packet: %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fake-source packet delivery")
	}
	if got := c.LastPacketTime(); got.Before(before) || got.After(time.Now()) {
		t.Errorf("LastPacketTime = %v, want the delivery time", got)
	}
	c.Stop()
	if !src.closed.Load() {
		t.Error("expected Stop to close the source")
	}
}

func TestStartOnDevice_ReadErrorReportsOnce(t *testing.T) {
	src := newFakeSource(layers.LinkTypeRaw, rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello")))
	src.errs = make([]error, 100)
	for i := range src.errs {
		src.errs[i] = errors.New("boom")
	}
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), fakeOpener(src))

	var cbCount atomic.Int32
	cbSeen := make(chan struct{}, 1)
	c.DeviceErrorCallback = func(_ string, _ error) {
		cbCount.Add(1)
		select {
		case cbSeen <- struct{}{}:
		default:
		}
	}

	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	select {
	case <-cbSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for read-error callback")
	}
	c.Stop()
	if cbCount.Load() != 1 {
		t.Errorf("expected exactly one read-error callback, got %d", cbCount.Load())
	}
	if src.errIdx != 1 {
		t.Errorf("expected read loop to stop after first reported error (no spin), consumed %d errors", src.errIdx)
	}
	select {
	case r := <-ch:
		t.Errorf("expected no delivery after persistent read error, got %+v", r)
	default:
	}
}

func TestStartOnDevice_DecodeErrorReportsOnce(t *testing.T) {
	badEth := make([]byte, 20)
	binary.BigEndian.PutUint16(badEth[12:14], 0x1234) // unknown ethertype: not game traffic, must not report
	// IPv4/UDP-shaped frame truncated inside the UDP header: IPv4 layer
	// present with protocol UDP, decode fails — this one must report.
	shortUDP := make([]byte, 14+20+4)
	binary.BigEndian.PutUint16(shortUDP[12:14], 0x0800)
	shortUDP[14] = 0x45
	binary.BigEndian.PutUint16(shortUDP[16:18], 24)
	shortUDP[14+9] = 17
	copy(shortUDP[14+12:14+16], net.ParseIP("10.0.0.1").To4())
	copy(shortUDP[14+16:14+20], net.ParseIP("10.0.0.2").To4())
	binary.BigEndian.PutUint16(shortUDP[34:36], 40000)
	binary.BigEndian.PutUint16(shortUDP[36:38], 5056)
	goodEth := udpFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello"))
	src := newFakeSource(layers.LinkTypeEthernet, badEth, shortUDP, shortUDP, goodEth)
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), fakeOpener(src))

	var cbCount atomic.Int32
	c.DeviceErrorCallback = func(_ string, _ error) { cbCount.Add(1) }

	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for packet after decode error")
	}
	c.Stop()
	if cbCount.Load() != 1 {
		t.Errorf("expected exactly one decode-error callback, got %d", cbCount.Load())
	}
}

func TestStart_InvalidCustomFilter_FailsBeforeOpeningDevices(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("userspace filter compilation does not apply on Windows (kernel BPF via libpcap)")
	}
	var calls atomic.Int32
	stubOpener := func(_ string, _ string) (packetSource, error) {
		calls.Add(1)
		return nil, errors.New("stub opener reached")
	}
	c := newCaptureWithOpener(noopHandler, stubOpener)
	c.bpfFilter = "this is not a valid bpf expression !!!"

	err := c.Start()
	if err == nil {
		c.Stop()
		t.Fatal("expected Start to fail for an invalid custom BPF filter, got nil")
	}
	if !strings.Contains(err.Error(), "bpf filter") {
		t.Errorf("expected error to mention 'bpf filter', got: %v", err)
	}
	if calls.Load() != 0 {
		t.Errorf("expected opener never called when filter compilation fails, got %d calls", calls.Load())
	}
	if c.running.Load() {
		t.Error("expected running=false after Start failure")
	}
}

func TestStartOnDevice_ValidFilterAssignsAcceptedPorts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("userspace filter compilation does not apply on Windows (kernel BPF via libpcap)")
	}
	tests := []struct {
		filter string
		want   map[uint16]struct{}
	}{
		{"udp port 9999", map[uint16]struct{}{9999: {}}},
		{"udp", nil},
	}
	for _, tc := range tests {
		src := newFakeSource(layers.LinkTypeRaw)
		c := newCaptureWithOpener(noopHandler, fakeOpener(src))
		c.bpfFilter = tc.filter
		if err := c.StartOnDevice("fake0"); err != nil {
			t.Fatalf("StartOnDevice(%q): %v", tc.filter, err)
		}
		c.Stop()
		if !reflect.DeepEqual(c.acceptedPorts, tc.want) {
			t.Errorf("filter %q: acceptedPorts = %v, want %v", tc.filter, c.acceptedPorts, tc.want)
		}
	}
}

func TestListDevices_IncludesIPv4Device(t *testing.T) {
	devices, err := ListDevices()
	if err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("ListDevices unavailable in this environment: %v", err)
		}
		t.Fatalf("ListDevices: %v", err)
	}
	if names := selectDevices(devices); len(names) == 0 {
		t.Errorf("expected at least one IPv4 device, got %d devices: %v", len(devices), devices)
	}
}

// cyclingSource round-robins canned frames without ever blocking.
type cyclingSource struct {
	link   layers.LinkType
	frames [][]byte
	idx    atomic.Uint64
}

func (s *cyclingSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	i := s.idx.Add(1) - 1
	frame := s.frames[i%uint64(len(s.frames))]
	data := make([]byte, len(frame))
	copy(data, frame)
	return data, gopacket.CaptureInfo{CaptureLength: len(data), Length: len(data)}, nil
}

func (s *cyclingSource) LinkType() layers.LinkType { return s.link }
func (s *cyclingSource) Close()                    {}

// BenchmarkCaptureDecodeThroughput measures the readPackets decode +
// processPacket path (matching UDP, non-matching UDP, TCP in rotation)
// through the same packet source construction the read loop uses.
func BenchmarkCaptureDecodeThroughput(b *testing.B) {
	src := &cyclingSource{
		link: layers.LinkTypeRaw,
		frames: [][]byte{
			rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("game-payload")),
			rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 9999, []byte("unrelated-udp-payload")),
			tcpFrame("10.0.0.1", "10.0.0.2", 40000, 80, []byte("tcp-payload"))[14:],
		},
	}
	c := NewCapture(noopHandler)
	c.acceptedPorts = defaultPortSet()
	ps := newPacketSourceFor(src)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pkt, err := ps.NextPacket()
		if err != nil {
			b.Fatal(err)
		}
		c.processPacket(pkt)
	}
}
func TestStartOnDevice_ExpectedErrorsStaySilent(t *testing.T) {
	src := newFakeSource(layers.LinkTypeRaw, rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello")))
	src.errs = []error{errReadTimeout, fmt.Errorf("wrapped: %w", errCaptureClosed), errors.New("boom")}
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), fakeOpener(src))
	var cbCount atomic.Int32
	cbSeen := make(chan struct{}, 1)
	c.DeviceErrorCallback = func(_ string, _ error) {
		cbCount.Add(1)
		select {
		case cbSeen <- struct{}{}:
		default:
		}
	}
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	// Expected idle/shutdown errors stay silent; the later generic error
	// still reports exactly once (and stops the device read loop).
	select {
	case <-cbSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for callback after generic error following expected errors")
	}
	c.Stop()
	if cbCount.Load() != 1 {
		t.Errorf("expected exactly one callback (only for the generic error), got %d", cbCount.Load())
	}
	if src.errIdx != 3 {
		t.Errorf("expected all three queued errors consumed (expected ones skipped, generic reported), got %d", src.errIdx)
	}
}

// gatedSource blocks in ReadPacketData until Close releases it with a
// generic (non-sentinel) error, simulating a late failure racing Stop.
type gatedSource struct {
	link      layers.LinkType
	frame     []byte // when non-nil, returned on release instead of an error
	release   chan struct{}
	entered   chan struct{}
	once      sync.Once
	enterOnce sync.Once
}

func (s *gatedSource) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	s.enterOnce.Do(func() { close(s.entered) })
	<-s.release
	if s.frame != nil {
		data := make([]byte, len(s.frame))
		copy(data, s.frame)
		return data, gopacket.CaptureInfo{CaptureLength: len(data), Length: len(data)}, nil
	}
	return nil, gopacket.CaptureInfo{}, errors.New("late boom")
}

func (s *gatedSource) LinkType() layers.LinkType { return s.link }

func (s *gatedSource) Close() { s.once.Do(func() { close(s.release) }) }

func TestStartOnDevice_ErrorAfterStopNotReported(t *testing.T) {
	src := &gatedSource{link: layers.LinkTypeRaw, release: make(chan struct{}), entered: make(chan struct{})}
	var cbCount atomic.Int32
	c := newCaptureWithOpener(noopHandler, fakeOpener(src))
	c.DeviceErrorCallback = func(_ string, _ error) { cbCount.Add(1) }
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	select {
	case <-src.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("read goroutine never entered ReadPacketData")
	}
	c.Stop()
	if cbCount.Load() != 0 {
		t.Errorf("expected no callback for error arriving after Stop, got %d", cbCount.Load())
	}
}

func TestNewPacketSourceFor_NoCopyEnabled(t *testing.T) {
	ps := newPacketSourceFor(newFakeSource(layers.LinkTypeRaw))
	if !ps.DecodeOptions.NoCopy {
		t.Error("expected DecodeOptions.NoCopy=true (bench-gated P1 fix)")
	}
}

func stubNetDevices(t *testing.T, ifaces []net.Interface, listErr error, addrs map[string]struct {
	list []net.Addr
	err  error
}) {
	t.Helper()
	origList, origAddrs := netInterfacesList, interfaceAddrs
	t.Cleanup(func() { netInterfacesList, interfaceAddrs = origList, origAddrs })
	netInterfacesList = func() ([]net.Interface, error) { return ifaces, listErr }
	interfaceAddrs = func(iface net.Interface) ([]net.Addr, error) {
		a := addrs[iface.Name]
		return a.list, a.err
	}
}

func TestNetDevices_AddrsErrorPropagates(t *testing.T) {
	errAddrsBoom := errors.New("addrs boom")
	stubNetDevices(t, []net.Interface{{Name: "fake0"}}, nil, map[string]struct {
		list []net.Addr
		err  error
	}{"fake0": {nil, errAddrsBoom}})
	_, err := netDevices()
	if !errors.Is(err, errAddrsBoom) {
		t.Errorf("netDevices with failing Addrs: err = %v, want errors.Is(errAddrsBoom) (the %%w wrap must survive)", err)
	}
	if err != nil && !strings.Contains(err.Error(), "addresses for \"fake0\"") {
		t.Errorf("netDevices with failing Addrs: err = %v, want addresses error naming fake0", err)
	}
}

func TestNetDevices_IPAddrCaseIncluded(t *testing.T) {
	stubNetDevices(t, []net.Interface{{Name: "fake0"}}, nil, map[string]struct {
		list []net.Addr
		err  error
	}{"fake0": {[]net.Addr{&net.IPAddr{IP: net.ParseIP("10.0.0.9")}}, nil}})
	devices, err := netDevices()
	if err != nil {
		t.Fatalf("netDevices: %v", err)
	}
	if len(devices) != 1 || len(devices[0].Addresses) != 1 || !devices[0].Addresses[0].Equal(net.ParseIP("10.0.0.9")) {
		t.Errorf("netDevices = %+v, want one device with 10.0.0.9 from IPAddr case", devices)
	}
	if len(devices) == 1 && devices[0].Name != "fake0" {
		t.Errorf("netDevices device Name = %q, want fake0 (the interface name must be carried over)", devices[0].Name)
	}
}

func TestNetDevices_InterfacesErrorPropagates(t *testing.T) {
	stubNetDevices(t, nil, errors.New("list boom"), nil)
	_, err := netDevices()
	if err == nil || !strings.Contains(err.Error(), "list boom") {
		t.Errorf("netDevices with failing Interfaces: err = %v, want list boom", err)
	}
}

func TestStartOnDevice_ReadErrorNilCallbackNoPanic(t *testing.T) {
	src := newFakeSource(layers.LinkTypeRaw)
	src.errs = make([]error, 100)
	for i := range src.errs {
		src.errs[i] = errors.New("boom")
	}
	c := newCaptureWithOpener(noopHandler, fakeOpener(src))
	// DeviceErrorCallback deliberately left nil: the read-error reporter
	// must not panic and the device loop must still stop after reporting.
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		src.mu.Lock()
		n := src.errIdx
		src.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			c.Stop()
			t.Fatalf("read loop never consumed the error (errIdx=%d)", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// With 100 queued errors and a nil callback, the loop must have exited
	// after the first one, not spin through the rest: give a spinning
	// mutant ample time to consume more, then re-check before Stop.
	time.Sleep(100 * time.Millisecond)
	src.mu.Lock()
	n := src.errIdx
	src.mu.Unlock()
	if n != 1 {
		c.Stop()
		t.Fatalf("read loop kept consuming errors after the first (errIdx=%d), want exit after first error even with nil callback", n)
	}
	c.Stop()
	if src.errIdx != 1 {
		t.Errorf("expected read loop to stop after first error, consumed %d errors", src.errIdx)
	}
}

func shortUDPFrame() []byte {
	frame := make([]byte, 14+20+4)
	binary.BigEndian.PutUint16(frame[12:14], 0x0800)
	frame[14] = 0x45
	binary.BigEndian.PutUint16(frame[16:18], 24)
	frame[14+9] = 17
	copy(frame[14+12:14+16], net.ParseIP("10.0.0.1").To4())
	copy(frame[14+16:14+20], net.ParseIP("10.0.0.2").To4())
	binary.BigEndian.PutUint16(frame[34:36], 40000)
	binary.BigEndian.PutUint16(frame[36:38], 5056)
	return frame
}

func TestStartOnDevice_DecodeErrorNilCallbackNoPanic(t *testing.T) {
	src := newFakeSource(layers.LinkTypeEthernet, shortUDPFrame(), udpFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("hello")))
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), fakeOpener(src))
	// DeviceErrorCallback deliberately left nil.
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	select {
	case r := <-ch:
		if string(r.payload) != "hello" {
			t.Errorf("unexpected delivered payload %q", r.payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delivery after decode error with nil callback")
	}
	c.Stop()
}

func TestStartOnDevice_DecodeErrorAfterStopNotReported(t *testing.T) {
	src := &gatedSource{link: layers.LinkTypeEthernet, frame: shortUDPFrame(), release: make(chan struct{}), entered: make(chan struct{})}
	var cbCount atomic.Int32
	c := newCaptureWithOpener(noopHandler, fakeOpener(src))
	c.DeviceErrorCallback = func(_ string, _ error) { cbCount.Add(1) }
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	select {
	case <-src.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("read goroutine never entered ReadPacketData")
	}
	c.Stop()
	if cbCount.Load() != 0 {
		t.Errorf("expected no decode callback for post-Stop error, got %d", cbCount.Load())
	}
}

func TestStart_SuccessDeliversPacket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("enumeration stub only applies to the net.Interfaces backends")
	}
	stubNetDevices(t, []net.Interface{{Name: "fake0"}}, nil, map[string]struct {
		list []net.Addr
		err  error
	}{"fake0": {[]net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.1"), Mask: net.CIDRMask(24, 32)}}, nil}})
	src := newFakeSource(layers.LinkTypeRaw,
		rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 9999, []byte("nope")),
		rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("game")),
	)
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), fakeOpener(src))
	if err := c.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !c.running.Load() {
		t.Error("expected running=true after successful Start")
	}
	if len(c.handles) != 1 {
		t.Errorf("expected 1 registered handle after Start, got %d", len(c.handles))
	}
	select {
	case r := <-ch:
		if string(r.payload) != "game" || r.dstPort != 5056 {
			t.Errorf("unexpected delivered packet %+v (non-matching frame must be dropped first)", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Start delivery")
	}
	c.Stop()
	if c.running.Load() {
		t.Error("expected running=false after Stop")
	}
	if !src.closed.Load() {
		t.Error("expected Stop to close the source")
	}
}

func TestStart_PartialFailureStillStarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("enumeration stub only applies to the net.Interfaces backends")
	}
	stubNetDevices(t, []net.Interface{{Name: "fake0"}, {Name: "fake1"}}, nil, map[string]struct {
		list []net.Addr
		err  error
	}{
		"fake0": {[]net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.1"), Mask: net.CIDRMask(24, 32)}}, nil},
		"fake1": {[]net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.2"), Mask: net.CIDRMask(24, 32)}}, nil},
	})
	src := newFakeSource(layers.LinkTypeRaw, rawUDPFrame("10.0.0.1", "10.0.0.2", 40000, 5056, []byte("game")))
	opener := func(device string, _ string) (packetSource, error) {
		if device == "fake0" {
			return nil, errors.New("permission denied")
		}
		return src, nil
	}
	ch := make(chan packetResult, 1)
	c := newCaptureWithOpener(packetResultHandler(ch), opener)
	var (
		mu     sync.Mutex
		failed []string
	)
	c.DeviceErrorCallback = func(device string, _ error) {
		mu.Lock()
		failed = append(failed, device)
		mu.Unlock()
	}
	if err := c.Start(); err != nil {
		t.Fatalf("Start with one failed + one working device: %v (partial failure must not fail Start)", err)
	}
	if len(c.handles) != 1 {
		t.Errorf("expected 1 registered handle after partial Start, got %d", len(c.handles))
	}
	select {
	case r := <-ch:
		if string(r.payload) != "game" {
			t.Errorf("unexpected delivered packet %+v, want payload from the working device", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delivery from the working device")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(failed) != 1 || failed[0] != "fake0" {
		t.Errorf("expected callback only for failed device fake0, got %v", failed)
	}
	c.Stop()
}

func TestStart_ZeroIPv4DevicesErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("enumeration stub only applies to the net.Interfaces backends")
	}
	stubNetDevices(t, []net.Interface{{Name: "fake0"}}, nil, map[string]struct {
		list []net.Addr
		err  error
	}{"fake0": {nil, nil}})
	c := newCaptureWithOpener(noopHandler, failingOpener)
	err := c.Start()
	if err == nil {
		c.Stop()
		t.Fatal("expected error when no IPv4 devices are available, got nil")
	}
	if !strings.Contains(err.Error(), "no IPv4 devices") {
		t.Errorf("expected no-IPv4-devices error, got: %v", err)
	}
	if c.running.Load() {
		t.Error("expected running=false after Start failure")
	}
}

func TestStart_ListDevicesErrorReturns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("enumeration stub only applies to the net.Interfaces backends")
	}
	errListBoom := errors.New("list boom")
	stubNetDevices(t, nil, errListBoom, nil)
	c := NewCapture(noopHandler)
	err := c.Start()
	if err == nil {
		c.Stop()
		t.Fatal("expected Start to fail when enumeration fails, got nil")
	}
	if !errors.Is(err, errListBoom) {
		t.Errorf("expected Start to wrap the enumeration error (%%w), got: %v", err)
	}
	if !strings.Contains(err.Error(), "failed to list devices") {
		t.Errorf("expected enumeration error to surface, got: %v", err)
	}
	if c.running.Load() {
		t.Error("expected running=false after Start failure")
	}
}

func TestOpenDevice_ForwardsDeviceAndFilter(t *testing.T) {
	var gotDevice, gotFilter string
	opener := func(device, filter string) (packetSource, error) {
		gotDevice, gotFilter = device, filter
		return newFakeSource(layers.LinkTypeRaw), nil
	}
	c := newCaptureWithOpener(noopHandler, opener)
	c.bpfFilter = "udp port 9999"
	if err := c.StartOnDevice("dev0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	c.Stop()
	if gotDevice != "dev0" || gotFilter != "udp port 9999" {
		t.Errorf("opener received (%q, %q), want (dev0, udp port 9999)", gotDevice, gotFilter)
	}
}

func TestSelectDevices_MixedIPVersions(t *testing.T) {
	devices := []Device{
		{Name: "v6first", Addresses: []net.IP{net.ParseIP("2001:db8::1"), net.ParseIP("192.168.1.10")}},
		{Name: "v4first", Addresses: []net.IP{net.ParseIP("10.0.0.5"), net.ParseIP("2001:db8::2")}},
		{Name: "v6only", Addresses: []net.IP{net.ParseIP("2001:db8::3")}},
	}
	got := selectDevices(devices)
	want := []string{"v6first", "v4first"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("selectDevices(mixed) = %v, want %v (any IPv4 address selects the device exactly once)", got, want)
	}
}

// TestLastPacketTime_FollowsGameTraffic verifies every game packet moves the
// time and other traffic does not, while another goroutine reads it.
func TestLastPacketTime_FollowsGameTraffic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewCapture(noopHandler)
		c.acceptedPorts = defaultPortSet()
		send := func(src, dst uint16) {
			frame := rawUDPFrame("10.0.0.1", "10.0.0.2", src, dst, []byte("payload"))
			c.processPacket(gopacket.NewPacket(frame, layers.LayerTypeIPv4, gopacket.Default))
		}
		started, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			_ = c.LastPacketTime()
			close(started)
			for {
				select {
				case <-stop:
					return
				default:
					_ = c.LastPacketTime()
				}
			}
		}()
		<-started
		for range 100 { // the reader is running meanwhile
			send(40000, 5056)
		}
		close(stop)
		<-done
		first := c.LastPacketTime()
		if !first.Equal(time.Now()) {
			t.Fatalf("after the first packet = %v, want %v", first, time.Now())
		}
		time.Sleep(time.Minute)
		send(40000, 9999)
		if got := c.LastPacketTime(); !got.Equal(first) {
			t.Errorf("after unrelated traffic = %v, want %v", got, first)
		}
		send(5056, 40000) // from the server
		if got := c.LastPacketTime(); !got.Equal(first.Add(time.Minute)) {
			t.Errorf("after the second packet = %v, want %v", got, first.Add(time.Minute))
		}
	})
}

// Closing the program must not wait for the next online check, up to 5s away.
func TestStop_DoesNotWaitForTheOnlineCheck(t *testing.T) {
	c := newCaptureWithOpener(noopHandler, fakeOpener(newFakeSource(layers.LinkTypeRaw)))
	if err := c.StartOnDevice("fake0"); err != nil {
		t.Fatalf("StartOnDevice: %v", err)
	}
	start := time.Now()
	c.Stop()
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("Stop took %v", took)
	}
	c.Stop() // again, as the program may do on exit
}
