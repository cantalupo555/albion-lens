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
		folders = append(folders, steamGames(filepath.Join(support, "Steam"))...)
		for _, name := range names {
			folders = append(folders, filepath.Join(home, "Applications", name))
		}
		folders = append(folders, filepath.Join(support, "Albion Online"), filepath.Join(support, "albiononline"))
	}
	return folders
}
