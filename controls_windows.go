package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ---------- window look: colors, fonts and custom controls ----------

type palette struct {
	background, card, border, strongBorder, track, hover, selected color.NRGBA
	accent, accentHover, accentPressed, accentDisabled, accentText color.NRGBA
	text, muted, faint                                             color.NRGBA
}

var (
	lightPalette = palette{
		background: color.NRGBA{241, 243, 247, 255}, card: color.NRGBA{255, 255, 255, 255},
		border: color.NRGBA{222, 226, 233, 255}, strongBorder: color.NRGBA{190, 197, 208, 255},
		track: color.NRGBA{234, 237, 242, 255}, hover: color.NRGBA{244, 246, 249, 255}, selected: color.NRGBA{253, 233, 231, 255},
		accent: color.NRGBA{208, 62, 58, 255}, accentHover: color.NRGBA{188, 50, 47, 255}, accentPressed: color.NRGBA{164, 40, 38, 255},
		accentDisabled: color.NRGBA{226, 170, 168, 255}, accentText: color.NRGBA{190, 48, 45, 255},
		text: color.NRGBA{31, 36, 48, 255}, muted: color.NRGBA{98, 105, 118, 255}, faint: color.NRGBA{163, 170, 181, 255},
	}
	darkPalette = palette{
		background: color.NRGBA{24, 26, 31, 255}, card: color.NRGBA{35, 38, 45, 255},
		border: color.NRGBA{54, 58, 68, 255}, strongBorder: color.NRGBA{82, 88, 101, 255},
		track: color.NRGBA{26, 28, 34, 255}, hover: color.NRGBA{47, 51, 60, 255}, selected: color.NRGBA{84, 44, 46, 255},
		accent: color.NRGBA{214, 72, 68, 255}, accentHover: color.NRGBA{228, 90, 85, 255}, accentPressed: color.NRGBA{184, 54, 51, 255},
		accentDisabled: color.NRGBA{96, 58, 60, 255}, accentText: color.NRGBA{255, 138, 132, 255},
		text: color.NRGBA{234, 237, 242, 255}, muted: color.NRGBA{164, 171, 184, 255}, faint: color.NRGBA{104, 110, 123, 255},
	}
	pal = lightPalette // palette in use

	knobColor      = color.NRGBA{255, 255, 255, 255}
	selectionColor = color.NRGBA{255, 176, 32, 255}
	darkActive     bool
)

func colorRef(c color.NRGBA) uintptr { return uintptr(uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16) }

// systemPrefersDark reports whether Windows uses the dark app mode.
func systemPrefersDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

// applyTheme switches colors to light, dark or the system setting.
func applyTheme() {
	darkActive = settings.Theme == themeDark || (settings.Theme != themeLight && systemPrefersDark())
	pal = lightPalette
	if darkActive {
		pal = darkPalette
	}
	createBrush := gdi32.NewProc("CreateSolidBrush")
	deleteObject.Call(backgroundBrush)
	deleteObject.Call(cardBrush)
	backgroundBrush, _, _ = createBrush.Call(colorRef(pal.background))
	cardBrush, _, _ = createBrush.Call(colorRef(pal.card))
	windowBackground = nil
	if mainWindow == 0 {
		return
	}
	listTheme := "Explorer"
	if darkActive {
		listTheme = "DarkMode_Explorer"
	}
	closePopups()
	setDarkTitle(mainWindow)
	if p := windows.NewLazySystemDLL("uxtheme.dll").NewProc("SetWindowTheme"); p.Find() == nil {
		p.Call(controls[idFolderList], u16(listTheme), 0) // scroll bar
	}
	user32.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x1|0x4|0x80) // the whole window with its controls
}

type buttonKind int

const (
	kindNormal buttonKind = iota
	kindPrimary
	kindToggle
	kindSegmentLeft
	kindSegmentMiddle // middle one
	kindSegmentRight
	kindSwatch   // button with a color swatch
	kindDropdown // opens a list
	kindChoice   // one of several options, highlighted when active
	kindLink     // web link
	kindUpdate   // link about a new version
)

type buttonSpec struct {
	buttonKind   buttonKind
	onBackground bool        // sits on the window background, not on a card
	showShape    bool        // shows a frame shape instead of text
	fontFor      string      // language whose font is used for the text
	swatch       func() rgb  // color shown by kindSwatch
	isActive     func() bool // toggle is on or segment is selected
}

