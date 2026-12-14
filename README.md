# Split Route

A Windows app that sends each program, or each website, through the network adapter you choose: for example Microsoft Edge or youtube.com through a USB Wi-Fi adapter, and everything else through the laptop's built-in card.

Developer: Thisara Sandeepa.

## Status (0.4.0 preview)

| Part | State |
|------|-------|
| Network: adapters (built-in / USB), Wi-Fi name, signal, IP, gateway, DNS, live speed, default internet, name a network | Works on the developer's PC |
| Apps: installed + running programs with icons; assign each to an adapter | Works; routing new |
| Websites: domains or presets (YouTube, Facebook, Instagram, WhatsApp, TikTok, Netflix) to an adapter | New, untested |
| Routing engine: WinDivert reflects new outbound TCP of routed programs (and ports 80/443 when website rules exist) into a local proxy; the proxy reads SNI / Host and connects from the chosen adapter's IPv4 address | New, untested |
| Speed limits: download / upload limit (Mbps) per program or website, shared by all its connections | New, untested |
| Activity: live routed connections per network | New, untested |
| In-app updates: checks GitHub releases (build-N) at start and every 6 h; "Update now" downloads SplitRoute.exe, checks its SHA-256, swaps it with the running exe and restarts | New, untested |
| Settings: routing on/off, normal-internet adapter (interface metrics), block when the adapter is gone, start with Windows (scheduled task), start minimized | New, untested |

Rule priority: **website rule → app rule → normal internet**. Local-network addresses are never rerouted. QUIC (UDP 443) is blocked for routed traffic, and for everything while website rules exist, so browsers use TCP. Split Route runs as administrator (WinDivert needs it). Routing works while the app is open.

## Build

GitHub Actions builds every push to `main` on a Windows runner and publishes a `build-N` pre-release with `SplitRoute.exe`.

Locally on Windows (Go and the Wails v2 CLI installed):

```
go mod tidy
wails build -platform windows/amd64
```

The UI is plain HTML/CSS/JS in `frontend/dist` (no npm step). Go code that talks to Windows is in `internal/`.

WinDivert 2.2.2 (basil00, LGPL-3.0) is downloaded by the workflow and embedded; Split Route writes it to `%LOCALAPPDATA%\SplitRoute\windivert` and loads it at run time.
