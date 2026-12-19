# Skein LAN Release / OTA Portal (`nginx:alpine`)

Lightweight, zero-telemetry static web portal for downloading Skein releases across **Android, Windows, macOS, iOS, and Linux** on your LAN—physically isolated from `~/.skein` (which holds `daemon.json`, TLS keys, and relay secrets).

## Layout on the Linux Host (`~/skein-ota/`)

```text
~/skein-ota/
├── docker-compose.yml   # nginx:alpine serving ./www on :8091 (configurable via SKEIN_OTA_PORT)
├── nginx.conf           # MIME types (.apk/.exe/.zip/.tar.gz/.dmg/.ipa/.plist) & cache headers
└── www/
    ├── index.html       # Responsive multi-platform download page with OS auto-detection
    ├── version.json     # Machine-readable multi-platform release manifest + history
    ├── latest.apk       # Floating symlink to latest Android Release APK
    ├── latest-windows-setup.exe
    ├── latest-windows.zip
    ├── latest-macos-arm64.dmg
    ├── latest-macos-arm64.tar.gz
    ├── latest-linux-amd64.tar.gz
    └── releases/        # Versioned immutable release artifacts (retains recent history)
```

## One-Click Publish from Windows

```powershell
# Standalone sync of already-built updates (~/.skein/updates + dist/skein-setup-*.exe)
.\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9

# Full multi-platform build + skeind in-app OTA + LAN Web OTA portal in one command
.\scripts\publish-all-updates.ps1 -RemoteTarget lcg@192.168.31.9

# Attach or update an iOS TestFlight / IPA / OTA link
.\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9 -IosUrl "https://testflight.apple.com/join/XXXXXX"
```

## Manual Container Control on the Linux Host

```bash
cd ~/skein-ota
docker compose up -d
docker compose logs -f skein-ota
```
