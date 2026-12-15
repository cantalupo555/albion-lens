//go:build !linux && !darwin && !windows

package capture

import (
	"runtime"
	"strings"
	"testing"
)

func TestOpenCaptureDevice_UnsupportedPlatform(t *testing.T) {
	src, err := openCaptureDevice("lo", BPFFilter)
	if src != nil {
		t.Errorf("openCaptureDevice on unsupported platform = %v, want nil source", src)
	}
	if err == nil {
		t.Fatal("openCaptureDevice on unsupported platform: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "not supported") || !strings.Contains(err.Error(), runtime.GOOS) {
		t.Errorf("error should name the platform %q, got: %v", runtime.GOOS, err)
	}
}

func TestCompileFilter_UnsupportedDelegatesToParser(t *testing.T) {
	got, err := compileFilter("udp port 80")
	if err != nil {
		t.Fatalf("compileFilter: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("compileFilter(udp port 80) = %v, want single port 80", got)
	}
	if _, ok := got[80]; !ok {
		t.Errorf("compileFilter(udp port 80) missing port 80: %v", got)
	}
	// Invalid expressions must propagate the parser error with a nil set:
	// storing nil would silently accept all UDP instead of failing loud.
	got, err = compileFilter("tcp port 80")
	if err == nil {
		t.Fatalf("compileFilter(tcp port 80) = nil error, want unsupported-expression error (got %v)", got)
	}
	if got != nil {
		t.Errorf("compileFilter(invalid) set = %v, want nil on error", got)
	}
}
