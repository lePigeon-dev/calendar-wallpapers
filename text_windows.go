package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"time"
	"unsafe"
)

// ---------- font, text size and text colors ----------

const (
	textClass   = "CalendarWallpapersText"
	sampleClass = "CalendarWallpapersSample"
	textWidth   = 720
	textHeight  = 478
)

var textWindow uintptr // 0 when closed

func textColor() rgb    { return settings.Calendar.TextColor.orDefault(rgb{255, 255, 255}) }
func sundayColor() rgb  { return settings.Calendar.SundayColor.orDefault(rgb{214, 40, 40}) }
func outlineColor() rgb { return settings.Calendar.OutlineColor.orDefault(rgb{0, 0, 0}) }

// pickInto asks for a color and stores it.
func pickInto(owner uintptr, target **rgb, current rgb) bool {
	c, ok := pickColor(owner, current)
	if ok {
		*target = &c
	}
	return ok
}

func openText() {
	if textWindow != 0 {
		showPopup(textWindow)
		return
	}
	var add popupAdder
	if textWindow, add = newPopup(textClass, textWidth, textHeight, false); textWindow == 0 {
		return
	}
	const noPrefix, tabStop = 0x80, 0x00010000
	add(0, "STATIC", tr("Czcionka", "Font"), fontSemibold, noPrefix, 20, 16, 310, 22)
	for i, n := range [][2]string{{"Nowoczesna", "Modern"}, {"Zaokrąglona", "Rounded"}, {"Szeryfowa", "Serif"}, {"Wąska", "Narrow"}, {"Odręczna", "Handwritten"}} {
		key := fontOrder[i]
		add.button(idTextFont+i, buttonSpec{buttonKind: kindChoice, isActive: func() bool { return settings.Calendar.normalized().Font == key }},
			tr(n[0], n[1]), 20+i%3*106, 42+i/3*38, 100, 32)
	}
	controls[idTextScaleLabel] = add(0, "STATIC", "", fontSemibold, noPrefix, 20, 128, 310, 22)
	sliders[idTextScale] = &slider{min: minTextScale / 5, max: maxTextScale / 5, step: 2}
	add(idTextScale, sliderClass, "", fontRegular, tabStop, 14, 150, 324, 26)

	auto, custom := tr("Automatyczny", "Automatic"), tr("Własny", "Custom")
	add(0, "STATIC", tr("Kolor tekstu", "Text color"), fontSemibold, noPrefix, 20, 190, 310, 22)
	add.button(idTextAuto, buttonSpec{buttonKind: kindSegmentLeft, isActive: func() bool { return settings.Calendar.TextColor == nil }}, auto, 20, 214, 122, 30)
	add.button(idTextCustom, buttonSpec{buttonKind: kindSegmentRight, isActive: func() bool { return settings.Calendar.TextColor != nil }}, custom, 142, 214, 80, 30)
	add.button(idTextColor, buttonSpec{buttonKind: kindSwatch, swatch: textColor}, tr("Zmień…", "Change…"), 232, 214, 100, 30)
	add(0, "STATIC", tr("Kolor niedziel", "Sunday color"), fontSemibold, noPrefix, 20, 256, 310, 22)
	add.button(idSundayAuto, buttonSpec{buttonKind: kindSegmentLeft, isActive: func() bool { return settings.Calendar.SundayColor == nil }}, auto, 20, 280, 122, 30)
	add.button(idSundayCustom, buttonSpec{buttonKind: kindSegmentRight, isActive: func() bool { return settings.Calendar.SundayColor != nil }}, custom, 142, 280, 80, 30)
	add.button(idSundayColor, buttonSpec{buttonKind: kindSwatch, swatch: sundayColor}, tr("Zmień…", "Change…"), 232, 280, 100, 30)
	k := add(0, "STATIC", tr("Automatyczny kolor sam robi się jasny lub ciemny, zależnie od tła kalendarza i zdjęcia.",
		"Automatic colors turn light or dark depending on the calendar background and the photo."), fontRegular, noPrefix, 356, 344, 344, 62)
	mutedLabels[k] = true

	add(0, "STATIC", tr("Obwódka tekstu", "Text outline"), fontSemibold, noPrefix, 20, 322, 310, 22)
	outline := func(m string) func() bool {
		return func() bool { return settings.Calendar.normalized().OutlineMode == m }
	}
	add.button(idOutlineAuto, buttonSpec{buttonKind: kindSegmentLeft, isActive: outline(outlineAuto)}, tr("Automatyczna", "Automatic"), 20, 346, 122, 30)
	add.button(idOutlineCustom, buttonSpec{buttonKind: kindSegmentMiddle, isActive: outline(outlineCustom)}, tr("Własna", "Custom"), 142, 346, 100, 30)
	add.button(idOutlineNone, buttonSpec{buttonKind: kindSegmentRight, isActive: outline(outlineNone)}, tr("Brak", "None"), 242, 346, 90, 30)
	controls[idOutlineLabel] = add(0, "STATIC", "", fontRegular, noPrefix, 20, 392, 206, 20)
	sliders[idOutlineStrength] = &slider{min: 1, max: 10, step: 1}
	add(idOutlineStrength, sliderClass, "", fontRegular, tabStop, 14, 414, 212, 26)
	add.button(idOutlineColor, buttonSpec{buttonKind: kindSwatch, swatch: outlineColor}, tr("Zmień…", "Change…"), 232, 400, 100, 30)

	add(idTextSample, sampleClass, "", fontRegular, 0, 356, 20, 344, 312)
	add.button(idTextReset, buttonSpec{buttonKind: kindNormal}, tr("Przywróć domyślne", "Reset"), 402, 424, 160, 34)
	add.button(idTextDone, buttonSpec{buttonKind: kindPrimary}, tr("Gotowe", "Done"), 570, 424, 130, 34)
	refreshText()
	showPopup(textWindow)
}

