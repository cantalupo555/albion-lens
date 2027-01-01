# Albion Lens

[![Release Status](https://github.com/cantalupo555/albion-lens/actions/workflows/release.yml/badge.svg)](https://github.com/cantalupo555/albion-lens/actions/workflows/release.yml)
[![Latest Release](https://img.shields.io/github/v/release/cantalupo555/albion-lens)](https://github.com/cantalupo555/albion-lens/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/cantalupo555/albion-lens)](https://github.com/cantalupo555/albion-lens/blob/master/go.mod)
[![License](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE)

Tracks your fame, silver and loot in Albion Online while you play, by reading the game's network traffic. It works on Windows, macOS and Linux, as a desktop app or in the terminal.

[![Total downloads](https://img.shields.io/github/downloads/cantalupo555/albion-lens/total?style=for-the-badge&label=total%20downloads&color=blue)](https://github.com/cantalupo555/albion-lens/releases)
[![Discord](https://img.shields.io/badge/Discord-join%20us-5865F2?style=for-the-badge&logo=discord&logoColor=white)](https://discord.gg/2QS2sC9jKX)

## Download

Every file has both the desktop app and the terminal version.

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

Then follow the [installation steps](#installation) for your system. Older versions and other files are in the [releases](https://github.com/cantalupo555/albion-lens/releases).


## Features

- Fame, silver, kills, deaths and loot of the current session
- Silver and gold of the character in the top bar of the desktop app, once the game tells them
- Who is in your party, in the top bar of the desktop app
- Recognizes your character when you pick up silver, gain fame, open your profile, create or join a party, or change maps, so it can be started in the middle of the game
- History of past play sessions in the desktop app, with duration, server and fame per hour
- Progress page in the desktop app: total fame, fame by type, ReSpec, Might, Favor, infamy, challenge and faction points, and standings of each character, day by day
- Gathering page in the desktop app: resources, bonus yield and estimated value by session, day, resource and map
- Loot page in the desktop app: what you took from mobs, chests and players, with estimated value, also on the Black Market, source and map, and in a separate tab what people near you took, which you can export to a file
- Random, Static and Corrupted Dungeons, Abyssal Depths, Expeditions, Hellgates, the Mists with their Knightfall Abbey, and Ancient Lands, from the entrance to the exit: kind, enemies, tier and level, floors, party, size and rarity of the Mists, difficulty of Corrupted Dungeons, group size of the Abyssal Depths, closing time of the Mists, Abyssal Depths and Ancient Lands, fame, ReSpec, silver, faction points, standings, the chests that you opened and the estimated value of your loot, also per hour and on the Black Market, and of what the whole party took
- Market prices page in the desktop app: browse the menu of the game's market, or search an item, and see what it costs in each city and on the Black Market, and how old each price is
- Damage meter in the desktop app: damage, healing, DPS and HPS of you and everyone in your party, with a summary to paste in the chat
- Party page in the desktop app: the equipment and average item power of each member of your party, and the spells they chose, with a warning for item power outside your limits
- Item names in loot events
- Notice of new versions in the desktop app, which can be turned off in Settings
- Debugging in the desktop app and in the terminal: the names of the game events that Albion Lens uses, never what they carry


## Installation

### Windows

1. Open the installer. If "Windows protected your PC" appears, choose **More info**, then **Run anyway**
2. Open **Albion Lens** from the Start menu and accept the administrator request

### macOS

It needs macOS 13 or later.

1. Open the installer. macOS blocks it the first time: choose **Open Anyway** in **System Settings > Privacy & Security**. On macOS 14 or older, right-click the file and choose **Open** instead
2. Open **AlbionLens** from the Applications folder

If capture fails, restart the Mac. To uninstall, run `sudo "/Library/Application Support/AlbionLens/uninstall.sh"`.

### Linux

Install the file you downloaded, then open **Albion Lens** from the applications menu:

```bash
# Ubuntu / Debian
sudo apt install ./albion-lens_linux_amd64.deb

# Fedora / RHEL
sudo dnf install ./albion-lens_linux_amd64.rpm

# openSUSE
sudo zypper install --allow-unsigned-rpm ./albion-lens_linux_amd64.rpm

# Arch / CachyOS
sudo pacman -U ./albion-lens_linux_amd64.pkg.tar.zst
```

On ARM64, use the name of the file you downloaded. The desktop app needs Ubuntu 24.04+, Debian 13+ or another system with GTK 4 and WebKitGTK 6.0. On older systems, only the terminal version works.

On other distributions, use the terminal version for [Intel/AMD](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_amd64) or [ARM64](https://github.com/cantalupo555/albion-lens/releases/latest/download/albion-lens_linux_arm64):

```bash
chmod +x albion-lens_linux_amd64
sudo setcap cap_net_raw+ep albion-lens_linux_amd64
./albion-lens_linux_amd64
```


## Terminal version

After installing, run `albion-lens` in a terminal. The most useful options:

| Option | What it does |
|--------|--------------|
| `-gui` | Opens the desktop app |
| `-list` | Lists the network devices |
| `-device <name>` | Captures on one device instead of all |
| `-items <folder>` | Folder of the game, when it is not found by itself. Item names, dungeon tiers and levels, and maps come from it |
| `-debug` | Shows the names of the game events that Albion Lens uses, to find out why something is not working |

Run `albion-lens -help` to see all of them.


## Building

See [BUILD.md](BUILD.md).


## References

- [Photon Engine](https://www.photonengine.com/) - The networking middleware used by Albion Online
- [ao-loot-logger](https://github.com/matheussampaio/ao-loot-logger) - Primary inspiration for Photon parsing
- [AlbionOnline-StatisticsAnalysis](https://github.com/Triky313/AlbionOnline-StatisticsAnalysis) - Reference for some features


## Is it allowed?

Albion Lens only reads, on your computer, the network traffic of the game and the files of its installation. The technical lead of Albion Online [wrote about reading the traffic](https://forum.albiononline.com/index.php/Thread/51604-Is-it-allowed-to-scan-your-internet-trafic-and-pick-up-logs/?postID=512670#post512670): "As long as you just look and analyze we are ok with it."

- It does not change the game, its files or its traffic
- It does not play for you: no bots, macros or automatic actions
- It has no radar: it never shows where players, mobs or resources are
- It has no overlay: everything is in its own window
- It uses the internet only to get item pictures from the official Albion Online server, to look for new versions on GitHub, to get the gold price from the [Albion Online Data Project](https://www.albion-online-data.com/), which can be turned off, and to get the prices of the items that you open in the Market prices page from the same project

Sandbox Interactive also has [rules about third-party software](https://forum.albiononline.com/index.php/Thread/124819-Regarding-3rd-Party-Software-and-Network-Traffic-aka-do-not-cheat-Update-16-45-U/), and changes that break them are [never accepted here](CONTRIBUTING.md#fair-play).

Albion Lens is an independent project, not affiliated with Sandbox Interactive.


## License

[GNU GPLv3](LICENSE)
