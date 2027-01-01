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

	xdraw "golang.org/x/image/draw"
	"golang.org/x/sys/windows"
)

// ---------- arranging calendars on the screen preview ----------

const (
	previewClass = "CalendarWallpapersPreview"
	sampleClass  = "CalendarWallpapersSample"
	photoZoom    = 3 // size of previewPhoto compared to the preview
)

var (
	dragged              int // month being dragged
	dragging             bool
	targetCol, targetRow = -1, -1
	selected             int // month whose background is being edited

	photoMu      sync.Mutex
	previewPhoto *image.RGBA // photo behind the preview, larger than it for the close-up
	customColors [16]uint32  // colors kept by the color dialog
)

// loadPreviewPhoto prepares the user's first photo in the background.
// previewOutdated means that the photo has to be loaded when the window is shown.
var previewOutdated bool

func loadPreviewPhoto() {
	visible, _, _ := user32.NewProc("IsWindowVisible").Call(mainWindow)
	if previewOutdated = visible == 0; previewOutdated {
		return
	}
	u, g := settingsCopy(), previewGeometry(controls[idPreview])
	go func() {
		defer func() { _ = recover() }()
		var t *image.RGBA
		if p := firstPhoto(u, paths.output); p != "" {
			t, _ = loadFitted(p, int(g.w)*photoZoom, int(g.h)*photoZoom)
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
	n := monthTitle(d)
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

func setTransparency(n int) {
	k := &settings.Calendar
	s := k.monthStyle(selected)
	if s.Opacity != 100-n {
		s.Opacity = 100 - n
		k.setStyle(selected, !oneMonth, s)
	}
}

var typing, fillingEdits bool

// refreshEdits updates the number fields, except the one the user is typing in.
func refreshEdits() {
	if typing {
		return
	}
	fillingEdits = true
	setControlText(controls[idTransparencyValue], fmt.Sprint(100-settings.Calendar.monthStyle(selected).Opacity))
	if settings.Minutes > 0 {
		setControlText(controls[idMinutes], fmt.Sprint(settings.Minutes))
	}
	fillingEdits = false
}

func typedTransparency() {
	n, err := strconv.Atoi(fieldText(idTransparencyValue))
	if err != nil || fillingEdits || busy {
		return
	}
	typing = true
	setTransparency(min(n, 100))
	changed()
	typing = false
}

type chooseColor struct {
	Size                 uint32
	Owner, Inst          uintptr
	Result               uint32
	Custom               *uint32
	Flags                uint32
	Data, Hook, Template uintptr
}

func pickColor(owner uintptr, current rgb) (rgb, bool) {
	c := chooseColor{Owner: owner, Result: uint32(current.R) | uint32(current.G)<<8 | uint32(current.B)<<16, Custom: &customColors[0], Flags: 1 | 2}
	c.Size = uint32(unsafe.Sizeof(c))
	r, _, _ := windows.NewLazySystemDLL("comdlg32.dll").NewProc("ChooseColorW").Call(uintptr(unsafe.Pointer(&c)))
	return rgb{uint8(c.Result), uint8(c.Result >> 8), uint8(c.Result >> 16)}, r != 0
}

func backgroundColor() rgb {
	look := settings.Calendar.monthStyle(selected)
	return rgb{look.R, look.G, look.B}
}

func previewScreenSize() (int, int) {
	w, h := screenSize()
	if w <= 0 || h <= 0 {
		return 1920, 1080
	}
	return w, h
}

// hintText explains the preview and tells how many months fit.
func hintText() string {
	w, h := previewScreenSize()
	k := settings.Calendar
	cols, rows := k.grid(w, h)
	t := tr("Przeciągnij miesiąc, żeby go przestawić.", "Drag a month to move it.")
	if total := k.MonthsBack + k.MonthsAhead + 1; total > cols*rows {
		return t + fmt.Sprintf(tr("\nMieści się tylko %d z %d miesięcy. Zmniejsz rozmiar.",
			"\nOnly %d of %d months fit. Make the calendars smaller."), cols*rows, total)
	}
	return t + fmt.Sprintf(tr("\nTwój ekran (%d×%d) mieści do %d miesięcy w tym rozmiarze.",
		"\nYour screen (%d×%d) fits up to %d months at this size."), w, h, cols*rows)
}

func redrawPreview() {
	invalidate(idPreview)
	invalidate(idSample)
}

// geometry of the preview: the screen rectangle and the scale of the grid.
type geometry struct {
	x, y, w, h, s float64 // s: preview pixels per calendar unit
	cols, rows    int
}

func previewGeometry(h uintptr) geometry {
	var r [4]int32
	user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
	ew, eh := previewScreenSize()
	k := min(float64(r[2])/float64(ew), float64(r[3])/float64(eh))
	g := geometry{w: float64(ew) * k, h: float64(eh) * k, s: settings.Calendar.scaleFor(ew, eh) * k}
	g.x, g.y = (float64(r[2])-g.w)/2, (float64(r[3])-g.h)/2
	g.cols, g.rows = settings.Calendar.grid(ew, eh)
	return g
}

func (g geometry) cell(cols, rows int) [4]int32 {
	m := settings.Calendar.metrics()
	x := g.x + g.w - (calMargin+m.width+float64(cols)*(m.width+calGap))*g.s
	y := g.y + (calMargin+float64(rows)*(m.height+calGap))*g.s
	return [4]int32{int32(x), int32(y), int32(x + m.width*g.s), int32(y + m.height*g.s)}
}

func (g geometry) hitTest(l uintptr) (int, int, bool) {
	x, y := int32(int16(l)), int32(int16(l>>16))
	for k := 0; k < g.cols; k++ {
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
		col, row, ok := previewGeometry(h).hitTest(l)
		if !ok {
			return 0
		}
		ew, eh := previewScreenSize()
		for _, p := range settings.Calendar.arrange(ew, eh) {
			if p.Column == col && p.Row == row {
				dragging, dragged, targetCol, targetRow = true, p.Offset, col, row
				user32.NewProc("SetCapture").Call(h)
				selected = p.Offset
				refreshWindow()
			}
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if dragging {
			if col, row, _ := previewGeometry(h).hitTest(l); col != targetCol || row != targetRow {
				targetCol, targetRow = col, row
				redrawPreview()
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if dragging {
			dragging = false
			user32.NewProc("ReleaseCapture").Call()
			ew, eh := previewScreenSize()
			col, row, ok := previewGeometry(h).hitTest(l)
			moved := ok
			for _, p := range settings.Calendar.arrange(ew, eh) {
				if p.Offset == dragged && p.Column == col && p.Row == row {
					moved = false
				}
			}
			if moved {
				settings.Calendar = settings.Calendar.move(dragged, col, row, ew, eh)
				changed()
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

func (g geometry) cellRect(cols, rows int) image.Rectangle {
	p := g.cell(cols, rows)
	return image.Rect(int(p[0]), int(p[1]), int(p[2]), int(p[3]))
}

// previewCanvas returns the photo at the size of the preview.
func previewCanvas(g geometry) *image.RGBA {
	o := newCanvas(int(g.w), int(g.h), color.NRGBA{126, 160, 190, 255})
	photoMu.Lock()
	defer photoMu.Unlock()
	if previewPhoto != nil {
		xdraw.ApproxBiLinear.Scale(o, o.Rect, previewPhoto, previewPhoto.Rect, draw.Src, nil)
	}
	return o
}

// previewStyles returns the months with their places and automatic text colors.
func previewStyles(g geometry, photo *image.RGBA) ([]position, map[monthStyle]bool) {
	months := settings.Calendar.arrange(previewScreenSize())
	var areas []area
	for _, p := range months {
		areas = append(areas, area{g.cellRect(p.Column, p.Row), settings.Calendar.monthStyle(p.Offset)})
	}
	return months, darkTextStyles(photo, areas)
}

// paintPreview shows the photo with the months in their places.
func paintPreview(h uintptr) {
	paintControl(h, func(o *image.RGBA) func(mem uintptr) {
		g := previewGeometry(h)
		x, y := int(g.x), int(g.y)
		g.x, g.y = 0, 0
		screen := previewCanvas(g)
		months, dark := previewStyles(g, screen)
		photo := image.NewRGBA(screen.Rect)
		copy(photo.Pix, screen.Pix)
		corner := 14 * g.s
		for k := 0; k < g.cols; k++ {
			for w := 0; w < g.rows; w++ {
				blendRoundRect(screen, g.cellRect(k, w), corner, color.NRGBA{255, 255, 255, 45})
			}
		}
		type label struct {
			r     [4]int32
			month int
			color color.NRGBA
		}
		var labels []label
		add := func(col, row, month int, c color.NRGBA) {
			r := g.cell(col, row)
			for i := range r {
				r[i] += int32([]int{x, y}[i%2])
			}
			labels = append(labels, label{r, month, c})
		}
		for _, p := range months {
			r := g.cellRect(p.Column, p.Row)
			look := settings.Calendar.monthStyle(p.Offset)
			text := settings.Calendar.textColors(dark[look]).normal
			if dragging && p.Offset == dragged {
				look.Opacity /= 3
			}
			if oneMonth && p.Offset == selected {
				blendRoundRect(screen, r.Inset(-3), corner+3, selectionColor)
				draw.Draw(screen, r, photo, r.Min, draw.Src)
			}
			blendRoundRect(screen, r, corner, look.fill())
			add(p.Column, p.Row, p.Offset, text)
		}
		if dragging && targetCol >= 0 {
			blendRoundRect(screen, g.cellRect(targetCol, targetRow), corner, selectionColor)
			add(targetCol, targetRow, dragged, color.NRGBA{18, 22, 30, 255})
		}
		draw.Draw(o, screen.Rect.Add(image.Pt(x, y)), screen, image.Point{}, draw.Src)
		return func(mem uintptr) {
			gdi32.NewProc("SelectObject").Call(mem, fontSmall)
			for _, n := range labels {
				gdi32.NewProc("SetTextColor").Call(mem, colorRef(n.color))
				drawMonthName(mem, n.r, monthDate(n.month))
			}
		}
	})
}

// paintSample shows the selected month as it will look on the wallpaper.
func paintSample(h uintptr) {
	paintControl(h, func(o *image.RGBA) func(uintptr) {
		g := previewGeometry(controls[idPreview])
		g.x, g.y = 0, 0
		months, dark := previewStyles(g, previewCanvas(g))
		k, size := settings.Calendar, settings.Calendar.metrics()
		scale := min(float64(windowDPI)/96, float64(o.Rect.Dx()-pxi(20))/size.width, float64(o.Rect.Dy()-pxi(20))/size.height)
		paint, err := newMonthPainter(k, scale, time.Now())
		if err != nil {
			return nil
		}
		d := monthDate(selected)
		m := paint(time.Date(d.Year(), d.Month(), 1, 12, 0, 0, 0, time.UTC), k.monthStyle(selected))
		m.r = m.r.Add(image.Pt((o.Rect.Dx()-m.r.Dx())/2, (o.Rect.Dy()-m.r.Dy())/2))

		draw.Draw(o, o.Rect, image.NewUniform(color.NRGBA{126, 160, 190, 255}), image.Point{}, draw.Src)
		photoMu.Lock()
		if previewPhoto != nil { // the part of the photo around the month
			w, height := float64(o.Rect.Dx())/scale*g.s*photoZoom, float64(o.Rect.Dy())/scale*g.s*photoZoom
			center := previewPhoto.Rect.Max.Div(2)
			for _, p := range months {
				if p.Offset == selected {
					r := g.cellRect(p.Column, p.Row)
					center = r.Min.Add(r.Max).Mul(photoZoom).Div(2)
				}
			}
			fit := func(c int, size float64, limit int) (int, int) {
				size = min(size, float64(limit))
				from := min(max(c-int(size/2), 0), limit-int(size))
				return from, from + int(size)
			}
			x0, x1 := fit(center.X, w, previewPhoto.Rect.Dx())
			y0, y1 := fit(center.Y, height, previewPhoto.Rect.Dy())
			xdraw.ApproxBiLinear.Scale(o, o.Rect, previewPhoto, image.Rect(x0, y0, x1, y1), draw.Src, nil)
		}
		photoMu.Unlock()
		drawMonth(o, m, dark[m.look])
		return nil
	})
}

func sampleProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		paintSample(h)
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

// paintControl handles WM_PAINT: the image is drawn in memory, then texts from
// the returned function, and the result is copied to the window.
func paintControl(h uintptr, paint func(o *image.RGBA) (texts func(mem uintptr))) {
	var ps [72]byte // PAINTSTRUCT
	var rc [4]int32
	dc, _, _ := user32.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user32.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&rc)))
	width, height := int(rc[2]), int(rc[3])
	if width <= 0 || height <= 0 {
		return
	}
	o := newCanvas(width, height, pal.card)
	texts := paint(o)
	mem, done := memoryDC(dc, o)
	defer done()
	if texts != nil {
		texts(mem)
	}
	blit(dc, mem, 0, 0, width, height)
}

func drawMonthName(dc uintptr, r [4]int32, d time.Time) {
	short := names().Short[d.Month()-1]
	center := (r[1] + r[3]) / 2
	top, bottom := [4]int32{r[0], r[1], r[2], center}, [4]int32{r[0], center, r[2], r[3]}
	drawTextW.Call(dc, u16(short), ^uintptr(0), uintptr(unsafe.Pointer(&top)), 0x1|0x8|0x20)               // centered, bottom, single line
	drawTextW.Call(dc, u16(fmt.Sprint(d.Year())), ^uintptr(0), uintptr(unsafe.Pointer(&bottom)), 0x1|0x20) // centered, single line
}
