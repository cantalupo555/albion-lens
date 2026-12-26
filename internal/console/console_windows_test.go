package console

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// roleVar makes the test binary act as one of the programs in the tests.
const roleVar = "ALBION_CONSOLE_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(roleVar) {
	case "terminal":
		runTerminal()
	case "desktop":
		runDesktop()
	case "own console":
		runOwnConsole()
	default:
		os.Exit(m.Run())
	}
}

// runTerminal owns a console, starts the desktop program from it and presses
// Ctrl+C once that program is ready.
func runTerminal() {
	setConsoleCtrlHandler.Call(0, 0) // the test's own parent may ignore Ctrl+C
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	cmd := desktop()
	if screen, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		cmd.Stdout, cmd.Stderr = screen, screen
	}
	switch to := os.Getenv("REDIRECT"); to {
	case "":
	case "pipe":
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr // the test reads them through a pipe
	default:
		out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			panic(err)
		}
		cmd.Stdout, cmd.Stderr = out, out
		if to := os.Getenv("REDIRECT_ERRORS"); to != "" {
			if cmd.Stderr, err = os.Create(to); err != nil {
				panic(err)
			}
		}
	}
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	for range 100 {
		if report, _ := os.ReadFile(os.Getenv("REPORT")); strings.Contains(string(report), "ready") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0)
	_ = cmd.Wait()
}

// runDesktop writes what it sees to a file, since a test cannot read a console.
func runDesktop() {
	report, err := os.Create(os.Getenv("REPORT"))
	if err != nil {
		panic(err)
	}
	interrupted := make(chan struct{}, 1)
	if os.Getenv("NO_OUTPUT") != "" { // what a shell gives a desktop program
		os.Stdout, os.Stderr = nil, nil
	}
	Attach()
	OnClose(func() { interrupted <- struct{}{} })
	var mode uint32
	for name, f := range map[string]*os.File{"stdout": os.Stdout, "stderr": os.Stderr} {
		_, err := fmt.Fprintln(f, name)
		fmt.Fprintf(report, "%s written=%t console=%t\n", name, err == nil,
			windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil)
	}
	fmt.Fprintf(report, "attached=%t log=%t early=%d\nready\n", attached, log.Writer() == os.Stderr, len(interrupted))
	select {
	case <-interrupted:
		fmt.Fprintln(report, "interrupted")
	case <-time.After(5 * time.Second):
	}
}

// runOwnConsole is a program with its own console, as a local build without
// -H windowsgui, so Attach has nothing to join. It presses Ctrl+C on itself.
func runOwnConsole() {
	setConsoleCtrlHandler.Call(0, 0) // the test's own parent may ignore Ctrl+C
	quits := make(chan struct{}, 1)
	Attach()
	OnClose(func() { quits <- struct{}{} })
	time.Sleep(100 * time.Millisecond)
	report := fmt.Sprintf("attached=%t early=%d", attached, len(quits))
	_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0)
	select {
	case <-quits:
		report += " quit"
	case <-time.After(5 * time.Second):
	}
	if err := os.WriteFile(os.Getenv("REPORT"), []byte(report), 0o600); err != nil {
		panic(err)
	}
}

// desktop returns the test binary as a program without a console of its own,
// which is what linking with -H windowsgui does.
func desktop() *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), roleVar+"=desktop")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	return cmd
}

func runFromTerminal(t *testing.T, env ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.txt")
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(append(os.Environ(), roleVar+"=terminal", "REPORT="+path), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	report, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(report)
}

// TestAttachUsesTheTerminal verifies output and Ctrl+C work in the terminal
// that started the program, whether or not it handed its output over.
func TestAttachUsesTheTerminal(t *testing.T) {
	for _, env := range []string{"NO_OUTPUT=", "NO_OUTPUT=1"} {
		report := runFromTerminal(t, env)
		for _, want := range []string{
			"attached=true log=true early=0", "stdout written=true console=true", "stderr written=true console=true", "interrupted",
		} {
			if !strings.Contains(report, want) {
				t.Errorf("%s: missing %q in:\n%s", env, want, report)
			}
		}
	}
}

// TestOnCloseWithItsOwnConsole verifies Ctrl+C still quits, once pressed, when
// there was no other console to join.
func TestOnCloseWithItsOwnConsole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), roleVar+"=own console", "REPORT="+path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "attached=false early=0 quit" {
		t.Errorf("report = %q, %v", got, err)
	}
}

// setAttached makes the program look started with or without a console.
func setAttached(t *testing.T, value bool) {
	t.Helper()
	before := attached
	t.Cleanup(func() { attached = before })
	attached = value
}

// TestShowErrorOnlyWithoutTerminal verifies the dialog appears only when the
// message could not be read anywhere else.
func TestShowErrorOnlyWithoutTerminal(t *testing.T) {
	original := messageBox
	defer func() { messageBox = original }()
	var shown []string
	messageBox = func(owner windows.HWND, text, caption *uint16, flags uint32) (int32, error) {
		if owner != 0 { // the program has no window yet, and a wrong one shows nothing
			t.Errorf("owner = %#x, want none", owner)
		}
		if flags != windows.MB_OK|windows.MB_ICONERROR {
			t.Errorf("flags = %#x, want an error with an OK button", flags)
		}
		shown = append(shown, windows.UTF16PtrToString(caption)+": "+windows.UTF16PtrToString(text))
		return 1, nil
	}
	stderr := os.Stderr
	defer func() { os.Stderr = stderr }()
	setAttached(t, false)
	for _, name := range []string{"file", "pipe", "NUL"} {
		reader, out, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		defer out.Close()
		if path := name; name != "pipe" {
			if name == "file" {
				path = filepath.Join(t.TempDir(), "err.txt")
			}
			if out, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o600); err != nil {
				t.Fatal(err)
			}
			defer out.Close()
		}
		os.Stderr = out
		ShowError("Albion Lens", "to a "+name)
	}
	if len(shown) != 0 {
		t.Errorf("a dialog blocked the reader of the output: %q", shown)
	}
	os.Stderr = nil // as from the Explorer
	setAttached(t, true)
	ShowError("Albion Lens", "in a terminal")
	if len(shown) != 0 {
		t.Errorf("a dialog blocked the terminal: %q", shown)
	}
	setAttached(t, false)
	ShowError("Albion Lens", "no capture")
	if len(shown) != 1 || shown[0] != "Albion Lens: no capture" {
		t.Errorf("dialogs = %q, want the error", shown)
	}
}

