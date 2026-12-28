package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	gdi32         = windows.NewLazySystemDLL("gdi32.dll")
	shell32       = windows.NewLazySystemDLL("shell32.dll")
	ole32         = windows.NewLazySystemDLL("ole32.dll")
	comctl32      = windows.NewLazySystemDLL("comctl32.dll")
	sendMsg       = user32.NewProc("SendMessageW")
	postMsg       = user32.NewProc("PostMessageW")
	setText       = user32.NewProc("SetWindowTextW")
	enableWindow  = user32.NewProc("EnableWindow")
	showWindow    = user32.NewProc("ShowWindow")
	defWindowProc = user32.NewProc("DefWindowProcW")
)

const authorURL = "https://github.com/lepigeon-dev"

// Size of the window's client area at 100% scaling.
const clientWidth, clientHeight = 1080, 542

const (
	idFolderList = 100 + iota
	idAddFolder
	idRemoveFolder
	idAuto
	idEveryMinutes
	idStartupOnly
	idMinutes
	idCleanUp
	idTrayIcon
	idBackMinus
	idBackValue
	idBackPlus
	idAheadMinus
	idAheadValue
	idAheadPlus
	idStacked
	idSideBySide
	idMonday
	idSunday
	idScale
	idFrames0 // none, followed by the shapes from frameShapes
	idFrames1
	idFrames2
	idFrames3
	idFrames4
	idScaleLabel
	idPreview
	idHint
	idStyleTitle
	idStyleNote
	idColor
	idTransparencyValue
	idTransparency
	idApplyToAll
	idResetStyles
	idLanguage
	idThemeSystem
	idThemeLight
	idThemeDark
	idCounter
	idStatus
	idProgress
	idRemoveUnneeded
	idOpenOutput
	idSlideshow
	idCreate
	idAuthor
	idHelpGo
	idHelpOK
	idTextOpen
	idDaysOpen
	idMoreOpen
	idUpdateLink
	idTextFont // followed by the other fonts from fontOrder
	idTextFont1
	idTextFont2
	idTextFont3
	idTextFont4
	idTextScale
	idTextScaleLabel
	idTextAuto
	idTextCustom
	idTextColor
	idSundayAuto
	idSundayCustom
	idSundayColor
	idOutlineAuto
	idOutlineCustom
	idOutlineNone
	idOutlineLabel
	idOutlineStrength
	idOutlineColor
	idTextSample
	idTextReset
	idTextDone
	idHolidays // the window with days
	idHolidayAuto
	idHolidayCustom
	idHolidayColor
	idTodayNone
	idTodayBold
	idTodayBackground
	idTodayAuto
	idTodayCustom
	idTodayColor
	idWeekNumbers
	idCountryNow
	idCountrySearch
	idCountryList
	idDaysSample
	idDaysDone
	idPerMonitor // the window with more settings
	idMonitorInfo
	idSlide0
	idSlide1
	idSlide2
	idSlide3
	idSlide4
	idSlide5
	idCheckUpdates
	idAutoUpdate
	idUpdateStatus
	idUpdateNow
	idMoreDone
	idFirstLanguage                        // one for each language
	idFirstLabel    = idFirstLanguage + 50 // static labels are numbered from here
)

const (
	msgProgress       = 0x8001 // WM_APP+1
	msgFinished       = 0x8002
	msgTray           = 0x8003 // tray icon events
	msgShow           = 0x8004 // another instance asks to show the window
	msgQuit           = 0x8005
	msgBackgroundDone = 0x8006 // background check finished
	msgPhotoReady     = 0x8007 // preview photo loaded
	msgVersion        = 0x8008 // returns the version number of the program (since 1.8)
	msgCall           = 0x8009 // runs functions from updateMessage

	windowClass = "CalendarWallpapersWindow"
)

var frameShapes = []string{framesNone, framesSquare, framesRounded, framesCircle, framesGrid}

type wndClass struct {
	Size, Styles                       uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

type msg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	_              uint32
}

type browseInfo struct {
	Owner, Root uintptr
	Display     *uint16
	Title       *uint16
	Flags       uint32
	Fn, Param   uintptr
	Image       int32
}

var (
	mainWindow   uintptr // program window; 0 when there is none
	controls     = map[int]uintptr{}
	labels       = map[int]func() string{} // texts that depend on the language
	paths        appPaths
	settings     userSettings
	busy         bool
	quitWhenDone bool // the user chose Quit during work
	lastRun      struct {
		res     updateResult
		err     error
		warning string
	}
)

// Strings passed to Windows as numbers must survive garbage collection.
var textRing [256]*uint16
var textRingPos int

func u16(s string) uintptr { // window thread only
	p, _ := windows.UTF16PtrFromString(s)
	textRing[textRingPos%len(textRing)] = p
	textRingPos++
	return uintptr(unsafe.Pointer(p))
}

func sendTo(id int, m uint32, w, l uintptr) uintptr {
	r, _, _ := sendMsg.Call(controls[id], uintptr(m), w, l)
	return r
}

func setLabel(id int, t string) { setControlText(controls[id], t) }

func status(t string) { setLabel(idStatus, t) }

func controlText(id int) string {
	if f := labels[id]; f != nil {
		return f()
	}
	return ""
}

func mb(b int64) string {
	t := fmt.Sprintf("%.1f MB", float64(b)/1e6)
	if strings.Contains("pl de es fr it pt tr ru uk vi", language) {
		t = strings.Replace(t, ".", ",", 1)
	}
	return t
}

