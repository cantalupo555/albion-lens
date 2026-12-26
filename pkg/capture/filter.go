package capture

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// This file holds the userspace port filter used on the pure-Go capture
// backends (Linux AF_PACKET, macOS BSD BPF), which have no BPF-expression
// compiler: the kernel cannot be handed an arbitrary expression there, so
// packets are decoded in userspace and dropped unless they are UDP traffic
// on an accepted port. Windows does the same without Npcap. With it,
// libpcap compiles the full expression (see opener_windows.go).

var (
	// "port 5056", "udp port 5056", "port 5055 or port 5056", ...
	rePortList = regexp.MustCompile(`^(?:udp\s+and\s+|udp\s+)?port\s+\d+(?:\s+or\s+port\s+\d+)*$`)
	// "udp and (port 5055 or port 5056)" (the BPFFilter form) and the
	// bare parenthesized port list.
	reParenPortList = regexp.MustCompile(`^(?:udp\s+and\s*)?\(\s*port\s+\d+(?:\s+or\s+port\s+\d+)*\s*\)$`)
	rePortNumber    = regexp.MustCompile(`port\s+(\d+)`)
)

// defaultPortSet returns the default Albion UDP port set.
func defaultPortSet() map[uint16]struct{} {
	return map[uint16]struct{}{
		PortMaster:    {},
		PortGame:      {},
		PortPhotonAlt: {},
	}
}

// parsePortFilter parses the supported BPF subset into an accepted-port
// set. A nil set (with a nil error) means "all UDP traffic". Supported
// forms (after trimming surrounding whitespace):
//
//	udp
//	port N [or port M ...] — the whole list optionally led by
//	"udp " or "udp and "
//	udp and (port N [or port M ...])   (the BPFFilter form)
//	(port N [or port M ...])
//
// Ports must be in 1..65535. The empty expression parses as the default
// Albion port set. Anything else is rejected: this platform family cannot
// compile arbitrary BPF, and silently misreading an expression is worse
// than failing loud at open time.
func parsePortFilter(expr string) (map[uint16]struct{}, error) {
	e := strings.TrimSpace(expr)
	if e == "" {
		return defaultPortSet(), nil
	}
	if e == "udp" {
		return nil, nil
	}
	if !rePortList.MatchString(e) && !reParenPortList.MatchString(e) {
		return nil, fmt.Errorf("unsupported filter expression %q: only udp/port filters are supported on this platform", expr)
	}
	ports := make(map[uint16]struct{})
	for _, m := range rePortNumber.FindAllStringSubmatch(e, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("invalid port %q in filter expression %q", m[1], expr)
		}
		ports[uint16(n)] = struct{}{}
	}
	return ports, nil
}
