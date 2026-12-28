package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- arranging calendars on the screen preview ----------

const previewClass = "CalendarWallpapersPreview"

var (
	dragged              int // month being dragged
	dragging             bool
	targetCol, targetRow = -1, -1
	selected             int // month whose background is being edited

	photoMu      sync.Mutex
	previewPhoto *image.RGBA // photo behind the preview
	customColors [16]uint32  // colors kept by the color dialog
)

// loadPreviewPhoto prepares the user's first photo in the background.
func loadPreviewPhoto() {
	u, g := settingsCopy(), previewGeometry(controls[idPreview])
	go func() {
		defer func() { _ = recover() }()
		var t *image.RGBA
		if p := firstPhoto(u, paths.output); p != "" {
			if img, err := load(p); err == nil {
				t = fitToScreen(img, int(g.w), int(g.h))
			}
		}
		photoMu.Lock()
		previewPhoto = t
		photoMu.Unlock()
		postMsg.Call(mainWindow, msgPhotoReady, 0, 0)
	}()
}

func monthDate(m int) time.Time {
	d := time.Now()
	return time.Date(d.Year(), d.Month()+time.Month(m), 1, 12, 0, 0, 0, time.UTC)
}

// monthLabel returns the month name and a note on what its style applies to.
func monthLabel(m int) (string, string) {
	d := monthDate(m)
	n := fmt.Sprintf("%s %d", monthNames[language][d.Month()-1], d.Year())
	switch {
	case m == 0:
		return n, tr("zawsze obecny miesiąc", "always the current month")
	case m == 1:
		return n, tr("zawsze następny miesiąc", "always the next month")
	case m == -1:
		return n, tr("zawsze poprzedni miesiąc", "always the previous month")
	case m > 0:
		return n, fmt.Sprintf(tr("zawsze %d. miesiąc naprzód", "always %d months ahead"), m)
	}
	return n, fmt.Sprintf(tr("zawsze %d. miesiąc wstecz", "always %d months back"), -m)
}

func refreshStyle() {
	look := settings.Calendar.monthStyle(selected)
	n, note := monthLabel(selected)
	setLabel(idStyleTitle, n)
	setLabel(idStyleNote, note)
	if !typingTransparency {
		settingTransparency = true
		setLabel(idTransparencyValue, fmt.Sprint(100-look.Opacity))
		settingTransparency = false
	}
	setSlider(idTransparency, 100-look.Opacity)
	invalidate(idColor)
	redrawPreview()
}

var typingTransparency, settingTransparency bool