// refreshText shows the current text settings, if the window is open.
func refreshText() {
	if textWindow == 0 {
		return
	}
	k := settings.Calendar.normalized()
	setLabel(idTextScaleLabel, fmt.Sprintf(tr("Rozmiar tekstu: %d%%", "Text size: %d%%"), k.TextScale))
	setSlider(idTextScale, k.TextScale/5)
	setLabel(idOutlineLabel, fmt.Sprintf(tr("Siła: %d%%", "Strength: %d%%"), k.OutlineStrength))
	setSlider(idOutlineStrength, k.OutlineStrength/10)
	setEnabled(idOutlineStrength, k.OutlineMode == outlineCustom)
	setEnabled(idOutlineColor, k.OutlineMode == outlineCustom)
	setEnabled(idTextColor, k.TextColor != nil)
	setEnabled(idSundayColor, k.SundayColor != nil)
	for id := idTextFont; id <= idTextDone; id++ {
		if id != idTextScaleLabel && id != idOutlineLabel {
			invalidate(id)
		}
	}
}

func onTextCommand(id int) {
	k := &settings.Calendar
	switch id {
	case idTextFont, idTextFont1, idTextFont2, idTextFont3, idTextFont4:
		k.Font = fontOrder[id-idTextFont]
	case idTextAuto:
		k.TextColor = nil
	case idSundayAuto:
		k.SundayColor = nil
	case idTextCustom, idTextColor:
		if id == idTextCustom && k.TextColor != nil || !pickInto(textWindow, &k.TextColor, textColor()) {
			return
		}
	case idSundayCustom, idSundayColor:
		if id == idSundayCustom && k.SundayColor != nil || !pickInto(textWindow, &k.SundayColor, sundayColor()) {
			return
		}
	case idOutlineAuto:
		k.OutlineMode = outlineAuto
	case idOutlineCustom:
		k.OutlineMode = outlineCustom
	case idOutlineNone:
		k.OutlineMode = outlineNone
	case idOutlineColor:
		if !pickInto(textWindow, &k.OutlineColor, outlineColor()) {
			return
		}
	case idTextReset:
		k.OutlineMode, k.OutlineColor, k.OutlineStrength = outlineAuto, nil, 50
		k.Font, k.TextScale, k.TextColor, k.SundayColor = defaultFont, 100, nil, nil
	case idTextDone, 2: // 2 = Escape
		closePopup(textWindow)
		return
	default:
		return
	}
	refreshText()
	onLayoutChanged()
}

func textProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		paintCard(w, textWidth, textHeight)
		return 1
	case 0x002B, 0x0138: // WM_DRAWITEM, WM_CTLCOLORSTATIC
		return windowProc(h, m, w, l)
	case 0x0111: // WM_COMMAND
		if n := w >> 16 & 0xFFFF; n == 0 || n == 5 {
			onTextCommand(int(w & 0xFFFF))
		}
		return 0
	case 0x0010: // WM_CLOSE
		closePopup(h)
		return 0
	case 0x0002: // WM_DESTROY
		textWindow = 0
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

// sampleProc paints the selected month as it will look on the wallpaper.
func sampleProc(h, m, w, l uintptr) uintptr {
	if uint32(m) == 0x0014 { // WM_ERASEBKGND
		return 1
	}
	if uint32(m) != 0x000F { // WM_PAINT
		r, _, _ := defWindowProc.Call(h, m, w, l)
		return r
	}
	var ps [72]byte // PAINTSTRUCT
	var rc [4]int32
	dc, _, _ := user32.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user32.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	user32.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&rc)))
	width, height := int(rc[2]), int(rc[3])
	if width <= 0 || height <= 0 {
		return 0
	}
	o := newCanvas(width, height, color.NRGBA{126, 160, 190, 255})
	photoMu.Lock()
	if p := previewPhoto; p != nil {
		if scaled := fitToScreen(p, width, height); scaled != nil {
			draw.Draw(o, o.Rect, scaled, image.Point{}, draw.Src)
		}
	}
	photoMu.Unlock()
	month := settings.Calendar.metrics()
	scale := math.Min(float64(windowDPI)/96, math.Min(float64(width-pxi(16))/month.width, float64(height-pxi(16))/month.height))
	if paint, err := newMonthPainter(settings.Calendar, scale, time.Now()); err == nil {
		d := monthDate(selected)
		g := paint(time.Date(d.Year(), d.Month(), 1, 12, 0, 0, 0, time.UTC), settings.Calendar.monthStyle(selected))
		g.r = g.r.Add(image.Pt((width-g.r.Dx())/2, (height-g.r.Dy())/2))
		drawMonths(o, []monthImage{g})
	}
	mem, done := memoryDC(dc, o)
	defer done()
	blit(dc, mem, 0, 0, width, height)
	return 0
}
