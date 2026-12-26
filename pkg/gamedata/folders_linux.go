package gamedata

import "path/filepath"

// defaultFolders lists where the game is usually installed.
func defaultFolders() []string {
	var folders []string
	for _, home := range homes() {
		for _, steam := range []string{
			".local/share/Steam",
			".steam/steam",
			"snap/steam/common/.local/share/Steam",
			".var/app/com.valvesoftware.Steam/.local/share/Steam",
		} {
			folders = append(folders, steamGames(filepath.Join(home, steam))...)
		}
		folders = append(folders,
			filepath.Join(home, "albiononline"),
			filepath.Join(home, "AlbionOnline"),
			filepath.Join(home, "Games", "albiononline"),
		)
	}
	return append(folders, "/opt/albiononline", "/usr/local/games/albiononline")
}
