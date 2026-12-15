//go:build !linux && !darwin && !windows

package capture

import (
	"fmt"
	"runtime"
)

// enumerateDevices still lists interfaces so -list works, but no capture
// backend exists outside Linux/macOS/Windows.
func enumerateDevices() ([]Device, error) {
	return netDevices()
}

func compileFilter(expr string) (map[uint16]struct{}, error) {
	return parsePortFilter(expr)
}

func openCaptureDevice(device string, filter string) (packetSource, error) {
	return nil, fmt.Errorf("packet capture is not supported on %s", runtime.GOOS)
}
