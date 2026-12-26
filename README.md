# Albion Lens

[![Release Status](https://github.com/cantalupo555/albion-lens/actions/workflows/release.yml/badge.svg)](https://github.com/cantalupo555/albion-lens/actions/workflows/release.yml)
[![Latest Release](https://img.shields.io/github/v/release/cantalupo555/albion-lens)](https://github.com/cantalupo555/albion-lens/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/cantalupo555/albion-lens)](https://github.com/cantalupo555/albion-lens/blob/master/go.mod)
[![Go Report Card](https://goreportcard.com/badge/github.com/cantalupo555/albion-lens)](https://goreportcard.com/report/github.com/cantalupo555/albion-lens)
[![Downloads](https://img.shields.io/github/downloads/cantalupo555/albion-lens/total)](https://github.com/cantalupo555/albion-lens/releases)
[![License](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE)

Cross-platform network analyzer for Albion Online written in Go.

## Download

Each link downloads the latest version directly. Every file has the desktop app (GUI) and the terminal version (TUI).

| System | Download |
|--------|----------|
| **Windows** (Intel/AMD) | [Download .zip](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_windows_amd64.zip) |
| **macOS** with Apple Silicon (M1 or newer) | [Download .zip](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_macOS_arm64.zip) |
| **macOS** with Intel | [Download .zip](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_macOS_amd64.zip) |
| **Ubuntu / Debian** (Intel/AMD) | [Download .deb](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64.deb) |
| **Ubuntu / Debian** (ARM64) | [Download .deb](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64.deb) |
| **Fedora / RHEL** (Intel/AMD) | [Download .rpm](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64.rpm) |
| **Fedora / RHEL** (ARM64) | [Download .rpm](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64.rpm) |
| **Arch / CachyOS** (Intel/AMD) | [Download .pkg.tar.zst](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64.pkg.tar.zst) |

**On Windows, also install [Npcap](https://npcap.com/#download)**, with the option "Install Npcap in WinPcap API-compatible Mode" checked. Albion Lens cannot read the game traffic without it.

Then follow the steps for your system under [Installation](#installation). The Linux terminal version also comes as a single program without a package: [x64](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64) or [ARM64](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64), with its setup under [Usage](#usage). Older versions, checksums and release notes are on the [Releases](https://github.com/cantalupo555/albion-lens/releases) page.


## Features

- UDP packet capture for Albion Online (ports 5055/5056/5058)
- Photon Engine protocol parser
- Protocol18 decoding
- Fame (XP) tracking with session counting
- Silver tracking
- Loot events with item names (via ao-bin-dumps)
- Discovery Mode - Discover unknown event codes
- Cross-platform (Linux, Windows, macOS)


## Prerequisites

### Linux
Nothing to install first: the packages bring what they need. Only the program without a package and source builds need `setcap`, from `libcap2-bin` on Debian/Ubuntu or `libcap` on Fedora and Arch.

### Windows
Install [Npcap](https://npcap.com/) with WinPcap compatibility mode.

### macOS
No capture library to install: capture uses BSD BPF in pure Go. Run the one-time `install-access-bpf.sh` setup under Installation below.


## Installation

### Option 1: Download (Recommended)

Get the file for your system from the [Download](#download) table, then follow its steps below.

Packaged installs need no per-launch sudo on any platform: Linux packages grant the capture capability at install time, Windows executables request elevation via their embedded manifest, and macOS uses a one-time `access_bpf` group grant (below).

#### Linux (Debian/Ubuntu)
```bash
# Download and install the .deb package (TUI + GUI; apt resolves the
# dependencies, and the postinstall grants cap_net_raw+ep to each
# binary, so both run without sudo afterwards)
sudo apt install ./albion-lens_*_linux_amd64.deb
# On ARM64 use the *_linux_arm64.deb filename instead
```

`apt` may end with `Notice: Download is performed unsandboxed as root ... Permission denied`. The installation still worked: the notice only means that `apt`'s restricted user cannot read your home folder. Installing from `/tmp` avoids it.

#### Linux (Fedora/RHEL)
```bash
# Download and install the .rpm package (same capability grant; dnf
# resolves the dependencies like apt above)
sudo dnf install ./albion-lens_*_linux_amd64.rpm
# On ARM64 use the *_linux_arm64.rpm filename instead
```

Version 0.8.0 had a separate `albion-lens-gui` package. Installing this one replaces it, and your saved data stays.

The GUI needs the GTK 4 and WebKitGTK 6.0 libraries of Ubuntu 24.04+ / Debian 13+. The package only recommends them, so it also installs on older releases and on servers, where the TUI works and the GUI does not. To skip them on purpose, pass `--no-install-recommends` to `apt` or `--setopt=install_weak_deps=False` to `dnf`.

If a postinstall prints a `setcap` warning, capture will require sudo until you grant it manually (`sudo setcap cap_net_raw+ep /usr/bin/albion-lens`, likewise for `albion-lens-gui`) — see the troubleshooting table in [BUILD.md](BUILD.md).

#### Windows
1. Download the `.zip` and extract it, keeping both files in the same folder
2. Install [Npcap](https://npcap.com/) with WinPcap compatibility mode
3. Open `albion-lens-gui.exe` for the desktop GUI, or run `albion-lens.exe` in
   a terminal for the TUI (add the folder to PATH if you like). Both carry a
   `requireAdministrator` manifest, so Windows shows a UAC prompt at launch

#### macOS
```bash
# Extract, then run the one-time permission setup included in the zip
unzip albion-lens_*_macOS_arm64.zip   # or the amd64 zip on Intel Macs
./install-access-bpf.sh   # once: adds your user to the access_bpf group
./albion-lens             # TUI; log out/in or reboot first if capture still fails
./albion-lens -gui        # desktop GUI, the same as opening AlbionLens.app
```

`-gui` finds `AlbionLens.app` in the same folder as `albion-lens` or in `/Applications`.

The GUI bundle is unsigned. On macOS 15 (Sequoia) and later, launch the app once, then choose **Open Anyway** in **System Settings > Privacy & Security**. On older macOS, right-click (or Control-click; with VoiceOver, VO+Shift+M) the app and choose **Open**.

### Option 2: Build from Source

Requires **Go 1.26+**. Windows additionally needs the WinPcap SDK (WpdPack) — Linux/macOS capture is pure Go and needs no pcap dependencies.

```bash
# Clone the repository
git clone https://github.com/cantalupo555/albion-lens
cd albion-lens

# Download dependencies
go mod download

# Build (Linux/macOS example)
go build -o bin/albion-lens ./cmd/tui

# Run on Linux (manual builds need a one-time capability grant instead
# of sudo; repeat the setcap after every rebuild -- packaged installs
# do it for you):
sudo setcap cap_net_raw+ep ./bin/albion-lens
./bin/albion-lens
```

Run on macOS instead (one-time `access_bpf` setup instead of sudo;
log out/in or reboot afterwards if capture still fails):

```bash
./packaging/macos/install-access-bpf.sh
./bin/albion-lens
```

Windows requires the WinPcap SDK (WpdPack) and CGO flags; macOS needs the Xcode Command Line Tools only for the GUI build. See **[BUILD.md](BUILD.md)** for full per-platform instructions, runtime requirements, and troubleshooting.


## Usage

Packaged installs run without sudo (`/usr/bin/albion-lens` on Linux); manual builds run the granted binary from Option 2. The examples below use the bare `albion-lens` name, which resolves for packaged installs; on macOS zip installs prefix it with `./`, on manual builds with `./bin/`, and on Windows run it from the extracted folder as `.\albion-lens.exe`. The Linux bare TUI binary is version-suffixed (e.g. `./albion-lens_<version>_linux_<arch>`) and receives no postinstall capability grant: after downloading it (release assets arrive without the executable bit), run `chmod +x <path>` first, then use that `./` path after the one-time `sudo setcap cap_net_raw+ep <path>` grant from Option 2.

```bash
# Run (capture on all interfaces)
albion-lens

# Open the desktop GUI (Linux packages, and the Windows and macOS zips)
albion-lens -gui

# List network devices
albion-lens -list

# Capture on specific device
albion-lens -device eth0

# Debug mode (shows all packets)
albion-lens -debug

# Discovery mode - discover new event codes
albion-lens -discover

# With item name resolution (ao-bin-dumps)
albion-lens -items ../ao-bin-dumps

# Full combination
albion-lens -discover -items ../ao-bin-dumps -debug
```


### Discovery Mode

Discovery mode is essential for identifying new event codes when the game is updated:

```bash
albion-lens -discover
```

When enabled:
- Logs all unknown events with their parameters
- Shows a summary at the end of the session (known vs unknown events)
- Auto-saves discovered events to `output/discovered-events-YYYYMMDD-HHMMSS.json`


### Item Name Resolution

To see item names instead of numeric IDs, point to the [ao-bin-dumps](https://github.com/ao-data/ao-bin-dumps) repository:

```bash
# Clone ao-bin-dumps
git clone https://github.com/ao-data/ao-bin-dumps ../ao-bin-dumps

# Run with the -items flag
albion-lens -items ../ao-bin-dumps
```

Albion Lens also attempts to auto-detect ao-bin-dumps in common locations.


## References

- [Photon Engine](https://www.photonengine.com/) - The networking middleware used by Albion Online
- [ao-bin-dumps](https://github.com/ao-data/ao-bin-dumps) - Data extracted from the client
- [ao-loot-logger](https://github.com/matheussampaio/ao-loot-logger) - Primary inspiration for Photon parsing


## Disclaimer

This project is for educational purposes only. Use at your own risk and in compliance with Albion Online's Terms of Service.


## License

[GNU GPLv3](LICENSE)
