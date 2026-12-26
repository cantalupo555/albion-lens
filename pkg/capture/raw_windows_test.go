//go:build windows

package capture

import (
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"
	"golang.org/x/sys/windows"
)

// udpPacket builds an IPv4 packet with a header of headerLen bytes.
func udpPacket(headerLen int, from, to uint16, payload string) []byte {
	p := make([]byte, headerLen+8+len(payload))
	p[0] = 0x40 | byte(headerLen/4)
	binary.BigEndian.PutUint16(p[2:], uint16(len(p)))
	p[8], p[9] = 64, 17
	copy(p[12:], []byte{192, 168, 1, 5, 10, 0, 0, 9})
	binary.BigEndian.PutUint16(p[headerLen:], from)
	binary.BigEndian.PutUint16(p[headerLen+2:], to)
	binary.BigEndian.PutUint16(p[headerLen+4:], uint16(8+len(payload)))
	copy(p[headerLen+8:], payload)
	return p
}

func TestIsUDPOnPorts(t *testing.T) {
	change := func(i int, v byte) []byte {
		p := udpPacket(20, 5056, 5056, "x")
		p[i] = v
		return p
	}
	ports := defaultPortSet()
	for _, tc := range []struct {
		name   string
		packet []byte
		ports  map[uint16]struct{}
		want   bool
	}{
		{"from a game port", udpPacket(20, 5056, 40000, "x"), ports, true},
		{"to a game port", udpPacket(20, 40000, 5055, "x"), ports, true},
		{"header with options", udpPacket(24, 5056, 40000, "x"), ports, true},
		{"first fragment", change(6, 0x20), ports, true},
		{"no payload", udpPacket(20, 5056, 40000, ""), ports, true},
		{"other ports", udpPacket(20, 443, 40000, "x"), ports, false},
		{"other ports, all accepted", udpPacket(20, 443, 40000, "x"), nil, true},
		{"TCP, all accepted", change(9, 6), nil, false},
		{"IPv6", change(0, 0x65), nil, false},
		{"later fragment", change(7, 1), nil, false},
		{"header length below the minimum", change(0, 0x44), nil, false},
		{"cut in the UDP header", udpPacket(20, 5056, 40000, "")[:27], nil, false},
		{"empty", nil, nil, false},
	} {
		if got := isUDPOnPorts(tc.packet, tc.ports); got != tc.want {
			t.Errorf("%s: isUDPOnPorts = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// fakeRawSocket returns its packets, then err.
type fakeRawSocket struct {
	packets [][]byte
	err     error
	closed  int
}

func (f *fakeRawSocket) Recv(buf []byte) (int, error) {
	if len(f.packets) == 0 {
		return 0, f.err
	}
	n := copy(buf, f.packets[0])
	f.packets = f.packets[1:]
	return n, nil
}

func (f *fakeRawSocket) Close() error { f.closed++; return nil }

func TestRawSource_Read(t *testing.T) {
	first, second := udpPacket(20, 5056, 40000, "first"), udpPacket(20, 40000, 5056, "other")
	socket := &fakeRawSocket{
		packets: [][]byte{udpPacket(20, 443, 40000, "web"), first, second},
		err:     windows.WSAETIMEDOUT,
	}
	s := &rawSource{socket: socket, buf: make([]byte, SnapshotLen), ports: defaultPortSet()}

	got, info, err := s.ReadPacketData()
	if err != nil || string(got) != string(first) {
		t.Fatalf("first read = (%q, %v), want the first game packet", got, err)
	}
	if info.CaptureLength != len(first) || info.Length != len(first) || info.Timestamp.IsZero() {
		t.Errorf("capture info = %+v, want the length %d and a time", info, len(first))
	}
	if next, _, err := s.ReadPacketData(); err != nil || string(next) != string(second) {
		t.Errorf("second read = (%q, %v), want the second game packet", next, err)
	}
	if string(got) != string(first) {
		t.Error("the second read changed the packet of the first")
	}
	for _, transient := range []error{windows.WSAETIMEDOUT, windows.WSAEINTR, windows.WSAENOBUFS} {
		socket.err = transient
		if _, _, err := s.ReadPacketData(); !errors.Is(err, errReadTimeout) {
			t.Errorf("%v: err = %v, want errReadTimeout", transient, err)
		}
	}
	socket.err = windows.WSAENETDOWN
	if _, _, err := s.ReadPacketData(); !errors.Is(err, windows.WSAENETDOWN) {
		t.Errorf("failed read: err = %v, want the error of the socket", err)
	}
	if got := s.LinkType(); got != layers.LinkTypeRaw {
		t.Errorf("LinkType = %v, want LinkTypeRaw", got)
	}
	s.Close()
	s.Close()
	if socket.closed != 1 {
		t.Errorf("the socket was closed %d times, want 1", socket.closed)
	}
	if _, _, err := s.ReadPacketData(); !errors.Is(err, errCaptureClosed) {
		t.Errorf("read after close: err = %v, want errCaptureClosed", err)
	}
}

// busySocket always has traffic that is not from the game.
type busySocket struct {
	reads   atomic.Int32
	reading atomic.Bool
	closed  atomic.Int32
	overlap atomic.Bool // closed during a read
}

func (b *busySocket) Recv(buf []byte) (int, error) {
	b.reading.Store(true)
	defer b.reading.Store(false)
	b.reads.Add(1)
	time.Sleep(5 * time.Millisecond)
	return copy(buf, udpPacket(20, 443, 40000, "web")), nil
}

func (b *busySocket) Close() error {
	b.closed.Add(1)
	// Long enough for a read that did not wait to show up.
	for end := time.Now().Add(20 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if b.reading.Load() {
			b.overlap.Store(true)
		}
	}
	return nil
}

func TestRawSource_OtherTrafficDoesNotBlockClose(t *testing.T) {
	socket := &busySocket{}
	s := &rawSource{socket: socket, buf: make([]byte, SnapshotLen), ports: defaultPortSet()}
	done := make(chan error, 1)
	go func() {
		_, _, err := s.ReadPacketData()
		done <- err
	}()
	for start := time.Now(); socket.reads.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the read never started")
		}
	}
	closed := make(chan struct{})
	go func() {
		s.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close never returned")
	}
	if err := <-done; !errors.Is(err, errReadTimeout) {
		t.Errorf("err = %v, want errReadTimeout", err)
	}
	if socket.overlap.Load() {
		t.Error("the socket was closed during a read")
	}
	if n := socket.closed.Load(); n != 1 {
		t.Errorf("the socket was closed %d times, want 1", n)
	}
}

// stubRawSockets makes every raw socket the given one and records addresses.
func stubRawSockets(t *testing.T, socket rawSocket, err error) *[]string {
	t.Helper()
	orig := openRawSocket
	t.Cleanup(func() { openRawSocket = orig })
	var opened []string
	openRawSocket = func(ip net.IP) (rawSocket, error) {
		opened = append(opened, ip.String())
		return socket, err
	}
	return &opened
}

// stubInterfaces replaces the interfaces of the computer.
func stubInterfaces(t *testing.T, ifaces []net.Interface, addrs map[string][]string) {
	t.Helper()
	origList, origAddrs := netInterfacesList, interfaceAddrs
	t.Cleanup(func() { netInterfacesList, interfaceAddrs = origList, origAddrs })
	netInterfacesList = func() ([]net.Interface, error) { return ifaces, nil }
	interfaceAddrs = func(iface net.Interface) ([]net.Addr, error) {
		var out []net.Addr
		for _, a := range addrs[iface.Name] {
			out = append(out, &net.IPNet{IP: net.ParseIP(a), Mask: net.CIDRMask(24, 32)})
		}
		return out, nil
	}
}

func TestOpenRawDevice(t *testing.T) {
	stubInterfaces(t, nil, map[string][]string{
		"Ethernet": {"fe80::1", "192.168.1.5", "192.168.1.6"},
		"Tunnel":   {"fe80::2"},
	})
	opened := stubRawSockets(t, &fakeRawSocket{}, nil)

	source, err := openRawDevice(&net.Interface{Name: "Ethernet"}, "udp port 5056")
	if err != nil {
		t.Fatalf("openRawDevice: %v", err)
	}
	if got := strings.Join(*opened, " "); got != "192.168.1.5" {
		t.Errorf("opened sockets on %q, want one, on the first IPv4 address", got)
	}
	if ports := source.(*rawSource).ports; len(ports) != 1 {
		t.Errorf("ports = %v, want only 5056", ports)
	}
	if _, err := openRawDevice(&net.Interface{Name: "Tunnel"}, BPFFilter); err == nil || !strings.Contains(err.Error(), "no IPv4 address") {
		t.Errorf("without IPv4: err = %v, want it to say so", err)
	}
	if _, err := openRawDevice(&net.Interface{Name: "Ethernet"}, "tcp port 80"); err == nil || !strings.Contains(err.Error(), "bpf filter") {
		t.Errorf("unsupported filter: err = %v, want a filter error", err)
	}
	interfaceAddrs = func(net.Interface) ([]net.Addr, error) { return nil, errors.New("no addresses") }
	if _, err := openRawDevice(&net.Interface{Name: "Ethernet"}, BPFFilter); err == nil || !strings.Contains(err.Error(), "no addresses") {
		t.Errorf("addresses failed: err = %v, want that error", err)
	}
	stubInterfaces(t, nil, map[string][]string{"Ethernet": {"192.168.1.5"}})
	stubRawSockets(t, nil, windows.WSAEACCES)
	if _, err := openRawDevice(&net.Interface{Name: "Ethernet"}, BPFFilter); !errors.Is(err, windows.WSAEACCES) {
		t.Errorf("without administrator rights: err = %v, want the error of the socket", err)
	}
}

// An interface name goes to a raw socket, and never to libpcap.
func TestOpenCaptureDevice_InterfaceNameUsesRawSocket(t *testing.T) {
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skipf("no interfaces: %v", err)
	}
	stubInterfaces(t, ifaces, map[string][]string{ifaces[0].Name: {"192.168.1.5"}})
	opened := stubRawSockets(t, &fakeRawSocket{}, nil)
	orig := pcapOpenLive
	defer func() { pcapOpenLive = orig }()
	pcapOpenLive = func(device string, _ int32, _ bool, _ time.Duration) (pcapHandle, error) {
		t.Errorf("libpcap was asked to open %q", device)
		return nil, errors.New("not here")
	}
	source, err := openCaptureDevice(ifaces[0].Name, "udp port 5056")
	if err != nil {
		t.Fatalf("openCaptureDevice: %v", err)
	}
	ports := source.(*rawSource).ports
	if _, ok := ports[5056]; !ok || len(ports) != 1 {
		t.Errorf("ports = %v, want only the one of the filter", ports)
	}
	if len(*opened) != 1 {
		t.Errorf("opened %d raw sockets, want 1", len(*opened))
	}
}

func TestEnumerateDevices_WithoutNpcap(t *testing.T) {
	stubInterfaces(t, []net.Interface{
		{Name: "Ethernet", Flags: net.FlagUp},
		{Name: "Unplugged"},
		{Name: "Tunnel", Flags: net.FlagUp},
		{Name: "Wi-Fi", Flags: net.FlagUp},
	}, map[string][]string{"Ethernet": {"192.168.1.5"}, "Unplugged": {"169.254.3.4"}, "Tunnel": {"fe80::2"}, "Wi-Fi": {"10.0.0.9"}})
	orig := pcapFindAllDevs
	defer func() { pcapFindAllDevs = orig }()

	for name, find := range map[string]func() ([]pcap.Interface, error){
		"library missing": func() ([]pcap.Interface, error) { return nil, errors.New("couldn't load wpcap.dll") },
		"no devices":      func() ([]pcap.Interface, error) { return nil, nil },
		"driver not running": func() ([]pcap.Interface, error) {
			return []pcap.Interface{
				{Name: `\Device\NPF_Loopback`, Addresses: []pcap.InterfaceAddress{{IP: net.IPv4(127, 0, 0, 1)}}},
				{Name: `\Device\NPF_{1}`, Addresses: []pcap.InterfaceAddress{{IP: net.ParseIP("fe80::1")}}},
			}, nil
		},
	} {
		pcapFindAllDevs = find
		devices, err := enumerateDevices()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var names []string
		for _, device := range devices {
			names = append(names, device.Name)
		}
		if got := strings.Join(names, " "); got != "Ethernet Wi-Fi" {
			t.Errorf("%s: devices = %q, want the interfaces that are up and have IPv4", name, got)
		}
	}
	interfaceAddrs = func(net.Interface) ([]net.Addr, error) { return nil, errors.New("no addresses") }
	if _, err := enumerateDevices(); err == nil || !strings.Contains(err.Error(), "no addresses") {
		t.Errorf("err = %v, want the error of the addresses", err)
	}
	netInterfacesList = func() ([]net.Interface, error) { return nil, errors.New("no list") }
	if _, err := enumerateDevices(); err == nil || err.Error() != "no list" {
		t.Errorf("err = %v, want the error of the interface list", err)
	}
}

// Sends packets with a normal socket and captures them with a raw one.
func TestRawCapture_Live(t *testing.T) {
	conn, err := net.Dial("udp4", "192.0.2.1:5056") // reserved for documentation
	if err != nil {
		t.Skipf("no network: %v", err)
	}
	defer conn.Close()
	ip := conn.LocalAddr().(*net.UDPAddr).IP
	devices, err := rawDevices()
	if err != nil {
		t.Fatalf("rawDevices: %v", err)
	}
	var name string
	for _, device := range devices {
		for _, a := range device.Addresses {
			if a.Equal(ip) {
				name = device.Name
			}
		}
	}
	if name == "" {
		t.Fatalf("no device has %s: %+v", ip, devices)
	}
	seen := make(chan struct{}, 100)
	c := NewCapture(func(payload []byte, from, to net.IP, _, port uint16) {
		if string(payload) == "albion-lens test" && from.Equal(ip) && to.String() == "192.0.2.1" && port == 5056 {
			select {
			case seen <- struct{}{}:
			default:
			}
		}
	})
	if err := c.StartOnDevice(name); errors.Is(err, windows.WSAEACCES) {
		t.Skip("needs administrator rights")
	} else if err != nil {
		t.Fatalf("StartOnDevice(%q): %v", name, err)
	}
	defer c.Stop()
	for i := 0; i < 50; i++ {
		if _, err := conn.Write([]byte("albion-lens test")); err != nil {
			t.Fatalf("send: %v", err)
		}
		select {
		case <-seen:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Fatal("no packet was captured")
}
