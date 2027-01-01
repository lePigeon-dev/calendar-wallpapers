# Calendar Wallpapers

A small Windows program that draws a calendar on copies of your photos, so you can use them as a desktop slideshow. When the month or day changes, the wallpapers and the desktop are refreshed automatically. Your original photos are never modified.

![Layout page, light theme](docs/app-light.png)

![Layout page, dark theme](docs/app-dark.png)

![Holidays, today and week numbers](docs/holidays-and-today.png)

![Text settings](docs/text.png)

| Default look | Your own colors, side by side |
| --- | --- |
| ![Wallpaper with three months stacked](docs/wallpaper-1.jpg) | ![Wallpaper with four months in a row](docs/wallpaper-2.jpg) |

## Features

- Any number of months back and ahead, stacked, side by side, or dragged anywhere on a grid
- Size from 50% to 200%, week starting on any day
- Month names, weekdays and digits in 19 languages, the same as the window
- Official holidays of 246 countries until 2040, with a searchable country list and your own color
- Today in bold or on a colored background, optional week numbers
- Five fonts, text size from 50% to 200%, custom colors for text, Sundays and holidays
- Text outline: automatic, or with your own color and strength
- Optional frames around the day numbers: squares, rounded, circles or a grid
- Background color and transparency, for all months or for a selected one
- Automatic text colors that turn light or dark depending on the photo, the same in all months; custom colors are used exactly as chosen
- Several photo folders at once, including subfolders
- Checks for new photos and a new date when it starts, after midnight, after waking from sleep and every chosen number of minutes
- Shows the current date on the desktop right away, without waiting for the next slide
- Live preview of the whole screen and a close-up of one month
- Removes its own outdated copies
- Runs in the background with an optional icon near the clock
- Optional separate wallpapers for monitors with different resolutions
- Tells you about new versions and can install them, also automatically
- Light, dark and system theme
- One `.exe`, no installer, no administrator rights

Supported photos: JPG, PNG, BMP, GIF, WebP, TIFF and HEIC (iPhone).

## Getting started

1. Download the `.exe` from the **Releases** page and run it. The file is not signed, so Windows may show a warning: choose **More info**, then **Run anyway**.
2. Click **Add folder** and choose a folder with photos.
3. Set the calendar look on the next pages and click **Create wallpapers**.
4. Click **Set up slideshow**. In Windows settings choose **Slideshow**, pick the folder shown by the program, and set the fit to **Fill**. The steps stay on screen while you do it.

You only do this once.

## Good to know

- Each photo is scaled to your main screen before the calendar is drawn, so the digits stay sharp. If your monitors have different resolutions, turn on **Monitors › Separate wallpapers for each resolution**. Windows has one slideshow folder for all monitors, so the program then changes the photos itself and must stay running. Extra copies are made only for resolutions that differ. They are deleted when you turn the option off, or 30 days after a monitor was last connected.
- Ready wallpapers are saved as PNG, because Windows compresses JPEG wallpapers again. Expect about 1 to 4 MB per photo at 1920×1080.
- Photos are read one at a time and the memory is released right away. Creating wallpapers usually takes up to about 100 MB, or more for very large or progressive JPEG photos.
- With today highlighted, all wallpapers are created again once a day.
- Week numbers follow ISO 8601 when the week starts on Monday, and otherwise the US system, where week 1 is the one with January 1.
- The holiday country follows the region set in Windows if the chosen language is used there. Holidays are calculated in advance: those that depend on the moon or on government decisions may move by a day or more, and regional ones are not included.
- When the date or the look changes, the program moves the Windows slideshow to the next photo, on one monitor after another, because Windows would otherwise keep showing the old picture until the next slide. If you use one ready wallpaper without a slideshow, it stays and only its calendar is renewed. Other wallpapers are never touched.
- The date can change on the desktop up to a minute after midnight, plus the time needed to create the wallpapers. For this the program must be running, for example near the clock.

### Network connections

