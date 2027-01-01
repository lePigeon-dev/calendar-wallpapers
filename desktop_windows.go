package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- the picture on the desktop now ----------

// Windows keeps showing its own copy of a wallpaper after the file has changed,
// so an old date would stay on the desktop until the next slide.

// shownKey tells for which look and date the desktop was last refreshed.
func shownKey(s appPaths) string {
	b, _ := os.ReadFile(filepath.Join(s.programDir, "shown.txt"))
	return string(b)
}

func saveShownKey(s appPaths, key string) {
	if err := os.WriteFile(filepath.Join(s.programDir, "shown.txt"), []byte(key), 0o644); err != nil {
		writeLog(s, "saving the state: "+err.Error())
	}
}

// refreshDesktop replaces an outdated wallpaper on the desktop with a current one.
// It does nothing if the desktop does not show our wallpapers.
func refreshDesktop(s appPaths, key string) error {
	if key == "" || key == shownKey(s) {
		return nil
	}
	d, err := openDesktopWallpaper()
	if err != nil {
		return err
	}
	defer d.close()
	screens := len(connectedMonitors())
	changed, err := d.refresh(s.output, screens)
	if err != nil {
		return err
	}
	if changed > 0 {
		writeLog(s, fmt.Sprintf("desktop refreshed on %d of %d screens", changed, screens))
	}
	saveShownKey(s, key)
	return nil
}

// desktopWallpaper is the COM object IDesktopWallpaper (Windows 8 and later).
type desktopWallpaper struct{ table *[19]uintptr }

// Positions of the methods in the table.
const (
	methodRelease             = 2
	methodSetWallpaper        = 3
	methodGetWallpaper        = 4
	methodGetMonitor          = 5
	methodCountMonitors       = 6
	methodSetPosition         = 10
	methodSetSlideshow        = 12
	methodGetSlideshow        = 13
	methodSetSlideshowOptions = 14
	methodGetSlideshowOptions = 15
	methodAdvanceSlideshow    = 16
	methodGetStatus           = 17
)

func openDesktopWallpaper() (*desktopWallpaper, error) {
	ole32.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
	class := windows.GUID{Data1: 0xC2CF3110, Data2: 0x460E, Data3: 0x4FC1, Data4: [8]byte{0xB9, 0xD0, 0x8A, 0x1C, 0x0C, 0x9C, 0xC4, 0xBD}}
	iid := windows.GUID{Data1: 0xB92B56A9, Data2: 0x8B55, Data3: 0x4E14, Data4: [8]byte{0x9A, 0x89, 0x01, 0x99, 0xBB, 0xB6, 0xF9, 0x3B}}
	var d *desktopWallpaper
	r, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&class)), 0, 4, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&d))) // CLSCTX_LOCAL_SERVER
	if int32(r) < 0 || d == nil {
		ole32.NewProc("CoUninitialize").Call()
		return nil, fmt.Errorf("IDesktopWallpaper: 0x%08X", uint32(r))
	}
	return d, nil
}

func (d *desktopWallpaper) call(method int, arg ...uintptr) error {
	r, _, _ := syscall.SyscallN(d.table[method], append([]uintptr{uintptr(unsafe.Pointer(d))}, arg...)...)
	if int32(r) < 0 {
		return fmt.Errorf("IDesktopWallpaper method %d: 0x%08X", method, uint32(r))
	}
	return nil
}

func (d *desktopWallpaper) close() {
	_ = d.call(methodRelease)
	ole32.NewProc("CoUninitialize").Call()
}

// refresh shows the next slide on every screen, or the same picture again if there
// is no slideshow. It returns the number of refreshed screens.
func (d *desktopWallpaper) refresh(folder string, screens int) (changed int, err error) {
	ours := func(p string) bool { return p != "" && (isInside(p, folder) || isOutput(filepath.Dir(p), folder)) }
	var status uint32
	if err = d.call(methodGetStatus, uintptr(unsafe.Pointer(&status))); err != nil {
		return 0, err
	}
	monitors, pictures := d.pictures()
	if status&2 == 0 { // DSS_SLIDESHOW
		for i, p := range pictures {
			if ours(p) && fileExists(p) {
				if e := d.setWallpaper(monitors[i], p); e != nil {
					err = e
				} else {
					changed++
				}
			}
		}
		return changed, err
	}

	var slideshow *shellObject
	_ = d.call(methodGetSlideshow, uintptr(unsafe.Pointer(&slideshow)))
	if slideshow != nil {
		defer slideshow.call(methodRelease)
		pictures = append(pictures, slideshow.paths()...)
	}
	if !slices.ContainsFunc(pictures, ours) {
		return 0, nil
	}
	return d.nextSlides(slideshow, max(screens, 1))
}

