package main

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// ---------- monitors and new versions ----------

const (
	moreClass  = "CalendarWallpapersMore"
	moreWidth  = 640
	moreHeight = 456
)

var moreWindow uintptr // 0 when closed

var slideIntervals = []int{1, 10, 30, 60, 360, 1440}

func openMore() {
	if moreWindow != 0 {
		showPopup(moreWindow)
		return
	}
	var add popupAdder
	if moreWindow, add = newPopup(moreClass, moreWidth, moreHeight, false); moreWindow == 0 {
		return
	}
	const noPrefix, wide = 0x80, moreWidth - 40
	add(0, "STATIC", tr("Kilka monitorów", "Several monitors"), fontSemibold, noPrefix, 20, 16, wide, 22)
	controls[idMonitorInfo] = add(0, "STATIC", "", fontRegular, noPrefix, 20, 40, wide, 20)
	add.button(idPerMonitor, buttonSpec{buttonKind: kindToggle, isActive: func() bool { return settings.PerMonitor }}, tr("Osobne tapety dla każdej rozdzielczości", "Separate wallpapers for each resolution"), 20, 66, wide, 28)
	add(0, "STATIC", tr("Zmieniaj zdjęcie co", "Change the photo every"), fontRegular, noPrefix, 20, 109, 190, 20)
	for i, t := range []string{"1 min", "10 min", "30 min", "1 h", "6 h", "24 h"} {
		minutes, kind := slideIntervals[i], kindSegmentMiddle
		if i == 0 {
			kind = kindSegmentLeft
		} else if i == len(slideIntervals)-1 {
			kind = kindSegmentRight
		}
		add.button(idSlide0+i, buttonSpec{buttonKind: kind, isActive: func() bool { return settings.SlideMinutes == minutes }}, t, 216+i*67, 104, 67, 30)
	}
	k := add(0, "STATIC", tr("Dodatkowe kopie powstają tylko wtedy, gdy monitory mają różne rozdzielczości. Windows ma jeden folder pokazu slajdów dla wszystkich monitorów, dlatego zdjęcia zmienia wtedy ten program, a nie pokaz slajdów.",
		"Extra copies are made only when the monitors have different resolutions. Windows has one slideshow folder for all monitors, so this program changes the photos then, instead of the slideshow."), fontRegular, noPrefix, 20, 144, wide, 76)
	mutedLabels[k] = true

	add(0, "STATIC", tr("Nowe wersje programu", "New versions"), fontSemibold, noPrefix, 20, 246, wide, 22)
	add.button(idCheckUpdates, buttonSpec{buttonKind: kindToggle, isActive: func() bool { return settings.CheckUpdates }}, tr("Sprawdzaj raz dziennie, czy jest nowa wersja", "Check for a new version once a day"), 20, 272, wide, 28)
	add.button(idAutoUpdate, buttonSpec{buttonKind: kindToggle, isActive: func() bool { return settings.AutoUpdate }}, tr("Instaluj nowe wersje automatycznie", "Install new versions automatically"), 20, 306, wide, 28)
	add(0, "STATIC", fmt.Sprintf(tr("Ta wersja: %s", "This version: %s"), appVersion), fontRegular, noPrefix, 20, 348, 250, 20)
	controls[idUpdateStatus] = add(0, "STATIC", "", fontRegular, noPrefix, 20, 370, 380, 20)
	mutedLabels[controls[idUpdateStatus]] = true
	add.button(idUpdateNow, buttonSpec{buttonKind: kindNormal}, "", moreWidth-20-210, 350, 210, 34)
	labels[idUpdateNow] = func() string {
		if update.found != nil {
			return tr("Pobierz i uruchom", "Download and start")
		}
		return tr("Sprawdź teraz", "Check now")
	}
	add.button(idMoreDone, buttonSpec{buttonKind: kindPrimary}, tr("Gotowe", "Done"), moreWidth-20-130, 406, 130, 34)
	refreshMore()
	showPopup(moreWindow)
}

func refreshMore() {
	if moreWindow == 0 {
		return
	}
	setLabel(idMonitorInfo, fmt.Sprintf(tr("Podłączone teraz: %s", "Connected now: %s"), monitorText()))
	setLabel(idUpdateStatus, update.status)
	setEnabled(idAutoUpdate, settings.CheckUpdates)
	setEnabled(idUpdateNow, !update.working && !busy)
	for i := range slideIntervals {
		setEnabled(idSlide0+i, settings.PerMonitor)
	}
	for id := idPerMonitor; id <= idMoreDone; id++ {
		if id != idMonitorInfo && id != idUpdateStatus {
			invalidate(id)
		}
	}
}

func onMoreCommand(id int) {
	switch id {
	case idPerMonitor:
		togglePerMonitor()
	case idSlide0, idSlide1, idSlide2, idSlide3, idSlide4, idSlide5:
		settings.SlideMinutes = slideIntervals[id-idSlide0]
	case idCheckUpdates:
		settings.CheckUpdates = !settings.CheckUpdates
	case idAutoUpdate:
		settings.AutoUpdate = !settings.AutoUpdate
	case idUpdateNow:
		if update.found != nil {
			askForUpdate()
		} else {
			checkForUpdate()
		}
		return
	case idMoreDone, 2: // 2 = Escape
		closePopup(moreWindow)
		return
	default:
		return
	}
	saveSettings()
	refreshMore()
}

// slidesMarker exists while this program changes wallpapers instead of the
// Windows slideshow.
func slidesMarker() string { return filepath.Join(paths.programDir, "monitors.txt") }

func togglePerMonitor() {
	if busy {
		return
	}
	settings.PerMonitor = !settings.PerMonitor
	saveSettings()
	if settings.PerMonitor {
		if len(currentSizes()) > 1 {
			status(tr("Kliknij „Utwórz tapety”, żeby przygotować tapety dla wszystkich monitorów.", "Click “Create wallpapers” to prepare wallpapers for all monitors."))
		}
		return
	}
	slides.mu.Lock()
	wasActive := slides.active
	slides.active, slides.shown = false, nil
	slides.mu.Unlock()
	_ = os.Remove(slidesMarker())
	if release, ok := lock(0); ok { // free the disk space right away
		for _, s := range paths.extraOutputs() {
			s.remove()
		}
		release()
	}
	refreshCounter()
	if wasActive {
		showMessage(tr("Zdjęcia znowu będzie zmieniać pokaz slajdów Windows. Trzeba go teraz włączyć.", "The Windows slideshow will change the photos again. It has to be turned on now."), windows.MB_ICONINFORMATION)
		openHelp(false)
	}
}

func moreProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		o := newCanvas(pxi(moreWidth), pxi(moreHeight), pal.card)
		drawBox(o, imageRect(20, 232, moreWidth-40, 1), 0, pal.border, pal.border)
		mem, done := memoryDC(w, o)
		defer done()
		blit(w, mem, 0, 0, o.Rect.Dx(), o.Rect.Dy())
		return 1
	case 0x002B, 0x0138: // WM_DRAWITEM, WM_CTLCOLORSTATIC
		return windowProc(h, m, w, l)
	case 0x0111: // WM_COMMAND
		if n := w >> 16 & 0xFFFF; n == 0 || n == 5 {
			onMoreCommand(int(w & 0xFFFF))
		}
		return 0
	case 0x0010: // WM_CLOSE
		closePopup(h)
		return 0
	case 0x0002: // WM_DESTROY
		moreWindow = 0
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}
