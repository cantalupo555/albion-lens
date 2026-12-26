package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeGUIEnv makes this test program act as a GUI that waits for signals.
const fakeGUIEnv = "ALBION_LENS_TEST_FAKE_GUI"

func TestMain(m *testing.M) {
	if os.Getenv(fakeGUIEnv) != "" {
		waitForEverySignal()
	}
	os.Exit(m.Run())
}

// waitForEverySignal exits with status 5 once each intercepted signal arrived,
// in any order. A shell script cannot stand in for the GUI here: bash, which
// is sh on macOS, can lose one of two signals that arrive together.
func waitForEverySignal() {
	intercepted := interceptedSignals(runtime.GOOS)
	signals := make(chan os.Signal, len(intercepted))
	signal.Notify(signals, intercepted...)
	os.Stdout.WriteString("ready\n")
	missing := map[os.Signal]bool{}
	for _, sig := range intercepted {
		missing[sig] = true
	}
	for len(missing) > 0 {
		delete(missing, <-signals)
	}
	os.Stdout.WriteString("got every signal\n")
	os.Exit(5)
}

func TestGUIPaths(t *testing.T) {
	dir := filepath.Join("opt", "albion")
	app := filepath.Join("AlbionLens.app", "Contents", "MacOS", "albion-lens-gui")
	for goos, want := range map[string][]string{
		"linux":   {filepath.Join(dir, "albion-lens-gui")},
		"windows": {filepath.Join(dir, "albion-lens-gui.exe")},
		"darwin":  {filepath.Join(dir, app), filepath.Join(dir, "albion-lens-gui"), filepath.Join("/Applications", app)},
	} {
		if got := guiPaths(filepath.Join(dir, "albion-lens"), goos); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, want %q", goos, got, want)
		}
	}
}

// TestInstalledGUIPrefersDownloadedLayout verifies each place is used when the
// ones before it have no GUI, and the first one is reported when none has it.
func TestInstalledGUIPrefersDownloadedLayout(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			original := applicationsDir
			applicationsDir = t.TempDir()
			t.Cleanup(func() { applicationsDir = original })

			program := filepath.Join(dir, "albion-lens")
			if err := os.WriteFile(program, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			paths := guiPaths(program, goos)
			if got, err := installedGUI(program, goos); err != nil || got != paths[0] {
				t.Errorf("without a GUI: %q, %v, want %q", got, err, paths[0])
			}
			for i := len(paths) - 1; i >= 0; i-- {
				// A folder with the GUI's name is not the GUI.
				if err := os.MkdirAll(paths[i], 0o755); err != nil {
					t.Fatal(err)
				}
				want := paths[0]
				if i+1 < len(paths) {
					want = paths[i+1]
				}
				if got, err := installedGUI(program, goos); err != nil || got != want {
					t.Errorf("with a folder at %q: %q, %v, want %q", paths[i], got, err, want)
				}
				if err := os.Remove(paths[i]); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(paths[i], nil, 0o755); err != nil {
					t.Fatal(err)
				}
				if got, err := installedGUI(program, goos); err != nil || got != paths[i] {
					t.Errorf("installedGUI = %q, %v, want %q", got, err, paths[i])
				}
			}
		})
	}
}

// TestInstalledGUIFollowsLinks verifies a link to the program leads to the GUI
// installed with the real file.
func TestInstalledGUIFollowsLinks(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "albion-lens")
	if err := os.WriteFile(program, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	want := guiPaths(program, runtime.GOOS)[0]
	if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := []string{program}
	link := filepath.Join(t.TempDir(), "lens")
	if err := os.Symlink(program, link); err == nil {
		paths = append(paths, link)
	} else if runtime.GOOS != "windows" { // there it needs a privilege
		t.Fatal(err)
	}
	for _, path := range paths {
		if got, err := installedGUI(path, runtime.GOOS); err != nil || got != want {
			t.Errorf("installedGUI(%q) = %q, %v, want %q", path, got, err, want)
		}
	}
	if got, err := installedGUI(filepath.Join(dir, "missing"), runtime.GOOS); err == nil {
		t.Errorf("installedGUI of a missing program = %q, want an error", got)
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
	want := "The GUI is not installed: " + path + " not found.\n" +
		"Get it from https://github.com/cantalupo555/albion-lens/releases\n"
	if got := stderr.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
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

// TestRunGUIReportsOtherStartErrors verifies a GUI that is there but cannot
// start is not reported as missing.
func TestRunGUIReportsOtherStartErrors(t *testing.T) {
	path := writeFakeGUI(t, "exit 0")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := runGUI(path, nil, io.Discard, &stderr); code != 1 {
		t.Errorf("exit status = %d, want 1", code)
	}
	if got := stderr.String(); !strings.HasPrefix(got, "Error starting the GUI: ") || strings.Contains(got, "not installed") {
		t.Errorf("stderr = %q, want a start error", got)
	}
}

func TestRunGUIExitStatus(t *testing.T) {
	for _, tt := range []struct {
		name, script, stderr string
		code                 int
	}{
		{"clean exit", "exit 0", "", 0},
		{"own failure", "exit 3", "", 3},
		{"killed", "kill -9 $$", "The GUI stopped unexpectedly: signal: killed\n", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := runGUI(writeFakeGUI(t, tt.script), nil, io.Discard, &stderr); code != tt.code {
				t.Errorf("exit status = %d, want %d", code, tt.code)
			}
			if stderr.String() != tt.stderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.stderr)
			}
		})
	}
}