type slider struct {
	min, max, pos, step int
	snap                int  // positions chosen with the mouse or keyboard are multiples of this
	progress            bool // progress bar only, no handle
	dragged             bool
}

var (
	buttons                    = map[int]buttonSpec{}
	sliders                    = map[int]*slider{}
	onBackground               = map[uintptr]bool{} // labels on the window background
	mutedLabels                = map[uintptr]bool{} // secondary labels
	hoveredButton              uintptr
	backgroundBrush, cardBrush uintptr
	deleteObject               = gdi32.NewProc("DeleteObject")
	windowDPI                  = 96
	drawTextW                  = user32.NewProc("DrawTextW")
	subclassProc               = syscall.NewCallback(buttonProc)
)

func pxi(v int) int     { return v * windowDPI / 96 }
func px(v int) uintptr  { return uintptr(pxi(v)) }
func pxf(v int) float64 { return float64(v) * float64(windowDPI) / 96 }

func invalidate(id int) { user32.NewProc("InvalidateRect").Call(controls[id], 0, 0) }

func setEnabled(id int, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	enableWindow.Call(controls[id], v)
}

// memoryDC creates a GDI context holding the image. Text is drawn on it
// before it is copied to the screen, which avoids flicker.
func memoryDC(dc uintptr, o *image.RGBA) (mem uintptr, done func()) {
	b := append([]byte{}, o.Pix...)
	for i := 0; i < len(b); i += 4 { // Windows expects BGR order
		b[i], b[i+2] = b[i+2], b[i]
	}
	w, h := o.Rect.Dx(), o.Rect.Dy()
	bmi := struct {
		Size                        uint32
		W, H                        int32
		Planes, Bits                uint16
		Compr, Img                  uint32
		Xp, Yp                      int32
		Used, Important, ColorTable uint32
	}{Size: 40, W: int32(w), H: -int32(h), Planes: 1, Bits: 32}
	mem, _, _ = gdi32.NewProc("CreateCompatibleDC").Call(dc)
	bmp, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(w), uintptr(h))
	previous, _, _ := gdi32.NewProc("SelectObject").Call(mem, bmp)
	gdi32.NewProc("SetDIBitsToDevice").Call(mem, 0, 0, uintptr(w), uintptr(h), 0, 0, 0, uintptr(h),
		uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&bmi)), 0)
	gdi32.NewProc("SetBkMode").Call(mem, 1)
	return mem, func() {
		gdi32.NewProc("SelectObject").Call(mem, previous)
		gdi32.NewProc("DeleteObject").Call(bmp)
		gdi32.NewProc("DeleteDC").Call(mem)
	}
}

func blit(dc, mem uintptr, x, y, w, h int) {
	gdi32.NewProc("BitBlt").Call(dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), mem, 0, 0, 0x00CC0020)
}

func drawTextIn(mem, fnt uintptr, t string, r [4]int32, textColor, flags uintptr) {
	if rightToLeft() {
		flags |= 0x20000 // DT_RTLREADING
	}
	gdi32.NewProc("SelectObject").Call(mem, fnt)
	gdi32.NewProc("SetTextColor").Call(mem, textColor)
	drawTextW.Call(mem, u16(t), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|0x20|0x800) // single line, no & shortcuts
}

// drawBox draws a rounded box with a 1-pixel border.
func drawBox(o *image.RGBA, r image.Rectangle, radius float64, fill, border color.NRGBA) {
	blendRoundRect(o, r, radius, border)
	blendRoundRect(o, r.Inset(1), radius-1, fill)
}

func newCanvas(w, h int, c color.NRGBA) *image.RGBA {
	o := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(o, o.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return o
}

func setDarkTitle(h uintptr) {
	v := uint32(0)
	if darkActive {
		v = 1
	}
	if p := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute"); p.Find() == nil {
		p.Call(h, 20, uintptr(unsafe.Pointer(&v)), 4) // DWMWA_USE_IMMERSIVE_DARK_MODE
	}
}

// imageRect scales a rectangle given for 100% scaling.
func imageRect(x, y, w, h int) image.Rectangle {
	return image.Rect(pxi(x), pxi(y), pxi(x+w), pxi(y+h))
}

