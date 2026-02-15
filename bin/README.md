# Binaries Directory

Place the following Windows executables in this directory for the VPN client to work:

| File | Description | Where to get it |
|------|-------------|-----------------|
| **openvpn.exe** | OpenVPN 2.x CLI for Windows | [OpenVPN Community](https://openvpn.net/community-downloads/) – install and copy from `C:\Program Files\OpenVPN\bin\openvpn.exe` |
| **tun2socks.exe** | tun2socks (optional, for proxy mode) | [badvpn](https://github.com/ambrop72/badvpn/wiki/Tun2socks) or [xairy/outline-go-tun2socks](https://github.com/Jigsaw-Code/outline-go-tun2socks) build |
| **tapinstaller.exe** | TAP-Windows driver installer (optional) | Often bundled with OpenVPN installer; or [OpenVPN TAP driver](https://build.openvpn.net/downloads/releases/) |

## Notes

- **openvpn.exe** is required for both System and Proxy modes.
- **tun2socks.exe** is optional; proxy mode will still run OpenVPN without redirect-gateway. A local SOCKS5 server on `127.0.0.1:1080` can be provided separately.
- **tapinstaller.exe** is optional; if the TAP-Windows adapter is already installed (e.g. via OpenVPN installer), the app will work without it.

## Build / Run

When building the VPN client with Wails, the final `.exe` and this `bin` folder should sit next to each other (e.g. both in the same directory or `bin` next to the executable). The app resolves the binary directory relative to the executable.
