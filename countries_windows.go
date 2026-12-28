package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- choosing the country for holidays ----------

var foundCountries []countryInfo // on the list now

func automaticCountryText() string {
	return fmt.Sprintf(tr("Automatycznie (%s)", "Automatic (%s)"), names().Countries[automaticCountry()])
}

// fieldText returns the text typed in a field.
func fieldText(id int) string {
	var b [64]uint16
	user32.NewProc("GetWindowTextW").Call(controls[id], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b[:])
}

// searchCountry shows countries that fit the typed text. Without a text, the
// automatic choice is first.
func searchCountry() {
	text := fieldText(idCountrySearch)
	foundCountries = nil
	if text == "" {
		foundCountries = append(foundCountries, countryInfo{"", automaticCountryText()})
	}
	for _, c := range countryList() {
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
	k := &settings.Calendar
	if i < 0 || i >= len(foundCountries) || foundCountries[i].code == k.Country && k.Holidays {
		return
	}
	k.Country, k.Holidays = foundCountries[i].code, true
	changed()
}

// chooseFirstCountry runs when Enter is pressed in the search field.
func chooseFirstCountry() {
	if f, _, _ := user32.NewProc("GetFocus").Call(); f == controls[idCountrySearch] && len(foundCountries) > 0 {
		sendTo(idCountryList, 0x0186, 0, 0) // LB_SETCURSEL
		chooseCountry(0)
	}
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
