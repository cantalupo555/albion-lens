//go:build linux || darwin

package capture

// enumerateDevices lists interfaces via net.Interfaces. The pure-Go
// backends bind by kernel interface name, which is exactly what
// net.Interfaces reports; descriptions (libpcap-only) are unavailable.
func enumerateDevices() ([]Device, error) {
	return netDevices()
}

// compileFilter parses the userspace BPF subset: neither AF_PACKET reader
// nor bsdbpf can compile arbitrary BPF expressions, so the core enforces
// the accepted-port set in processPacket instead.
func compileFilter(expr string) (map[uint16]struct{}, error) {
	return parsePortFilter(expr)
}