func TestGUIExitStatusReportsWaitErrors(t *testing.T) {
	var stderr bytes.Buffer
	if code := guiExitStatus(errors.New("broken pipe"), "linux", &stderr); code != 1 {
		t.Errorf("exit status = %d, want 1", code)
	}
	if got := stderr.String(); got != "The GUI stopped unexpectedly: broken pipe\n" {
		t.Errorf("stderr = %q", got)
	}
}

// TestGUIExitStatusExplainsMissingLibraries verifies the packages to install
// are named only on Linux, where status 127 comes from the loader.
func TestGUIExitStatusExplainsMissingLibraries(t *testing.T) {
	err := exec.Command(writeFakeGUI(t, "exit 127")).Run()
	const linux = "The GUI needs GTK 4 and WebKitGTK 6.0. Install them with:\n" +
		"  Debian/Ubuntu: sudo apt install libgtk-4-1 libwebkitgtk-6.0-4\n" +
		"  Fedora:        sudo dnf install gtk4 webkitgtk6.0\n" +
		"  openSUSE:      sudo zypper install libgtk-4-1 libwebkitgtk-6_0-4\n" +
		"  Arch:          sudo pacman -S gtk4 webkitgtk-6.0\n"
	for goos, want := range map[string]string{"linux": linux, "darwin": "", "windows": ""} {
		var stderr bytes.Buffer
		if code := guiExitStatus(err, goos, &stderr); code != 127 {
			t.Errorf("%s: exit status = %d, want 127", goos, code)
		}
		if got := stderr.String(); got != want {
			t.Errorf("%s: stderr = %q, want %q", goos, got, want)
		}
	}

	var stderr bytes.Buffer
	other := exec.Command(writeFakeGUI(t, "exit 128")).Run()
	if code := guiExitStatus(other, "linux", &stderr); code != 128 || stderr.Len() != 0 {
		t.Errorf("exit 128: status %d, stderr %q, want only the status", code, stderr.String())
	}
}

// TestRunGUIForwardsEarlySignals verifies signals that arrive while the GUI is
// still starting do not end this program and reach the GUI afterwards.
func TestRunGUIForwardsEarlySignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a program cannot send itself an interrupt")
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeGUIEnv, "1")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// Keeps a signal that runGUI misses from ending the test run.
	intercepted := interceptedSignals(runtime.GOOS)
	arrived := make(chan os.Signal, len(intercepted))
	signal.Notify(arrived, intercepted...)
	defer signal.Stop(arrived)

	started := startGUI
	defer func() { startGUI = started }()
	startGUI = func(cmd *exec.Cmd) error {
		if err := started(cmd); err != nil {
			return err
		}
		// Ends the wait if the signals are lost.
		timer := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
		t.Cleanup(func() { timer.Stop() })
		if _, err := io.ReadFull(r, make([]byte, len("ready\n"))); err != nil {
			t.Error(err)
		}
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Error(err)
			return nil
		}
		for _, sig := range intercepted {
			if err := self.Signal(sig); err != nil {
				t.Error(err)
			}
			select {
			case <-arrived:
			case <-time.After(5 * time.Second):
				t.Errorf("%v never arrived", sig)
			}
		}
		return nil
	}
	if code := runGUI(path, nil, w, io.Discard); code != 5 {
		t.Errorf("exit status = %d, want the GUI's own 5", code)
	}
	w.Close()
	if rest, _ := io.ReadAll(r); string(rest) != "got every signal\n" {
		t.Errorf("GUI output = %q, want it to get both signals", rest)
	}
}