// Windows changes the slide on one screen at a time, always the one that is next in
// turn, and ignores a request made before the previous change has finished.
var slideTimeout, slidePause = 4 * time.Second, 1500 * time.Millisecond

// nextSlides changes the slides one by one until every screen has a new one.
func (d *desktopWallpaper) nextSlides(slideshow *shellObject, screens int) (changed int, err error) {
	before := shownPictures()
	for try := 0; try < 2*screens && changed < screens; try++ {
		if try > 0 {
			time.Sleep(slidePause)
		}
		last := shownPictures()
		if err = d.call(methodAdvanceSlideshow, 0, 0); err != nil {
			break
		}
		waitForSlide(last)
		changed = min(countChanges(before, shownPictures()), screens)
	}
	if changed == screens || slideshow == nil {
		return changed, err
	}

	// Starting the same slideshow anew changes all screens at once.
	var options, interval uint32
	known := d.call(methodGetSlideshowOptions, uintptr(unsafe.Pointer(&options)), uintptr(unsafe.Pointer(&interval))) == nil
	last := shownPictures()
	if err = d.call(methodSetSlideshow, uintptr(unsafe.Pointer(slideshow))); err != nil {
		return changed, err
	}
	if known {
		_ = d.call(methodSetSlideshowOptions, uintptr(options), uintptr(interval))
	}
	waitForSlide(last)
	time.Sleep(slidePause)
	return min(countChanges(before, shownPictures()), screens), nil
}

// shownPictures returns the save times of the pictures that Windows keeps for each
// screen: Transcoded_000, Transcoded_001 and so on, or TranscodedWallpaper alone.
var shownPictures = func() map[string]time.Time {
	folder := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Themes`)
	files, _ := filepath.Glob(filepath.Join(folder, "Transcoded_*"))
	if len(files) == 0 {
		files = []string{filepath.Join(folder, "TranscodedWallpaper")}
	}
	times := map[string]time.Time{}
	for _, f := range files {
		if i, err := os.Stat(f); err == nil {
			times[f] = i.ModTime()
		}
	}
	return times
}

func countChanges(before, now map[string]time.Time) (n int) {
	for f, t := range now {
		if !t.Equal(before[f]) { // may be older, because Windows also reuses saved pictures
			n++
		}
	}
	return
}

func waitForSlide(last map[string]time.Time) {
	for end := time.Now().Add(slideTimeout); time.Now().Before(end) && countChanges(last, shownPictures()) == 0; {
		time.Sleep(100 * time.Millisecond)
	}
}

func (d *desktopWallpaper) setWallpaper(monitor, file string) error {
	m, err := windows.UTF16PtrFromString(monitor)
	if err != nil {
		return err
	}
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	return d.call(methodSetWallpaper, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(f)))
}

// pictures returns the monitors and the files shown on them.
func (d *desktopWallpaper) pictures() (monitors, files []string) {
	var n uint32
	_ = d.call(methodCountMonitors, uintptr(unsafe.Pointer(&n)))
	for i := range min(n, 64) {
		var id, file *uint16
		if d.call(methodGetMonitor, uintptr(i), uintptr(unsafe.Pointer(&id))) != nil || id == nil {
			continue
		}
		_ = d.call(methodGetWallpaper, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&file)))
		monitors, files = append(monitors, takeText(id)), append(files, takeText(file))
	}
	return
}

// takeText copies a text returned by COM and frees it.
func takeText(p *uint16) string {
	if p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	windows.CoTaskMemFree(unsafe.Pointer(p))
	return strings.TrimSpace(s)
}

// shellObject is an IShellItemArray or IShellItem.
type shellObject struct{ table *[10]uintptr }

func (o *shellObject) call(method int, arg ...uintptr) bool {
	r, _, _ := syscall.SyscallN(o.table[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, arg...)...)
	return int32(r) >= 0
}

// paths lists the first items of an IShellItemArray.
func (o *shellObject) paths() (list []string) {
	var n uint32
	o.call(7, uintptr(unsafe.Pointer(&n))) // GetCount
	for i := range min(n, 20) {
		var item *shellObject
		if !o.call(8, uintptr(i), uintptr(unsafe.Pointer(&item))) || item == nil { // GetItemAt
			continue
		}
		var name *uint16
		item.call(5, 0x80058000, uintptr(unsafe.Pointer(&name))) // GetDisplayName, SIGDN_FILESYSPATH
		list = append(list, takeText(name))
		item.call(methodRelease)
	}
	return
}
