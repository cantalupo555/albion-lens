package capture

import (
	"encoding/binary"
	"net"
	"reflect"
	"runtime"
	"testing"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
)

// udpFrame builds a minimal Ethernet/IPv4/UDP frame gopacket can decode.
// Checksums are left zero: gopacket does not verify them on decode.
func udpFrame(srcIP, dstIP string, srcPort, dstPort uint16, payload []byte) []byte {
	frame := make([]byte, 14+20+8+len(payload))
	// Ethernet header: ethertype IPv4.
	binary.BigEndian.PutUint16(frame[12:14], 0x0800)
	// IPv4 header.
	ip := frame[14:]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+8+len(payload)))
	ip[8] = 64 // TTL
	ip[9] = 17 // protocol: UDP
	copy(ip[12:16], net.ParseIP(srcIP).To4())
	copy(ip[16:20], net.ParseIP(dstIP).To4())
	// UDP header.
	udp := ip[20:]
	binary.BigEndian.PutUint16(udp[0:2], srcPort)
	binary.BigEndian.PutUint16(udp[2:4], dstPort)
	binary.BigEndian.PutUint16(udp[4:6], uint16(8+len(payload)))
	copy(udp[8:], payload)
	return frame
}

// tcpFrame builds a minimal Ethernet/IPv4/TCP frame (20-byte TCP header).
func tcpFrame(srcIP, dstIP string, srcPort, dstPort uint16, payload []byte) []byte {
	frame := make([]byte, 14+20+20+len(payload))
	binary.BigEndian.PutUint16(frame[12:14], 0x0800)
	ip := frame[14:]
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+20+len(payload)))
	ip[8] = 64
	ip[9] = 6 // protocol: TCP
	copy(ip[12:16], net.ParseIP(srcIP).To4())
	copy(ip[16:20], net.ParseIP(dstIP).To4())
	tcp := ip[20:]
	binary.BigEndian.PutUint16(tcp[0:2], srcPort)
	binary.BigEndian.PutUint16(tcp[2:4], dstPort)
	tcp[12] = 5 << 4 // data offset: 20 bytes
	copy(tcp[20:], payload)
	return frame
}

type capturedPacket struct {
	payload []byte
	srcIP   net.IP
	dstIP   net.IP
	srcPort uint16
	dstPort uint16
}

// recordingHandler returns a PacketHandler appending every packet it
// receives to out.
func recordingHandler(out *[]capturedPacket) PacketHandler {
	return func(payload []byte, srcIP, dstIP net.IP, srcPort, dstPort uint16) {
		cp := make([]byte, len(payload))
		copy(cp, payload)
		*out = append(*out, capturedPacket{payload: cp, srcIP: srcIP, dstIP: dstIP, srcPort: srcPort, dstPort: dstPort})
	}
}

func processFrame(t *testing.T, c *Capture, frame []byte) {
	t.Helper()
	pkt := gopacket.NewPacket(frame, layers.LinkTypeEthernet, gopacket.Default)
	c.processPacket(pkt)
}

