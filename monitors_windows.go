package main

import (
	"encoding/binary"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------- monitors ----------

type monitor struct {
	id   string // the same as in IDesktopWallpaper
	w, h int
}

type displayDevice struct { // DISPLAY_DEVICEW
	Size   uint32
	Name   [32]uint16
	Text   [128]uint16
	Flags  uint32
	ID     [128]uint16
	RegKey [128]uint16
}

// connectedMonitors lists the monitors in physical pixels, the main one first.
func connectedMonitors() (list []monitor) {
	devices := user32.NewProc("EnumDisplayDevicesW")
	for i := 0; i < 64; i++ {
		var adapter displayDevice
		adapter.Size = uint32(unsafe.Sizeof(adapter))
		if r, _, _ := devices.Call(0, uintptr(i), uintptr(unsafe.Pointer(&adapter)), 0); r == 0 {
			break
		}
		if adapter.Flags&1 == 0 { // DISPLAY_DEVICE_ATTACHED_TO_DESKTOP
			continue
		}
		w, h := resolution(uintptr(unsafe.Pointer(&adapter.Name[0])))
		if w <= 0 || h <= 0 {
			continue
		}
		m := monitor{w: w, h: h}
		for j := 0; j < 16; j++ {
			var d displayDevice
			d.Size = uint32(unsafe.Sizeof(d))
			if r, _, _ := devices.Call(uintptr(unsafe.Pointer(&adapter.Name[0])), uintptr(j), uintptr(unsafe.Pointer(&d)), 1); r == 0 { // EDD_GET_DEVICE_INTERFACE_NAME
				break
			}
			if d.Flags&1 != 0 || m.id == "" {
				m.id = windows.UTF16ToString(d.ID[:])
			}
		}
		if adapter.Flags&4 != 0 { // DISPLAY_DEVICE_PRIMARY_DEVICE
			list = append([]monitor{m}, list...)
		} else {
			list = append(list, m)
		}
	}
	if len(list) == 0 {
		if w, h := resolution(0); w > 0 && h > 0 {
			list = []monitor{{w: w, h: h}}
		}
	}
	return
}

// resolution returns the current resolution of a display device, 0 = the main one.
func resolution(device uintptr) (int, int) {
	var dm [220]byte // DEVMODEW
	binary.LittleEndian.PutUint16(dm[68:], uint16(len(dm)))
	if r, _, _ := user32.NewProc("EnumDisplaySettingsW").Call(device, uintptr(0xFFFFFFFF), uintptr(unsafe.Pointer(&dm[0]))); r == 0 {
		return 0, 0
	}
	return int(binary.LittleEndian.Uint32(dm[172:])), int(binary.LittleEndian.Uint32(dm[176:]))
}

func currentSizes() (sizes screenSizes) {
	seen := map[[2]int]bool{}
	for _, m := range connectedMonitors() {
		if s := [2]int{m.w, m.h}; !seen[s] {
			seen[s] = true
			sizes = append(sizes, s)
		}
	}
	return
}

// screenSize returns the resolution of the main screen, or zeros.
func screenSize() (int, int) {
	if s := currentSizes(); len(s) > 0 {
		return s[0][0], s[0][1]
	}
	return 0, 0
}

// ---------- a different wallpaper on each monitor ----------

// The Windows slideshow has one folder for all monitors, so the program changes
// separate wallpapers itself.

var slides struct {
	mu      sync.Mutex
	active  bool // the program changes wallpapers instead of Windows
	last    time.Time
	shown   map[string]string // monitor -> file name
	working bool
}

func slidesWanted(u userSettings) bool {
	return u.PerMonitor && len(u.Folders) > 0 && (slides.active || len(currentSizes()) > 1)
}

// changeSlides shows the next photos when it is time. With refresh it shows the
// current ones again, because their files have changed.
func changeSlides(u userSettings, refresh bool) {
	slides.mu.Lock()
	defer slides.mu.Unlock()
	if slides.working || !slidesWanted(u) {
		return
	}
	due := time.Since(slides.last) >= time.Duration(u.SlideMinutes)*time.Minute-5*time.Second
	if !due && !refresh {
		return
	}
	slides.working = true
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		shown, err := showSlides(due)
		slides.mu.Lock()
		defer slides.mu.Unlock()
		slides.working = false
		if err != nil {
			writeLog(paths, "changing wallpapers: "+err.Error())
		}
		if due {
			slides.last = time.Now()
		}
		if len(shown) > 0 {
			if !slides.active {
				_ = os.WriteFile(slidesMarker(), []byte("This program changes the wallpapers instead of the Windows slideshow.\r\n"), 0o644)
			}
			slides.active, slides.shown = true, shown
		}
	}()
}

