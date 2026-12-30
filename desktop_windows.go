package main

import (
	"fmt"
	"os"
	"path/filepath"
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
	changed, err := d.refresh(s.output, len(connectedMonitors()), 5*time.Second)
	if err != nil {
		return err
	}
	if changed {
		writeLog(s, "desktop refreshed")
	}
	saveShownKey(s, key)
	return nil
}

// desktopWallpaper is the COM object IDesktopWallpaper (Windows 8 and later).
type desktopWallpaper struct{ table *[19]uintptr }

// Positions of the methods in the table.
const (
	methodRelease          = 2
	methodSetWallpaper     = 3
	methodGetWallpaper     = 4
	methodGetMonitor       = 5
	methodCountMonitors    = 6
	methodSetPosition      = 10
	methodSetSlideshow     = 12
	methodGetSlideshow     = 13
	methodAdvanceSlideshow = 16
	methodGetStatus        = 17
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
// is no slideshow. wait is the time for Windows to change the slide.
func (d *desktopWallpaper) refresh(folder string, screens int, wait time.Duration) (changed bool, err error) {
	ours := func(p string) bool { return p != "" && (isInside(p, folder) || isOutput(filepath.Dir(p), folder)) }
	var status uint32
	if err = d.call(methodGetStatus, uintptr(unsafe.Pointer(&status))); err != nil {
		return false, err
	}
	monitors, pictures := d.pictures()
	if status&2 == 0 { // DSS_SLIDESHOW
		for i, p := range pictures {
			if ours(p) && fileExists(p) {
				if e := d.setWallpaper(monitors[i], p); e != nil {
					err = e
				}
				changed = true
			}
		}
		return changed, err
	}

	var slideshow *shellObject
	_ = d.call(methodGetSlideshow, uintptr(unsafe.Pointer(&slideshow)))
	found := false
	if slideshow != nil {
		defer slideshow.call(methodRelease)
		for _, p := range slideshow.paths() {
			found = found || ours(p)
		}
	}
	for _, p := range pictures {
		found = found || ours(p)
	}
	if !found {
		return false, nil
	}
	before := time.Now().Add(-time.Second)
	for range max(screens, 1) {
		if err = d.call(methodAdvanceSlideshow, 0, 0); err != nil { // forward, on the screen that is next in turn
			break
		}
	}
	if err == nil && slideChanged(before, wait) || slideshow == nil {
		return err == nil, err
	}
	// If Windows ignored that, starting the same slideshow anew also changes the slide.
	err = d.call(methodSetSlideshow, uintptr(unsafe.Pointer(slideshow)))
	return err == nil, err
}

// slideChanged waits until Windows saves its own copy of the new picture.
var slideChanged = func(since time.Time, wait time.Duration) bool {
	pattern := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Themes\Transcoded*`)
	for end := time.Now().Add(wait); ; time.Sleep(200 * time.Millisecond) {
		files, _ := filepath.Glob(pattern)
		for _, f := range files {
			if i, err := os.Stat(f); err == nil && i.ModTime().After(since) {
				return true
			}
		}
		if time.Now().After(end) {
			return false
		}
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
