package capture

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"
)

func TestCompileFilter_WindowsAcceptsArbitrary(t *testing.T) {
	got, err := compileFilter("tcp port 80 and host 10.0.0.1")
	if err != nil {
		t.Fatalf("compileFilter(arbitrary) on Windows: %v", err)
	}
	if got != nil {
		t.Errorf("compileFilter on Windows = %v, want nil (kernel filtering authoritative)", got)
	}
}

func TestPcapSource_ReadAfterClose(t *testing.T) {
	s := &pcapSource{closed: true}
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errCaptureClosed) {
		t.Errorf("ReadPacketData after close: err = %v, want errCaptureClosed", err)
	}
	s.Close() // idempotent no-op: must not touch the nil handle
}

// fakePcapHandle stands in for *pcap.Handle so pcapSource's timeout
// mapping, Close delegation and cached link type are exercised without
// a live Npcap device.
type fakePcapHandle struct {
	data         []byte
	err          error
	link         layers.LinkType
	setFilterErr error
	closeCalls   int
	linkCalls    int
	filterCalls  int
	filter       string
}

func (f *fakePcapHandle) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	return f.data, gopacket.CaptureInfo{CaptureLength: len(f.data), Length: len(f.data)}, f.err
}

func (f *fakePcapHandle) LinkType() layers.LinkType {
	f.linkCalls++
	return f.link
}

func (f *fakePcapHandle) SetBPFFilter(filter string) error {
	f.filterCalls++
	f.filter = filter
	return f.setFilterErr
}

func (f *fakePcapHandle) Close() { f.closeCalls++ }

func TestPcapSource_FakeHandleDelegation(t *testing.T) {
	// Timeout mapping: an expired libpcap read surfaces as the shared
	// errReadTimeout sentinel (idle stays silent in the core loop).
	timeoutFake := &fakePcapHandle{err: pcap.NextErrorTimeoutExpired}
	s := &pcapSource{handle: timeoutFake, link: layers.LinkTypeEthernet}
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
		t.Errorf("timeout read: err = %v, want errReadTimeout", err)
	}
	// Non-timeout errors pass through untouched.
	genericFake := &fakePcapHandle{err: errors.New("npcap boom")}
	s2 := &pcapSource{handle: genericFake, link: layers.LinkTypeEthernet}
	if _, _, err := s2.ReadPacketData(); err == nil || err.Error() != "npcap boom" {
		t.Errorf("generic read: err = %v, want passthrough of the handle error", err)
	}
	// Close delegates exactly once (idempotent at the source level).
	s.Close()
	s.Close()
	if timeoutFake.closeCalls != 1 {
		t.Errorf("handle Close calls = %d, want exactly 1", timeoutFake.closeCalls)
	}
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errCaptureClosed) {
		t.Errorf("read after close: err = %v, want errCaptureClosed", err)
	}
	// Success passthrough: data and CaptureInfo reach the caller untouched.
	dataFake := &fakePcapHandle{data: []byte("pkt-data")}
	sData := &pcapSource{handle: dataFake, link: layers.LinkTypeEthernet}
	data, ci, err := sData.ReadPacketData()
	if err != nil {
		t.Fatalf("success read: %v", err)
	}
	if string(data) != "pkt-data" || ci.CaptureLength != len("pkt-data") || ci.Length != len("pkt-data") {
		t.Errorf("success read = (%q, %+v), want exact data/CaptureInfo passthrough", data, ci)
	}
	// LinkType returns the value cached at open without touching the
	// handle: the read goroutine calls it without mu, so delegating to
	// a possibly-closed handle would race Stop.
	linkFake := &fakePcapHandle{link: layers.LinkTypeRaw}
	s3 := &pcapSource{handle: linkFake, link: layers.LinkTypeEthernet}
	if got := s3.LinkType(); got != layers.LinkTypeEthernet {
		t.Errorf("LinkType() = %v, want cached LinkTypeEthernet", got)
	}
	if linkFake.linkCalls != 0 {
		t.Errorf("LinkType() delegated to the handle %d times, want 0 (cached at open)", linkFake.linkCalls)
	}
}

