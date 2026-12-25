// Package console gives a Windows desktop program the terminal it was started
// from. Such a program gets no console of its own, which avoids an empty black
// window, but it would also lose its output and Ctrl+C in a terminal.
package console

import (
	"log"
	"os"

	"golang.org/x/sys/windows"
)

// attachParentProcess is the value of ATTACH_PARENT_PROCESS, (DWORD)-1.
const attachParentProcess = ^uint32(0)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	attachConsole         = kernel32.NewProc("AttachConsole")
	setConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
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
	_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR)
}