// TestRunGUIWaitsForGUIOnSignals verifies that an interrupt and a termination
// request both reach the GUI, and that only the GUI ends the wait.
func TestRunGUIWaitsForGUIOnSignals(t *testing.T) {
	path := writeFakeGUI(t, `trap 'echo interrupted' INT; trap 'echo saved; exit 5' TERM
echo ready; while :; do sleep 0.05; done`)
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
	if err := self.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-code:
		t.Fatalf("an interrupt ended the wait with status %d", got)
	case <-time.After(300 * time.Millisecond): // several turns of the script's loop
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
	if rest, _ := io.ReadAll(r); string(rest) != "interrupted\nsaved\n" {
		t.Errorf("output after the signals = %q, want the GUI to get both", rest)
	}
}

// TestGUIFlagLaunchesInstalledGUI runs the built program through a symlink:
// -gui must start the GUI next to the real file with the other flags and
// report its status, and any other run must not start it.
func TestGUIFlagLaunchesInstalledGUI(t *testing.T) {
	// The program is built outside the test binary, so go test would reuse an
	// old result after a change to main; opening the folder makes it look.
	src, err := os.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	src.Close()

	gui := writeFakeGUI(t, `echo "out $*"; echo "err" >&2; exit 3`)
	program := filepath.Join(filepath.Dir(gui), "albion-lens")
	if out, err := exec.Command("go", "build", "-ldflags=-X main.appVersion=1.2.3", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	link := filepath.Join(t.TempDir(), "lens")
	if err := os.Symlink(program, link); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (stdout, stderr string, code int) {
		var out, errOut bytes.Buffer
		cmd := exec.Command(link, args...)
		cmd.Stdout, cmd.Stderr = &out, &errOut
		// The exit status is checked instead of the error.
		_ = cmd.Run()
		return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
	}

	for _, tt := range []struct {
		args []string
		want string // the GUI's output, or empty when it must not start
	}{
		{[]string{"-gui"}, "out \n"},
		{[]string{"-gui", "-list"}, "out -list=true\n"},
		{[]string{"-gui", "-debug", "-device", "eth0"}, "out -debug=true -device=eth0\n"},
		{[]string{"-list"}, ""},
		{[]string{"-debug", "-list"}, ""},
	} {
		stdout, stderr, code := run(tt.args...)
		if tt.want == "" {
			if strings.Contains(stdout, "out ") {
				t.Errorf("%q started the GUI: %q", tt.args, stdout)
			}
			continue
		}
		// The version banner belongs to the terminal UI.
		if stdout != tt.want || stderr != "err\n" || code != 3 {
			t.Errorf("%q: stdout %q, stderr %q, status %d", tt.args, stdout, stderr, code)
		}
	}
}

func TestLaunchGUIReportsUnknownLocation(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for name, executable := range map[string]func() (string, error){
		"no path": func() (string, error) { return "", errors.New("no path") },
		missing:   func() (string, error) { return missing, nil },
	} {
		var stderr bytes.Buffer
		if code := launchGUI(executable, nil, io.Discard, &stderr); code != 1 {
			t.Errorf("%s: exit status = %d, want 1", name, code)
		}
		// Each name is part of its own cause, which the message must keep.
		if got := stderr.String(); !strings.HasPrefix(got, "Error locating the GUI: ") || !strings.Contains(got, name) {
			t.Errorf("%s: stderr = %q", name, got)
		}
	}
}

// TestInterceptedSignals verifies Windows keeps its default for a termination
// request, which it could not pass on to the GUI.
func TestInterceptedSignals(t *testing.T) {
	for goos, want := range map[string][]os.Signal{
		"linux":   {os.Interrupt, syscall.SIGTERM},
		"darwin":  {os.Interrupt, syscall.SIGTERM},
		"windows": {os.Interrupt},
	} {
		if got := interceptedSignals(goos); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", goos, got, want)
		}
	}
}

func TestRunGUIForwardsArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := writeFakeGUI(t, `printf '%s|' "$@"`)
	if code := runGUI(path, []string{"-debug=true", "-items=my dir"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit status = %d, want 0", code)
	}
	if got := stdout.String(); got != "-debug=true|-items=my dir|" {
		t.Errorf("GUI received %q", got)
	}
}
