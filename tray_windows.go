package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- tray icon and background work ----------

type notifyIcon struct {
	Size                uint32
	Hwnd                uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}

var (
	smallIcon, taskbarCreated uintptr
	trayIconVisible           bool
	balloonShown              bool
	notify                    = shell32.NewProc("Shell_NotifyIconW")
)

func trayIconData() *notifyIcon {
	n := &notifyIcon{Hwnd: mainWindow, ID: 1, Flags: 1 | 2 | 4, Callback: msgTray, Icon: smallIcon}
	n.Size = uint32(unsafe.Sizeof(*n))
	t, _ := windows.UTF16FromString(appName)
	copy(n.Tip[:], t)
	return n
}

func setTrayIcon(on bool) {
	if on == trayIconVisible {
		return
	}
	n := trayIconData()
	if on {
		r, _, _ := notify.Call(0, uintptr(unsafe.Pointer(n))) // NIM_ADD
		trayIconVisible = r != 0
	} else {
		notify.Call(2, uintptr(unsafe.Pointer(n))) // NIM_DELETE
		trayIconVisible = false
	}
}

func showBalloon(text string) {
	if !trayIconVisible {
		return
	}
	n := trayIconData()
	n.Flags = 0x10 // NIF_INFO
	n.InfoFlags = 1
	a, _ := windows.UTF16FromString(text)
	copy(n.Info[:255], a)
	b, _ := windows.UTF16FromString(appName)
	copy(n.InfoTitle[:63], b)
	notify.Call(1, uintptr(unsafe.Pointer(n))) // NIM_MODIFY
}

func showMainWindow() {
	refreshCounter()
	showWindow.Call(mainWindow, 9) // SW_RESTORE
	if previewOutdated {
		loadPreviewPhoto()
	}
	user32.NewProc("SetForegroundWindow").Call(mainWindow)
}

func hideMainWindow() {
	if !busy {
		commitMinutes()
	}
	showWindow.Call(mainWindow, 0)
	if !balloonShown {
		balloonShown = true
		showBalloon(tr("Program działa dalej w tle. Kliknij ikonę, żeby otworzyć okno.", "The program keeps running in the background. Click the icon to open it."))
	}
}

func quit() {
	if busy { // finish creating wallpapers first
		quitWhenDone = true
		showWindow.Call(mainWindow, 0)
		setTrayIcon(false)
		return
	}
	user32.NewProc("DestroyWindow").Call(mainWindow)
}

func setTrayIconSetting(on bool) {
	if !on && showMessage(tr("Ukryć ikonę przy zegarze?\n\nProgram będzie dalej działał w tle. Żeby otworzyć okno, uruchom ponownie plik programu.",
		"Hide the icon near the clock?\n\nThe program will keep running in the background. To open the window, start the program file again."), windows.MB_OKCANCEL|windows.MB_ICONINFORMATION) != 1 {
		return
	}
	settings.TrayIcon = on
	setTrayIcon(on)
	saveSettings()
	refreshWindow()
}

func showTrayMenu() {
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if m == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(m)
	add := func(id uintptr, t string, flags uintptr) { user32.NewProc("AppendMenuW").Call(m, flags, id, u16(t)) }
	muted := uintptr(0)
	if busy {
		muted = 1
	}
	add(1, tr("Otwórz", "Open"), 0)
	add(2, tr("Odśwież tapety teraz", "Refresh wallpapers now"), muted)
	add(3, tr("Ukryj ikonę", "Hide icon"), 0)
	add(0, "", 0x800)
	add(4, tr("Zakończ", "Quit"), 0)
	user32.NewProc("SetMenuDefaultItem").Call(m, 1, 0)
	var p [2]int32
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	user32.NewProc("SetForegroundWindow").Call(mainWindow)
	r, _, _ := user32.NewProc("TrackPopupMenu").Call(m, 0x0100|0x0002, uintptr(p[0]), uintptr(p[1]), 0, mainWindow, 0) // TPM_RETURNCMD
	postMsg.Call(mainWindow, 0, 0, 0)
	switch r {
	case 1:
		showMainWindow()
	case 2:
		createWallpapers()
	case 3:
		setTrayIconSetting(false)
	case 4:
		quit()
	}
}