func TestEnumerateDevices_WindowsNPFMapping(t *testing.T) {
	orig := pcapFindAllDevs
	pcapFindAllDevs = func() ([]pcap.Interface, error) {
		return []pcap.Interface{
			{
				Name:        "\\Device\\NPF_{12345678-1234-1234-1234-123456789ABC}",
				Description: "Fake NIC",
				Addresses:   []pcap.InterfaceAddress{{IP: net.ParseIP("192.168.1.5")}, {IP: net.ParseIP("10.0.0.9")}},
			},
			{
				Name:        "\\Device\\NPF_{FEDCBA98-7654-3210-FEDC-BA9876543210}",
				Description: "Second NIC",
				Addresses:   []pcap.InterfaceAddress{{IP: net.ParseIP("172.16.0.2")}},
			},
		}, nil
	}
	defer func() { pcapFindAllDevs = orig }()

	devices, err := enumerateDevices()
	if err != nil {
		t.Fatalf("enumerateDevices: %v", err)
	}
	if len(devices) != 2 {
		t.Fatalf("enumerateDevices = %d devices, want 2 (no truncation after the first interface)", len(devices))
	}
	d := devices[0]
	if d.Name != "\\Device\\NPF_{12345678-1234-1234-1234-123456789ABC}" {
		t.Errorf("device name = %q, want the NPF name OpenLive requires", d.Name)
	}
	if d.Description != "Fake NIC" {
		t.Errorf("device description = %q, want Fake NIC", d.Description)
	}
	if len(d.Addresses) != 2 || !d.Addresses[0].Equal(net.ParseIP("192.168.1.5")) || !d.Addresses[1].Equal(net.ParseIP("10.0.0.9")) {
		t.Errorf("device addresses = %v, want [192.168.1.5 10.0.0.9] (no truncation after the first address)", d.Addresses)
	}
	if devices[1].Name != "\\Device\\NPF_{FEDCBA98-7654-3210-FEDC-BA9876543210}" || len(devices[1].Addresses) != 1 || !devices[1].Addresses[0].Equal(net.ParseIP("172.16.0.2")) {
		t.Errorf("second device = %+v, want the second NPF interface with 172.16.0.2", devices[1])
	}

	// Enumeration failures propagate instead of masquerading as empty.
	pcapFindAllDevs = func() ([]pcap.Interface, error) {
		return nil, errors.New("npcap missing")
	}
	devices, err = enumerateDevices()
	if err == nil || !strings.Contains(err.Error(), "npcap missing") {
		t.Errorf("enumerateDevices with failing FindAllDevs: err = %v, want the enumeration error propagated", err)
	}
	if len(devices) != 0 {
		t.Errorf("enumerateDevices on error = %v devices, want none", devices)
	}
}

