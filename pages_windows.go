package main

import (
	"fmt"
	"time"
)

// ---------- contents of the main window ----------

// Size of the window's client area at 100% scaling. It fits on a 1366×768 screen.
const clientWidth, clientHeight = 1080, 572

const (
	pagePhotos = iota
	pageLayout
	pageBackground
	pageText
	pageDays
	pageMonitors
	pageProgram
)

var pageNames = [][2]string{{"Zdjęcia", "Photos"}, {"Układ", "Layout"}, {"Tło kalendarza", "Calendar background"}, {"Tekst", "Text"},
	{"Święta i dzisiaj", "Holidays and today"}, {"Monitory", "Monitors"}, {"Program", "Program"}}

var (
	currentPage  int
	pageControls [][]int             // controls of each page
	pageFrames   = map[int][][4]int{ // boxes painted around lists and fields
		pagePhotos:     {{232, 128, 388, 134}},
		pageBackground: {{544, 250, 50, 28}},
		pageDays:       {{312, 122, 308, 28}, {232, 156, 388, 110}},
		pageProgram:    {{508, 100, 60, 30}},
	}
	enabledIf = map[int]func() bool{} // controls that are not always available
	closeUp   bool                    // the preview shows one month instead of the screen
	oneMonth  bool                    // the background is changed only for the selected month
)

const (
	left, wide = 232, 388 // content of a page
	rightHalf  = left + 198
)

// showPage switches to a page and to the preview that suits it.
func showPage(n int) {
	if n == currentPage && lastShown[pageControls[n][0]] {
		return
	}
	currentPage = n
	closeUp = n == pageText || n == pageDays
	for i, ids := range pageControls {
		for _, id := range ids {
			setVisible(id, i == n)
		}
	}
	refreshWindow()
	repaintWindow()
}

// refreshWindow shows the current settings in all controls.
func refreshWindow() {
	settings.Calendar = settings.Calendar.normalized()
	refreshEdits()
	for id, f := range labels {
		if labelFonts[controls[id]] != nil {
			setLabel(id, f())
		}
	}
	for id, s := range sliders {
		if s.get != nil && !s.dragged {
			s.pos = min(max(s.get(), s.min), s.max)
			invalidate(id)
		}
	}
	for i, ids := range pageControls {
		for _, id := range ids {
			setEnabled(id, !busy && (enabledIf[id] == nil || enabledIf[id]()))
			if i == currentPage && buttons[id].click != nil {
				invalidate(id)
			}
		}
	}
	setVisible(idPreview, !closeUp)
	setVisible(idHint, !closeUp)
	setVisible(idSample, closeUp)
	setVisible(idUpdateLink, update.found != nil)
	for _, id := range alwaysVisible {
		invalidate(id)
	}
	redrawPreview()
}

// changed saves the settings after a change of the calendar's look.
func changed() {
	saveSettings()
	refreshWindow()
	status(tr("Zmieniono wygląd. Kliknij „Utwórz tapety”, żeby go zastosować.", "Look changed. Click “Create wallpapers” to apply it."))
}

// look makes a click handler that changes the calendar.
func look(change func(k *calendar)) func() {
	return func() {
		change(&settings.Calendar)
		changed()
	}
}

// option makes a click handler that changes other settings.
func option(change func()) func() {
	return func() {
		change()
		saveSettings()
		refreshWindow()
	}
}

