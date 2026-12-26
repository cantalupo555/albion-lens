package gamedata

import (
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
)

// maxDepth is how far below a folder the data may be. The macOS layout is the
// deepest: <folder>/<game>/<name>.app/Contents/Resources/Data/StreamingAssets/GameData.
const maxDepth = 8

// maxFolders stops the search when someone picks a folder such as the disk root.
var maxFolders = 20_000 // lower in tests

// Find returns the folder with the game's data files at or below folder. The
// layout differs between systems and launchers, so it searches instead of
// assuming one.
func Find(folder string) (string, bool) {
	if folder == "" {
		return "", false
	}
	if hasData(folder) {
		return folder, true
	}
	// WalkDir does not enter a link, and a game moved to another disk may be one.
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", false
	}
	found, visited := "", 0
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // an unreadable folder must not end the search
		}
		if entry.Name() == "GameData" && hasData(path) { // may be a link too
			found = path
			return filepath.SkipAll
		}
		if !entry.IsDir() {
			return nil
		}
		if visited++; visited > maxFolders {
			return filepath.SkipAll
		}
		rel, err := filepath.Rel(root, path)
		if err == nil && rel != "." && strings.Count(rel, string(filepath.Separator))+1 >= maxDepth {
			return filepath.SkipDir
		}
		return nil
	})
	return found, found != ""
}

// hasData tells the live game's data apart from any other folder by the file
// every part of this package depends on.
func hasData(folder string) bool {
	info, err := os.Stat(filepath.Join(folder, itemsFile))
	return err == nil && info.Mode().IsRegular()
}

var libraryPath = regexp.MustCompile(`"path"\s+"((?:[^"\\]|\\.)*)"`)

// steamGames returns where Steam may have installed the game: in its own folder
// and in every other library the user added.
func steamGames(steam string) []string {
	libraries := []string{steam}
	list, err := os.ReadFile(filepath.Join(steam, "steamapps", "libraryfolders.vdf"))
	if err == nil {
		for _, match := range libraryPath.FindAllStringSubmatch(string(list), -1) {
			libraries = append(libraries, strings.ReplaceAll(match[1], `\\`, `\`))
		}
	}
	games := make([]string, 0, len(libraries))
	for _, library := range libraries {
		games = append(games, filepath.Join(library, "steamapps", "common", "Albion Online"))
	}
	return games
}

// homes returns the home of the current user and, under sudo, of the person who
// ran it: root has no game installed.
func homes() []string {
	var homes []string
	if home, err := os.UserHomeDir(); err == nil {
		homes = append(homes, home)
	}
	if name := os.Getenv("SUDO_USER"); name != "" {
		if person, err := user.Lookup(name); err == nil {
			homes = append(homes, person.HomeDir)
		}
	}
	return homes
}