func TestOpenCaptureDevice_WindowsLinkCacheAndFilterError(t *testing.T) {
	orig := pcapOpenLive
	defer func() { pcapOpenLive = orig }()

	// Success path through the opener: the link type is captured exactly
	// once, at open, and the source serves it without touching the handle.
	fake := &fakePcapHandle{link: layers.LinkTypeEthernet}
	var gotDevice string
	var gotSnaplen int32
	var gotPromisc bool
	var gotTimeout time.Duration
	pcapOpenLive = func(device string, snaplen int32, promisc bool, timeout time.Duration) (pcapHandle, error) {
		gotDevice, gotSnaplen, gotPromisc, gotTimeout = device, snaplen, promisc, timeout
		return fake, nil
	}
	src, err := openCaptureDevice("dev0", "udp port 5056")
	if err != nil {
		t.Fatalf("openCaptureDevice: %v", err)
	}
	if got := src.LinkType(); got != layers.LinkTypeEthernet {
		t.Errorf("LinkType() = %v, want the link cached at open (LinkTypeEthernet)", got)
	}
	if fake.linkCalls != 1 {
		t.Errorf("handle LinkType calls = %d, want exactly 1 (captured at open, never delegated)", fake.linkCalls)
	}
	if fake.filterCalls != 1 {
		t.Errorf("SetBPFFilter calls = %d, want 1", fake.filterCalls)
	}
	if fake.filter != "udp port 5056" {
		t.Errorf("SetBPFFilter filter = %q, want the caller's expression forwarded verbatim (kernel filtering is authoritative on Windows)", fake.filter)
	}
	if gotDevice != "dev0" || gotSnaplen != SnapshotLen || gotPromisc != Promiscuous || gotTimeout != 250*time.Millisecond {
		t.Errorf("openCaptureDevice forwarded (%q, %d, %v, %v), want (dev0, %d, %v, 250ms literal) — the finite read timeout bounds Stop", gotDevice, gotSnaplen, gotPromisc, gotTimeout, SnapshotLen, Promiscuous)
	}
	src.Close()
	if fake.closeCalls != 1 {
		t.Errorf("handle Close calls = %d, want 1", fake.closeCalls)
	}

	// Filter failure: the opener closes the handle (no leak) and wraps
	// the error as a bpf filter failure.
	errBadFilter := errors.New("bad filter")
	fakeFail := &fakePcapHandle{link: layers.LinkTypeEthernet, setFilterErr: errBadFilter}
	pcapOpenLive = func(string, int32, bool, time.Duration) (pcapHandle, error) {
		return fakeFail, nil
	}
	src2, err := openCaptureDevice("dev0", "bogus")
	if src2 != nil {
		t.Errorf("source = %v, want nil on filter failure", src2)
	}
	if err == nil || !strings.Contains(err.Error(), "bpf filter") || !strings.Contains(err.Error(), "bad filter") {
		t.Errorf("filter failure: err = %v, want wrapped bpf filter error naming the failure", err)
	}
	if !errors.Is(err, errBadFilter) {
		t.Errorf("filter failure: err = %v, want errors.Is(errBadFilter) (the %%w wrap must survive)", err)
	}
	if fakeFail.filter != "bogus" {
		t.Errorf("SetBPFFilter filter on failure path = %q, want the caller's bogus expression forwarded verbatim", fakeFail.filter)
	}
	if fakeFail.closeCalls != 1 {
		t.Errorf("handle Close calls after filter failure = %d, want 1 (no leaked handle)", fakeFail.closeCalls)
	}

	// Open failure: the opener error propagates untouched, no source.
	errOpenBoom := errors.New("open boom")
	pcapOpenLive = func(string, int32, bool, time.Duration) (pcapHandle, error) {
		return nil, errOpenBoom
	}
	src3, err := openCaptureDevice("dev0", "udp")
	if src3 != nil {
		t.Errorf("source = %v, want nil when OpenLive fails", src3)
	}
	if !errors.Is(err, errOpenBoom) {
		t.Errorf("open failure: err = %v, want the OpenLive error propagated", err)
	}
}

// blockingPcapHandle blocks in ReadPacketData until released, so the
// mu serialization between an in-flight read and a concurrent Close is
// observable: Close must wait for the read, never run underneath it.
type blockingPcapHandle struct {
	entered    chan struct{}
	release    chan struct{}
	closeCalls int
}

func (f *blockingPcapHandle) ReadPacketData() ([]byte, gopacket.CaptureInfo, error) {
	select {
	case f.entered <- struct{}{}:
	default:
	}
	<-f.release
	return []byte("pkt"), gopacket.CaptureInfo{CaptureLength: 3, Length: 3}, nil
}

func (f *blockingPcapHandle) LinkType() layers.LinkType { return layers.LinkTypeEthernet }

func (f *blockingPcapHandle) SetBPFFilter(string) error { return nil }

func (f *blockingPcapHandle) Close() { f.closeCalls++ }

func TestPcapSource_CloseWaitsForInflightRead(t *testing.T) {
	fake := &blockingPcapHandle{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	s := &pcapSource{handle: fake, link: layers.LinkTypeEthernet}

	readDone := make(chan error, 1)
	go func() {
		_, _, err := s.ReadPacketData()
		readDone <- err
	}()
	<-fake.entered

	closeDone := make(chan struct{})
	go func() {
		s.Close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
		t.Fatal("Close returned while the read was still in flight (mu serialization missing)")
	case <-time.After(1 * time.Second):
	}
	close(fake.release)
	select {
	case err := <-readDone:
		if err != nil {
			t.Errorf("in-flight read: err = %v, want nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("read did not return after release")
	}
	select {
	case <-closeDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return after the read finished")
	}
	if fake.closeCalls != 1 {
		t.Errorf("handle Close calls = %d, want exactly 1", fake.closeCalls)
	}
}