func paintCard(dc uintptr, w, h int) {
	mem, done := memoryDC(dc, newCanvas(pxi(w), pxi(h), pal.card))
	defer done()
	blit(dc, mem, 0, 0, pxi(w), pxi(h))
}

// ---------- window background with cards ----------

var windowBackground *image.RGBA

func paintBackground(dc uintptr) {
	if windowBackground == nil {
		windowBackground = newCanvas(pxi(clientWidth), pxi(clientHeight), pal.background)
		drawBox(windowBackground, imageRect(16, 54, 400, 418), pxf(10), pal.card, pal.border)
		drawBox(windowBackground, imageRect(428, 54, 636, 418), pxf(10), pal.card, pal.border)
		drawBox(windowBackground, imageRect(32, 90, 368, 108), pxf(6), pal.card, pal.strongBorder)                      // folder list
		drawBox(windowBackground, imageRect(292, 318, 52, 28), pxf(6), pal.card, pal.strongBorder)                      // minutes
		drawBox(windowBackground, imageRect(922, 306, 50, 26), pxf(6), pal.card, pal.strongBorder)                      // transparency
		draw.Draw(windowBackground, imageRect(32, 252, 368, 1), image.NewUniform(pal.border), image.Point{}, draw.Src)  // card divider
		draw.Draw(windowBackground, imageRect(908, 160, 1, 252), image.NewUniform(pal.border), image.Point{}, draw.Src) // next to the preview
	}
	mem, done := memoryDC(dc, windowBackground)
	defer done()
	blit(dc, mem, 0, 0, windowBackground.Rect.Dx(), windowBackground.Rect.Dy())
}

// ---------- buttons ----------

type drawItem struct {
	CtlType, CtlID, ItemID, Action, State uint32
	Hwnd, DC                              uintptr
	Rc                                    [4]int32
	Data                                  uintptr
}

func buttonProc(h, m, w, l, id, data uintptr) uintptr {
	switch uint32(m) {
	case 0x0200: // WM_MOUSEMOVE
		if hoveredButton != h {
			hoveredButton = h
			t := struct {
				Size, Flags uint32
				Hwnd        uintptr
				ModTime     uint32
			}{Flags: 2, Hwnd: h} // TME_LEAVE
			t.Size = uint32(unsafe.Sizeof(t))
			user32.NewProc("TrackMouseEvent").Call(uintptr(unsafe.Pointer(&t)))
			user32.NewProc("InvalidateRect").Call(h, 0, 0)
		}
	case 0x02A3: // WM_MOUSELEAVE
		if hoveredButton == h {
			hoveredButton = 0
		}
		user32.NewProc("InvalidateRect").Call(h, 0, 0)
	case 0x0014: // WM_ERASEBKGND
		return 1
	}
	r, _, _ := comctl32.NewProc("DefSubclassProc").Call(h, m, w, l)
	return r
}

