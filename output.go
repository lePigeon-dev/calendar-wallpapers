package main

import (
	"os"
	"path/filepath"
	"strings"
)

// Ready wallpapers are kept in this folder inside the user's Pictures folder.
var defaultOutput = filepath.Join("CalendarWallpapers", "ReadyWallpapers")

// Folder names used by earlier versions.
var olderOutputs = []string{filepath.Join("Tapety z kalendarzem", "Gotowe tapety"), "Calendar Wallpapers"}

// moveOutput moves wallpapers from the folder of an earlier version to the
// current one. It reports whether the folder used by the slideshow has changed.
func moveOutput(pictures string, u *userSettings) bool {
	for _, old := range olderOutputs {
		if !strings.EqualFold(filepath.Clean(u.Output), old) {
			continue
		}
		u.Output = defaultOutput
		from, to := filepath.Join(pictures, old), filepath.Join(pictures, defaultOutput)
		if _, err := os.Stat(from); err != nil {
			return false
		}
		_ = os.MkdirAll(filepath.Dir(to), 0o755)
		if os.Rename(from, to) != nil { // in use, or the new folder already exists
			_ = os.MkdirAll(to, 0o755)
			files, _ := os.ReadDir(from)
			for _, f := range files {
				if p := filepath.Join(from, f.Name()); !f.IsDir() && isOurFile(p) {
					_ = os.Rename(p, filepath.Join(to, f.Name()))
				}
			}
			_ = os.Remove(from) // only works if empty
		}
		if d := filepath.Dir(from); d != filepath.Clean(pictures) {
			_ = os.Remove(d) // only works if empty
		}
		return true
	}
	return false
}