// showStartHint tells what to do first.
func showStartHint() {
	if len(settings.Folders) == 0 {
		status(tr("Kliknij „Dodaj folder” i wskaż folder ze zdjęciami.", "Click “Add folder” and choose a folder with photos."))
	}
}

func switchLanguage(j string) {
	if settings.Language == j {
		return
	}
	closePopups()
	settings.Language = j
	setLanguage(j)
	saveSettings()
	createFonts()
	for _, id := range []int{idMinutes, idTransparencyValue} {
		sendMsg.Call(controls[id], 0x0030, fontRegular, 1) // WM_SETFONT
	}
	for id, f := range labels {
		setLabel(id, f())
		invalidate(id)
	}
	invalidate(idFolderList)
	lastCount = [2]int64{-1, -1}
	refreshCounter()
	status("")
	onLayoutChanged()
	if trayIconVisible { // refresh the tooltip
		notify.Call(1, uintptr(unsafe.Pointer(trayIconData()))) // NIM_MODIFY
	}
}

func refreshList() {
	sendTo(idFolderList, 0x0184, 0, 0) // LB_RESETCONTENT
	for _, f := range settings.Folders {
		sendTo(idFolderList, 0x0180, 0, u16(f)) // LB_ADDSTRING
	}
}

// lastCount remembers what is shown, to avoid needless redrawing.
var lastDay string // when wallpapers were last checked because of a new day

var lastCount = [2]int64{-1, -1}

// refreshCounter counts the ready wallpapers. It also runs every 2 seconds,
// because the scheduled task and the user can change the folder too.
func refreshCounter() {
	n, b := int64(0), int64(0)
	folders := []outputSet{{dir: paths.output}}
	if settings.PerMonitor {
		folders = append(folders, paths.extraOutputs()...)
	}
	for _, f := range folders {
		l, _ := os.ReadDir(f.dir)
		for _, d := range l {
			if strings.HasSuffix(d.Name(), ".tmp") {
				continue
			}
			if i, err := d.Info(); err == nil && !d.IsDir() {
				n++
				b += i.Size()
			}
		}
	}
	if lastCount != [2]int64{n, b} {
		lastCount = [2]int64{n, b}
		setLabel(idCounter, fmt.Sprintf(tr("Gotowe tapety: %d, zajmują %s.", "Ready wallpapers: %d, using %s."), n, mb(b)))
	}
}

func saveSettings() bool {
	if err := writeJSON(paths.settingsFile, settings); err != nil {
		showMessage(tr("Nie udało się zapisać ustawień:\n", "Could not save the settings:\n")+err.Error(), windows.MB_ICONERROR)
		return false
	}
	return true
}

func pickFolder() string {
	var nameBuf [windows.MAX_PATH]uint16
	title, _ := windows.UTF16PtrFromString(tr("Wskaż folder ze zdjęciami (podfoldery też będą uwzględnione):", "Choose a folder with photos (subfolders are included):"))
	bi := browseInfo{Owner: mainWindow, Display: &nameBuf[0], Title: title, Flags: 0x0001 | 0x0040 | 0x0200}
	pidl, _, _ := shell32.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer ole32.NewProc("CoTaskMemFree").Call(pidl)
	buf := make([]uint16, 32768)
	r, _, _ := shell32.NewProc("SHGetPathFromIDListEx").Call(pidl, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

func addFolder(f string) {
	if f == "" {
		return
	}
	f = filepath.Clean(f)
	if isInside(f, paths.output) || isOutput(f, paths.output) {
		showMessage(tr("To jest folder z gotowymi tapetami. Wskaż folder z oryginalnymi zdjęciami.", "This is the folder with ready wallpapers. Choose a folder with your original photos."), windows.MB_ICONWARNING)
		return
	}
	for _, g := range settings.Folders {
		if isInside(f, g) {
			showMessage(tr("Ten folder jest już uwzględniony:\n", "This folder is already included:\n")+g, windows.MB_ICONINFORMATION)
			return
		}
	}
	settings.Folders = append(settings.Folders, f)
	if saveSettings() {
		refreshList()
		loadPreviewPhoto()
		status(tr("Dodano folder. Kliknij „Utwórz tapety”.", "Folder added. Click “Create wallpapers”."))
	}
}

func setBusy(on bool) {
	busy = on
	for _, id := range []int{idAddFolder, idRemoveFolder, idCleanUp, idAuto, idEveryMinutes, idStartupOnly, idMinutes, idCreate, idRemoveUnneeded,
		idBackMinus, idBackPlus, idAheadMinus, idAheadPlus, idScale, idStacked, idSideBySide, idMonday, idSunday, idPreview,
		idFrames0, idFrames1, idFrames2, idFrames3, idFrames4,
		idColor, idTransparency, idTransparencyValue, idTextOpen, idDaysOpen, idMoreOpen, idApplyToAll, idResetStyles, idLanguage} {
		setEnabled(id, !on)
	}
	v := uintptr(0)
	if on {
		v = 5
	}
	showWindow.Call(controls[idProgress], v)
}

func settingsCopy() userSettings {
	u := settings
	u.Folders = append([]string{}, settings.Folders...)
	u.Calendar = settings.Calendar.clone()
	return u
}

// checkInBackground runs silently at startup and at the chosen interval.
func checkInBackground() {
	if busy || !settings.Auto || len(settings.Folders) == 0 {
		return
	}
	u := settingsCopy()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		release, ok := lock(0)
		if !ok {
			return
		}
		res, err := paths.updateAll(u, currentSizes(), time.Now(), nil)
		release()
		logResult(paths, res, err)
		if res.Created+res.Removed > 0 {
			postMsg.Call(mainWindow, msgBackgroundDone, 0, 0)
		}
	}()
}

func createWallpapers() {
	if len(settings.Folders) == 0 {
		showMessage(tr("Najpierw dodaj folder ze zdjęciami.", "First add a folder with photos."), windows.MB_ICONINFORMATION)
		return
	}
	setBusy(true)
	status(tr("Przeglądam foldery…", "Looking through folders…"))
	sliders[idProgress].pos = 0
	u := settingsCopy()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		lastRun.res, lastRun.err, lastRun.warning = updateResult{}, nil, ""
		if release, ok := lock(120_000); !ok {
			lastRun.err = errors.New(tr("Program właśnie aktualizuje tapety w tle. Spróbuj za kilka minut.", "The program is updating wallpapers in the background. Try again in a few minutes."))
		} else {
			lastRun.warning, lastRun.err = install(paths, u)
			if lastRun.err == nil {
				lastRun.res, lastRun.err = paths.updateAll(u, currentSizes(), time.Now(), func(i, n int) {
					postMsg.Call(mainWindow, msgProgress, uintptr(i), uintptr(n))
				})
			}
			release()
		}
		logResult(paths, lastRun.res, lastRun.err)
		if lastRun.warning != "" {
			writeLog(paths, lastRun.warning)
		}
		postMsg.Call(mainWindow, msgFinished, 0, 0)
	}()
}