func paintButton(d *drawItem) {
	p := buttons[int(d.CtlID)]
	w, h := int(d.Rc[2]-d.Rc[0]), int(d.Rc[3]-d.Rc[1])
	if w <= 0 || h <= 0 {
		return
	}
	disabled, pressed, focused := d.State&4 != 0, d.State&1 != 0, d.State&0x10 != 0 && d.State&0x200 == 0
	hovered := hoveredButton == d.Hwnd && !disabled
	active := p.isActive != nil && p.isActive()
	surface := pal.card
	if p.onBackground {
		surface = pal.background
	}
	o := newCanvas(w, h, surface)
	t := controlText(int(d.CtlID))
	textColor, fnt := colorRef(pal.text), fontRegular
	if disabled {
		textColor = colorRef(pal.faint)
	}
	r := [4]int32{0, 0, int32(w), int32(h)}
	flags := uintptr(0x1 | 0x4) // centered
	cell := o.Rect
	if focused && p.buttonKind != kindToggle && p.buttonKind != kindSegmentLeft && p.buttonKind != kindSegmentMiddle && p.buttonKind != kindSegmentRight && p.buttonKind != kindLink && p.buttonKind != kindUpdate {
		blendRoundRect(o, cell, pxf(7), color.NRGBA{pal.accent.R, pal.accent.G, pal.accent.B, 90})
		cell = cell.Inset(max(1, pxi(2)))
	}
	switch p.buttonKind {
	case kindPrimary:
		c := pal.accent
		if pressed {
			c = pal.accentPressed
		} else if hovered {
			c = pal.accentHover
		}
		if disabled {
			c = pal.accentDisabled
		}
		blendRoundRect(o, cell, pxf(6), c)
		textColor, fnt = 0xFFFFFF, fontSemibold
	case kindNormal, kindSwatch, kindChoice, kindDropdown:
		c := pal.card
		if pressed {
			c = pal.border
		} else if hovered {
			c = pal.hover
		}
		if active {
			drawBox(o, cell, pxf(6), pal.accent, pal.accent)
			drawBox(o, cell.Inset(max(1, pxi(1))), pxf(5), pal.selected, pal.selected)
			textColor, fnt = colorRef(pal.accentText), fontSemibold
		} else {
			drawBox(o, cell, pxf(6), c, pal.strongBorder)
		}
		if p.buttonKind == kindDropdown {
			arrow := color.RGBA{pal.muted.R, pal.muted.G, pal.muted.B, 255}
			size := pxi(5)
			for y := 0; y < size; y++ {
				for x := y - size + 1; x < size-y; x++ {
					o.Set(w-pxi(16)+x, h/2-size/2+y, arrow)
				}
			}
			r[2] = int32(w - pxi(22))
		}
		if p.buttonKind == kindSwatch {
			look := p.swatch()
			b := pxi(16)
			drawBox(o, image.Rect(pxi(10), (h-b)/2, pxi(10)+b, (h-b)/2+b), pxf(4), color.NRGBA{look.R, look.G, look.B, 255}, pal.strongBorder)
			r[0] = int32(pxi(26))
		}
	case kindSegmentLeft, kindSegmentMiddle, kindSegmentRight:
		whole := image.Rect(0, 0, w+pxi(20), h)
		pick := image.Rect(pxi(3), pxi(3), w-pxi(1), h-pxi(3))
		if p.buttonKind == kindSegmentRight {
			whole = image.Rect(-pxi(20), 0, w, h)
			pick = image.Rect(pxi(1), pxi(3), w-pxi(3), h-pxi(3))
		} else if p.buttonKind == kindSegmentMiddle {
			whole = image.Rect(-pxi(20), 0, w+pxi(20), h)
			pick = image.Rect(pxi(1), pxi(3), w-pxi(1), h-pxi(3))
		}
		blendRoundRect(o, whole, pxf(7), pal.track)
		if p.onBackground {
			blendRoundRect(o, whole, pxf(7), pal.border)
		}
		if active {
			drawBox(o, pick, pxf(5), pal.hover, pal.strongBorder)
			fnt = fontSemibold
			if !disabled {
				textColor = colorRef(pal.accentText)
			}
		} else if hovered {
			blendRoundRect(o, pick, pxf(5), color.NRGBA{pal.hover.R, pal.hover.G, pal.hover.B, 170})
		}
		if focused {
			blendRoundRect(o, image.Rect(w/2-pxi(8), h-pxi(5), w/2+pxi(8), h-pxi(3)), 1, pal.accent)
		}
	case kindLink:
		textColor = colorRef(pal.muted)
		if hovered || focused {
			textColor, fnt = colorRef(pal.accentText), fontLink
		}
		flags = 0x2 | 0x4 // right-aligned
	case kindUpdate:
		textColor, fnt = colorRef(pal.accentText), fontSemibold
		if hovered || focused {
			fnt = fontLink
		}
		flags = 0x4
	case kindToggle:
		trackW, dest := pxi(36), pxi(20)
		y := (h - dest) / 2
		track := image.Rect(0, y, trackW, y+dest)
		if focused {
			blendRoundRect(o, image.Rect(0, y-pxi(1), trackW, y+dest+pxi(1)), float64(dest)/2+1, color.NRGBA{pal.accent.R, pal.accent.G, pal.accent.B, 110})
			track = track.Inset(pxi(1))
		}
		c := pal.strongBorder
		if active {
			c = pal.accent
		}
		if disabled {
			c = pal.border
		} else if hovered && active {
			c = pal.accentHover
		}
		blendRoundRect(o, track, float64(track.Dy())/2, c)
		g := dest - pxi(6)
		x := pxi(3)
		if active {
			x = trackW - g - pxi(3)
		}
		blendRoundRect(o, image.Rect(x, y+pxi(3), x+g, y+pxi(3)+g), float64(g)/2, knobColor)
		r[0] = int32(trackW + pxi(10))
		flags = 0x4
	}
	if p.showShape {
		paintShape(o, frameShapes[int(d.CtlID)-idFrames0], uint32(textColor))
		t = ""
	}
	mem, done := memoryDC(d.DC, o)
	defer done()
	if p.fontFor != "" {
		fnt = nameFont(p.fontFor)
	}
	margin := pxi(6)
	if p.buttonKind == kindToggle || p.buttonKind == kindLink || p.buttonKind == kindUpdate {
		margin = 0
	}
	fnt = fitFont(mem, fnt, t, int(r[2]-r[0])-2*margin, h, false)
	drawTextIn(mem, fnt, t, r, textColor, flags)
	blit(d.DC, mem, int(d.Rc[0]), int(d.Rc[1]), w, h)
}