// TestOnCloseReportsFailure verifies a handler that cannot be registered is
// reported, and that none is without a console.
func TestOnCloseReportsFailure(t *testing.T) {
	original := setConsoleCtrlHandler
	defer func() { setConsoleCtrlHandler = original }()
	// Takes the same arguments and fails, since they are not a console.
	setConsoleCtrlHandler = kernel32.NewProc("SetConsoleMode")
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)

	setAttached(t, false)
	OnClose(func() {})
	if out.Len() != 0 {
		t.Errorf("without a console: log %q", out.String())
	}
	setAttached(t, true)
	OnClose(func() {})
	if want := "Ctrl+C will not save before closing: " + windows.ERROR_INVALID_HANDLE.Error(); !strings.Contains(out.String(), want) {
		t.Errorf("log %q, want %q", out.String(), want)
	}
}

// TestCloseHandlerWaitsWhenTheConsoleCloses verifies Ctrl+C is reported as
// handled without waiting for the program to quit, and that a closing console
// waits, since returning ends the program.
func TestCloseHandlerWaitsWhenTheConsoleCloses(t *testing.T) {
	for event, waits := range map[uintptr]bool{
		windows.CTRL_C_EVENT: false, windows.CTRL_BREAK_EVENT: false,
		windows.CTRL_CLOSE_EVENT: true, windows.CTRL_LOGOFF_EVENT: true, windows.CTRL_SHUTDOWN_EVENT: true,
	} {
		quit, release, returned := make(chan struct{}), make(chan struct{}), make(chan uintptr, 1)
		go func() {
			handled, _, _ := syscall.SyscallN(closeHandler(func() {
				close(quit)
				<-release // still closing
			}), event)
			returned <- handled
		}()
		select {
		case <-quit:
		case <-time.After(5 * time.Second):
			t.Fatalf("event %d did not quit", event)
		}
		limit := 5 * time.Second
		if waits {
			limit = 200 * time.Millisecond
		}
		select {
		case handled := <-returned:
			if waits || handled != 1 {
				t.Errorf("event %d returned %d", event, handled)
			}
		case <-time.After(limit):
			if !waits {
				t.Errorf("event %d waited for the program to quit", event)
			}
		}
		close(release)
	}
}

// keptOutput tells whether neither stream was moved to the console.
func keptOutput(report string) bool {
	return strings.Contains(report, "stdout written=true console=false") &&
		strings.Contains(report, "stderr written=true console=false")
}

// TestCloseHandlerQuitsOnce verifies repeated events, which Windows may deliver
// at the same time, are all handled but quit only once.
func TestCloseHandlerQuitsOnce(t *testing.T) {
	var quits [50]atomic.Int32
	for i := range quits {
		handler := closeHandler(func() { quits[i].Add(1) })
		start := make(chan struct{})
		var events sync.WaitGroup
		for range 8 {
			events.Go(func() {
				<-start
				if handled, _, _ := syscall.SyscallN(handler, windows.CTRL_C_EVENT); handled != 1 {
					t.Errorf("returned %d, want 1", handled)
				}
			})
		}
		close(start)
		events.Wait()
	}
	for i := range quits {
		for deadline := time.Now().Add(5 * time.Second); quits[i].Load() == 0 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	}
	time.Sleep(200 * time.Millisecond) // for a second quit that should not come
	for i := range quits {
		if got := quits[i].Load(); got != 1 {
			t.Errorf("round %d: quit %d times, want 1", i, got)
		}
	}
}

// TestAttachKeepsRedirectedOutput verifies output sent to files, a pipe or NUL
// still goes there. NUL is a character device, like a console.
func TestAttachKeepsRedirectedOutput(t *testing.T) {
	for _, to := range []string{"pipe", "NUL"} {
		if report := runFromTerminal(t, "REDIRECT="+to); !keptOutput(report) {
			t.Errorf("output to %s went to the console:\n%s", to, report)
		}
	}
	dir := t.TempDir()
	out, errs := filepath.Join(dir, "out.txt"), filepath.Join(dir, "errors.txt")
	if report := runFromTerminal(t, "REDIRECT="+out, "REDIRECT_ERRORS="+errs); !keptOutput(report) {
		t.Errorf("redirected output went to the console:\n%s", report)
	}
	for path, want := range map[string]string{out: "stdout\n", errs: "stderr\n"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", filepath.Base(path), got, err, want)
		}
	}
}

// TestAttachWithoutTerminal verifies a program started without one, as from
// the Explorer, goes on by itself.
func TestAttachWithoutTerminal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	terminal := exec.Command(os.Args[0]) // without a console either
	terminal.Env = append(os.Environ(), roleVar+"=terminal", "REPORT="+path, "NO_OUTPUT=1")
	terminal.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	if out, err := terminal.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	report, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(report), "attached=false log=false") {
		t.Errorf("used a console that does not exist:\n%s", report)
	}
}