func onFinished() {
	setBusy(false)
	refreshLayout()
	refreshAuto()
	refreshMore()
	changeSlides(settingsCopy(), lastRun.res.Created > 0)
	refreshCounter()
	status("")
	if quitWhenDone {
		user32.NewProc("DestroyWindow").Call(mainWindow)
		return
	}
	w := lastRun.res
	if lastRun.err != nil {
		showMessage(tr("Nie udało się utworzyć tapet:\n", "Could not create the wallpapers:\n")+lastRun.err.Error(), windows.MB_ICONERROR)
		return
	}
	if lastRun.warning != "" {
		showMessage(tr("Harmonogram zadań Windows nie przyjął zadania. Kalendarz będzie się aktualizował tylko po zalogowaniu.\n\n", "Windows Task Scheduler did not accept the task. The calendar will be updated only while the program is running.\n\n")+lastRun.warning, windows.MB_ICONWARNING)
	}
	if v, _, _ := user32.NewProc("IsWindowVisible").Call(mainWindow); v == 0 {
		showBalloon(fmt.Sprintf(tr("Gotowe. Nowe lub odświeżone tapety: %d.", "Done. New or refreshed wallpapers: %d."), w.Created))
		return
	}
	t := fmt.Sprintf(tr("Gotowe!\n\nZdjęcia: %d\nNowe lub odświeżone tapety: %d\nUsunięte zbędne kopie: %d", "Done!\n\nPhotos: %d\nNew or refreshed wallpapers: %d\nUnneeded copies removed: %d"), w.Total, w.Created, w.Removed)
	if n := len(w.Failed); n > 0 {
		t += fmt.Sprintf(tr("\n\nPominięte pliki (%d):\n%s", "\n\nSkipped files (%d):\n%s"), n, strings.Join(w.Failed[:min(5, n)], "\n"))
	}
	if len(w.Unavailable) > 0 {
		t += tr("\n\nNie udało się odczytać w całości:\n", "\n\nCould not be fully read:\n") + strings.Join(w.Unavailable, "\n")
	}
	t += tr("\n\nJeśli pokaz slajdów nie jest jeszcze włączony, kliknij „Ustaw pokaz slajdów”.", "\n\nIf the slideshow is not on yet, click “Set up slideshow”.")
	showMessage(t, windows.MB_ICONINFORMATION)
}

func removeUnneeded() {
	release, ok := lock(0)
	if !ok {
		showMessage(tr("Program właśnie aktualizuje tapety w tle. Spróbuj za kilka minut.", "The program is updating wallpapers in the background. Try again in a few minutes."), windows.MB_ICONINFORMATION)
		return
	}
	defer release()
	sets := append([]outputSet{{dir: paths.output, stateFile: paths.stateFile}}, paths.extraOutputs()...)
	var scans []scan
	var z []string
	var b int64
	for _, f := range sets {
		pr := scanFolders(settings, f.dir, f.stateFile)
		files, size := pr.unneeded(f.dir)
		scans, z, b = append(scans, pr), append(z, files...), b+size
	}
	if len(z) == 0 {
		showMessage(tr("Nie ma zbędnych kopii.", "There are no unneeded copies."), windows.MB_ICONINFORMATION)
		return
	}
	if showMessage(fmt.Sprintf(tr("Zbędne kopie: %d (%s).\n\nTo tapety utworzone ze zdjęć, których nie ma już w wybranych folderach. Usunąć je na stałe? Oryginalne zdjęcia nie zostaną naruszone.", "Unneeded copies: %d (%s).\n\nThese wallpapers were made from photos that are no longer in the chosen folders. Delete them permanently? Your original photos will not be touched."), len(z), mb(b)),
		windows.MB_YESNO|windows.MB_ICONQUESTION) != 6 {
		return
	}
	n := removeFiles(z)
	for i, pr := range scans {
		_ = writeJSON(sets[i].stateFile, pr.look)
	}
	refreshCounter()
	showMessage(fmt.Sprintf(tr("Usunięto: %d z %d.", "Deleted: %d of %d."), n, len(z)), windows.MB_ICONINFORMATION)
}

func toggleAuto() {
	settings.Auto = !settings.Auto
	applyAuto()
}