// paintShape draws the day frame icon in the middle of a button.
func paintShape(o *image.RGBA, shape string, textColor uint32) {
	c := color.NRGBA{uint8(textColor), uint8(textColor >> 8), uint8(textColor >> 16), 255}
	b, thickness := pxi(14), max(1, pxi(3)/2)
	x, y := (o.Rect.Dx()-b)/2, (o.Rect.Dy()-b)/2
	r := image.Rect(x, y, x+b, y+b)
	outlineMask, center := image.NewAlpha(o.Rect), image.NewAlpha(o.Rect)
	switch shape {
	case framesNone:
		frameMask(outlineMask, center, image.Rect(x+pxi(2), y+b/2, x+b-pxi(2), y+b/2+thickness), 0, thickness) // dash
		draw.DrawMask(o, o.Rect, image.NewUniform(c), image.Point{}, center, image.Point{}, draw.Over)
	case framesSquare:
		frameMask(outlineMask, center, r, 0, thickness)
	case framesRounded:
		frameMask(outlineMask, center, r, pxf(5), thickness)
	case framesCircle:
		frameMask(outlineMask, center, r, float64(b)/2, thickness)
	case framesGrid:
		p := (b + thickness) / 2
		for i := 0; i < 4; i++ {
			q := image.Rect(0, 0, p, p).Add(image.Pt(x+i%2*(p-thickness), y+i/2*(p-thickness)))
			frameMask(outlineMask, center, q, 0, thickness)
		}
	}
	draw.DrawMask(o, o.Rect, image.NewUniform(c), image.Point{}, outlineMask, image.Point{}, draw.Over)
}

// paintFolder draws one row of the folder list.
func paintFolder(d *drawItem) {
	w, h := int(d.Rc[2]-d.Rc[0]), int(d.Rc[3]-d.Rc[1])
	i := int(int32(d.ItemID))
	if w <= 0 || h <= 0 || i < 0 || i >= len(settings.Folders) {
		return
	}
	o := newCanvas(w, h, pal.card)
	if d.State&1 != 0 {
		blendRoundRect(o, o.Rect.Inset(1), pxf(4), pal.selected)
	}
	// folder icon
	x, y := pxi(9), h/2-pxi(6)
	yellow, darkYellow := color.NRGBA{247, 196, 84, 255}, color.NRGBA{226, 168, 48, 255}
	blendRoundRect(o, image.Rect(x, y, x+pxi(8), y+pxi(6)), pxf(2), darkYellow)
	blendRoundRect(o, image.Rect(x, y+pxi(2), x+pxi(17), y+pxi(13)), pxf(2), yellow)
	mem, done := memoryDC(d.DC, o)
	defer done()
	drawTextIn(mem, fontRegular, settings.Folders[i], [4]int32{int32(pxi(34)), 0, int32(w - pxi(6)), int32(h)}, colorRef(pal.text), 0x4|0x4000) // shorten the middle of the path
	blit(d.DC, mem, int(d.Rc[0]), int(d.Rc[1]), w, h)
}

// ---------- sliders and progress bar ----------

const sliderClass = "CalendarWallpapersSlider"

func registerClass(classNameText string, proc func(h, m, w, l uintptr) uintptr, inst, cursor uintptr) {
	n, _ := windows.UTF16PtrFromString(classNameText)
	wc := wndClass{WndProc: syscall.NewCallback(proc), Instance: inst, Cursor: cursor, ClassName: n}
	wc.Size = uint32(unsafe.Sizeof(wc))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
}

