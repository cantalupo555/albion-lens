package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
)

// guiFlagName is the flag that opens the desktop GUI instead of the TUI.
const guiFlagName = "gui"

// loaderFailure is the exit status of the Linux dynamic loader when a shared
// library is missing.
const loaderFailure = 127

// startGUI starts the GUI process; tests replace it to act during the start.
var startGUI = (*exec.Cmd).Start

// applicationsDir is where macOS users move apps; tests replace it.
var applicationsDir = "/Applications"

// guiPaths returns where the GUI may be for the program at self, in order of
// preference. The first one is where a download puts it.
func guiPaths(self, goos string) []string {
	const name = "albion-lens-gui"
	dir := filepath.Dir(self)
	switch goos {
	case "windows":
		// The permission prompt shows the file name, so it is the name of the app.
		return []string{filepath.Join(dir, "Albion Lens.exe")}
	case "darwin":
		app := filepath.Join("AlbionLens.app", "Contents", "MacOS", name)
		return []string{
			filepath.Join(dir, app),
			filepath.Join(dir, name), // a local build
			filepath.Join(applicationsDir, app),
		}
	default:
		return []string{filepath.Join(dir, name)}
	}
}

// guiArgs rebuilds the flags set on fs for the GUI, which accepts the same
// ones, leaving out the flag that selected it.
func guiArgs(fs *flag.FlagSet) []string {
	var args []string
	fs.Visit(func(f *flag.Flag) {
		if f.Name != guiFlagName {
			args = append(args, "-"+f.Name+"="+f.Value.String())
		}
	})
	return args
}

// launchGUI runs the GUI installed with this executable until it closes
// and returns the exit status to report.
//
// The GUI is a separate executable because it links GTK and WebKit: linking
// them here would stop the TUI from starting on machines without them.
//
// executable returns the path of this program, as os.Executable does.
func launchGUI(executable func() (string, error), args []string, stdout, stderr io.Writer) int {
	self, err := executable()
	var path string
	if err == nil {
		path, err = installedGUI(self, runtime.GOOS)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error locating the GUI: %v\n", err)
		return 1
	}
	return runGUI(path, args, stdout, stderr)
}

// installedGUI returns the GUI path for the executable at self, or where it
// should be when it is missing. A link to the
// program, such as one in a personal bin folder, has no GUI beside it, so the
// real file decides. Only some systems resolve the link in os.Executable.
func installedGUI(self, goos string) (string, error) {
	real, err := filepath.EvalSymlinks(self)
	if err != nil {
		return "", err
	}
	paths := guiPaths(real, goos)
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return paths[0], nil
}

// runGUI runs the GUI executable at path. On an interrupt or a termination
// request it stays alive until the GUI has saved its data and exited. Windows
// has no termination request to pass on.
func runGUI(path string, args []string, stdout, stderr io.Writer) int {
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr

	// Intercepted before the start, so a signal that arrives during it does not
	// end this program. The channel keeps one of each until they are read.
	intercepted := interceptedSignals(runtime.GOOS)
	signals := make(chan os.Signal, len(intercepted))
	signal.Notify(signals, intercepted...)
	defer signal.Stop(signals)

	if err := startGUI(cmd); err != nil {
		// Windows looks the path up first and reports ErrNotFound instead.
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			fmt.Fprintf(stderr, "The GUI is not installed: %s not found.\n", path)
			fmt.Fprintln(stderr, "Get it from https://github.com/cantalupo555/albion-lens/releases")
		} else {
			fmt.Fprintf(stderr, "Error starting the GUI: %v\n", err)
		}
		return 1
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case sig := <-signals:
			// Ctrl+C also reaches the GUI through the terminal, but an
			// interrupt sent only to this program does not. The GUI starts
			// closing on the first request and ignores a repeated one.
			// Fails when the GUI has already exited, and for an interrupt
			// on Windows, where Ctrl+C always comes from the console.
			_ = cmd.Process.Signal(sig)
		case err := <-done:
			return guiExitStatus(err, runtime.GOOS, stderr)
		}
	}
}

// interceptedSignals returns the signals that must not end this program before
// the GUI. Windows cannot pass a termination request on, so there it keeps its
// default.
func interceptedSignals(goos string) []os.Signal {
	if goos == "windows" {
		return []os.Signal{os.Interrupt}
	}
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

// guiExitStatus maps the result of the GUI process to an exit status,
// explaining a missing library, which the Linux loader reports only by file
// name.
func guiExitStatus(err error, goos string, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() < 0 {
		fmt.Fprintf(stderr, "The GUI stopped unexpectedly: %v\n", err)
		return 1
	}
	if goos == "linux" && exit.ExitCode() == loaderFailure {
		fmt.Fprintln(stderr, "The GUI needs GTK 4 and WebKitGTK 6.0. Install them with:")
		fmt.Fprintln(stderr, "  Debian/Ubuntu: sudo apt install libgtk-4-1 libwebkitgtk-6.0-4")
		fmt.Fprintln(stderr, "  Fedora:        sudo dnf install gtk4 webkitgtk6.0")
		fmt.Fprintln(stderr, "  openSUSE:      sudo zypper install libgtk-4-1 libwebkitgtk-6_0-4")
		fmt.Fprintln(stderr, "  Arch:          sudo pacman -S gtk4 webkitgtk-6.0")
	}
	return exit.ExitCode()
}