// applyAuto saves the background settings and applies them in Windows.
func applyAuto() {
	refreshAuto()
	if !saveSettings() {
		return
	}
	switch {
	case !settings.Auto:
		status(tr("Automatyczne sprawdzanie wyłączone. Kalendarz nie będzie się sam zmieniał.", "Automatic checking is off. The calendar will not change by itself."))
	case settings.Minutes == 0:
		status(tr("Sprawdzanie tylko po starcie Windows (po zalogowaniu).", "Checking only when Windows starts (after you sign in)."))
	default:
		status(fmt.Sprintf(tr("Sprawdzanie po starcie Windows i co %d min.", "Checking when Windows starts and every %d min."), settings.Minutes))
	}
	if _, err := os.Stat(paths.exe); err != nil {
		return // not installed yet: applied when wallpapers are created
	}
	release, ok := lock(10_000)
	if !ok {
		status(tr("Ustawienie zapisane. Kliknij „Utwórz tapety”, żeby zadziałało.", "Setting saved. Click “Create wallpapers” to apply it."))
		return
	}
	defer release()
	if warning, err := install(paths, settings); err != nil {
		showMessage(tr("Nie udało się zmienić ustawienia:\n", "Could not change the setting:\n")+err.Error(), windows.MB_ICONERROR)
	} else if warning != "" {
		showMessage(tr("Harmonogram zadań Windows zgłosił problem:\n", "Windows Task Scheduler reported a problem:\n")+warning, windows.MB_ICONWARNING)
	}
}

// refreshAuto updates the interval controls and the timer.
func refreshAuto() {
	if settings.Minutes > 0 {
		setLabel(idMinutes, fmt.Sprint(settings.Minutes))
	}
	setEnabled(idEveryMinutes, settings.Auto && !busy)
	setEnabled(idStartupOnly, settings.Auto && !busy)
	setEnabled(idMinutes, settings.Auto && settings.Minutes > 0 && !busy)
	for _, id := range []int{idAuto, idEveryMinutes, idStartupOnly} {
		invalidate(id)
	}
	if settings.Auto && settings.Minutes > 0 {
		user32.NewProc("SetTimer").Call(mainWindow, 1, uintptr(settings.Minutes)*60*1000, 0)
	} else {
		user32.NewProc("KillTimer").Call(mainWindow, 1)
	}
}

