//go:build !windows

package console

// Attach does nothing: only Windows separates desktop and terminal programs.
func Attach() {}

// OnClose calls quit when Ctrl+C is pressed or the program is asked to end.
func OnClose(quit func()) { quitOnSignal(quit) }

// ShowError does nothing: the caller also prints the message.
func ShowError(title, message string) {}
