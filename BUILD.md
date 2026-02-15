# VPN Client – Build Instructions

## Prerequisites

- **Go 1.21+** – [golang.org/dl](https://go.dev/dl/)
- **Wails v2 CLI** – install with:
  ```bash
  go install github.com/wailsapp/wails/v2/cmd/wails@latest
  ```
  Ensure `$GOPATH/bin` (or `$HOME/go/bin`) is in your `PATH`.
- **Windows** – build is targeted for Windows (TAP, routes, firewall, registry).
- **Binaries** – place `openvpn.exe` (and optionally `tun2socks.exe`, `tapinstaller.exe`) in the `bin/` directory; see [bin/README.md](bin/README.md).

## Build (development)

From the project root (`vpn-client/`):

```bash
# Install Go dependencies
go mod tidy

# Development run (opens window with live reload if frontend changes)
wails dev
```

## Build (production .exe)

```bash
# Production build (embeds UI, outputs to build/bin/)
wails build -clean

# Or build with Go only (no Wails CLI); UI is embedded via go:embed
go build -o vpn-client.exe .
```

The built executable will be at:

- **Wails:** `build/bin/vpn-client.exe`
- **Go only:** `vpn-client.exe` in the current directory.

## Deploy

1. Copy the built `vpn-client.exe` to the target machine.
2. Copy the `bin/` folder (containing `openvpn.exe`, and optionally `tun2socks.exe`, `tapinstaller.exe`) next to `vpn-client.exe`, or ensure the app can find them (see “Binary directory” below).
3. Run **as Administrator** for:
   - TAP driver installation
   - Route changes (system mode)
   - DNS changes
   - Kill switch (firewall rules)

The app will show a warning if it is not running as administrator and can offer to restart with elevation.

## Binary directory

The app looks for `openvpn.exe` (and other binaries) in:

1. The directory of the executable (`vpn-client.exe`) → `bin` subfolder:  
   `path/to/vpn-client.exe` → `path/to/bin/openvpn.exe`
2. If that `bin` folder does not exist, it falls back to the working directory `bin/`.

So either:

- Put `vpn-client.exe` and a `bin` folder (with `openvpn.exe`, etc.) in the same parent folder, or  
- Run from the project root where `bin/` exists.

## Optional: NSIS / installer

To create an installer (e.g. NSIS), point the installer to:

- Application: `build/bin/vpn-client.exe` (or your `vpn-client.exe`)
- Include the `bin/` directory (with `openvpn.exe`, etc.) in the same directory as the exe or under `bin/` next to it.

## Troubleshooting

- **“openvpn not found”** – Ensure `openvpn.exe` is in the `bin/` directory next to the app (or in the path the app uses for binaries).
- **TAP / routes / firewall not working** – Run as Administrator.
- **Wails build fails** – Ensure `wails` CLI is installed and `wails build` is run from the project root where `go.mod` and `main.go` live.
