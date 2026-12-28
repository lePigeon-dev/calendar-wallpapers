package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- holidays, today and week numbers ----------

const (
	daysClass  = "CalendarWallpapersDays"
	daysWidth  = 1010
	daysHeight = 432
)

var (
	daysWindow     uintptr // 0 when closed
	allCountries   []countryInfo
	foundCountries []countryInfo // on the list now
)

func holidayColor() rgb { return settings.Calendar.HolidayColor.orDefault(rgb{214, 40, 40}) }
func todayColor() rgb   { return settings.Calendar.TodayColor.orDefault(rgb{255, 255, 255}) }

func (c *rgb) orDefault(d rgb) rgb {
	if c == nil {
		return d
	}
	return *c
}

func openDays() {
	if daysWindow != 0 {
		showPopup(daysWindow)
		return
	}
	var add popupAdder
	if daysWindow, add = newPopup(daysClass, daysWidth, daysHeight, false); daysWindow == 0 {
		return
	}
	const noPrefix, tabStop = 0x80, 0x00010000
	k := func() *calendar { return &settings.Calendar }
	auto, custom, change := tr("Automatyczny", "Automatic"), tr("Własny", "Custom"), tr("Zmień…", "Change…")

	add.button(idHolidays, buttonSpec{buttonKind: kindToggle, isActive: func() bool { return k().Holidays }}, tr("Zaznaczaj oficjalne święta", "Mark official holidays"), 20, 14, 310, 28)
	add(0, "STATIC", tr("Kolor świąt", "Holiday color"), fontSemibold, noPrefix, 20, 54, 310, 22)
	add.button(idHolidayAuto, buttonSpec{buttonKind: kindSegmentLeft, isActive: func() bool { return k().HolidayColor == nil }}, auto, 20, 78, 122, 30)
	add.button(idHolidayCustom, buttonSpec{buttonKind: kindSegmentRight, isActive: func() bool { return k().HolidayColor != nil }}, custom, 142, 78, 80, 30)
	add.button(idHolidayColor, buttonSpec{buttonKind: kindSwatch, swatch: holidayColor}, change, 232, 78, 100, 30)

	add(0, "STATIC", tr("Wyróżnienie dzisiejszego dnia", "Highlight today"), fontSemibold, noPrefix, 20, 134, 310, 22)
	today := func(t string) func() bool { return func() bool { return k().normalized().Today == t } }
	add.button(idTodayNone, buttonSpec{buttonKind: kindSegmentLeft, isActive: today(todayNone)}, tr("Brak", "None"), 20, 158, 84, 30)
	add.button(idTodayBold, buttonSpec{buttonKind: kindSegmentMiddle, isActive: today(todayBold)}, tr("Pogrubienie", "Bold"), 104, 158, 118, 30)
	add.button(idTodayBackground, buttonSpec{buttonKind: kindSegmentRight, isActive: today(todayBackground)}, tr("Tło", "Background"), 222, 158, 110, 30)
	add(0, "STATIC", tr("Kolor dzisiejszego dnia", "Color of today"), fontSemibold, noPrefix, 20, 200, 310, 22)
	add.button(idTodayAuto, buttonSpec{buttonKind: kindSegmentLeft, isActive: func() bool { return k().TodayColor == nil }}, auto, 20, 224, 122, 30)
	add.button(idTodayCustom, buttonSpec{buttonKind: kindSegmentRight, isActive: func() bool { return k().TodayColor != nil }}, custom, 142, 224, 80, 30)
	add.button(idTodayColor, buttonSpec{buttonKind: kindSwatch, swatch: todayColor}, change, 232, 224, 100, 30)
	n := add(0, "STATIC", tr("Z tą opcją tapety odświeżają się codziennie.", "With this option wallpapers are refreshed every day."), fontRegular, noPrefix, 20, 260, 312, 40)
	mutedLabels[n] = true

	add.button(idWeekNumbers, buttonSpec{buttonKind: kindToggle, isActive: func() bool { return k().WeekNumbers }}, tr("Numery tygodni", "Week numbers"), 20, 316, 310, 28)

	add(0, "STATIC", tr("Święta kraju", "Holidays of"), fontSemibold, noPrefix, 356, 16, 290, 22)
	controls[idCountryNow] = add(0, "STATIC", "", fontRegular, noPrefix, 356, 38, 290, 20)
	n = add(0, "STATIC", tr("Szukaj:", "Search:"), fontRegular, noPrefix, 356, 72, 70, 20)
	mutedLabels[n] = true
	add(idCountrySearch, "EDIT", "", fontRegular, tabStop|0x0080, 434, 73, 206, 19)
	list := add(idCountryList, "LISTBOX", "", fontRegular, tabStop|0x00200000|0x0001|0x0010|0x0040|0x0100, 358, 104, 286, 260)
	sendMsg.Call(list, 0x01A0, 0, px(26)) // LB_SETITEMHEIGHT
	if darkActive {
		if p := windows.NewLazySystemDLL("uxtheme.dll").NewProc("SetWindowTheme"); p.Find() == nil {
			p.Call(list, u16("DarkMode_Explorer"), 0)
		}
	}
	allCountries = countryList()
	searchCountry()

	add(idDaysSample, sampleClass, "", fontRegular, 0, 670, 20, 320, 344)
	add.button(idDaysDone, buttonSpec{buttonKind: kindPrimary}, tr("Gotowe", "Done"), daysWidth-20-130, 382, 130, 34)
	refreshDays()
	showPopup(daysWindow)
	user32.NewProc("SetFocus").Call(controls[idCountrySearch]) // a country can be typed right away
}

