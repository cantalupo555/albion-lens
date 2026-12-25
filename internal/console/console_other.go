//go:build !windows

package console

// Attach does nothing: only Windows separates desktop and terminal programs.
func Attach() {}

// OnClose does nothing: os/signal reports these requests here.
func OnClose(quit func()) {}

// ShowError does nothing: the caller also prints the message.
func ShowError(title, message string) {}
