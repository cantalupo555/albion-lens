# Albion Lens GUI

Desktop frontend for Albion Lens (Wails v3 + SolidJS). A sidebar opens
the pages, and a bar at the top shows the character, server, zone, party and
connection on all of them. The event log, the debug filter and the packet
counters are under Settings, in Diagnostics. The number keys open any page.

The Go service layer lives in `internal/gui` (no Wails imports);
`cmd/gui` is the Wails host and is built only with the `gui` build
tag, so default `go build ./...` is unaffected.

## Prerequisites

- Go (see `go.mod`), Node 22.22.2+, 24.15+ or 26+, pnpm, `wails3` CLI in the go.mod version (from this repository, `go install "github.com/wailsapp/wails/v3/cmd/wails3@$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"`)
- Linux build dependencies: the GTK4/WebKitGTK 6.0 development
  packages, e.g. on Ubuntu 24.04+ / Debian 13+ (the floor for this
  stack, per the nfpm manifest); `libcap2-bin` provides `setcap` for
  the capability grant below:

  ```sh
  sudo apt-get install libgtk-4-dev libwebkitgtk-6.0-dev libcap2-bin
  ```

## New versions

When it opens, the app asks GitHub for the newest release and shows a notice
that opens its page (`internal/update`). Only builds stamped with
`-X main.appVersion=<version>`, such as the releases, do it. The others show
"Dev build" where the version would be.

## Silver in dollars

The app tells what silver would cost in the shop, such as what the character has or
what a dungeon or gathering gave, by the price of 30 days of Premium: `premiumUSD` in `internal/gui/dollars.go`, which has to
be changed by hand when the shop does. The gold that Premium costs comes from the
installed game. The gold price comes from the game, when the player opens the gold
market or the Premium window, and from the Albion Online Data Project once an hour
(`internal/gold`), unless the user turns it off in Settings.

## Build and run

From the repository root:

```sh
# Default task build (frontend + embedded assets + gui-tagged binary -> cmd/gui/bin/albion-lens-gui)
(cd cmd/gui && wails3 build -tags gui)
```

Or manually, from the repository root (frontend first, then the tagged Go build):

```sh
pnpm --dir cmd/gui/frontend install
pnpm --dir cmd/gui/frontend run build
go build -tags gui -o /tmp/albion-lens-gui ./cmd/gui
```

Capture needs a capability grant on the built binary (repeat after
every rebuild, since the file capability does not survive replacing
the binary), with the path matching the build flavor:

```sh
sudo setcap cap_net_raw+ep cmd/gui/bin/albion-lens-gui   # task build
sudo setcap cap_net_raw+ep /tmp/albion-lens-gui          # manual build
```

Without it, capture fails to open any device and the app exits with
a fatal log naming each failed device before the window opens;
grant the capability (or run with sudo) and retry. Packaged installs
apply this grant at install time (see the nfpm postinstall script under
`packaging/nfpm/scripts/`), and it is reapplied on every package
upgrade. Release builds publish the GUI alongside the TUI from one tag:
Linux `.deb`/`.rpm`/`.pkg.tar.zst` that carry both programs (`packaging/nfpm/`), a Windows zip
with both, each with a `requireAdministrator` manifest (see `packaging/windows/` in the
repository root), and a macOS `.pkg` and zip with the TUI, the unsigned `AlbionLens.app` and the
one-time `install-access-bpf.sh` setup, which the `.pkg` runs by itself — log out/in or reboot afterwards
if capture still fails (see `packaging/macos/`).

## Flags

`albion-lens -gui` opens this program and passes the other flags on.
Mirrors the TUI flags: `-list` (devices, exits before the GUI),
`-device`, `-debug`, `-items` (folder of the game; by default it is found by itself, and the
Settings view can choose it).

On Windows the program has no console window. Started from a terminal, it
prints there. Started with no output at all, as from the Explorer, it
shows errors in a dialog.

## Development checks

```sh
pnpm --dir cmd/gui/frontend run test        # Vitest suite (store/format/api/wire/Dashboard/App tests)
pnpm --dir cmd/gui/frontend run lint        # Biome check
pnpm --dir cmd/gui/frontend run typecheck   # tsc --noEmit
pnpm --dir cmd/gui/frontend run build       # creates frontend/dist for the gui embed
go test -tags gui ./cmd/gui ./internal/gui  # Go tests (cmd/gui host wiring + internal/gui service)
go mod tidy                                 # plain tidy keeps the gui-tagged wails dep
```
