# Albion Lens

[![Release Status](https://github.com/cantalupo555/albion-lens/actions/workflows/release.yml/badge.svg)](https://github.com/cantalupo555/albion-lens/actions/workflows/release.yml)
[![Latest Release](https://img.shields.io/github/v/release/cantalupo555/albion-lens)](https://github.com/cantalupo555/albion-lens/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/cantalupo555/albion-lens)](https://github.com/cantalupo555/albion-lens/blob/master/go.mod)
[![Go Report Card](https://goreportcard.com/badge/github.com/cantalupo555/albion-lens)](https://goreportcard.com/report/github.com/cantalupo555/albion-lens)
[![Downloads](https://img.shields.io/github/downloads/cantalupo555/albion-lens/total)](https://github.com/cantalupo555/albion-lens/releases)
[![License](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE)

Cross-platform network analyzer for Albion Online written in Go.

## Download

Each link downloads the latest version directly. Every file in this table has the desktop app (GUI) and the terminal version (TUI).

| System | Download |
|--------|----------|
| **Windows** (Intel/AMD) | [Download installer (.exe)](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_windows_amd64_setup.exe) |
| **macOS** with Apple Silicon (M1 or newer) | [Download installer (.pkg)](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_macOS_arm64.pkg) |
| **macOS** with Intel | [Download installer (.pkg)](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_macOS_amd64.pkg) |
| **Ubuntu / Debian** (Intel/AMD) | [Download .deb](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64.deb) |
| **Ubuntu / Debian** (ARM64) | [Download .deb](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64.deb) |
| **Fedora / RHEL / openSUSE** (Intel/AMD) | [Download .rpm](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64.rpm) |
| **Fedora / RHEL / openSUSE** (ARM64) | [Download .rpm](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64.rpm) |
| **Arch / CachyOS** (Intel/AMD) | [Download .pkg.tar.zst](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64.pkg.tar.zst) |

**On Windows, also install [Npcap](https://npcap.com/#download)**, with the option "Install Npcap in WinPcap API-compatible Mode" checked. Albion Lens cannot read the game traffic without it.

After downloading, follow the [installation steps](#installation) for your system.

Looking for an older version? See all [releases](https://github.com/cantalupo555/albion-lens/releases).


## Features

- UDP packet capture for Albion Online (ports 5055/5056/5058)
- Photon Engine protocol parser
- Protocol18 decoding
- Fame (XP) tracking with session counting
- Silver tracking
- History of past play sessions in the desktop app, with duration, server and fame per hour. Sessions are detected from the game traffic, or you can start one yourself
- Loot events with item names (via ao-bin-dumps)
- Discovery Mode - Discover unknown event codes
- Cross-platform (Linux, Windows, macOS)


## Installation

Get the file for your system from the [Download](#download) table, then follow its steps. To compile the program yourself, see [BUILD.md](BUILD.md) instead.

### Windows

1. Install [Npcap](https://npcap.com/#download) with the option "Install Npcap in WinPcap API-compatible Mode" checked. It is required: Albion Lens captures the game traffic through it
2. Open `albion-lens_windows_amd64_setup.exe` and follow the steps. The installer is unsigned, so Windows may show "Windows protected your PC": choose **More info**, then **Run anyway**
3. Open **Albion Lens** from the Start menu, or **Albion Lens (terminal)** for the terminal version. Windows asks for administrator permission each time

To update, run the newer installer. To remove it, use **Settings > Apps**.

If you prefer not to install, get the [.zip](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_windows_amd64.zip) instead. Extract it, keep both files in the same folder, and open `albion-lens-gui.exe` or `albion-lens.exe`.

### macOS

It needs macOS 13 (Ventura) or later.

1. Open the `.pkg`. It is unsigned, so macOS blocks it the first time. On macOS 15 (Sequoia) and later, choose **Open Anyway** in **System Settings > Privacy & Security**. On older macOS, right-click (or Control-click; with VoiceOver, VO+Shift+M) the file and choose **Open**
2. Follow the steps. The installer also allows your user to capture without sudo, through a small service that runs when the Mac starts. macOS may notify you about this background item: keep it on
3. Open **AlbionLens** from the Applications folder, or run `albion-lens` in a terminal for the terminal version

If capture still fails, log out and in again, or restart. To let another user of the same Mac capture, run this from their account, which needs to be an administrator:

```bash
"/Library/Application Support/AlbionLens/install-access-bpf.sh"
```

To update, open the newer `.pkg`. To remove everything except your saved data:

```bash
sudo "/Library/Application Support/AlbionLens/uninstall.sh"
```

If you prefer not to install, get the .zip for [Apple Silicon](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_macOS_arm64.zip) or [Intel](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_macOS_amd64.zip) instead:

```bash
unzip albion-lens_macOS_arm64.zip   # albion-lens_macOS_amd64.zip on Intel Macs
./install-access-bpf.sh   # once: lets your user capture without sudo; --remove ends that at the next restart
./albion-lens -gui        # desktop app, the same as opening AlbionLens.app
./albion-lens             # terminal version
```

The app in the .zip is unsigned too. The first time macOS blocks it, allow `AlbionLens.app` the same way as the `.pkg` in step 1.

`-gui` finds `AlbionLens.app` in the same folder as `albion-lens` or in `/Applications`.

### Linux

The packages install what they need and allow capture without sudo. Afterwards, open Albion Lens from the applications menu, or run `albion-lens` in a terminal.

**Ubuntu / Debian**

```bash
sudo apt install ./albion-lens_linux_amd64.deb   # or ./albion-lens_linux_arm64.deb
```

**Fedora / RHEL**

```bash
sudo dnf install ./albion-lens_linux_amd64.rpm   # or ./albion-lens_linux_arm64.rpm
```

**openSUSE** Tumbleweed or Leap 16

```bash
sudo zypper install --allow-unsigned-rpm ./albion-lens_linux_amd64.rpm   # or ./albion-lens_linux_arm64.rpm
```

**Arch / CachyOS** and others based on Arch, such as EndeavourOS and Manjaro

```bash
sudo pacman -U ./albion-lens_linux_amd64.pkg.tar.zst
```

Good to know:

- The desktop app needs Ubuntu 24.04+, Debian 13+ or another system with GTK 4 and WebKitGTK 6.0. On older releases and on servers the `.deb` and `.rpm` still install, and only the terminal version works. To skip those libraries on purpose, pass `--no-install-recommends` to `apt`, `--setopt=install_weak_deps=False` to `dnf` or `--no-recommends` to `zypper`.
- Version 0.8.0 had a separate `albion-lens-gui` package. Installing this one replaces it, and your saved data stays.
- `apt` may end with `Notice: Download is performed unsandboxed as root ... Permission denied`. The installation still worked: `apt`'s restricted user just cannot read your home folder.
- If the installation prints a `setcap` warning, allow capture by hand: `sudo setcap cap_net_raw+ep /usr/bin/albion-lens`, and the same for `/usr/bin/albion-lens-gui`.

**Other distributions**

The terminal version also comes as a single program that needs no installation: [Intel/AMD](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64) or [ARM64](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64). Allow it to capture, then run it:

```bash
chmod +x albion-lens_linux_amd64
sudo setcap cap_net_raw+ep albion-lens_linux_amd64
./albion-lens_linux_amd64
```

Repeat the first two commands after each new download. If `setcap` is missing, install `libcap2-bin` (Debian/Ubuntu), `libcap-progs` (openSUSE) or `libcap` (most others).


## Usage

On Linux the command is `albion-lens`, or `./albion-lens_linux_amd64` for the single program without a package. On Windows it is `albion-lens` too, in a terminal opened after the installation, or `.\albion-lens.exe` in the folder of the extracted `.zip`. On macOS it is also `albion-lens` after the `.pkg`, or `./albion-lens` in the folder of the extracted `.zip`.

```bash
# Run (capture on all interfaces)
albion-lens

# Open the desktop app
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
- [AlbionOnline-StatisticsAnalysis](https://github.com/Triky313/AlbionOnline-StatisticsAnalysis) - Reference for some features


## Disclaimer

This project is for educational purposes only. Use at your own risk and in compliance with Albion Online's Terms of Service.


## License

[GNU GPLv3](LICENSE)
