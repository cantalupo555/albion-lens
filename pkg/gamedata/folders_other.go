//go:build !linux && !darwin && !windows

package gamedata

// defaultFolders is empty where the game does not run.
func defaultFolders() []string { return nil }
