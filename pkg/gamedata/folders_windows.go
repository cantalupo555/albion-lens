package gamedata

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

// defaultFolders lists where the game is usually installed.
func defaultFolders() []string {
	var folders []string
	// The app runs as administrator, which may be another account than the one
	// that installed Steam: the machine-wide values work for both.
	for _, steam := range []string{
		readString(registry.CURRENT_USER, `SOFTWARE\Valve\Steam`, "SteamPath"),
		readString(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"),
		readString(registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"),
	} {
		if steam != "" {
			folders = append(folders, steamGames(filepath.FromSlash(steam))...)
		}
	}
	folders = append(folders, installedFolders()...)
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("SystemDrive") + `\`} {
		if base != "" && base != `\` {
			folders = append(folders, filepath.Join(base, "AlbionOnline"), filepath.Join(base, "Albion Online"))
		}
	}
	return folders
}

// installedFolders returns the folders of the programs named after the game in
// the list Windows shows in its settings.
func installedFolders() []string {
	var folders []string
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			list, err := registry.OpenKey(root, uninstallKey, registry.ENUMERATE_SUB_KEYS|view)
			if err != nil {
				continue
			}
			names, _ := list.ReadSubKeyNames(-1)
			list.Close()
			for _, name := range names {
				key, err := registry.OpenKey(root, uninstallKey+`\`+name, registry.QUERY_VALUE|view)
				if err != nil {
					continue
				}
				title, _, _ := key.GetStringValue("DisplayName")
				folder, _, _ := key.GetStringValue("InstallLocation")
				key.Close()
				if folder != "" && strings.HasPrefix(strings.ToLower(strings.ReplaceAll(title, " ", "")), "albiononline") {
					folders = append(folders, strings.Trim(folder, `"`))
				}
			}
		}
	}
	return folders
}

func readString(root registry.Key, path, name string) string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	value, _, _ := key.GetStringValue(name)
	return value
}