func TestParsePortFilter_Subsets(t *testing.T) {
	ports := func(ns ...uint16) map[uint16]struct{} {
		m := make(map[uint16]struct{}, len(ns))
		for _, n := range ns {
			m[n] = struct{}{}
		}
		return m
	}
	defaults := ports(PortMaster, PortGame, PortPhotonAlt)
	tests := []struct {
		expr string
		want map[uint16]struct{}
	}{
		{"", defaults},
		{BPFFilter, defaults},
		{"udp", nil},
		{"port 5056", ports(5056)},
		{"udp port 5056", ports(5056)},
		{"udp and port 5056", ports(5056)},
		{"udp and port 5055 or port 5056", ports(5055, 5056)},
		{"port 5055 or port 5056", ports(5055, 5056)},
		{"udp and (port 5055 or port 5056 or port 5058)", defaults},
		{"udp and (port 9999)", ports(9999)},
		{"(port 53)", ports(53)},
		{"port 1", ports(1)},
		{"port 65535", ports(65535)},
		{"port 5055 or port 5056 or port 5058", defaults},
		{"  udp   port   5056  ", ports(5056)},
	}
	for _, tc := range tests {
		got, err := parsePortFilter(tc.expr)
		if err != nil {
			t.Errorf("parsePortFilter(%q): unexpected error: %v", tc.expr, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parsePortFilter(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}
}

func TestParsePortFilter_RejectsUnsupported(t *testing.T) {
	for _, expr := range []string{
		"src port 5056",
		"dst port 5056",
		"not port 5056",
		"tcp port 5056",
		"port 0",
		"port 65536",
		"portrange 10-20",
		"host 1.2.3.4",
		"udp and (port 5056",
		"udp and port 5056)",
		"this is not a valid bpf expression !!!",
		"udp port abc",
		"port -1",
		"port 5056 junk",
		"(port 53) junk",
		"junk (port 53)",
	} {
		got, err := parsePortFilter(expr)
		if err == nil {
			t.Errorf("parsePortFilter(%q) = %v, expected error", expr, got)
		}
		if got != nil {
			t.Errorf("parsePortFilter(%q) returned non-nil set %v on error", expr, got)
		}
	}
}

func TestProcessPacket_DefaultPorts(t *testing.T) {
	var got []capturedPacket
	c := NewCapture(recordingHandler(&got))
	ports, err := parsePortFilter(BPFFilter)
	if err != nil {
		t.Fatalf("parsePortFilter(BPFFilter): %v", err)
	}
	c.acceptedPorts = ports

	// Source port matches (game server -> client).
	processFrame(t, c, udpFrame("1.2.3.4", "10.0.0.2", 5056, 40000, []byte("hello")))
	if len(got) != 1 {
		t.Fatalf("expected src-port match to reach handler, got %d packets", len(got))
	}
	if string(got[0].payload) != "hello" || got[0].srcPort != 5056 || got[0].dstPort != 40000 {
		t.Errorf("unexpected packet delivered to handler: %+v", got[0])
	}
	if !got[0].srcIP.Equal(net.ParseIP("1.2.3.4")) || !got[0].dstIP.Equal(net.ParseIP("10.0.0.2")) {
		t.Errorf("unexpected IPs delivered to handler: %v -> %v", got[0].srcIP, got[0].dstIP)
	}

	// Destination port matches (client -> master server on 5055).
	processFrame(t, c, udpFrame("10.0.0.2", "5.6.7.8", 40000, 5055, []byte("x")))
	// Neither port matches: must be dropped by the userspace filter.
	processFrame(t, c, udpFrame("10.0.0.2", "5.6.7.8", 40000, 9999, []byte("nope")))
	if len(got) != 2 {
		t.Fatalf("expected dst-port match accepted and non-matching dropped (2 packets), got %d", len(got))
	}
}

func TestProcessPacket_DroppedPacketDoesNotFlipOnline(t *testing.T) {
	var got []capturedPacket
	c := NewCapture(recordingHandler(&got))
	ports, err := parsePortFilter(BPFFilter)
	if err != nil {
		t.Fatalf("parsePortFilter(BPFFilter): %v", err)
	}
	c.acceptedPorts = ports

	// First packet on a fresh capture is unrelated UDP (neither port
	// matches): it must be dropped without flipping the capture online.
	// Moving the accepted-port check after the online update would
	// report the game present for unrelated traffic on backends without
	// a kernel filter (macOS).
	processFrame(t, c, udpFrame("10.0.0.2", "5.6.7.8", 40000, 9999, []byte("nope")))
	if len(got) != 0 {
		t.Fatalf("expected dropped packet to reach no handler, got %+v", got)
	}
	if c.IsOnline() {
		t.Error("dropped non-matching packet flipped IsOnline to true")
	}
}

func TestProcessPacket_CustomPortFilter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("userspace filter compilation is a no-op on Windows (kernel BPF via libpcap)")
	}
	var got []capturedPacket
	c := NewCaptureWithFilter(recordingHandler(&got), "udp port 9999")
	// Exercise storage + compilation instead of hand-assigning the
	// parsed set (which would stay green if either ignored the filter).
	if err := c.compileAcceptedPorts(); err != nil {
		t.Fatalf("compileAcceptedPorts: %v", err)
	}

	processFrame(t, c, udpFrame("1.2.3.4", "10.0.0.2", 1234, 9999, []byte("yes")))
	processFrame(t, c, udpFrame("1.2.3.4", "10.0.0.2", 5056, 40000, []byte("no")))
	if len(got) != 1 || string(got[0].payload) != "yes" {
		t.Fatalf("expected only the port-9999 packet to reach the handler, got %+v", got)
	}
}

func TestProcessPacket_AllUDPFilter(t *testing.T) {
	var got []capturedPacket
	c := NewCapture(recordingHandler(&got))
	ports, err := parsePortFilter("udp")
	if err != nil {
		t.Fatalf("parsePortFilter(udp): %v", err)
	}
	if ports != nil {
		t.Fatalf("parsePortFilter(\"udp\") = %v, want nil (all UDP)", ports)
	}
	c.acceptedPorts = ports

	processFrame(t, c, udpFrame("1.2.3.4", "10.0.0.2", 1111, 2222, []byte("any")))
	if len(got) != 1 {
		t.Fatalf("expected any-UDP filter to accept the packet, got %d", len(got))
	}
}

func TestProcessPacket_NonUDP(t *testing.T) {
	var got []capturedPacket
	c := NewCapture(recordingHandler(&got))
	// With a non-nil accepted set (as compiled on Linux/macOS), TCP must
	// still never reach the handler: processPacket is UDP-only, and the
	// UDP guard must run before the port check dereferences the UDP layer.
	ports, err := parsePortFilter(BPFFilter)
	if err != nil {
		t.Fatalf("parsePortFilter(BPFFilter): %v", err)
	}
	c.acceptedPorts = ports
	processFrame(t, c, tcpFrame("1.2.3.4", "10.0.0.2", 5056, 40000, []byte("hello")))
	if len(got) != 0 {
		t.Fatalf("expected TCP packet to be dropped, got %d packets", len(got))
	}
}