func showSlides(next bool) (map[string]string, error) {
	monitors := connectedMonitors()
	main := readyWallpapers(paths.output)
	if len(monitors) == 0 || len(main) == 0 {
		return nil, nil
	}
	now := make([]string, len(monitors))
	missing := false
	for i, m := range monitors {
		now[i] = slides.shown[m.id]
		missing = missing || now[i] == ""
	}
	chosen := now
	if next || missing {
		chosen = nextPhotos(main, now, len(monitors), rand.Intn)
	}
	d, err := openDesktopWallpaper()
	if err != nil {
		return nil, err
	}
	defer d.close()
	shown := map[string]string{}
	d.call(10, 4) // SetPosition: DWPOS_FILL
	for i, m := range monitors {
		file := filepath.Join(paths.output, chosen[i])
		if m.w != monitors[0].w || m.h != monitors[0].h {
			if p := filepath.Join(paths.set(m.w, m.h).dir, chosen[i]); fileExists(p) {
				file = p
			}
		}
		id, _ := windows.UTF16PtrFromString(m.id)
		f, _ := windows.UTF16PtrFromString(file)
		e := d.call(3, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(f))) // SetWallpaper
		runtime.KeepAlive(id)
		runtime.KeepAlive(f)
		if e != nil {
			err = e
			continue
		}
		shown[m.id] = chosen[i]
	}
	return shown, err
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// desktopWallpaper is the COM object IDesktopWallpaper (Windows 8 and later).
type desktopWallpaper struct{ table *[19]uintptr }

func openDesktopWallpaper() (*desktopWallpaper, error) {
	ole32.NewProc("CoInitializeEx").Call(0, 0)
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

// call runs a method by its position in the table of the object.
func (d *desktopWallpaper) call(method int, arg ...uintptr) error {
	r, _, _ := syscall.SyscallN(d.table[method], append([]uintptr{uintptr(unsafe.Pointer(d))}, arg...)...)
	if int32(r) < 0 {
		return fmt.Errorf("IDesktopWallpaper method %d: 0x%08X", method, uint32(r))
	}
	return nil
}

func (d *desktopWallpaper) close() {
	_ = d.call(2) // Release
	ole32.NewProc("CoUninitialize").Call()
}

// monitorText describes the connected monitors, for example "1920×1080, 2560×1440".
func monitorText() string {
	var l []string
	for _, m := range connectedMonitors() {
		l = append(l, fmt.Sprintf("%d×%d", m.w, m.h))
	}
	return strings.Join(l, ", ")
}

var slideIntervals = []int{1, 10, 30, 60, 360, 1440}

// slidesMarker exists while this program changes wallpapers instead of the
// Windows slideshow.
func slidesMarker() string { return filepath.Join(paths.programDir, "monitors.txt") }

func togglePerMonitor() {
	settings.PerMonitor = !settings.PerMonitor
	saveSettings()
	refreshWindow()
	if settings.PerMonitor {
		if len(currentSizes()) > 1 {
			status(tr("Kliknij „Utwórz tapety”, żeby przygotować tapety dla wszystkich monitorów.", "Click “Create wallpapers” to prepare wallpapers for all monitors."))
		}
		return
	}
	slides.mu.Lock()
	wasActive := slides.active
	slides.active, slides.shown = false, nil
	slides.mu.Unlock()
	_ = os.Remove(slidesMarker())
	if release, ok := lock(0); ok { // free the disk space right away
		for _, s := range paths.extraOutputs() {
			s.remove()
		}
		release()
	}
	refreshCounter()
	if wasActive {
		showMessage(tr("Zdjęcia znowu będzie zmieniać pokaz slajdów Windows. Trzeba go teraz włączyć.", "The Windows slideshow will change the photos again. It has to be turned on now."), windows.MB_ICONINFORMATION)
		openHelp(false)
	}
}
