package gamedata

import "testing"

func TestProgramFolder(t *testing.T) {
	for _, tc := range []struct{ location, uninstaller, want string }{
		// What the installer of Albion Online writes.
		{"", `"C:\Users\me\AppData\Local\AlbionOnline\uninstall.exe"`, `C:\Users\me\AppData\Local\AlbionOnline`},
		{"", `"D:\My Games\Albion\uninstall.exe" /S`, `D:\My Games\Albion`},
		{"", `C:\Albion\uninstall.exe`, `C:\Albion`},
		{`"D:\Steam\Albion Online"`, `"C:\Steam\steam.exe" steam://uninstall/761890`, `D:\Steam\Albion Online`},
		{"", "MsiExec.exe /X{0}", ""},
		{"", "", ""},
	} {
		if got := programFolder(tc.location, tc.uninstaller); got != tc.want {
			t.Errorf("programFolder(%q, %q) = %q, want %q", tc.location, tc.uninstaller, got, tc.want)
		}
	}
}