// typedTransparency applies the number in the transparency field while the
// user is typing, without rewriting the field.
func typedTransparency() {
	var b [8]uint16
	user32.NewProc("GetWindowTextW").Call(controls[idTransparencyValue], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	n, err := strconv.Atoi(windows.UTF16ToString(b[:]))
	if err != nil || settingTransparency || busy {
		return // empty for now, or changed by the program
	}
	look := settings.Calendar.monthStyle(selected)
	if n = 100 - min(max(n, 0), 100); n == look.Opacity {
		return
	}
	look.Opacity = n
	settings.Calendar.setStyle(selected, look)
	typingTransparency = true
	onLayoutChanged()
	typingTransparency = false
}

func onSlider(id, pos int, dragged bool) {
	switch id {
	case idScale:
		settings.Calendar.Scale = pos * 5
	case idTransparency:
		look := settings.Calendar.monthStyle(selected)
		if n := 100 - pos; n != look.Opacity {
			look.Opacity = n
			settings.Calendar.setStyle(selected, look)
		}
	}
	if dragged {
		refreshLayout()
	} else {
		onLayoutChanged()
	}
}

type chooseColor struct {
	Size                 uint32
	Owner, Inst          uintptr
	Result               uint32
	Custom               *uint32
	Flags                uint32
	Data, Hook, Template uintptr
}

func pickColor() {
	look := settings.Calendar.monthStyle(selected)
	c := chooseColor{Owner: mainWindow, Result: uint32(look.R) | uint32(look.G)<<8 | uint32(look.B)<<16, Custom: &customColors[0], Flags: 1 | 2}
	c.Size = uint32(unsafe.Sizeof(c))
	r, _, _ := windows.NewLazySystemDLL("comdlg32.dll").NewProc("ChooseColorW").Call(uintptr(unsafe.Pointer(&c)))
	if r == 0 {
		return
	}
	look.R, look.G, look.B = uint8(c.Result), uint8(c.Result>>8), uint8(c.Result>>16)
	settings.Calendar.setStyle(selected, look)
	onLayoutChanged()
}

func previewScreenSize() (int, int) {
	w, h := screenSize()
	if w <= 0 || h <= 0 {
		return 1920, 1080
	}
	return w, h
}

func refreshLayout() {
	w, h := previewScreenSize()
	settings.Calendar = settings.Calendar.normalized()
	pal, rows := settings.Calendar.grid(w, h)
	total := settings.Calendar.MonthsBack + settings.Calendar.MonthsAhead + 1
	setLabel(idBackValue, fmt.Sprint(settings.Calendar.MonthsBack))
	setLabel(idAheadValue, fmt.Sprint(settings.Calendar.MonthsAhead))
	setEnabled(idBackMinus, settings.Calendar.MonthsBack > 0 && !busy)
	setEnabled(idAheadMinus, settings.Calendar.MonthsAhead > 0 && !busy)
	setEnabled(idBackPlus, total < pal*rows && !busy)
	setEnabled(idAheadPlus, total < pal*rows && !busy)
	setLabel(idScaleLabel, fmt.Sprintf(tr("Rozmiar: %d%%", "Size: %d%%"), settings.Calendar.Scale))
	setSlider(idScale, settings.Calendar.Scale/5)
	for _, id := range []int{idStacked, idSideBySide, idMonday, idSunday, idFrames0, idFrames1, idFrames2, idFrames3, idFrames4} {
		invalidate(id)
	}
	visible := false
	for _, p := range settings.Calendar.arrange(w, h) {
		visible = visible || p.Offset == selected
	}
	if !visible {
		selected = 0
	}
	refreshStyle()
	t := tr("Kliknij miesiąc, żeby zmienić jego tło. Przeciągnij, żeby go przestawić.",
		"Click a month to change its background. Drag it to move it.")
	if total > pal*rows {
		t += fmt.Sprintf(tr("\nMieści się tylko %d z %d miesięcy. Zmniejsz rozmiar.",
			"\nOnly %d of %d months fit. Make the calendars smaller."), pal*rows, total)
	} else {
		t += fmt.Sprintf(tr("\nTwój ekran (%d×%d) mieści do %d miesięcy w tym rozmiarze.",
			"\nYour screen (%d×%d) fits up to %d months at this size."), w, h, pal*rows)
	}
	setLabel(idHint, t)
}

func redrawPreview() { invalidate(idPreview) }

func onLayoutChanged() {
	saveSettings()
	refreshLayout()
	status(tr("Zmieniono wygląd. Kliknij „Utwórz tapety”, żeby go zastosować.", "Look changed. Click “Create wallpapers” to apply it."))
}

func changeCount(back, ahead int) {
	settings.Calendar.MonthsBack += back
	settings.Calendar.MonthsAhead += ahead
	onLayoutChanged()
}

// geometry of the preview: the screen rectangle and the scale of the grid.
type geometry struct {
	x, y, w, h, s float64 // s: preview pixels per calendar unit
	pal, rows     int
}

func previewGeometry(h uintptr) geometry {
	var r [4]int32
	user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
	ew, eh := previewScreenSize()
	k := min(float64(r[2])/float64(ew), float64(r[3])/float64(eh))
	g := geometry{w: float64(ew) * k, h: float64(eh) * k, s: settings.Calendar.scaleFor(ew, eh) * k}
	g.x, g.y = (float64(r[2])-g.w)/2, (float64(r[3])-g.h)/2
	g.pal, g.rows = settings.Calendar.grid(ew, eh)
	return g
}

func (g geometry) cell(pal, rows int) [4]int32 {
	x := g.x + g.w - (calMargin+calWidth+float64(pal)*(calWidth+calGap))*g.s
	y := g.y + (calMargin+float64(rows)*(calHeight+calGap))*g.s
	return [4]int32{int32(x), int32(y), int32(x + calWidth*g.s), int32(y + calHeight*g.s)}
}

func (g geometry) hitTest(l uintptr) (int, int, bool) {
	x, y := int32(int16(l)), int32(int16(l>>16))
	for k := 0; k < g.pal; k++ {
		for w := 0; w < g.rows; w++ {
			if p := g.cell(k, w); x >= p[0] && x < p[2] && y >= p[1] && y < p[3] {
				return k, w, true
			}
		}
	}
	return -1, -1, false
}

func previewProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F:
		paintPreview(h)
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		k, rowIdx, ok := previewGeometry(h).hitTest(l)
		if !ok {
			return 0
		}
		ew, eh := previewScreenSize()
		for _, p := range settings.Calendar.arrange(ew, eh) {
			if p.Column == k && p.Row == rowIdx {
				dragging, dragged, targetCol, targetRow = true, p.Offset, k, rowIdx
				user32.NewProc("SetCapture").Call(h)
				selected = p.Offset
				refreshStyle()
			}
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if dragging {
			if k, rowIdx, _ := previewGeometry(h).hitTest(l); k != targetCol || rowIdx != targetRow {
				targetCol, targetRow = k, rowIdx
				redrawPreview()
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if dragging {
			dragging = false
			user32.NewProc("ReleaseCapture").Call()
			ew, eh := previewScreenSize()
			k, rowIdx, ok := previewGeometry(h).hitTest(l)
			changed := ok
			for _, p := range settings.Calendar.arrange(ew, eh) {
				if p.Offset == dragged && p.Column == k && p.Row == rowIdx {
					changed = false
				}
			}
			if changed {
				settings.Calendar = settings.Calendar.move(dragged, k, rowIdx, ew, eh)
				onLayoutChanged()
			}
			redrawPreview()
		}
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		dragging = false
		redrawPreview()
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

func (g geometry) cellRect(pal, rows int) image.Rectangle {
	p := g.cell(pal, rows)
	return image.Rect(int(p[0]), int(p[1]), int(p[2]), int(p[3]))
}

// blendRoundRect draws a translucent rounded box over the image.
func blendRoundRect(o *image.RGBA, r image.Rectangle, radius float64, c color.NRGBA) {
	t := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	fillRoundRect(t, t.Bounds(), radius, c)
	draw.Draw(o, r, t, image.Point{}, draw.Over)
}

// paintPreview composes the image in memory with the real photo and colors,
// adds the month names and copies it to the window.
func paintPreview(h uintptr) {
	var ps [72]byte // PAINTSTRUCT
	var rc [4]int32
	dc, _, _ := user32.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user32.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&rc)))
	width, height := int(rc[2]), int(rc[3])
	if width <= 0 || height <= 0 {
		return
	}
	o := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(o, o.Bounds(), image.NewUniform(pal.card), image.Point{}, draw.Src)

	g := previewGeometry(h)
	screenRect := image.Rect(int(g.x), int(g.y), int(g.x+g.w), int(g.y+g.h))
	draw.Draw(o, screenRect, image.NewUniform(color.RGBA{126, 160, 190, 255}), image.Point{}, draw.Src)
	photoMu.Lock()
	if previewPhoto != nil {
		draw.Draw(o, screenRect, previewPhoto, image.Point{}, draw.Src)
	}
	photoMu.Unlock()
	corner := 14 * g.s
	for k := 0; k < g.pal; k++ {
		for w := 0; w < g.rows; w++ {
			blendRoundRect(o, g.cellRect(k, w), corner, color.NRGBA{255, 255, 255, 45})
		}
	}
	type label struct {
		r    [4]int32
		m    int
		dark bool
	}
	var labels []label
	ew, eh := previewScreenSize()
	for _, p := range settings.Calendar.arrange(ew, eh) {
		r := g.cellRect(p.Column, p.Row)
		look := settings.Calendar.monthStyle(p.Offset)
		if dragging && p.Offset == dragged {
			look.Opacity /= 3
		}
		if p.Offset == selected {
			blendRoundRect(o, r.Inset(-3), corner+3, selectionColor) // selection border
			if photoMu.Lock(); previewPhoto != nil {
				draw.Draw(o, r, previewPhoto, r.Min.Sub(screenRect.Min), draw.Src)
			} else {
				draw.Draw(o, r, image.NewUniform(color.RGBA{126, 160, 190, 255}), image.Point{}, draw.Src)
			}
			photoMu.Unlock()
		}
		dark := needsDarkText(o, r, look)
		blendRoundRect(o, r, corner, look.textColor())
		labels = append(labels, label{g.cell(p.Column, p.Row), p.Offset, dark})
	}
	if dragging && targetCol >= 0 {
		blendRoundRect(o, g.cellRect(targetCol, targetRow), corner, selectionColor)
		labels = append(labels, label{g.cell(targetCol, targetRow), dragged, true})
	}

	mem, done := memoryDC(dc, o)
	defer done()
	gdi32.NewProc("SelectObject").Call(mem, fontSmall)
	gdi32.NewProc("SetBkMode").Call(mem, 1)
	for _, n := range labels {
		textColor := uintptr(0xFFFFFF)
		if n.dark {
			textColor = 0x1E1612
		}
		gdi32.NewProc("SetTextColor").Call(mem, textColor)
		drawMonthName(mem, n.r, monthDate(n.m))
	}
	gdi32.NewProc("BitBlt").Call(dc, 0, 0, uintptr(width), uintptr(height), mem, 0, 0, 0x00CC0020)
}

func drawMonthName(dc uintptr, r [4]int32, d time.Time) {
	short := string([]rune(monthNames[language][d.Month()-1])[:3])
	center := (r[1] + r[3]) / 2
	top, bottom := [4]int32{r[0], r[1], r[2], center}, [4]int32{r[0], center, r[2], r[3]}
	drawText := user32.NewProc("DrawTextW")
	drawText.Call(dc, u16(short), ^uintptr(0), uintptr(unsafe.Pointer(&top)), 0x1|0x8|0x20)               // centered, bottom, single line
	drawText.Call(dc, u16(fmt.Sprint(d.Year())), ^uintptr(0), uintptr(unsafe.Pointer(&bottom)), 0x1|0x20) // centered, single line
}
