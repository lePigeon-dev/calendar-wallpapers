package main

import "unsafe"

// ---------- choosing the language ----------

const (
	languageClass  = "CalendarWallpapersLanguage"
	languageWidth  = 640
	languageHeight = 282
)

var languageWindow uintptr // 0 when closed

// openLanguages asks for the language when the program runs for the first time.
func openLanguages() {
	var add popupAdder
	if languageWindow, add = newPopup(languageClass, languageWidth, languageHeight, false); languageWindow == 0 {
		return
	}
	title := tr("Wybierz język", "Choose your language")
	if language != "en" {
		title += "  •  Choose your language"
	}
	add(0, "STATIC", title, fontSemibold, 0x80, 20, 16, languageWidth-40, 24)
	for i, l := range languages {
		code := l.code
		add.button(idFirstLanguage+i, buttonSpec{buttonKind: kindChoice, fontFor: code, isActive: func() bool { return language == code }},
			l.name, 20+i%4*152, 52+i/4*43, 144, 35)
	}
	showPopup(languageWindow)
}

func languageProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		paintCard(w, languageWidth, languageHeight)
		return 1
	case 0x002B, 0x0138: // WM_DRAWITEM, WM_CTLCOLORSTATIC
		return windowProc(h, m, w, l)
	case 0x0111: // WM_COMMAND
		id := int(w & 0xFFFF)
		if n := w >> 16 & 0xFFFF; n != 0 && n != 5 {
			return 0
		}
		if i := id - idFirstLanguage; i >= 0 && i < len(languages) {
			closePopup(h)
			switchLanguage(languages[i].code)
			showStartHint()
		} else if id == 2 { // Escape
			closePopup(h)
		}
		return 0
	case 0x0010: // WM_CLOSE
		closePopup(h)
		return 0
	case 0x0002: // WM_DESTROY
		languageWindow = 0
		saveSettings() // do not ask again
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

// showLanguageMenu opens the list of languages under the button in the header.
func showLanguageMenu() {
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if m == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(m)
	for i, l := range languages {
		flags := uintptr(0)
		if l.code == language {
			flags = 0x8 // MF_CHECKED
		}
		user32.NewProc("AppendMenuW").Call(m, flags, uintptr(i+1), u16(l.name))
	}
	var r [4]int32
	user32.NewProc("GetWindowRect").Call(controls[idLanguage], uintptr(unsafe.Pointer(&r)))
	n, _, _ := user32.NewProc("TrackPopupMenu").Call(m, 0x0100|0x0008, uintptr(r[2]), uintptr(r[3]), 0, mainWindow, 0) // TPM_RETURNCMD, TPM_RIGHTALIGN
	if n > 0 && int(n) <= len(languages) {
		switchLanguage(languages[n-1].code)
	}
}