The program connects only to GitHub, to check once a day for a new version and to download it, if you agree or have turned on automatic installation. Nothing about you or your photos is sent. A downloaded version is started only if its SHA-256 checksum matches the one published by GitHub. You can turn the check off on the **Program** page.

### What the program changes in Windows

| What | Where |
| --- | --- |
| Program copy, settings, log | `%LOCALAPPDATA%\CalendarWallpapers` |
| Ready wallpapers | `CalendarWallpapers\ReadyWallpapers` in your **Pictures** folder, plus folders such as `ReadyWallpapers 2560x1440` for other monitors |
| Startup entry | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` |
| Periodic check | a Task Scheduler task named `Calendar Wallpapers` |
| Entry on the list of installed apps | `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\CalendarWallpapers` |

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

To publish a release, push a tag such as `v1.8.2`. GitHub Actions builds the program and attaches it to the release. The version number is in `update.go` and `resources/app.rc`. The program finds a new version only if the release has a tag like `v1.8.2` and an attached file whose name starts with `CalendarWallpapers` and ends with `.exe`.

### Code overview

| File | Contents |
| --- | --- |
| `main.go` | settings, finding photos, creating and cleaning up copies |
| `fonts.go` | bundled fonts |
| `output.go` | folder for ready wallpapers |
| `render.go`, `scale.go`, `photo_color.go` | reading and scaling photos, saving PNG |
| `render_month.go` | drawing one month |
| `calendar_data.go`, `data/` | names of months and days, countries, holidays |
| `screens.go`, `monitors_windows.go` | wallpapers for several resolutions |
| `desktop_windows.go` | refreshing the picture on the desktop |
| `update.go`, `update_windows.go` | new versions |
| `layout.go` | calendar layout and styles |
| `language.go`, `translations/` | languages of the window |
| `window_windows.go`, `pages_windows.go`, `builder_windows.go` | main window, contents of its pages, creating controls |
| `controls_windows.go`, `preview_windows.go`, `countries_windows.go`, `text_fit_windows.go` | custom controls, preview, country list, fitting texts |
| `popup_windows.go`, `language_windows.go`, `help_windows.go` | small windows: first language choice, slideshow instructions |
| `tools/` | Python scripts that generated `data/` and the reduced fonts; not needed for building |
| `tray_windows.go`, `system_windows.go` | tray icon, startup, Task Scheduler |
| `legacy.go`, `legacy_windows.go` | moving settings from versions 1–4, which had a Polish name |

The drawing part also runs on Linux and macOS, which helps with testing:

```sh
go run . --test "photos" "output" 1920x1080 2026-12-28 '{"MonthsBack":1,"MonthsAhead":2,"Mode":"side","Scale":100}' en
```

### Adding or correcting a translation

Each file in `translations/` maps the English texts to one language. The translations other than Polish were not checked by native speakers, so corrections are welcome. `go test` reports missing texts and wrong placeholders. To add a language, create a new file and add one line to `languages` in `language.go`.

## Author

[lepigeon-dev](https://github.com/lepigeon-dev)

## License

See [LICENSE.txt](LICENSE.txt).

## Third-party components

- Fonts under the SIL Open Font License 1.1: [Inter](fonts/Inter-OFL.txt), [Nunito](fonts/Nunito-OFL.txt), [Bitter](fonts/Bitter-OFL.txt), [Oswald](fonts/Oswald-OFL.txt), [Caveat](fonts/Caveat-OFL.txt) and [Noto](fonts/Noto-OFL.txt) (`Words-*`)
- [h265](https://github.com/gen2brain/h265), HEIC decoder, [MIT](third_party/h265-MIT.txt)
- Holidays generated with [holidays](https://github.com/vacanza/holidays), [MIT](third_party/holidays-MIT.txt)
- Names of months, days and countries from [Unicode CLDR](https://cldr.unicode.org), [Unicode License](third_party/Unicode-CLDR.txt)
- Go standard library and `golang.org/x` packages, [BSD 3-Clause](third_party/Go-BSD-3-Clause.txt)
