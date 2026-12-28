package main

import "unsafe"

// ---------- fonts and fitting texts of different length ----------

var (
	fontRegular, fontSemibold, fontTitle, fontSmall, fontLink uintptr

	smallerFonts = map[uintptr][]uintptr{} // the same font in decreasing sizes
	nameFonts    = map[string]uintptr{}    // by language
	controlTexts = map[uintptr]string{}    // to avoid needless redrawing
	labelFonts   = map[uintptr]*uintptr{}  // static controls and the font they use
)

// typefaces returns the fonts that Windows uses for a language.
func typefaces(code string) (regular, semibold string) {
	switch code {
	case "zh":
		return "Microsoft YaHei UI", "Microsoft YaHei UI"
	case "ja":
		return "Yu Gothic UI", "Yu Gothic UI"
	case "ko":
		return "Malgun Gothic", "Malgun Gothic"
	case "hi", "bn":
		return "Nirmala UI", "Nirmala UI"
	}
	return "Segoe UI", "Segoe UI Semibold"
}

func makeFont(size, weight, underline int, face string) uintptr {
	create := func(size int) uintptr {
		f, _, _ := gdi32.NewProc("CreateFontW").Call(^(px(size) - 1), 0, 0, 0, uintptr(weight), 0, uintptr(underline), 0, 1, 0, 0, 5, 0, u16(face))
		return f
	}
	f := create(size)
	for s := size - 1; s >= 9; s-- {
		smallerFonts[f] = append(smallerFonts[f], create(s))
	}
	return f
}

// nameFont returns a font suitable for the name of the given language.
func nameFont(code string) uintptr {
	if nameFonts[code] == 0 {
		regular, _ := typefaces(code)
		nameFonts[code] = makeFont(15, 400, 0, regular)
	}
	return nameFonts[code]
}

func createFonts() {
	for f, list := range smallerFonts {
		for _, h := range append(list, f) {
			deleteObject.Call(h)
		}
	}
	smallerFonts = map[uintptr][]uintptr{}
	nameFonts = map[string]uintptr{}
	regular, semibold := typefaces(language)
	fontRegular = makeFont(15, 400, 0, regular)
	fontSemibold = makeFont(15, 600, 0, semibold)
	fontTitle = makeFont(20, 600, 0, semibold)
	fontLink = makeFont(15, 400, 1, regular)
	fontSmall = makeFont(12, 600, 0, semibold)
}

// fitFont returns fnt or its smaller version, so that the text fits in w×h.
func fitFont(dc, fnt uintptr, text string, w, h int, wrap bool) uintptr {
	flags := uintptr(0x400 | 0x800) // DT_CALCRECT, DT_NOPREFIX
	if wrap {
		flags |= 0x10 // DT_WORDBREAK
	} else {
		flags |= 0x20 // DT_SINGLELINE
	}
	for _, f := range append([]uintptr{fnt}, smallerFonts[fnt]...) {
		gdi32.NewProc("SelectObject").Call(dc, f)
		r := [4]int32{0, 0, int32(w), 0}
		drawTextW.Call(dc, u16(text), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
		if int(r[2]) <= w && int(r[3]) <= h {
			return f
		}
		fnt = f
	}
	return fnt
}

// addLabel remembers a static control, so that its text can be fitted.
func addLabel(h, fnt uintptr) {
	for _, f := range []*uintptr{&fontRegular, &fontSemibold, &fontTitle, &fontSmall, &fontLink} {
		if *f == fnt {
			labelFonts[h] = f
		}
	}
}

// setControlText changes the text of a control. Static controls also get a
// matching font size and reading direction.
func setControlText(h uintptr, text string) {
	if last, found := controlTexts[h]; found && last == text+language {
		return
	}
	controlTexts[h] = text + language
	if f := labelFonts[h]; f != nil {
		style := user32.NewProc("GetWindowLongW")
		ex, _, _ := style.Call(h, ^uintptr(19)) // GWL_EXSTYLE
		ex &^= 0x2000                           // WS_EX_RTLREADING
		if rightToLeft() {
			ex |= 0x2000
		}
		user32.NewProc("SetWindowLongW").Call(h, ^uintptr(19), ex)
		var r [4]int32
		user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
		dc, _, _ := user32.NewProc("GetDC").Call(h)
		fnt := fitFont(dc, *f, text, int(r[2]), int(r[3])+pxi(2), true)
		user32.NewProc("ReleaseDC").Call(h, dc)
		sendMsg.Call(h, 0x0030, fnt, 1) // WM_SETFONT
	}
	setText.Call(h, u16(text))
}
