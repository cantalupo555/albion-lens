//go:build !windows

package console

// Attach does nothing: only Windows separates desktop and terminal programs.
func Attach() {}

// ShowError does nothing: the caller also prints the message.
func ShowError(title, message string) {}
