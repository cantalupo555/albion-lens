package gamedata

import "path/filepath"

// defaultFolders lists where the game is usually installed.
func defaultFolders() []string {
	names := []string{"Albion Online.app", "Albion Online", "AlbionOnline.app", "Albion-Online.app"}
	var folders []string
	for _, name := range names {
		folders = append(folders, filepath.Join("/Applications", name))
	}
	for _, home := range homes() {
		support := filepath.Join(home, "Library", "Application Support")
		// The app in /Applications is only the launcher, which downloads the game here.
		folders = append(folders, filepath.Join(support, "Sandbox Interactive GmbH", "Albion Online Launcher", "game"))
		folders = append(folders, steamGames(filepath.Join(support, "Steam"))...)
		for _, name := range names {
			folders = append(folders, filepath.Join(home, "Applications", name))
		}
	}
	return folders
}