func buildWindow() {
	k := &settings.Calendar
	b := &builder{page: -1}

	// navigation
	b.label(fontTitle, appName, appName, 20, 18, 182, 28)
	for i, n := range pageNames {
		b.button(buttonSpec{buttonKind: kindPage, isActive: func() bool { return currentPage == i }, click: func() { showPage(i) }}, n[0], n[1], 14, 60+i*40, 184, 36)
	}
	b.named(idUpdateLink).button(buttonSpec{buttonKind: kindUpdate, click: askForUpdate}, "", "", 20, 350, 178, 40)
	labels[idUpdateLink] = newVersionText
	b.label(fontRegular, "Język", "Language", 20, 412, 176, 20)
	b.named(idLanguage).button(buttonSpec{buttonKind: kindDropdown, click: showLanguageMenu}, "", "", 16, 434, 180, 32)
	labels[idLanguage] = func() string { return languageName(language) }
	b.button(buttonSpec{buttonKind: kindLink, click: func() { openInShell(authorURL) }}, "Autor: lepigeon-dev (GitHub)", "Author: lepigeon-dev (GitHub)", 20, 476, 176, 20)

	// preview
	b.card = true
	b.segments(668, 26, 380, []segment{
		{"Cały ekran", "Whole screen", func() bool { return !closeUp }, func() { closeUp = false; refreshWindow() }},
		{"Zbliżenie", "Close-up", func() bool { return closeUp }, func() { closeUp = true; refreshWindow() }}})
	b.named(idPreview).control(previewClass, 0, 668, 70, 380, 238)
	b.named(idHint).value(fontRegular, true, hintText, 668, 320, 380, 100)
	b.named(idSample).control(sampleClass, 0, 668, 70, 380, 416)

	for i, build := range []func(*builder, *calendar){photosPage, layoutPage, backgroundPage, textPage, daysPage, monitorsPage, programPage} {
		b.page = i
		pageControls = append(pageControls, nil)
		b.label(fontTitle, pageNames[i][0], pageNames[i][1], left, 24, wide, 30)
		build(b, k)
	}

	// bottom bar
	b.page, b.card = -1, false
	b.named(idCounter).value(fontRegular, false, nil, 20, 514, 480, 20)
	b.named(idStatus).value(fontRegular, true, nil, 20, 534, 480, 36)
	b.named(idProgress).slider(slider{max: 1, progress: true}, 20, 560, 470, 6)
	setVisible(idProgress, false)
	b.button(buttonSpec{buttonKind: kindNormal, click: openOutput}, "Otwórz folder", "Open folder", 520, 518, 150, 38)
	b.button(buttonSpec{buttonKind: kindNormal, click: func() { openHelp(false) }}, "Ustaw pokaz slajdów", "Set up slideshow", 678, 518, 186, 38)
	b.named(idCreate).button(buttonSpec{buttonKind: kindPrimary, click: createWallpapers}, "Utwórz tapety", "Create wallpapers", 872, 518, 192, 38)
}

func photosPage(b *builder, _ *calendar) {
	b.label(fontSemibold, "Foldery ze zdjęciami", "Photo folders", left, 66, wide, 22)
	b.note("Podfoldery też są uwzględniane. Oryginały nigdy nie są zmieniane.", "Subfolders are included. Your originals are never changed.", left, 88, wide, 38)
	b.named(idFolderList).list(234, 130, 384, 130)
	b.button(buttonSpec{buttonKind: kindNormal, click: func() { addFolder(pickFolder()) }}, "Dodaj folder…", "Add folder…", left, 272, 190, 32)
	b.button(buttonSpec{buttonKind: kindNormal, click: removeFolder}, "Zdejmij z listy", "Remove from list", rightHalf, 272, 190, 32)

	b.label(fontSemibold, "Porządki", "Cleaning up", left, 334, wide, 22)
	b.toggle(func() bool { return settings.CleanUp }, option(func() { settings.CleanUp = !settings.CleanUp }), "Usuwaj niepotrzebne kopie tapet", "Delete unneeded wallpaper copies", 360)
	b.note("Kopia jest niepotrzebna, gdy jej zdjęcia nie ma już w wybranych folderach.", "A copy is unneeded when its photo is no longer in the chosen folders.", left, 392, wide, 40)
	b.button(buttonSpec{buttonKind: kindNormal, click: removeUnneeded}, "Usuń niepotrzebne kopie teraz…", "Delete unneeded copies now…", left, 440, 270, 32)
}

