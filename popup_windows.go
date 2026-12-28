package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- small windows on top of the main one ----------

// popupAdder creates a control in a popup. Coordinates are for 100% scaling.
type popupAdder func(id int, className, t string, fnt uintptr, look, x, y, w, h int) uintptr

func (add popupAdder) button(id int, spec buttonSpec, t string, x, y, w, h int) {
	buttons[id] = spec
	labels[id] = func() string { return t }
	k := add(id, "BUTTON", t, fontRegular, 0x00010000|0x0B, x, y, w, h) // WS_TABSTOP, BS_OWNERDRAW
	comctl32.NewProc("SetWindowSubclass").Call(k, subclassProc, 1, 0)
}

func newPopup(class string, clientW, clientH int, topmost bool) (uintptr, popupAdder) {
	var inst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &inst)
	const look = 0x00C80000 // caption and system menu
	exLook := uintptr(0)
	if topmost {
		exLook = 0x00000008 // WS_EX_TOPMOST
	}
	r := [4]int32{0, 0, int32(px(clientW)), int32(px(clientH))}
	user32.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&r)), look, 0, exLook)
	width, height := int(r[2]-r[0]), int(r[3]-r[1])
	var p [4]int32
	user32.NewProc("GetWindowRect").Call(mainWindow, uintptr(unsafe.Pointer(&p)))
	x, y := (int(p[0])+int(p[2])-width)/2, (int(p[1])+int(p[3])-height)/2
	createWindow := user32.NewProc("CreateWindowExW")
	h, _, _ := createWindow.Call(exLook, u16(class), u16(appName), look|0x02000000, uintptr(x), uintptr(y), uintptr(width), uintptr(height), mainWindow, 0, uintptr(inst), 0)
	if h == 0 {
		return 0, nil
	}
	setDarkTitle(h)
	return h, func(id int, className, t string, fnt uintptr, look, x, y, w, height int) uintptr {
		k, _, _ := createWindow.Call(0, u16(className), u16(t), uintptr(0x50000000|look), px(x), px(y), px(w), px(height), h, uintptr(id), uintptr(inst), 0)
		sendMsg.Call(k, 0x0030, fnt, 1) // WM_SETFONT
		if id != 0 {
			controls[id] = k
		}
		if className == "STATIC" {
			addLabel(k, fnt)
			setControlText(k, t)
		}
		return k
	}
}

func showPopup(h uintptr) {
	showWindow.Call(h, 5)
	user32.NewProc("SetForegroundWindow").Call(h)
}

func closePopup(h uintptr) {
	if h != 0 {
		user32.NewProc("DestroyWindow").Call(h)
	}
}

func closePopups() {
	closePopup(helpWindow)
	closePopup(textWindow)
	closePopup(languageWindow)
	closePopup(daysWindow)
	closePopup(moreWindow)
}

// popupOf returns the popup that h belongs to, or 0.
func popupOf(h uintptr) uintptr {
	for _, p := range []uintptr{helpWindow, textWindow, languageWindow, daysWindow, moreWindow} {
		if p == 0 {
			continue
		}
		if c, _, _ := user32.NewProc("IsChild").Call(p, h); c != 0 || h == p {
			return p
		}
	}
	return 0
}

func registerPopups(inst, cursor, icon uintptr) {
	for class, proc := range map[string]func(h, m, w, l uintptr) uintptr{helpClass: helpProc, textClass: textProc, languageClass: languageProc, daysClass: daysProc, moreClass: moreProc} {
		n, _ := windows.UTF16PtrFromString(class)
		wc := wndClass{WndProc: syscall.NewCallback(proc), Instance: inst, Cursor: cursor, Icon: icon, IconSm: icon, ClassName: n}
		wc.Size = uint32(unsafe.Sizeof(wc))
		user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	}
	registerClass(sampleClass, sampleProc, inst, cursor)
}