func typedMinutes() int {
	var b [16]uint16
	user32.NewProc("GetWindowTextW").Call(controls[idMinutes], uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	n, err := strconv.Atoi(windows.UTF16ToString(b[:]))
	if err != nil {
		return 15
	}
	return min(max(n, 1), maxMinutes)
}

// commitMinutes runs when the field loses focus or the window closes.
func commitMinutes() {
	if !settings.Auto || settings.Minutes == 0 {
		return
	}
	n := typedMinutes()
	if n == settings.Minutes {
		refreshAuto() // an empty field returns to the previous value
		return
	}
	settings.Minutes = n
	applyAuto()
}

func onCommand(id int) {
	switch id {
	case idAddFolder:
		addFolder(pickFolder())
	case idRemoveFolder:
		i := int(int32(sendTo(idFolderList, 0x0188, 0, 0))) // LB_GETCURSEL
		if i < 0 || i >= len(settings.Folders) {
			showMessage(tr("Najpierw zaznacz folder na liście.", "First select a folder on the list."), windows.MB_ICONINFORMATION)
			return
		}
		settings.Folders = append(settings.Folders[:i:i], settings.Folders[i+1:]...)
		if saveSettings() {
			refreshList()
			loadPreviewPhoto()
			status(tr("Folder zdjęto z listy. Zdjęcia zostały na dysku.", "Folder removed from the list. The photos stay on the disk."))
		}
	case idAuto:
		toggleAuto()
	case idEveryMinutes:
		if settings.Minutes == 0 {
			settings.Minutes = typedMinutes()
			applyAuto()
		}
	case idStartupOnly:
		if settings.Minutes != 0 {
			settings.Minutes = 0
			applyAuto()
		}
	case idCleanUp:
		settings.CleanUp = !settings.CleanUp
		invalidate(idCleanUp)
		saveSettings()
	case idTrayIcon:
		setTrayIconSetting(!settings.TrayIcon)
	case idBackMinus:
		changeCount(-1, 0)
	case idBackPlus:
		changeCount(1, 0)
	case idAheadMinus:
		changeCount(0, -1)
	case idAheadPlus:
		changeCount(0, 1)
	case idStacked, idSideBySide:
		settings.Calendar.Mode = layoutStacked
		if id == idSideBySide {
			settings.Calendar.Mode = layoutSide
		}
		onLayoutChanged()
	case idMonday, idSunday:
		settings.Calendar.SundayFirst = id == idSunday
		onLayoutChanged()
	case idFrames0, idFrames1, idFrames2, idFrames3, idFrames4:
		settings.Calendar.DayFrames = frameShapes[id-idFrames0]
		onLayoutChanged()
	case idColor:
		if c, ok := pickColor(mainWindow, backgroundColor()); ok {
			look := settings.Calendar.monthStyle(selected)
			look.R, look.G, look.B = c.R, c.G, c.B
			settings.Calendar.setStyle(selected, look)
			onLayoutChanged()
		}
	case idTextOpen:
		openText()
	case idDaysOpen:
		openDays()
	case idMoreOpen:
		openMore()
	case idUpdateLink:
		askForUpdate()
	case idApplyToAll:
		look := settings.Calendar.monthStyle(selected)
		settings.Calendar.Shared, settings.Calendar.Styles = &look, nil
		onLayoutChanged()
	case idResetStyles:
		settings.Calendar.Shared, settings.Calendar.Styles = nil, nil
		onLayoutChanged()
	case idThemeSystem, idThemeLight, idThemeDark:
		settings.Theme = map[int]string{idThemeSystem: themeSystem, idThemeLight: themeLight, idThemeDark: themeDark}[id]
		saveSettings()
		applyTheme()
	case idLanguage:
		showLanguageMenu()
	case idCreate:
		createWallpapers()
	case idSlideshow:
		openHelp(false)
	case idOpenOutput:
		_ = os.MkdirAll(paths.output, 0o755)
		openInShell(paths.output)
	case idAuthor:
		openInShell(authorURL)
	case idRemoveUnneeded:
		removeUnneeded()
	}
}

func windowProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case 0x0014: // WM_ERASEBKGND
		paintBackground(w)
		return 1
	case 0x002B: // WM_DRAWITEM
		d := (*drawItem)(*(*unsafe.Pointer)(unsafe.Pointer(&l)))
		if d.CtlID == idFolderList {
			paintFolder(d)
		} else {
			paintButton(d)
		}
		return 1
	case 0x0138, 0x0133, 0x0134: // WM_CTLCOLORSTATIC, WM_CTLCOLOREDIT, WM_CTLCOLORLISTBOX
		textColor := colorRef(pal.text)
		if mutedLabels[l] {
			textColor = colorRef(pal.muted)
		}
		gdi32.NewProc("SetTextColor").Call(w, textColor)
		gdi32.NewProc("SetBkMode").Call(w, 1)
		if onBackground[l] {
			return backgroundBrush
		}
		return cardBrush
	case 0x0111: // WM_COMMAND
		id, notification := int(w&0xFFFF), w>>16&0xFFFF
		if l == 0 {
			return 0
		}
		if id == idMinutes {
			if notification == 0x0200 && !busy { // EN_KILLFOCUS
				commitMinutes()
			}
			return 0
		}
		if id == idTransparencyValue {
			switch notification {
			case 0x0300: // EN_CHANGE
				typedTransparency()
			case 0x0200: // EN_KILLFOCUS: an empty or too large number returns to the current value
				refreshStyle()
			}
			return 0
		}
		if _, found := buttons[id]; found && (notification == 0 || notification == 5) { // including a quick second click
			if !busy || id == idSlideshow || id == idOpenOutput || id == idTrayIcon || id == idAuthor {
				onCommand(id)
			}
		}
		return 0
	case 0x001A: // WM_SETTINGCHANGE, for example a theme change in Windows
		if settings.Theme == themeSystem && systemPrefersDark() != darkActive {
			applyTheme()
		}
	case msgProgress:
		sliders[idProgress].max = max(1, int(l))
		sliders[idProgress].pos = int(w)
		invalidate(idProgress)
		status(fmt.Sprintf(tr("Tworzę tapety: %d z %d…", "Creating wallpapers: %d of %d…"), w, l))
		return 0
	case msgFinished:
		onFinished()
		return 0
	case msgPhotoReady:
		redrawPreview()
		return 0
	case msgBackgroundDone:
		if !busy {
			refreshCounter()
		}
		changeSlides(settingsCopy(), true)
		return 0
	case msgTray:
		switch uint32(l & 0xFFFF) {
		case 0x0202, 0x0203: // left button
			showMainWindow()
		case 0x0205: // right button
			showTrayMenu()
		case 0x0405: // NIN_BALLOONUSERCLICK
			showMainWindow()
			if update.found != nil {
				openMore()
			}
		}
		return 0
	case msgVersion:
		return uintptr(versionNumber(appVersion))
	case msgCall:
		for len(updateMessage) > 0 {
			(<-updateMessage)()
		}
		return 0
	case msgShow:
		showMainWindow()
		return 0
	case msgQuit:
		quit()
		return 0
	case 0x0113: // WM_TIMER
		if w == 3 {
			if v, _, _ := user32.NewProc("IsWindowVisible").Call(h); v != 0 {
				refreshCounter()
			}
			return 0
		}
		if w == 2 {
			if settings.TrayIcon {
				setTrayIcon(true) // the taskbar may not have been ready at startup
			}
			if d := time.Now().Format("2006-01-02"); d != lastDay && !busy { // a new month, or a new day to highlight
				lastDay = d
				checkInBackground()
				redrawPreview()
			}
			changeSlides(settingsCopy(), false)
			tickUpdate()
			return 0
		}
		checkInBackground()
		return 0
	case 0x007E: // WM_DISPLAYCHANGE
		refreshLayout()
		refreshMore()
		if settings.PerMonitor {
			checkInBackground()
		}
	case 0x0112: // WM_SYSCOMMAND
		if w&0xFFF0 == 0xF020 { // SC_MINIMIZE
			hideMainWindow()
			return 0
		}
	case 0x0010: // WM_CLOSE
		hideMainWindow()
		return 0
	case 0x0002: // WM_DESTROY
		setTrayIcon(false)
		mainWindow = 0
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	if taskbarCreated != 0 && m == taskbarCreated { // Explorer restarted
		trayIconVisible = false
		if settings.TrayIcon {
			setTrayIcon(true)
		}
		return 0
	}
	r, _, _ := defWindowProc.Call(h, m, w, l)
	return r
}