func layoutPage(b *builder, k *calendar) {
	b.label(fontSemibold, "Pokazywane miesiące", "Months to show", left, 64, wide, 22)
	b.stepper("Wstecz", "Back", left, 90, &k.MonthsBack)
	b.stepper("Naprzód", "Ahead", rightHalf, 90, &k.MonthsAhead)

	b.label(fontSemibold, "Ułożenie", "Arrangement", left, 132, wide, 22)
	mode := func(m string) (func() bool, func()) {
		return func() bool { return k.Mode == m }, look(func(k *calendar) { k.Mode = m })
	}
	stacked, setStacked := mode(layoutStacked)
	side, setSide := mode(layoutSide)
	custom, setCustom := mode(layoutCustom)
	b.segments(left, 156, wide, []segment{{"Pod sobą", "Stacked", stacked, setStacked}, {"Obok siebie", "Side by side", side, setSide}, {"Własne", "Custom", custom, setCustom}})

	b.dynamic(func() string { return fmt.Sprintf(tr("Rozmiar kalendarzy: %d%%", "Calendar size: %d%%"), k.Scale) }, left, 200, wide)
	b.slider(slider{min: minScale / 5, max: maxScale / 5, step: 2, get: func() int { return k.Scale / 5 }, set: func(n int) { k.Scale = n * 5 }}, left-6, 222, wide+12, 26)

	b.label(fontSemibold, "Pierwszy dzień tygodnia", "First day of the week", left, 260, wide, 22)
	var days []segment
	for i := range 7 {
		d := time.Weekday((i + 1) % 7) // the list starts on Monday
		days = append(days, segment{active: func() bool { return k.WeekStart == d }, click: look(func(k *calendar) { k.WeekStart = d })})
	}
	for i, id := range b.segments(left, 284, wide, days) {
		labels[id] = func() string { return names().Days[(i+1)%7] }
	}

	frameNames := [][2]string{{"Brak", "None"}, {"Kwadraty", "Squares"}, {"Zaokrąglone", "Rounded"}, {"Koła", "Circles"}, {"Kratka", "Grid"}}
	var frames []segment
	for _, shape := range frameShapes {
		frames = append(frames, segment{active: func() bool { return k.DayFrames == shape }, click: look(func(k *calendar) { k.DayFrames = shape })})
	}
	b.dynamic(func() string {
		for i, shape := range frameShapes {
			if shape == k.DayFrames {
				return fmt.Sprintf(tr("Ramki dni: %s", "Day frames: %s"), tr(frameNames[i][0], frameNames[i][1]))
			}
		}
		return ""
	}, left, 330, wide)
	for i, id := range b.segments(left, 354, wide, frames) {
		s := buttons[id]
		s.shape = &frameShapes[i]
		buttons[id] = s
	}
	b.toggle(func() bool { return k.WeekNumbers }, look(func(k *calendar) { k.WeekNumbers = !k.WeekNumbers }), "Numery tygodni", "Week numbers", 400)
}

func backgroundPage(b *builder, k *calendar) {
	b.segments(left, 68, wide, []segment{
		{"Wszystkie miesiące", "All months", func() bool { return !oneMonth }, look(func(k *calendar) {
			oneMonth = false
			k.setStyle(selected, true, k.monthStyle(selected))
		})},
		{"Tylko wybrany miesiąc", "Only the selected month", func() bool { return oneMonth }, func() { oneMonth = true; refreshWindow() }}})
	b.value(fontRegular, true, func() string {
		if oneMonth {
			name, note := monthLabel(selected)
			return name + " – " + note + ".\n" + tr("Inny miesiąc wybierzesz kliknięciem w podgląd.", "Click another month in the preview to select it.")
		}
		return tr("Każda zmiana działa na wszystkie miesiące.", "Every change applies to all months.")
	}, left, 108, wide, 44)

	b.label(fontSemibold, "Kolor tła", "Background color", left, 164, wide, 22)
	b.button(buttonSpec{buttonKind: kindSwatch, swatch: backgroundColor, click: func() {
		if c, ok := pickColor(mainWindow, backgroundColor()); ok {
			s := k.monthStyle(selected)
			s.R, s.G, s.B = c.R, c.G, c.B
			k.setStyle(selected, !oneMonth, s)
			changed()
		}
	}}, "Zmień…", "Change…", left, 188, 190, 32)

	b.label(fontSemibold, "Przezroczystość tła", "Background transparency", left, 228, wide, 22)
	b.slider(slider{max: 100, step: 10, snap: 5, get: func() int { return 100 - k.monthStyle(selected).Opacity }, set: setTransparency}, left-6, 251, 310, 26)
	b.named(idTransparencyValue).edit(3, 547, 255, 44, 19)
	b.label(fontRegular, "%", "%", 600, 255, 18, 20)

	b.button(buttonSpec{buttonKind: kindNormal, click: look(func(k *calendar) { oneMonth, k.Shared, k.Styles = false, nil, nil })}, "Przywróć domyślne", "Reset", left, 300, 190, 32)
}

