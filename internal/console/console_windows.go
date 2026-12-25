// Package console gives a Windows desktop program the terminal it was started
// from. Such a program gets no console of its own, which avoids an empty black
// window, but it would also lose its output and Ctrl+C in a terminal.
package console

import (
	"log"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// attachParentProcess is the value of ATTACH_PARENT_PROCESS, (DWORD)-1.
const attachParentProcess = ^uint32(0)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	attachConsole         = kernel32.NewProc("AttachConsole")
	setConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
)

// Replaced in tests: a dialog would wait for a click, and registering a handler
// does not fail on demand.
var (
	messageBox      = windows.MessageBox
	registerHandler = func(handler uintptr) error {
		if ok, _, err := setConsoleCtrlHandler.Call(handler, 1); ok == 0 {
			return err
		}
		return nil
	}
)

// attached is false when nobody can see what the program prints.
var attached bool

// Attach joins the console of the parent process, if it has one, and sends
// output there unless it was redirected.
func Attach() {
	ok, _, _ := attachConsole.Call(uintptr(attachParentProcess))
	attached = ok != 0
	if !attached {
		return
	}
	os.Stdout = output(os.Stdout)
	os.Stderr = output(os.Stderr)
	log.SetOutput(os.Stderr)
}

// output returns the console in place of f when f is unusable or already meant
// the console, which it could not reach before attaching. A file, a pipe or NUL
// was chosen by whoever started the program, so it stays.
func output(f *os.File) *os.File {
	handle := windows.Handle(f.Fd())
	kind, err := windows.GetFileType(handle)
	var mode uint32
	if err == nil && kind != windows.FILE_TYPE_UNKNOWN && windows.GetConsoleMode(handle, &mode) != nil {
		return f
	}
	console, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return f
	}
	return console
}

// OnClose calls quit when Ctrl+C is pressed in the console Attach joined, or
// when that console closes. Joining one makes Windows drop the handler of the Go
// runtime, so os/signal no longer reports these and the program would just end.
func OnClose(quit func()) {
	if !attached {
		return
	}
	handler := syscall.NewCallback(func(event uint32) uintptr {
		return handleEvent(event, quit)
	})
	if err := registerHandler(handler); err != nil {
		log.Printf("Ctrl+C will not save before closing: %v", err)
	}
}

// handleEvent runs quit for a console event and reports it as handled.
func handleEvent(event uint32, quit func()) uintptr {
	go quit() // Windows does not wait long for this handler
	if event != windows.CTRL_C_EVENT && event != windows.CTRL_BREAK_EVENT {
		// The console is closing: Windows ends the program when this returns,
		// or after a few seconds, so leave it that time to finish.
		select {}
	}
	return 1
}

// ShowError shows message in a dialog when there is no console to print it on.
func ShowError(title, message string) {
	if attached {
		return
	}
	text, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _ = messageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR)
}