func setSlider(id, pos int) {
	if s := sliders[id]; s != nil && s.pos != pos {
		s.pos = min(max(pos, s.min), s.max)
		invalidate(id)
	}
}

func sliderProc(h, m, w, l uintptr) uintptr {
	ctrlID, _, _ := user32.NewProc("GetDlgCtrlID").Call(h)
	id := int(ctrlID)
	s := sliders[id]
	if s == nil {
		r, _, _ := defWindowProc.Call(h, m, w, l)
		return r
	}
	change := func(pos int, dragged bool) {
		if s.snap > 1 {
			pos = int(math.Round(float64(pos)/float64(s.snap))) * s.snap
		}
		pos = min(max(pos, s.min), s.max)
		if pos != s.pos || !dragged {
			s.pos = pos
			invalidate(id)
			onSlider(id, pos, dragged)
		}
	}
	fromMouse := func() int {
		var r [4]int32
		user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
		b := pxf(9)
		u := (float64(int16(l)) - b) / (float64(r[2]) - 2*b)
		return s.min + int(math.Round(u*float64(s.max-s.min)))
	}
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		paintSlider(h, s)
		return 0
	case 0x000A, 0x0007, 0x0008: // WM_ENABLE, WM_SETFOCUS, WM_KILLFOCUS
		invalidate(id)
		return 0
	case 0x0087: // WM_GETDLGCODE
		if !s.progress {
			return 1 // arrow keys
		}
	case 0x0201: // WM_LBUTTONDOWN
		if !s.progress {
			user32.NewProc("SetFocus").Call(h)
			user32.NewProc("SetCapture").Call(h)
			s.dragged = true
			change(fromMouse(), true)
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if s.dragged {
			change(fromMouse(), true)
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if s.dragged {
			s.dragged = false
			user32.NewProc("ReleaseCapture").Call()
			change(fromMouse(), false)
		}
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		if s.dragged {
			s.dragged = false
			change(s.pos, false)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if s.progress {
			break
		}
		switch w {
		case 0x25, 0x28: // left, down
			change(s.pos-max(1, s.snap), false)
		case 0x27, 0x26: // right, up
			change(s.pos+max(1, s.snap), false)
		case 0x22: // Page Down
			change(s.pos-s.step, false)
		case 0x21: // Page Up
			change(s.pos+s.step, false)
		case 0x24: // Home
			change(s.min, false)
		case 0x23: // End
			change(s.max, false)
		}
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

func paintSlider(h uintptr, s *slider) {
	var ps [72]byte // PAINTSTRUCT
	var rc [4]int32
	dc, _, _ := user32.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user32.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&rc)))
	w, height := int(rc[2]), int(rc[3])
	if w <= 0 || height <= 0 {
		return
	}
	surface := pal.card
	if s.progress {
		surface = pal.background
	}
	o := newCanvas(w, height, surface)
	u := float64(s.pos-s.min) / float64(max(1, s.max-s.min))
	enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(h)
	focused, _, _ := user32.NewProc("GetFocus").Call()
	accent := pal.accent
	if enabled == 0 {
		accent = pal.strongBorder
	}
	if s.progress {
		blendRoundRect(o, o.Rect, float64(height)/2, pal.border)
		if x := int(u * float64(w)); x >= height {
			blendRoundRect(o, image.Rect(0, 0, x, height), float64(height)/2, accent)
		}
	} else {
		b, g := pxi(9), pxi(4)
		x := b + int(u*float64(w-2*b))
		y := height / 2
		blendRoundRect(o, image.Rect(b-g/2, y-g/2, w-b+g/2, y-g/2+g), float64(g)/2, pal.border)
		blendRoundRect(o, image.Rect(b-g/2, y-g/2, x+g/2, y-g/2+g), float64(g)/2, accent)
		if focused == h {
			blendRoundRect(o, image.Rect(x-pxi(11), y-pxi(11), x+pxi(11), y+pxi(11)), pxf(11), color.NRGBA{accent.R, accent.G, accent.B, 60})
		}
		knobRect := image.Rect(x-pxi(8), y-pxi(8), x+pxi(8), y+pxi(8))
		blendRoundRect(o, knobRect, pxf(8), accent)
		blendRoundRect(o, knobRect.Inset(pxi(3)), pxf(5), pal.card)
	}
	mem, done := memoryDC(dc, o)
	defer done()
	blit(dc, mem, 0, 0, w, height)
}