func menu(s appPaths, hidden bool) {
	paths = s
	classText, _ := windows.UTF16PtrFromString(windowClass)
	defer runtime.KeepAlive(classText)
	classPtr := uintptr(unsafe.Pointer(classText))
	if useRunning(classPtr, hidden) {
		return
	}
	migrated := !hidden && migrateLegacy(paths)
	_, noSettings := os.Stat(paths.settingsFile)
	firstRun := !hidden && os.IsNotExist(noSettings)
	var err error
	if settings, err = paths.load(); err != nil {
		showMessage(tr("Nie można odczytać ustawień, trzeba będzie dodać foldery od nowa.\n", "Cannot read the settings, you will need to add the folders again.\n")+err.Error(), windows.MB_ICONWARNING)
		settings.Folders = nil
	}
	moved := false
	if !hidden && err == nil {
		if release, ok := lock(10_000); ok {
			before := settings.Output
			moved = moveOutput(paths.pictures, &settings)
			paths.output = filepath.Join(paths.pictures, settings.Output)
			if settings.Output != before {
				saveSettings()
			}
			release()
		}
	}
	ole32.NewProc("OleInitialize").Call(0)

	var inst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &inst)
	largeIcon, _, _ := user32.NewProc("LoadIconW").Call(uintptr(inst), 1)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	wc := wndClass{WndProc: syscall.NewCallback(windowProc), Instance: uintptr(inst), Icon: largeIcon, IconSm: largeIcon,
		Cursor: cursor, ClassName: classText}
	wc.Size = uint32(unsafe.Sizeof(wc))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))

	dc, _, _ := user32.NewProc("GetDC").Call(0)
	dpi, _, _ := gdi32.NewProc("GetDeviceCaps").Call(dc, 88)
	user32.NewProc("ReleaseDC").Call(0, dc)
	if dpi != 0 {
		windowDPI = int(dpi)
	}
	createFonts()
	applyTheme()

	const monthStyle = 0x00CA0000 | 0x02000000 // caption, system menu, minimize box; WS_CLIPCHILDREN
	r := [4]int32{0, 0, int32(px(clientWidth)), int32(px(clientHeight))}
	user32.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), monthStyle, 0)
	width, height := uintptr(r[2]-r[0]), uintptr(r[3]-r[1])
	systemMetrics := user32.NewProc("GetSystemMetrics")
	ew, _, _ := systemMetrics.Call(0)
	eh, _, _ := systemMetrics.Call(1)
	y := max(0, (int(eh)-int(height))/2-pxi(16))
	mainWindow, _, err = user32.NewProc("CreateWindowExW").Call(0, classPtr, u16(appName), monthStyle, (ew-width)/2, uintptr(y), width, height, 0, 0, uintptr(inst), 0)
	if mainWindow == 0 {
		showMessage(tr("Nie udało się otworzyć okna programu:\n", "Could not open the program window:\n")+err.Error(), windows.MB_ICONERROR)
		os.Exit(1)
	}
	registerClass(sliderClass, sliderProc, uintptr(inst), cursor)
	registerClass(previewClass, previewProc, uintptr(inst), cursor)
	registerPopups(uintptr(inst), cursor, largeIcon)
	buildWindow(uintptr(inst))
	applyTheme()

	sidePad := px(16)
	smallIcon, _, _ = user32.NewProc("LoadImageW").Call(uintptr(inst), 1, 1, sidePad, sidePad, 0)
	sendMsg.Call(mainWindow, 0x0080, 0, smallIcon) // WM_SETICON
	refreshLayout()
	refreshList()
	refreshAuto()
	refreshCounter()
	showStartHint()
	taskbarCreated, _, _ = user32.NewProc("RegisterWindowMessageW").Call(u16("TaskbarCreated"))
	if settings.TrayIcon {
		setTrayIcon(true)
	}
	user32.NewProc("SetTimer").Call(mainWindow, 2, 60*1000, 0)
	user32.NewProc("SetTimer").Call(mainWindow, 3, 2000, 0)
	loadPreviewPhoto()
	lastDay = time.Now().Format("2006-01-02")
	slides.active = settings.PerMonitor && fileExists(slidesMarker())
	self, _ := os.Executable()
	updated := isInside(self, updateDir(paths))
	if updated || migrated || fileExists(paths.exe) && !(hidden && isInstalledCopy(paths)) { // update the installed copy
		if release, ok := lock(5000); ok {
			if _, err := install(paths, settings); err != nil {
				writeLog(paths, "program update: "+err.Error())
			}
			release()
		}
	}
	if !updated {
		cleanUpdateDir(paths)
	}
	tickUpdate()
	if hidden {
		checkInBackground()
	} else {
		showMainWindow()
		if moved {
			openHelp(true)
		}
		if firstRun {
			openLanguages()
		}
	}

	getMessage, isDialogMessage := user32.NewProc("GetMessageW"), user32.NewProc("IsDialogMessageW")
	translateMessage, dispatchMessage := user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	var m msg
	for {
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if h := popupOf(m.Hwnd); h != 0 {
			if d, _, _ := isDialogMessage.Call(h, uintptr(unsafe.Pointer(&m))); d != 0 {
				continue
			}
		}
		if mainWindow != 0 {
			if d, _, _ := isDialogMessage.Call(mainWindow, uintptr(unsafe.Pointer(&m))); d != 0 {
				continue
			}
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// buildWindow creates the controls. Coordinates are for 100% scaling.
func buildWindow(inst uintptr) {
	createWindow := user32.NewProc("CreateWindowExW")
	const tabStop = 0x00010000
	add := func(id int, className, t string, look, x, y, w, h int) uintptr {
		k, _, _ := createWindow.Call(0, u16(className), u16(t), uintptr(0x50000000|look), px(x), px(y), px(w), px(h), mainWindow, uintptr(id), inst, 0)
		sendMsg.Call(k, 0x0030, fontRegular, 1) // WM_SETFONT
		controls[id] = k
		return k
	}
	addButton := func(id int, o buttonSpec, pl, en string, x, y, w, h int) {
		buttons[id] = o
		labels[id] = func() string { return tr(pl, en) }
		k := add(id, "BUTTON", tr(pl, en), tabStop|0x0B, x, y, w, h) // BS_OWNERDRAW
		comctl32.NewProc("SetWindowSubclass").Call(k, subclassProc, 1, 0)
	}
	nextID := idFirstLabel
	label := func(fnt uintptr, background bool, pl, en string, x, y, w, h int) {
		k := add(nextID, "STATIC", tr(pl, en), 0x80, x, y, w, h) // SS_NOPREFIX
		sendMsg.Call(k, 0x0030, fnt, 1)
		onBackground[k] = background
		addLabel(k, fnt)
		setControlText(k, tr(pl, en))
		labels[nextID] = func() string { return tr(pl, en) }
		nextID++
	}
	addValue := func(id int, fnt uintptr, background, muted bool, look, x, y, w, h int) {
		k := add(id, "STATIC", "", 0x80|look, x, y, w, h)
		sendMsg.Call(k, 0x0030, fnt, 1)
		onBackground[k], mutedLabels[k] = background, muted
		addLabel(k, fnt)
	}
	addSlider := func(id int, s slider, look, x, y, w, h int) {
		sliders[id] = &s
		add(id, sliderClass, "", look, x, y, w, h)
	}
	mode := func(t string) func() bool { return func() bool { return settings.Calendar.Mode == t } }

	// header
	label(fontTitle, true, appName, appName, 20, 14, 500, 28)
	themeIs := func(m string) func() bool { return func() bool { return settings.Theme == m } }
	addButton(idThemeSystem, buttonSpec{buttonKind: kindSegmentLeft, onBackground: true, isActive: themeIs(themeSystem)}, "Systemowy", "System", 662, 13, 102, 28)
	addButton(idThemeLight, buttonSpec{buttonKind: kindSegmentMiddle, onBackground: true, isActive: themeIs(themeLight)}, "Jasny", "Light", 764, 13, 68, 28)
	addButton(idThemeDark, buttonSpec{buttonKind: kindSegmentRight, onBackground: true, isActive: themeIs(themeDark)}, "Ciemny", "Dark", 832, 13, 74, 28)
	addButton(idLanguage, buttonSpec{buttonKind: kindDropdown, onBackground: true}, "", "", 920, 13, 144, 28)
	labels[idLanguage] = func() string { return languageName(language) }

	// left card: photos and background work
	label(fontSemibold, false, "Foldery ze zdjęciami", "Photo folders", 32, 64, 360, 22)
	k := add(idFolderList, "LISTBOX", "", tabStop|0x00200000|0x0010|0x0040|0x0100, 34, 92, 364, 104)
	sendMsg.Call(k, 0x01A0, 0, px(26)) // LB_SETITEMHEIGHT
	addButton(idAddFolder, buttonSpec{buttonKind: kindNormal}, "Dodaj folder…", "Add folder…", 32, 208, 180, 32)
	addButton(idRemoveFolder, buttonSpec{buttonKind: kindNormal}, "Zdejmij z listy", "Remove from list", 220, 208, 180, 32)

	label(fontSemibold, false, "Działanie w tle", "Background work", 32, 262, 206, 22)
	addButton(idMoreOpen, buttonSpec{buttonKind: kindNormal}, "Więcej ustawień…", "More settings…", 246, 258, 154, 27)
	addButton(idAuto, buttonSpec{buttonKind: kindToggle, onBackground: false, isActive: func() bool { return settings.Auto }},
		"Uruchamiaj i sprawdzaj po starcie Windows", "Run and check when Windows starts", 32, 286, 368, 26)
	addButton(idStartupOnly, buttonSpec{buttonKind: kindSegmentLeft, onBackground: false, isActive: func() bool { return settings.Minutes == 0 }}, "Tylko wtedy", "Only then", 32, 318, 112, 28)
	addButton(idEveryMinutes, buttonSpec{buttonKind: kindSegmentRight, onBackground: false, isActive: func() bool { return settings.Minutes > 0 }}, "a potem co", "and then every", 144, 318, 136, 28)
	add(idMinutes, "EDIT", "15", tabStop|0x2000|0x0080|0x0001, 295, 323, 46, 19) // digits only, centered
	sendTo(idMinutes, 0x00C5, 5, 0)                                              // EM_LIMITTEXT
	label(fontRegular, false, "min", "min", 352, 323, 40, 20)
	addButton(idCleanUp, buttonSpec{buttonKind: kindToggle, onBackground: false, isActive: func() bool { return settings.CleanUp }},
		"Usuwaj niepotrzebne kopie tapet", "Delete unneeded wallpaper copies", 32, 360, 368, 28)
	addButton(idTrayIcon, buttonSpec{buttonKind: kindToggle, onBackground: false, isActive: func() bool { return settings.TrayIcon }},
		"Pokazuj ikonę przy zegarze", "Show an icon near the clock", 32, 394, 368, 28)

	// right card: calendar look
	label(fontSemibold, false, "Wygląd kalendarza", "Calendar look", 444, 64, 260, 22)
	addButton(idTextOpen, buttonSpec{buttonKind: kindNormal}, "Czcionka i kolory…", "Font and colors…", 884, 60, 164, 27)
	addButton(idDaysOpen, buttonSpec{buttonKind: kindNormal}, "Święta i dni…", "Holidays and today…", 712, 60, 164, 27)
	stepper := func(x int, pl, en string, minus, value, plus int) {
		label(fontRegular, false, pl, en, x, 97, 64, 20)
		addButton(minus, buttonSpec{buttonKind: kindNormal}, "–", "–", x+66, 92, 28, 28)
		addValue(value, fontSemibold, false, false, 1, x+95, 97, 26, 20)
		addButton(plus, buttonSpec{buttonKind: kindNormal}, "+", "+", x+122, 92, 28, 28)
	}
	stepper(444, "Wstecz", "Back", idBackMinus, idBackValue, idBackPlus)
	stepper(604, "Naprzód", "Ahead", idAheadMinus, idAheadValue, idAheadPlus)
	addButton(idStacked, buttonSpec{buttonKind: kindSegmentLeft, onBackground: false, isActive: mode(layoutStacked)}, "Pod sobą", "Stacked", 764, 92, 88, 28)
	addButton(idSideBySide, buttonSpec{buttonKind: kindSegmentRight, onBackground: false, isActive: mode(layoutSide)}, "Obok siebie", "Side by side", 852, 92, 96, 28)
	addButton(idMonday, buttonSpec{buttonKind: kindSegmentLeft, onBackground: false, isActive: func() bool { return !settings.Calendar.SundayFirst }}, "Pon", "Mon", 960, 92, 44, 28)
	addButton(idSunday, buttonSpec{buttonKind: kindSegmentRight, onBackground: false, isActive: func() bool { return settings.Calendar.SundayFirst }}, "Ndz", "Sun", 1004, 92, 44, 28)
	addValue(idScaleLabel, fontRegular, false, false, 0, 444, 131, 116, 20)
	addSlider(idScale, slider{min: minScale / 5, max: maxScale / 5, step: 2}, tabStop, 560, 128, 196, 26)
	label(fontRegular, false, "Ramki dni", "Day frames", 768, 131, 84, 20)
	for i, n := range [][2]string{{"Brak", "None"}, {"Kwadraty", "Squares"}, {"Zaokrąglone", "Rounded"}, {"Koła", "Circles"}, {"Kratka", "Grid"}} {
		r := kindSegmentMiddle
		if i == 0 {
			r = kindSegmentLeft
		} else if i == len(frameShapes)-1 {
			r = kindSegmentRight
		}
		shape := frameShapes[i]
		addButton(idFrames0+i, buttonSpec{buttonKind: r, isActive: func() bool { return settings.Calendar.DayFrames == shape }, showShape: true},
			n[0], n[1], 853+i*39, 127, 39, 28)
	}
	add(idPreview, previewClass, "", 0, 444, 160, 448, 252)
	addValue(idHint, fontRegular, false, true, 0, 444, 418, 604, 44)

	addValue(idStyleTitle, fontSemibold, false, false, 0, 922, 160, 134, 20)
	addValue(idStyleNote, fontRegular, false, true, 0, 922, 182, 134, 40)
	addButton(idColor, buttonSpec{buttonKind: kindSwatch, swatch: backgroundColor}, "Kolor tła…", "Color…", 922, 224, 126, 30)
	label(fontRegular, false, "Przezroczystość", "Transparency", 922, 262, 134, 20)
	add(idTransparencyValue, "EDIT", "", tabStop|0x2000|0x0080|0x0001, 925, 310, 44, 19) // digits only, centered
	sendTo(idTransparencyValue, 0x00C5, 3, 0)                                            // EM_LIMITTEXT
	label(fontRegular, false, "%", "%", 977, 310, 20, 20)
	addSlider(idTransparency, slider{min: 0, max: 100, step: 10, snap: 5}, tabStop, 914, 281, 142, 24)
	addButton(idApplyToAll, buttonSpec{buttonKind: kindNormal}, "Dla wszystkich", "Apply to all", 922, 342, 126, 30)
	addButton(idResetStyles, buttonSpec{buttonKind: kindNormal}, "Domyślne tła", "Reset colors", 922, 380, 126, 30)

	// bottom bar
	addValue(idCounter, fontRegular, true, false, 0, 20, 480, 400, 20)
	addValue(idStatus, fontRegular, true, true, 0, 20, 500, 400, 40)
	addSlider(idProgress, slider{max: 1, progress: true}, 0, 20, 526, 392, 6)
	showWindow.Call(controls[idProgress], 0)
	addButton(idRemoveUnneeded, buttonSpec{buttonKind: kindNormal, onBackground: true}, "Usuń zbędne…", "Clean up…", 428, 480, 134, 34)
	addButton(idOpenOutput, buttonSpec{buttonKind: kindNormal, onBackground: true}, "Otwórz folder", "Open folder", 570, 480, 134, 34)
	addButton(idSlideshow, buttonSpec{buttonKind: kindNormal, onBackground: true}, "Ustaw pokaz slajdów", "Set up slideshow", 712, 480, 166, 34)
	addButton(idCreate, buttonSpec{buttonKind: kindPrimary, onBackground: true}, "Utwórz tapety", "Create wallpapers", 886, 480, 178, 34)
	addButton(idAuthor, buttonSpec{buttonKind: kindLink, onBackground: true}, "Autor: lepigeon-dev (GitHub)", "Author: lepigeon-dev (GitHub)", 844, 518, 220, 20)
	addButton(idUpdateLink, buttonSpec{buttonKind: kindUpdate, onBackground: true}, "", "", 428, 518, 400, 20)
	labels[idUpdateLink] = newVersionText
	showWindow.Call(controls[idUpdateLink], 0)
}
