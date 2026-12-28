package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ---------- new versions ----------

var update struct { // used by the window thread only
	found     *release
	working   bool   // checking or downloading
	failed    string // version that could not be installed automatically
	status    string
	nextCheck time.Time
}

// updateMessage carries results from background goroutines to the window thread.
var updateMessage = make(chan func(), 8)

func onWindowThread(f func()) {
	updateMessage <- f
	postMsg.Call(mainWindow, msgCall, 0, 0)
}

// checkForUpdate asks GitHub for the latest release. Nothing about the user or
// the computer is sent.
func checkForUpdate() {
	if update.working {
		return
	}
	update.working = true
	update.nextCheck = time.Now().Add(24 * time.Hour)
	setUpdateStatus(tr("Sprawdzam…", "Checking…"))
	go func() {
		r, err := newerRelease(latestReleaseURL)
		onWindowThread(func() {
			update.working = false
			switch {
			case err != nil:
				update.nextCheck = time.Now().Add(time.Hour)
				setUpdateStatus(tr("Nie udało się sprawdzić. Program spróbuje później.", "Could not check. The program will try again later."))
			case r == nil:
				update.found = nil
				setUpdateStatus(tr("Masz najnowszą wersję.", "You have the latest version."))
			default:
				update.found = r
				setUpdateStatus(newVersionText())
				if settings.LastNotice != r.Version && !settings.AutoUpdate {
					settings.LastNotice = r.Version
					saveSettings()
					showBalloon(newVersionText())
				}
			}
			tickUpdate()
		})
	}()
}

func newVersionText() string {
	if update.found == nil {
		return ""
	}
	return fmt.Sprintf(tr("Dostępna nowa wersja %s", "New version %s available"), update.found.Version)
}

func setUpdateStatus(t string) {
	update.status = t
	refreshWindow()
}

// tickUpdate runs every minute. Automatic installation waits until the window is
// closed and no wallpapers are being created.
func tickUpdate() {
	if settings.CheckUpdates && time.Now().After(update.nextCheck) {
		checkForUpdate()
		return
	}
	if visible, _, _ := user32.NewProc("IsWindowVisible").Call(mainWindow); visible == 0 && settings.CheckUpdates && settings.AutoUpdate &&
		update.found != nil && update.failed != update.found.Version && !busy {
		installUpdate(true)
	}
}

func askForUpdate() {
	if update.found == nil || update.working {
		return
	}
	if showMessage(fmt.Sprintf(tr("Pobrać wersję %s i od razu ją uruchomić?\n\nUstawienia i tapety zostaną zachowane.", "Download version %s and start it right away?\n\nYour settings and wallpapers will be kept."), update.found.Version),
		windows.MB_OKCANCEL|windows.MB_ICONQUESTION) == 1 {
		installUpdate(false)
	}
}

// installUpdate downloads the new version and starts it. The new version closes
// this one and replaces the installed copy.
func installUpdate(silent bool) {
	if update.working {
		return
	}
	r := update.found
	update.working = true
	setUpdateStatus(tr("Pobieram nową wersję…", "Downloading the new version…"))
	go func() {
		path := filepath.Join(updateDir(paths), "CalendarWallpapers-"+r.Version+".exe")
		err := downloadUpdate(r, path)
		if err == nil {
			var arg []string
			if silent {
				arg = []string{"--tray"}
			}
			err = exec.Command(path, arg...).Start()
		}
		onWindowThread(func() {
			update.working = false
			if err == nil {
				setUpdateStatus(tr("Uruchamiam nową wersję…", "Starting the new version…"))
				return
			}
			update.failed = r.Version
			writeLog(paths, "update: "+err.Error())
			setUpdateStatus(newVersionText())
			if !silent {
				showMessage(tr("Nie udało się pobrać nowej wersji:\n", "Could not download the new version:\n")+err.Error(), windows.MB_ICONERROR)
			}
		})
	}()
}

func updateDir(s appPaths) string { return filepath.Join(s.programDir, "update") }

// cleanUpdateDir removes downloaded versions that are already installed.
func cleanUpdateDir(s appPaths) {
	files, _ := os.ReadDir(updateDir(s))
	for _, f := range files {
		os.Remove(filepath.Join(updateDir(s), f.Name())) // a running program stays
	}
	os.Remove(updateDir(s))
}

// ---------- several versions on one computer ----------

// startNewerInstalled starts the installed copy if it is newer than this file,
// for example when the user opens an old file from the Desktop.
func startNewerInstalled(s appPaths) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("DisplayVersion")
	if err != nil || versionNumber(v) <= versionNumber(appVersion) || !fileExists(s.exe) || isInstalledCopy(s) {
		return false
	}
	return exec.Command(s.exe, os.Args[1:]...).Start() == nil
}

func isInstalledCopy(s appPaths) bool {
	self, err := os.Executable()
	return err == nil && strings.EqualFold(filepath.Clean(self), filepath.Clean(s.exe))
}

func isSameProgram(s appPaths) bool {
	self, err := os.Executable()
	if err != nil {
		return true
	}
	a, err1 := os.ReadFile(self)
	b, err2 := os.ReadFile(s.exe)
	return err1 != nil || err2 != nil || bytes.Equal(a, b)
}

// useRunning shows the window of the program if it is already running. An older
// version, or another build of the same one, is closed and replaced.
func useRunning(s appPaths, class uintptr, hidden bool) bool {
	find := func() uintptr {
		h, _, _ := user32.NewProc("FindWindowW").Call(class, 0)
		return h
	}
	h := find()
	if h == 0 {
		return false
	}
	var version uintptr
	user32.NewProc("SendMessageTimeoutW").Call(h, msgVersion, 0, 0, 2, 5000, uintptr(unsafe.Pointer(&version))) // SMTO_ABORTIFHUNG
	own := versionNumber(appVersion)
	if int(version) < own || int(version) == own && !hidden && fileExists(s.exe) && !isSameProgram(s) {
		postMsg.Call(h, msgQuit, 0, 0) // it finishes creating wallpapers first
		for i := 0; i < 1200; i++ {
			if h = find(); h == 0 {
				return false
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !hidden {
		user32.NewProc("AllowSetForegroundWindow").Call(0xFFFFFFFF)
		postMsg.Call(h, msgShow, 0, 0)
	}
	return true
}