func countryName(code string) string { return names().Countries[code] }

func automaticCountryText() string {
	return fmt.Sprintf(tr("Automatycznie (%s)", "Automatic (%s)"), countryName(automaticCountry()))
}

// searchCountry shows countries that fit the typed text. The automatic choice
// is always first.
func searchCountry() {
	var b [64]uint16
	user32.NewProc("GetWindowTextW").Call(controls[idCountrySearch], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	text := windows.UTF16ToString(b[:])
	foundCountries = nil
	if text == "" {
		foundCountries = append(foundCountries, countryInfo{"", automaticCountryText()})
	}
	for _, c := range allCountries {
		if text == "" || c.matches(text) {
			foundCountries = append(foundCountries, c)
		}
	}
	sendTo(idCountryList, 0x000B, 0, 0) // WM_SETREDRAW
	sendTo(idCountryList, 0x0184, 0, 0) // LB_RESETCONTENT
	for i, c := range foundCountries {
		sendTo(idCountryList, 0x0180, 0, u16(c.name)) // LB_ADDSTRING
		if c.code == settings.Calendar.Country {
			sendTo(idCountryList, 0x0186, uintptr(i), 0) // LB_SETCURSEL
		}
	}
	sendTo(idCountryList, 0x000B, 1, 0)
	invalidate(idCountryList)
}

func chooseCountry(i int) {
	if i < 0 || i >= len(foundCountries) || foundCountries[i].code == settings.Calendar.Country && settings.Calendar.Holidays {
		return
	}
	settings.Calendar.Country, settings.Calendar.Holidays = foundCountries[i].code, true
	refreshDays()
	onLayoutChanged()
}

func paintCountry(d *drawItem) {
	i := int(int32(d.ItemID))
	w, h := int(d.Rc[2]-d.Rc[0]), int(d.Rc[3]-d.Rc[1])
	if w <= 0 || h <= 0 || i < 0 || i >= len(foundCountries) {
		return
	}
	o := newCanvas(w, h, pal.card)
	textColor, fnt := colorRef(pal.text), fontRegular
	if d.State&1 != 0 {
		blendRoundRect(o, o.Rect.Inset(1), pxf(4), pal.selected)
		textColor, fnt = colorRef(pal.accentText), fontSemibold
	}
	mem, done := memoryDC(d.DC, o)
	defer done()
	flags := uintptr(0x4 | 0x8000) // vertically centered, "…" at the end
	if rightToLeft() {
		flags |= 0x2
	}
	drawTextIn(mem, fnt, foundCountries[i].name, [4]int32{int32(pxi(10)), 0, int32(w - pxi(8)), int32(h)}, textColor, flags)
	blit(d.DC, mem, int(d.Rc[0]), int(d.Rc[1]), w, h)
}

func refreshDays() {
	if daysWindow == 0 {
		return
	}
	k := settings.Calendar.normalized()
	name := automaticCountryText()
	if k.Country != "" {
		name = countryName(k.country())
	}
	setLabel(idCountryNow, name)
	setEnabled(idHolidayAuto, k.Holidays)
	setEnabled(idHolidayCustom, k.Holidays)
	setEnabled(idHolidayColor, k.Holidays && k.HolidayColor != nil)
	setEnabled(idTodayAuto, k.Today != todayNone)
	setEnabled(idTodayCustom, k.Today != todayNone)
	setEnabled(idTodayColor, k.Today != todayNone && k.TodayColor != nil)
	for id := idHolidays; id <= idDaysDone; id++ {
		if id != idCountryNow && id != idCountrySearch {
			invalidate(id)
		}
	}
}

func onDaysCommand(id int) {
	k := &settings.Calendar
	switch id {
	case idHolidays:
		k.Holidays = !k.Holidays
	case idHolidayAuto:
		k.HolidayColor = nil
	case idHolidayCustom, idHolidayColor:
		if id == idHolidayCustom && k.HolidayColor != nil || !pickInto(daysWindow, &k.HolidayColor, holidayColor()) {
			return
		}
	case idTodayNone:
		k.Today = todayNone
	case idTodayBold:
		k.Today = todayBold
	case idTodayBackground:
		k.Today = todayBackground
	case idTodayAuto:
		k.TodayColor = nil
	case idTodayCustom, idTodayColor:
		if id == idTodayCustom && k.TodayColor != nil || !pickInto(daysWindow, &k.TodayColor, todayColor()) {
			return
		}
	case idWeekNumbers:
		k.WeekNumbers = !k.WeekNumbers
	case 1: // Enter chooses the first country found
		if f, _, _ := user32.NewProc("GetFocus").Call(); f == controls[idCountrySearch] && len(foundCountries) > 0 {
			sendTo(idCountryList, 0x0186, 0, 0)
			chooseCountry(0)
		}
		return
	case idDaysDone, 2: // 2 = Escape
		closePopup(daysWindow)
		return
	default:
		return
	}
	refreshDays()
	onLayoutChanged()
}

func daysProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		o := newCanvas(pxi(daysWidth), pxi(daysHeight), pal.card)
		drawBox(o, imageRect(428, 68, 218, 28), pxf(6), pal.card, pal.strongBorder)   // search
		drawBox(o, imageRect(356, 102, 290, 264), pxf(6), pal.card, pal.strongBorder) // list
		mem, done := memoryDC(w, o)
		defer done()
		blit(w, mem, 0, 0, o.Rect.Dx(), o.Rect.Dy())
		return 1
	case 0x002B: // WM_DRAWITEM
		if d := (*drawItem)(*(*unsafe.Pointer)(unsafe.Pointer(&l))); d.CtlID == idCountryList {
			paintCountry(d)
			return 1
		}
		return windowProc(h, m, w, l)
	case 0x0138, 0x0133, 0x0134: // WM_CTLCOLORSTATIC, WM_CTLCOLOREDIT, WM_CTLCOLORLISTBOX
		return windowProc(h, m, w, l)
	case 0x0111: // WM_COMMAND
		id, n := int(w&0xFFFF), w>>16&0xFFFF
		switch {
		case id == idCountrySearch:
			if n == 0x0300 && daysWindow != 0 { // EN_CHANGE
				searchCountry()
			}
		case id == idCountryList:
			if n == 1 { // LBN_SELCHANGE
				chooseCountry(int(int32(sendTo(idCountryList, 0x0188, 0, 0))))
			}
		case n == 0 || n == 5:
			onDaysCommand(id)
		}
		return 0
	case 0x0010: // WM_CLOSE
		closePopup(h)
		return 0
	case 0x0002: // WM_DESTROY
		daysWindow = 0
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}
