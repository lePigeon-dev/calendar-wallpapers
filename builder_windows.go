package main

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// builder creates the controls of the main window. Coordinates are for 100%
// scaling. Controls get successive numbers unless named gives a fixed one.
type builder struct {
	page   int  // page of new controls, -1 = always visible
	card   bool // new controls are on a card, not on the window background
	nextID int
	name   int
}

const (
	noPrefix = 0x80 // SS_NOPREFIX
	tabStop  = 0x00010000
)

var (
	alwaysVisible []int // buttons that are not on a page
	defaultRed    = rgb{214, 40, 40}
)

func (b *builder) named(id int) *builder {
	b.name = id
	return b
}

func (b *builder) create(class string, fnt uintptr, look, x, y, w, h int) (int, uintptr) {
	id := b.name
	if b.name = 0; id == 0 {
		id = idFirstAutomatic + b.nextID
		b.nextID++
	}
	k, _, _ := user32.NewProc("CreateWindowExW").Call(0, u16(class), 0, uintptr(0x50000000|look), px(x), px(y), px(w), px(h), mainWindow, uintptr(id), 0, 0)
	sendMsg.Call(k, 0x0030, fnt, 1) // WM_SETFONT
	controls[id] = k
	onBackground[k] = !b.card
	if b.page >= 0 {
		pageControls[b.page] = append(pageControls[b.page], id)
	} else {
		alwaysVisible = append(alwaysVisible, id)
	}
	return id, k
}

func (b *builder) control(class string, look, x, y, w, h int) {
	b.create(class, fontRegular, look, x, y, w, h)
}

// value is a text that depends on the settings; nil = set with setLabel.
func (b *builder) value(fnt uintptr, muted bool, text func() string, x, y, w, h int) int {
	id, k := b.create("STATIC", fnt, noPrefix, x, y, w, h)
	mutedLabels[k] = muted
	addLabel(k, fnt)
	if text != nil {
		labels[id] = text
	}
	return id
}

func (b *builder) dynamic(text func() string, x, y, w int) int {
	return b.value(fontSemibold, false, text, x, y, w, 22)
}

func (b *builder) label(fnt uintptr, pl, en string, x, y, w, h int) {
	b.value(fnt, false, func() string { return tr(pl, en) }, x, y, w, h)
}

func (b *builder) note(pl, en string, x, y, w, h int) {
	b.value(fontRegular, true, func() string { return tr(pl, en) }, x, y, w, h)
}

func (b *builder) button(s buttonSpec, pl, en string, x, y, w, h int) int {
	s.onBackground = !b.card
	id, k := b.create("BUTTON", fontRegular, tabStop|0x0B, x, y, w, h) // BS_OWNERDRAW
	buttons[id] = s
	labels[id] = func() string { return tr(pl, en) }
	comctl32.NewProc("SetWindowSubclass").Call(k, subclassProc, 1, 0)
	return id
}

func (b *builder) toggle(active func() bool, click func(), pl, en string, y int) int {
	return b.button(buttonSpec{buttonKind: kindToggle, isActive: active, click: click}, pl, en, left, y, wide, 28)
}

type segment struct {
	pl, en string
	active func() bool
	click  func()
}

// segments is a row of options, of which one is active.
func (b *builder) segments(x, y, w int, list []segment) (ids []int) {
	for i, s := range list {
		kind := kindSegmentMiddle
		if i == 0 {
			kind = kindSegmentLeft
		} else if i == len(list)-1 {
			kind = kindSegmentRight
		}
		from, to := w*i/len(list), w*(i+1)/len(list)
		ids = append(ids, b.button(buttonSpec{buttonKind: kind, isActive: s.active, click: s.click}, s.pl, s.en, x+from, y, to-from, 30))
	}
	return
}

func (b *builder) slider(s slider, x, y, w, h int) int {
	look := tabStop
	if s.progress {
		look = 0
	}
	id, _ := b.create(sliderClass, fontRegular, look, x, y, w, h)
	sliders[id] = &s
	return id
}

// edit is a borderless field; its frame comes from pageFrames.
func (b *builder) edit(limit, x, y, w, h int) {
	look := tabStop | 0x0080 // ES_AUTOHSCROLL
	if limit < 10 {
		look |= 0x2000 | 0x0001 // digits only, centered
	}
	_, k := b.create("EDIT", fontRegular, look, x, y, w, h)
	sendMsg.Call(k, 0x00C5, uintptr(limit), 0) // EM_LIMITTEXT
}

func (b *builder) list(x, y, w, h int) {
	_, k := b.create("LISTBOX", fontRegular, tabStop|0x00200000|0x0001|0x0010|0x0040|0x0100, x, y, w, h) // owner-drawn, with a scroll bar
	sendMsg.Call(k, 0x01A0, 0, px(26))                                                                   // LB_SETITEMHEIGHT
}

// swatch is a button that shows and changes a color.
func (b *builder) swatch(c **rgb, auto rgb, x, y int) int {
	current := func() rgb {
		if *c == nil {
			return auto
		}
		return **c
	}
	return b.button(buttonSpec{buttonKind: kindSwatch, swatch: current, click: func() {
		if n, ok := pickColor(mainWindow, current()); ok {
			*c = &n
			changed()
		}
	}}, "Zmień…", "Change…", x, y, 126, 30)
}

// color is a choice between an automatic and a custom color.
func (b *builder) color(pl, en string, y int, c **rgb, auto rgb, enabled func() bool) {
	b.label(fontSemibold, pl, en, left, y, wide, 22)
	ids := b.segments(left, y+23, 254, []segment{
		{"Automatyczny", "Automatic", func() bool { return *c == nil }, look(func(*calendar) { *c = nil })},
		{"Własny", "Custom", func() bool { return *c != nil }, func() {
			if *c == nil {
				first := auto
				*c = &first
				changed()
			}
		}}})
	id := b.swatch(c, auto, 494, y+23)
	enabledIf[ids[0]], enabledIf[ids[1]] = enabled, enabled
	enabledIf[id] = func() bool { return *c != nil && (enabled == nil || enabled()) }
}

// stepper is a number with − and + buttons.
func (b *builder) stepper(pl, en string, x, y int, n *int) {
	b.label(fontRegular, pl, en, x, y+5, 76, 20)
	step := func(sign string, d, x int, enabled func() bool) {
		id := b.button(buttonSpec{buttonKind: kindNormal, click: look(func(*calendar) { *n += d })}, sign, sign, x, y, 30, 30)
		enabledIf[id] = enabled
	}
	step("–", -1, x+78, func() bool { return *n > 0 })
	b.value(fontSemibold, false, func() string { return fmt.Sprint(*n) }, x+119, y+5, 28, 20)
	step("+", 1, x+148, func() bool {
		cols, rows := settings.Calendar.grid(previewScreenSize())
		return settings.Calendar.MonthsBack+settings.Calendar.MonthsAhead+1 < cols*rows
	})
}

func setListTheme() {
	theme := "Explorer"
	if darkActive {
		theme = "DarkMode_Explorer"
	}
	if p := windows.NewLazySystemDLL("uxtheme.dll").NewProc("SetWindowTheme"); p.Find() == nil {
		for _, id := range []int{idFolderList, idCountryList} {
			p.Call(controls[id], u16(theme), 0) // scroll bar
		}
	}
}
