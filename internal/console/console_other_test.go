//go:build !windows

package console

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// TestOnCloseQuitsOnce verifies both requests to end the program reach quit,
// and that a repeated one neither ends it nor quits again.
func TestOnCloseQuitsOnce(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		quits := make(chan struct{}, 2)
		OnClose(func() { quits <- struct{}{} })
		select {
		case <-quits:
			t.Fatal("quit before any request")
		case <-time.After(100 * time.Millisecond):
		}
		if err := syscall.Kill(os.Getpid(), sig); err != nil {
			t.Fatal(err)
		}
		select {
		case <-quits:
		case <-time.After(5 * time.Second):
			t.Fatalf("%v did not quit", sig)
		}
		if err := syscall.Kill(os.Getpid(), sig); err != nil {
			t.Fatal(err)
		}
		select {
		case <-quits:
			t.Errorf("a repeated %v quit again", sig)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
