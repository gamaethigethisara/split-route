# Split Route

A Windows app that sends each program, or each website, through the network adapter you choose: for example Microsoft Edge or youtube.com through a USB Wi-Fi adapter, and everything else through the laptop's built-in card.

Developer: Thisara Sandeepa.

## Status

| Part | State |
|------|-------|
| Network screen: adapters (built-in / USB), Wi-Fi name, signal, IP, gateway, DNS, live speed, default internet | Done, not yet tried on a real PC |
| Apps screen: installed + running programs with icons, assign each to an adapter (saved in %APPDATA%\\SplitRoute\\config.json) | Done, routing not yet applied |
| Name a network (e.g. "S50 router") | Done |
| Websites screen: assign a domain (with presets such as YouTube) to an adapter | Planned |
| Routing engine: WinDivert redirect into a local proxy bound to the chosen adapter | Planned |
| Activity, Settings (start with Windows, tray) | Planned |

Rule priority when routing is added: **website rule → app rule → default connection**.

## Build

GitHub Actions builds every push to `main` on a Windows runner and publishes a `build-N` pre-release with `SplitRoute.exe`.

Locally on Windows (Go and the Wails v2 CLI installed):

```
go mod tidy
wails build -platform windows/amd64
```

The UI is plain HTML/CSS/JS in `frontend/dist` (no npm step). Go code that talks to Windows is in `internal/`.