func textPage(b *builder, k *calendar) {
	b.label(fontSemibold, "Czcionka", "Font", left, 60, wide, 22)
	for i, n := range [][2]string{{"Nowoczesna", "Modern"}, {"Zaokrąglona", "Rounded"}, {"Szeryfowa", "Serif"}, {"Wąska", "Narrow"}, {"Odręczna", "Handwritten"}} {
		key := fontOrder[i]
		b.button(buttonSpec{buttonKind: kindChoice, isActive: func() bool { return k.Font == key }, click: look(func(k *calendar) { k.Font = key })},
			n[0], n[1], left+i%3*132, 84+i/3*37, 124, 32)
	}
	b.dynamic(func() string { return fmt.Sprintf(tr("Rozmiar tekstu: %d%%", "Text size: %d%%"), k.TextScale) }, left, 164, wide)
	b.slider(slider{min: minTextScale / 5, max: maxTextScale / 5, step: 2, get: func() int { return k.TextScale / 5 }, set: func(n int) { k.TextScale = n * 5 }}, left-6, 185, wide+12, 26)

	b.color("Kolor tekstu", "Text color", 220, &k.TextColor, rgb{255, 255, 255}, nil)
	b.color("Kolor niedziel", "Sunday color", 280, &k.SundayColor, defaultRed, nil)

	b.label(fontSemibold, "Obwódka tekstu", "Text outline", left, 340, wide, 22)
	outline := func(m string) (func() bool, func()) {
		return func() bool { return k.OutlineMode == m }, look(func(k *calendar) { k.OutlineMode = m })
	}
	auto, setAuto := outline(outlineAuto)
	custom, setCustom := outline(outlineCustom)
	none, setNone := outline(outlineNone)
	b.segments(left, 363, wide, []segment{{"Automatyczna", "Automatic", auto, setAuto}, {"Własna", "Custom", custom, setCustom}, {"Brak", "None", none, setNone}})
	id := b.dynamic(func() string { return fmt.Sprintf(tr("Siła: %d%%", "Strength: %d%%"), k.OutlineStrength) }, left, 400, 240)
	enabledIf[id] = custom
	id = b.slider(slider{min: 1, max: 10, step: 1, get: func() int { return k.OutlineStrength / 10 }, set: func(n int) { k.OutlineStrength = n * 10 }}, left-6, 420, 252, 26)
	enabledIf[id] = custom
	id = b.swatch(&k.OutlineColor, rgb{0, 0, 0}, 494, 412)
	enabledIf[id] = custom

	b.button(buttonSpec{buttonKind: kindNormal, click: look(func(k *calendar) {
		d := defaultCalendar()
		k.Font, k.TextScale, k.TextColor, k.SundayColor = d.Font, d.TextScale, nil, nil
		k.OutlineMode, k.OutlineColor, k.OutlineStrength = d.OutlineMode, nil, d.OutlineStrength
	})}, "Przywróć domyślne", "Reset", left, 456, 190, 32)
}

func daysPage(b *builder, k *calendar) {
	b.toggle(func() bool { return k.Holidays }, look(func(k *calendar) { k.Holidays = !k.Holidays }), "Zaznaczaj oficjalne święta", "Mark official holidays", 62)
	b.label(fontSemibold, "Święta kraju", "Holidays of", left, 96, 150, 22)
	b.value(fontRegular, false, func() string {
		if k.Country == "" {
			return automaticCountryText()
		}
		return names().Countries[k.country()]
	}, 384, 96, 236, 22)
	b.label(fontRegular, "Szukaj:", "Search:", left, 126, 76, 20)
	b.named(idCountrySearch).edit(60, 320, 127, 292, 19)
	b.named(idCountryList).list(234, 158, 384, 106)
	b.color("Kolor świąt", "Holiday color", 274, &k.HolidayColor, defaultRed, func() bool { return k.Holidays })

	b.label(fontSemibold, "Wyróżnienie dzisiejszego dnia", "Highlight today", left, 334, wide, 22)
	today := func(m string) (func() bool, func()) {
		return func() bool { return k.Today == m }, look(func(k *calendar) { k.Today = m })
	}
	none, setNone := today(todayNone)
	bold, setBold := today(todayBold)
	background, setBackground := today(todayBackground)
	b.segments(left, 357, wide, []segment{{"Brak", "None", none, setNone}, {"Pogrubienie", "Bold", bold, setBold}, {"Tło", "Background", background, setBackground}})
	b.color("Kolor dzisiejszego dnia", "Color of today", 394, &k.TodayColor, rgb{255, 255, 255}, func() bool { return !none() })
	b.note("Z tym wyróżnieniem tapety odświeżają się codziennie.", "With this highlight wallpapers are refreshed every day.", left, 454, wide, 36)
}

