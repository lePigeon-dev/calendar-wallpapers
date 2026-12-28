# Calendar Wallpapers

A small Windows program that draws a calendar on copies of your photos, so you can use them as a desktop slideshow. When the month changes, the wallpapers are refreshed automatically. Your original photos are never modified.

![Main window, light theme](docs/app-light.png)

![Main window, dark theme](docs/app-dark.png)

| Default look | Your own colors, side by side |
| --- | --- |
| ![Wallpaper with three months stacked](docs/wallpaper-1.jpg) | ![Wallpaper with four months in a row](docs/wallpaper-2.jpg) |

## Features

- Any number of months back and ahead, stacked, side by side, or dragged anywhere on a grid
- Size from 50% to 200%, week starting on Monday or Sunday
- Optional frames around the day numbers: squares, rounded, circles or a grid
- Separate background color and transparency for every month
- Digits switch between light and dark depending on the photo behind them
- Several photo folders at once, including subfolders
- Checks for new photos and month changes at startup and every chosen number of minutes
- Removes its own outdated copies
- Runs in the background with an optional icon near the clock
- Light, dark and system theme; window and calendars in English or Polish
- One `.exe`, no installer, no administrator rights, no network connections

Supported photos: JPG, PNG, BMP, GIF, WebP, TIFF. HEIC is not supported.

## Getting started

1. Download the `.exe` from the **Releases** page and run it. The file is not signed, so Windows may show a warning: choose **More info**, then **Run anyway**.
2. Click **Add folder** and choose a folder with photos.
3. Set the calendar look and click **Create wallpapers**.
4. Click **Set up slideshow**. In Windows settings choose **Slideshow**, pick the folder shown by the program, and set the fit to **Fill**. The steps stay on screen while you do it.

You only do this once.

## Good to know

- Each photo is scaled to your main screen before the calendar is drawn, so the digits stay sharp. On a second screen with a different resolution Windows scales the picture, and the calendar may look softer.
- Wallpapers are saved as PNG, because Windows compresses JPEG wallpapers again. Expect about 1 to 4 MB per photo at 1920×1080.
- After a month change, the wallpaper on screen may show the old calendar until the next slide.

### What the program changes in Windows

| What | Where |
| --- | --- |
| Program copy, settings, log | `%LOCALAPPDATA%\CalendarWallpapers` |
| Ready wallpapers | `CalendarWallpapers\ReadyWallpapers` in your **Pictures** folder |
| Startup entry | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` |
| Periodic check | a Task Scheduler task named `Calendar Wallpapers` |

To turn everything off, uninstall **Calendar Wallpapers** in Windows settings, in the list of installed apps. This removes the startup entry and the task. The files in the two folders stay, and you can delete them by hand.

## Building from source

You need [Go](https://go.dev/dl/) 1.26 or newer.

```sh
go test ./...
go build -trimpath -ldflags "-H windowsgui -s -w" -o CalendarWallpapers.exe .
```

On Linux or macOS put `GOOS=windows GOARCH=amd64` before `go build`.

The icon, manifest and version number are in `resources/` and are already compiled into `resources_windows_amd64.syso`. After changing them, rebuild that file with MinGW:

```sh
cd resources
windres app.rc -O coff -o ../resources_windows_amd64.syso
```

To publish a release, push a tag such as `v1.6.0`. GitHub Actions builds the program and attaches it to the release.

### Code overview

| File | Contents |
| --- | --- |
| `main.go` | settings, finding photos, creating and cleaning up copies |
| `output.go` | folder for ready wallpapers |
| `render.go` | reading and scaling photos, drawing the calendar, saving PNG |
| `layout.go` | calendar layout and styles |
| `language.go` | languages |
| `window_windows.go`, `controls_windows.go`, `preview_windows.go`, `help_windows.go` | window, controls, preview and slideshow instructions |
| `tray_windows.go`, `system_windows.go` | tray icon, startup, Task Scheduler |
| `legacy.go`, `legacy_windows.go` | moving settings from versions 1–4, which had a Polish name |

The drawing part also runs on Linux and macOS, which helps with testing:

```sh
go run . --test "photos" "output" 1920x1080 2026-12-28 '{"MonthsBack":1,"MonthsAhead":2,"Mode":"side","Scale":100}' en
```

## Author

[lepigeon-dev](https://github.com/lepigeon-dev)

## License

See [LICENSE.txt](LICENSE.txt).

## Third-party components

- [Inter](https://github.com/rsms/inter) font, [SIL Open Font License 1.1](fonts/OFL.txt)
- Go standard library and `golang.org/x` packages, [BSD 3-Clause](third_party/Go-BSD-3-Clause.txt)
