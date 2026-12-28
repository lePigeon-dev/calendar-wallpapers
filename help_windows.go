package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- slideshow instructions ----------

const (
	helpClass  = "CalendarWallpapersHelp"
	helpWidth  = 640
	helpHeight = 250
)

var helpWindow uintptr // 0 when closed

func closeHelp() {
	if helpWindow != 0 {
		user32.NewProc("DestroyWindow").Call(helpWindow)
	}
}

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
	var inst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &inst)
	const look, topmost = 0x00C80000, 0x00000008 // caption and system menu; WS_EX_TOPMOST
	r := [4]int32{0, 0, int32(px(helpWidth)), int32(px(helpHeight))}
	user32.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&r)), look, 0, topmost)
	width, height := int(r[2]-r[0]), int(r[3]-r[1])
	var p [4]int32
	user32.NewProc("GetWindowRect").Call(mainWindow, uintptr(unsafe.Pointer(&p)))
	x, y := (int(p[0])+int(p[2])-width)/2, (int(p[1])+int(p[3])-height)/2
	createWindow := user32.NewProc("CreateWindowExW")
	helpWindow, _, _ = createWindow.Call(topmost, u16(helpClass), u16(appName), look, uintptr(x), uintptr(y), uintptr(width), uintptr(height), mainWindow, 0, uintptr(inst), 0)
	if helpWindow == 0 {
		return
	}
	setDarkTitle(helpWindow)
	add := func(id int, className, t string, fnt uintptr, look, x, y, w, h int) uintptr {
		k, _, _ := createWindow.Call(0, u16(className), u16(t), uintptr(0x50000000|look), px(x), px(y), px(w), px(h), helpWindow, uintptr(id), uintptr(inst), 0)
		sendMsg.Call(k, 0x0030, fnt, 1) // WM_SETFONT
		return k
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
	button := func(id int, kind buttonKind, t string, x int) {
		buttons[id] = buttonSpec{buttonKind: kind}
		labels[id] = func() string { return t }
		k := add(id, "BUTTON", t, fontRegular, 0x00010000|0x0B, x, 198, 130, 34) // BS_OWNERDRAW
		comctl32.NewProc("SetWindowSubclass").Call(k, subclassProc, 1, 0)
	}
	button(idHelpOK, kindNormal, "OK", helpWidth-20-130-8-130)
	button(idHelpGo, kindPrimary, tr("Przejdź", "Go"), helpWidth-20-130)
	showWindow.Call(helpWindow, 5)
	user32.NewProc("SetForegroundWindow").Call(helpWindow)
}

func registerHelp(inst, cursor, icon uintptr) {
	n, _ := windows.UTF16PtrFromString(helpClass)
	wc := wndClass{WndProc: syscall.NewCallback(helpProc), Instance: inst, Cursor: cursor, Icon: icon, IconSm: icon, ClassName: n}
	wc.Size = uint32(unsafe.Sizeof(wc))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
}
