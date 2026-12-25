package console

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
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
	if os.Getenv("REDIRECT") != "" {
		out, err := os.Create(os.Getenv("REDIRECT"))
		if err != nil {
			panic(err)
		}
		cmd.Stdout = out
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
	Attach()
	OnClose(func() { interrupted <- struct{}{} })
	var mode uint32
	for name, f := range map[string]*os.File{"stdout": os.Stdout, "stderr": os.Stderr} {
		_, err := fmt.Fprintln(f, "hello")
		fmt.Fprintf(report, "%s written=%t console=%t\n", name, err == nil,
			windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil)
	}
	// A shell gives a desktop program no output at all.
	none := output(nil)
	fmt.Fprintf(report, "no output console=%t\n", none != nil && windows.GetConsoleMode(windows.Handle(none.Fd()), &mode) == nil)
	fmt.Fprintf(report, "attached=%t\nready\n", attached)
	select {
	case <-interrupted:
		fmt.Fprintln(report, "interrupted")
	case <-time.After(5 * time.Second):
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
// that started the program.
func TestAttachUsesTheTerminal(t *testing.T) {
	report := runFromTerminal(t)
	for _, want := range []string{
		"attached=true", "stdout written=true console=true", "stderr written=true console=true",
		"no output console=true", "interrupted",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in:\n%s", want, report)
		}
	}
}

// TestHandleEventWaitsWhenTheConsoleCloses verifies Ctrl+C is reported as
// handled, and that a closing console waits, since returning ends the program.
func TestHandleEventWaitsWhenTheConsoleCloses(t *testing.T) {
	for event, waits := range map[uint32]bool{
		windows.CTRL_C_EVENT: false, windows.CTRL_BREAK_EVENT: false,
		windows.CTRL_CLOSE_EVENT: true, windows.CTRL_LOGOFF_EVENT: true, windows.CTRL_SHUTDOWN_EVENT: true,
	} {
		quit, returned := make(chan struct{}), make(chan uintptr, 1)
		go func() { returned <- handleEvent(event, func() { close(quit) }) }()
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
				t.Errorf("event %d never returned", event)
			}
		}
	}
}

// TestAttachKeepsRedirectedOutput verifies output sent to a file still goes
// there.
func TestAttachKeepsRedirectedOutput(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.txt")
	report := runFromTerminal(t, "REDIRECT="+out)
	if !strings.Contains(report, "stdout written=true console=false") {
		t.Errorf("redirected output went to the console:\n%s", report)
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != "hello\n" {
		t.Errorf("redirected output = %q, %v", got, err)
	}
}

// TestAttachWithoutTerminal verifies a program started without one, as from
// the Explorer, goes on by itself.
func TestAttachWithoutTerminal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	terminal := exec.Command(os.Args[0]) // without a console either
	terminal.Env = append(os.Environ(), roleVar+"=terminal", "REPORT="+path)
	terminal.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	if out, err := terminal.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	report, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(report), "attached=false") {
		t.Errorf("attached to a console that does not exist:\n%s", report)
	}
}