func monitorsPage(b *builder, _ *calendar) {
	b.value(fontRegular, false, func() string {
		return fmt.Sprintf(tr("Podłączone teraz: %s", "Connected now: %s"), monitorText())
	}, left, 66, wide, 40)
	b.toggle(func() bool { return settings.PerMonitor }, togglePerMonitor, "Osobne tapety dla każdej rozdzielczości", "Separate wallpapers for each resolution", 110)
	b.label(fontSemibold, "Zmieniaj zdjęcie co", "Change the photo every", left, 156, wide, 22)
	var intervals []segment
	for _, n := range slideIntervals {
		intervals = append(intervals, segment{active: func() bool { return settings.SlideMinutes == n }, click: option(func() { settings.SlideMinutes = n })})
	}
	for i, id := range b.segments(left, 180, wide, intervals) {
		labels[id] = func() string { return []string{"1 min", "10 min", "30 min", "1 h", "6 h", "24 h"}[i] }
		enabledIf[id] = func() bool { return settings.PerMonitor }
	}
	b.note("Dodatkowe kopie powstają tylko wtedy, gdy monitory mają różne rozdzielczości. Windows ma jeden folder pokazu slajdów dla wszystkich monitorów, dlatego zdjęcia zmienia wtedy ten program, a nie pokaz slajdów.",
		"Extra copies are made only when the monitors have different resolutions. Windows has one slideshow folder for all monitors, so this program changes the photos then, instead of the slideshow.", left, 228, wide, 130)
}

func programPage(b *builder, _ *calendar) {
	b.toggle(func() bool { return settings.Auto }, func() { settings.Auto = !settings.Auto; applyAuto() }, "Uruchamiaj i sprawdzaj po starcie Windows", "Run and check when Windows starts", 64)
	auto := func() bool { return settings.Auto }
	setMinutes := func(on bool) func() {
		return func() {
			if on != (settings.Minutes > 0) {
				settings.Minutes = 0
				if on {
					settings.Minutes = typedMinutes()
				}
				applyAuto()
			}
		}
	}
	for _, id := range b.segments(left, 100, 268, []segment{
		{"Tylko wtedy", "Only then", func() bool { return settings.Minutes == 0 }, setMinutes(false)},
		{"a potem co", "and then every", func() bool { return settings.Minutes > 0 }, setMinutes(true)}}) {
		enabledIf[id] = auto
	}
	b.named(idMinutes).edit(5, 511, 106, 54, 19)
	enabledIf[idMinutes] = func() bool { return settings.Auto && settings.Minutes > 0 }
	b.label(fontRegular, "min", "min", 576, 106, 44, 20)
	b.toggle(func() bool { return settings.TrayIcon }, func() { setTrayIconSetting(!settings.TrayIcon) }, "Pokazuj ikonę przy zegarze", "Show an icon near the clock", 140)

	b.label(fontSemibold, "Wygląd okna", "Window theme", left, 188, wide, 22)
	theme := func(m string) (func() bool, func()) {
		return func() bool { return settings.Theme == m }, func() { settings.Theme = m; saveSettings(); applyTheme() }
	}
	system, setSystem := theme(themeSystem)
	light, setLight := theme(themeLight)
	dark, setDark := theme(themeDark)
	b.segments(left, 212, wide, []segment{{"Systemowy", "System", system, setSystem}, {"Jasny", "Light", light, setLight}, {"Ciemny", "Dark", dark, setDark}})

	b.label(fontSemibold, "Nowe wersje programu", "New versions", left, 268, wide, 22)
	b.toggle(func() bool { return settings.CheckUpdates }, option(func() { settings.CheckUpdates = !settings.CheckUpdates }), "Sprawdzaj raz dziennie, czy jest nowa wersja", "Check for a new version once a day", 292)
	id := b.toggle(func() bool { return settings.AutoUpdate }, option(func() { settings.AutoUpdate = !settings.AutoUpdate }), "Instaluj nowe wersje automatycznie", "Install new versions automatically", 326)
	enabledIf[id] = func() bool { return settings.CheckUpdates }
	b.value(fontRegular, false, func() string { return fmt.Sprintf(tr("Ta wersja: %s", "This version: %s"), appVersion) }, left, 370, wide, 20)
	b.value(fontRegular, true, func() string { return update.status }, left, 392, wide, 38)
	id = b.button(buttonSpec{buttonKind: kindNormal, click: func() {
		if update.found != nil {
			askForUpdate()
		} else {
			checkForUpdate()
		}
	}}, "", "", left, 438, 240, 32)
	labels[id] = func() string {
		if update.found != nil {
			return tr("Pobierz i uruchom", "Download and start")
		}
		return tr("Sprawdź teraz", "Check now")
	}
	enabledIf[id] = func() bool { return !update.working }
}
