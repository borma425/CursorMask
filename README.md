# Cursor++ Setup

A desktop installer and model gateway manager for Cursor++. It detects existing Cursor and Node.js installations, checks compatibility, and imports model catalogs from providers you connect with your own API keys.

## Download

Download the build for your computer from [Releases](https://github.com/borma425/CCursor/releases/latest).

| Platform | File |
| --- | --- |
| Windows x64 | `CCursor-Setup-x64.exe` |
| Windows ARM64 | `CCursor-Setup-arm64.exe` |
| Linux x64 | `CCursor-Setup-Linux-x64` |

Keep the executable in a directory you can write to, such as Documents. On Linux, make it executable with `chmod +x CCursor-Setup-Linux-x64`. The Linux window uses system Python 3 with GObject, GTK 4, and WebKitGTK 6.0.

Open Setup and let it scan your computer. If anything is missing, choose **Install missing components**. Setup retrieves Cursor and Node.js from their official download services and automatically fetches its pinned Cursor++ package from npm when needed.

See the [Windows installation and testing guide](Windows-Installation-Guide.md) for the first install, provider setup, and troubleshooting. Enter your own provider key under **Gateways → Add gateway**.

## Build and release

Build from `Windows-Setup` on a system with Go 1.22 or later. The build script creates all three platform executables and links them to the specified GitHub release channel.

```sh
cd Windows-Setup
go test ./...
./build-release.sh 1.1.3 borma425/CCursor
```

Attach the executables from `release/` to the matching version tag on GitHub. Preserve their file names. The app's update checker reads public GitHub release metadata. For a private repository, members can download releases from GitHub after signing in.

## Upstream and fonts

Setup uses the published `@cometix/ccursor` installer from [CometixSpace/CCursor](https://github.com/CometixSpace/CCursor), which is licensed under AGPL-3.0. Font license notices are included in [Windows-Setup/ui/fonts](Windows-Setup/ui/fonts).
