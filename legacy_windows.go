package main

import (
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/registry"
)

const legacyName = "Tapety z kalendarzem"

var legacyWindows = []string{"TapetyZKalendarzemOkno2", "TapetyZKalendarzemOkno3", "TapetyZKalendarzemOkno4"}

// migrateLegacy takes over from versions 1-4: closes them, imports their
// settings and removes their startup entry, task and program folder.
// Wallpapers stay where they are, because the slideshow points to them.
func migrateLegacy(p appPaths) bool {
	dir := filepath.Join(filepath.Dir(p.programDir), legacyMarker)
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	quitOthers(legacyWindows)
	release, ok := lockNamed(`Local\`+legacyMarker, 60_000)
	if !ok {
		return false // still working; the next start will try again
	}
	defer release()

	migrated := false
	if _, err := os.Stat(p.settingsFile); os.IsNotExist(err) {
		data, err := os.ReadFile(filepath.Join(dir, "ustawienia.json"))
		if err == nil {
			var u userSettings
			if u, err = convertLegacySettings(data); err == nil {
				err = writeJSON(p.settingsFile, u)
			}
			if err != nil {
				writeLog(p, "importing old settings: "+err.Error())
				return false
			}
			migrated = true
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(legacyMarker)
		k.Close()
	}
	_ = registry.DeleteKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+legacyMarker)
	if err := deleteTask(legacyName); err != nil {
		writeLog(p, "removing the old task: "+err.Error())
	}
	for i := 0; i < 10 && os.RemoveAll(dir) != nil; i++ { // its program may still be closing
		time.Sleep(300 * time.Millisecond)
	}
	return migrated
}
