package main

// ---------- slideshow instructions ----------

const (
	helpClass  = "CalendarWallpapersHelp"
	helpWidth  = 640
	helpHeight = 250
)

var helpWindow uintptr // 0 when closed

func closeHelp() { closePopup(helpWindow) }

func helpProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		o := newCanvas(pxi(helpWidth), pxi(helpHeight), pal.card)
		drawBox(o, imageRect(20, 118, helpWidth-40, 32), pxf(6), pal.card, pal.strongBorder)
		mem, done := memoryDC(w, o)
		defer done()
		blit(w, mem, 0, 0, o.Rect.Dx(), o.Rect.Dy())
		return 1
	case 0x002B, 0x0138, 0x0133: // WM_DRAWITEM, WM_CTLCOLORSTATIC, WM_CTLCOLOREDIT
		return windowProc(h, m, w, l)
	case 0x0111: // WM_COMMAND
		switch int(w & 0xFFFF) {
		case idHelpGo:
			openInShell("ms-settings:personalization-background")
		case idHelpOK, 2: // 2 = Escape
			closeHelp()
		}
		return 0
	case 0x0010: // WM_CLOSE
		closeHelp()
		return 0
	case 0x0002: // WM_DESTROY
		helpWindow = 0
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

// openHelp shows how to set up the slideshow. The window stays above others,
// so that the steps remain visible next to Windows settings.
func openHelp(moved bool) {
	closeHelp()
	var add popupAdder
	if helpWindow, add = newPopup(helpClass, helpWidth, helpHeight, true); helpWindow == 0 {
		return
	}
	title := tr("Ustaw pokaz slajdów w Windows", "Set up the slideshow in Windows")
	if moved {
		title = tr("Folder z tapetami ma nową nazwę. Wskaż go ponownie:", "The wallpaper folder has a new name. Pick it again:")
	}
	add(0, "STATIC", title, fontSemibold, 0x80, 20, 16, helpWidth-40, 22)
	add(0, "STATIC", tr("1. Kliknij „Przejdź” i wybierz tło „Pokaz slajdów”.", "1. Click “Go” and choose the “Slideshow” background."), fontRegular, 0x80, 20, 48, helpWidth-40, 20)
	add(0, "STATIC", tr("2. Przy albumie kliknij „Przeglądaj” i wskaż ten folder:", "2. Next to the album click “Browse” and pick this folder:"), fontRegular, 0x80, 20, 74, helpWidth-40, 20)
	add(0, "STATIC", tr("(ścieżkę można zaznaczyć i skopiować)", "(you can select and copy the path)"), fontRegular, 0x80, 34, 94, helpWidth-60, 20)
	add(0, "EDIT", paths.output, fontRegular, 0x00010000|0x0880, 30, 125, helpWidth-60, 19) // read-only
	add(0, "STATIC", tr("3. Ustaw dopasowanie „Wypełnij”.", "3. Set the fit to “Fill”."), fontRegular, 0x80, 20, 162, helpWidth-40, 20)
	add.button(idHelpOK, buttonSpec{buttonKind: kindNormal}, "OK", helpWidth-20-130-8-130, 198, 130, 34)
	add.button(idHelpGo, buttonSpec{buttonKind: kindPrimary}, tr("Przejdź", "Go"), helpWidth-20-130, 198, 130, 34)
	showPopup(helpWindow)
}
