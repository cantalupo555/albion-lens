package main

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestGUIPathIsNextToExecutable(t *testing.T) {
	self := filepath.Join("opt", "albion", "albion-lens")
	if got, want := guiPath(self, "linux"), filepath.Join("opt", "albion", "albion-lens-gui"); got != want {
		t.Errorf("linux path = %q, want %q", got, want)
	}
	if got, want := guiPath(self, "windows"), filepath.Join("opt", "albion", "albion-lens-gui.exe"); got != want {
		t.Errorf("windows path = %q, want %q", got, want)
	}
}

func TestGUIArgsForwardsOnlySetFlags(t *testing.T) {
	fs := flag.NewFlagSet("albion-lens", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Bool(guiFlagName, false, "")
	fs.Bool("debug", false, "")
	fs.Bool("discover", false, "")
	fs.String("device", "", "")
	fs.String("items", "", "")
	if err := fs.Parse([]string{"-gui", "-debug", "-items", "my dir", "-device", "eth0"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"-debug=true", "-device=eth0", "-items=my dir"}
	if got := guiArgs(fs); !reflect.DeepEqual(got, want) {
		t.Errorf("args = %q, want %q", got, want)
	}
}

func TestRunGUIExplainsMissingExecutable(t *testing.T) {
	var stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "albion-lens-gui")
	if code := runGUI(path, nil, io.Discard, &stderr); code != 1 {
		t.Errorf("exit status = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "The GUI is not installed: "+path) {
		t.Errorf("stderr = %q, want it to say the GUI is not installed", stderr.String())
	}
}

// writeFakeGUI installs a shell script standing in for the GUI executable.
func writeFakeGUI(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	path := filepath.Join(t.TempDir(), "albion-lens-gui")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunGUIForwardsArgsAndExitStatus(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := writeFakeGUI(t, `printf '%s|' "$@"; exit 3`)
	if code := runGUI(path, []string{"-debug=true", "-items=my dir"}, &stdout, &stderr); code != 3 {
		t.Errorf("exit status = %d, want 3", code)
	}
	if got := stdout.String(); got != "-debug=true|-items=my dir|" {
		t.Errorf("GUI received %q", got)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing added", stderr.String())
	}
}

func TestRunGUIExplainsMissingLibraries(t *testing.T) {
	var stderr bytes.Buffer
	if code := runGUI(writeFakeGUI(t, "exit 127"), nil, io.Discard, &stderr); code != 127 {
		t.Errorf("exit status = %d, want 127", code)
	}
	if !strings.Contains(stderr.String(), "libwebkitgtk-6.0-4") {
		t.Errorf("stderr = %q, want the packages to install", stderr.String())
	}
}

// TestRunGUIWaitsForGUIOnTermination verifies a termination request reaches
// the GUI and that its own shutdown decides the exit status.
func TestRunGUIWaitsForGUIOnTermination(t *testing.T) {
	path := writeFakeGUI(t, `trap 'echo saved; exit 5' TERM; echo ready; while :; do sleep 0.05; done`)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	code := make(chan int, 1)
	go func() {
		code <- runGUI(path, nil, w, io.Discard)
		w.Close()
	}()

	buf := make([]byte, 64)
	n, err := r.Read(buf)
	if err != nil || string(buf[:n]) != "ready\n" {
		t.Fatalf("first output = %q, %v", buf[:n], err)
	}
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-code:
		if got != 5 {
			t.Errorf("exit status = %d, want the GUI's own 5", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("GUI did not receive the termination request")
	}
	if rest, _ := io.ReadAll(r); string(rest) != "saved\n" {
		t.Errorf("output after the signal = %q, want the GUI to finish saving", rest)
	}
}
