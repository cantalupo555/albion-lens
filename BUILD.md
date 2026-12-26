# Build Instructions

This document describes how to build **albion-lens** from source on Linux, Windows, and macOS. To only use the program, download it and follow the [README](README.md#installation) instead.

These instructions mirror the official release pipeline in [`.github/workflows/release.yml`](.github/workflows/release.yml), so a local build reproduces the binaries published on the [Releases](https://github.com/cantalupo555/albion-lens/releases) page.

Packet capture needs no [CGO](https://go.dev/blog/cgo) or libpcap on Linux/macOS: both use pure-Go backends (AF_PACKET on Linux, BSD BPF on macOS). **Windows** uses raw sockets, or libpcap when Npcap is installed. The Windows build below uses CGO and the WinPcap SDK, so the build steps vary per OS. The Linux GUI build additionally needs CGO for the GTK/WebKit stack.


## Prerequisites (all platforms)

- **Go 1.26+** — [go.dev/dl](https://go.dev/dl/)
- Git to clone the repository:

```bash
git clone https://github.com/cantalupo555/albion-lens
cd albion-lens
go mod download
```

- On Windows, CGO must be enabled with a C compiler and the WinPcap SDK (below). Linux/macOS capture builds need neither; the Linux/macOS GUI builds still use CGO for the desktop toolkit.


## Linux

### 1. Install the capability tooling

Capture itself is pure Go (AF_PACKET) — no libpcap development package is needed. Only `setcap`/`getcap` (for the one-time capability grant in step 3) is required:

Debian / Ubuntu:

```bash
sudo apt-get install -y libcap2-bin
```

Fedora / RHEL:

```bash
sudo dnf install -y libcap
```

### 2. Build

```bash
mkdir -p bin
go build -o bin/albion-lens ./cmd/tui
```

### 3. Run

Manual builds need a one-time capability grant instead of running under sudo (repeat after every rebuild; packaged `.deb`/`.rpm` installs apply it in their postinstall):

```bash
sudo setcap cap_net_raw+ep ./bin/albion-lens
./bin/albion-lens
```


## Windows

Only **amd64** is built, since the WinPcap SDK has no ARM64 libraries. Windows on ARM can run these programs through emulation, but nobody has tested Albion Lens there.

### 1. Install the WinPcap SDK (WpdPack)

Download and extract the WinPcap Developer's Pack (WpdPack 4.1.2) to `C:\` so that `C:\WpdPack\Include` and `C:\WpdPack\Lib\x64` exist:

```powershell
Invoke-WebRequest -Uri "https://www.winpcap.org/install/bin/WpdPack_4_1_2.zip" -OutFile "WpdPack.zip"
Expand-Archive -Path "WpdPack.zip" -DestinationPath "C:\"
```

You also need a C compiler (CGO requirement). Git Bash + [MinGW-w64](https://www.mingw-w64.org/) is the most common setup.

### 2. Build

Run from a shell that understands the environment-variable syntax below (Git Bash, WSL, or PowerShell with appropriate syntax adjustments):

```bash
mkdir -p bin
CGO_ENABLED=1 \
  CGO_CFLAGS="-IC:/WpdPack/Include" \
  CGO_LDFLAGS="-LC:/WpdPack/Lib/x64" \
  go build -o bin/albion-lens.exe ./cmd/tui
```

### 3. Capture at runtime

Nothing else has to be installed. Without [Npcap](https://npcap.com/), the programs capture with a raw socket for each network interface, which needs administrator rights. When Npcap is installed, they use it instead, in any of its modes. `-list` shows which one is in use: the devices of Npcap start with `\Device\NPF_`, the others have names such as `Ethernet`. `-device Ethernet` uses a raw socket even with Npcap installed.


## macOS

### 1. Install Xcode Command Line Tools

Capture on macOS uses BSD BPF (`/dev/bpf`) in pure Go — no libpcap install is needed (the system libpcap is no longer used). The Xcode Command Line Tools are only needed for the GUI build toolchain:

```bash
xcode-select --install
```

If the tools are already installed, the command will report so — no further action is needed.

### 2. Build

```bash
mkdir -p bin
go build -o bin/albion-lens ./cmd/tui
```

### 3. Run

Run the one-time `access_bpf` setup shipped in `packaging/macos/` (or grant it manually), then capture without sudo:

```bash
./packaging/macos/install-access-bpf.sh
./bin/albion-lens
```


## GUI (desktop)

The GUI lives in `cmd/gui` (Wails v3 + SolidJS frontend). Build it the same way CI does — frontend first, then the tagged Go build (the two `pnpm` lines below are shared by every platform; repeat them in the Windows/macOS sequences). Linux example — Linux needs the GTK4/WebKitGTK 6.0 development packages (`libgtk-4-dev`, `libwebkitgtk-6.0-dev`), `libcap2-bin` (`setcap`/`getcap`), and Node 22.22.2+, 24.15+ or 26+ with pnpm for the frontend build. Capture is pure Go — no libpcap development package is needed:

```bash
pnpm --dir cmd/gui/frontend install --frozen-lockfile
pnpm --dir cmd/gui/frontend run build
mkdir -p bin
CGO_ENABLED=1 go build -tags production,gui -trimpath -buildvcs=false -ldflags="-s -w" -o bin/albion-lens-gui ./cmd/gui
sudo setcap cap_net_raw+ep bin/albion-lens-gui   # Linux only
./bin/albion-lens-gui
```

On Windows, in this order: install the pinned `goversioninfo` tool, point the CGO flags at the extracted WpdPack (see the Windows build section above), generate the elevation manifest resource, then build:

```powershell
pnpm --dir cmd/gui/frontend install --frozen-lockfile
pnpm --dir cmd/gui/frontend run build
go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0
$env:PATH = "$(go env GOPATH)\bin;$env:PATH"
$env:CGO_CFLAGS = "-IC:/WpdPack/Include"
$env:CGO_LDFLAGS = "-LC:/WpdPack/Lib/x64"
$env:CGO_ENABLED = "1"
$ver = "9.9.9.9"  # chosen version for this manual build (CI stamps the tag quad)
$ver = ($ver -replace '^v', '') -replace '-.*$', ''
$parts = @($ver -split '\.')
while ($parts.Count -lt 4) { $parts += '0' }
$a,$b,$c,$d = $parts[0..3]
$ver = "$a.$b.$c.$d"
$json = Get-Content packaging/windows/versioninfo.gui.json -Raw
$json = $json -replace '"Major": 0, "Minor": 0, "Patch": 0, "Build": 0', "`"Major`": $a, `"Minor`": $b, `"Patch`": $c, `"Build`": $d"
$jsonPath = Join-Path $env:TEMP "versioninfo.gui.json"
$json | Set-Content $jsonPath
$manifest = (Get-Content packaging/windows/albion-lens-gui.manifest -Raw) -replace 'version="1\.0\.0\.0"', "version=`"$ver`""
$manifestPath = Join-Path $env:TEMP "albion-lens-gui.manifest"
$manifest | Set-Content $manifestPath
goversioninfo -manifest=$manifestPath -o cmd/gui/resource.syso $jsonPath
New-Item -ItemType Directory -Force bin | Out-Null
go build -tags "production,gui" -trimpath -buildvcs=false -ldflags="-s -w -H windowsgui" -o bin/albion-lens-gui.exe ./cmd/gui
```

`packaging/windows/package.sh <tui-exe> <gui-exe> <output-zip>` puts both programs in the release zip. Run it from Git Bash with 7-Zip on the PATH.

`packaging/windows/installer.sh <tui-exe> <gui-exe> <version> <output-exe>` builds the installer. Run it from Git Bash with [Inno Setup 6.3 or newer](https://jrsoftware.org/isinfo.php) installed; set `ISCC` if `ISCC.exe` is not in the default folder. Give `<version>` without the leading v, e.g. `1.2.3`.

On macOS, assemble the unsigned app bundle and run the one-time `access_bpf` setup shipped in `packaging/macos/` (log out/in or reboot afterwards if capture still fails):

```bash
pnpm --dir cmd/gui/frontend install --frozen-lockfile
pnpm --dir cmd/gui/frontend run build
mkdir -p bin
CGO_ENABLED=1 go build -tags production,gui -trimpath -buildvcs=false -ldflags="-s -w" -o bin/albion-lens-gui ./cmd/gui
bash packaging/macos/bundle-app.sh bin/albion-lens-gui 1.2.3 dist-macos   # <version> without the leading v, e.g. 1.2.3
./packaging/macos/install-access-bpf.sh
open dist-macos/AlbionLens.app
```

`packaging/macos/package.sh <tui-binary> <gui-binary> <version> <output-zip>` builds the release zip: the TUI, the app bundle and the permission setup.

`packaging/macos/installer.sh <tui-binary> <gui-binary> <version> <amd64|arm64> <output-pkg>` builds the installer with the same content.

The Linux package is built with nfpm from `packaging/nfpm/albion-lens.yaml` and carries both programs. It expects them in `bin/albion-lens` and `bin/albion-lens-gui`, and its postinstall script grants `cap_net_raw+ep` on each. `albion-lens -gui` starts the `albion-lens-gui` in its own folder, so it also works from `bin/`.

## Troubleshooting

| Symptom | Cause / Fix |
|---|---|
| `cgo: C compiler "gcc" not found` | No C compiler installed. Linux: `sudo apt-get install build-essential`. Windows: install MinGW-w64 and ensure `gcc` is on `PATH`. macOS: run `xcode-select --install`. |
| `pcap.h: No such file or directory` | Windows-only: `CGO_CFLAGS` does not point to the extracted WpdPack `Include` folder. (Linux/macOS capture no longer uses libpcap.) |
| Linker errors referencing `wpcap` / `Packet` | `CGO_LDFLAGS` does not point to `C:/WpdPack/Lib/x64`, or you are building for an unsupported architecture (only amd64 is supported on Windows). |
| `You don't have permission to capture` / raw-socket error | Grant capture permission for your platform. Linux: packaged installs carry `cap_net_raw+ep` from their postinstall (verify with `getcap <binary>`; a postinstall warning means it was not granted) — manual builds need the one-time `sudo setcap cap_net_raw+ep <binary>` above. macOS: run `install-access-bpf.sh` once, then log out/in or reboot if capture still fails. Windows: the packaged executables elevate via their UAC manifest (a manual GUI build also elevates automatically through its generated manifest resource); manual TUI builds need "Run as administrator". On Linux/macOS, running under `sudo` also works as a fallback. |
| Build works but no traffic is captured on Windows | A VPN or another network driver may hide the traffic from raw sockets. Install [Npcap](https://npcap.com/#download), which is then used instead; any of its modes works. |


## Reference

- Release pipeline: [`.github/workflows/release.yml`](.github/workflows/release.yml)
- WinPcap Developer's Pack: [winpcap.org/devel](https://www.winpcap.org/devel.htm)
- Npcap (optional at runtime, Windows): [npcap.com](https://npcap.com/)
- Go CGO: [go.dev/blog/cgo](https://go.dev/blog/cgo)
