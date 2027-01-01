package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fakeDesktop imitates the COM objects of Windows and records the calls.
type fakeDesktop struct {
	status    uint32
	picture   string // shown on the only monitor
	slideshow string // folder of the slideshow
	advances  bool   // AdvanceSlideshow works
	ignored   int    // number of requests that change nothing
	stuck     bool   // only the first screen changes, unless the slideshow starts anew
	screens   int
	shown     []int // changes of the pictures on the screens
	turn      int
	log       []string
}

func (f *fakeDesktop) pictures() map[string]time.Time {
	m := map[string]time.Time{}
	for i, n := range f.shown {
		m[strconv.Itoa(i)] = time.Unix(int64(n), 0)
	}
	return m
}

const comFailure = 0x80004001 // E_NOTIMPL

func comText(s string) *uint16 {
	u, _ := windows.UTF16FromString(s)
	p, _, _ := ole32.NewProc("CoTaskMemAlloc").Call(uintptr(len(u) * 2))
	text := *(**uint16)(unsafe.Pointer(&p))
	copy(unsafe.Slice(text, len(u)), u)
	return text
}

func (f *fakeDesktop) object() *desktopWallpaper {
	note := func(s string) { f.log = append(f.log, s) }
	item, array, d := &shellObject{new([10]uintptr)}, &shellObject{new([10]uintptr)}, &desktopWallpaper{new([19]uintptr)}
	release := syscall.NewCallback(func(this uintptr) uintptr { return 0 })
	item.table[2], array.table[2], d.table[2] = release, release, release
	item.table[5] = syscall.NewCallback(func(this, form uintptr, out **uint16) uintptr {
		*out = comText(f.slideshow)
		return 0
	})
	array.table[7] = syscall.NewCallback(func(this uintptr, n *uint32) uintptr { *n = 1; return 0 })
	array.table[8] = syscall.NewCallback(func(this, i uintptr, out **shellObject) uintptr { *out = item; return 0 })
	d.table[methodSetWallpaper] = syscall.NewCallback(func(this uintptr, monitor, file *uint16) uintptr {
		note("set " + windows.UTF16PtrToString(monitor) + " " + filepath.Base(windows.UTF16PtrToString(file)))
		return 0
	})
	d.table[methodGetWallpaper] = syscall.NewCallback(func(this uintptr, monitor *uint16, out **uint16) uintptr {
		*out = comText(f.picture)
		return 0
	})
	d.table[methodGetMonitor] = syscall.NewCallback(func(this, i uintptr, out **uint16) uintptr { *out = comText("M1"); return 0 })
	d.table[methodCountMonitors] = syscall.NewCallback(func(this uintptr, n *uint32) uintptr { *n = 1; return 0 })
	d.table[methodSetSlideshow] = syscall.NewCallback(func(this uintptr, a *shellObject) uintptr {
		if a != array {
			note("wrong slideshow")
		}
		note("restart")
		for i := range f.shown {
			f.shown[i]++
		}
		return 0
	})
	d.table[methodGetSlideshow] = syscall.NewCallback(func(this uintptr, out **shellObject) uintptr { *out = array; return 0 })
	d.table[methodAdvanceSlideshow] = syscall.NewCallback(func(this, monitor, direction uintptr) uintptr {
		note("next")
		if !f.advances {
			return comFailure
		}
		if f.ignored > 0 {
			f.ignored--
			return 0
		}
		f.shown[f.turn]++
		if !f.stuck {
			f.turn = (f.turn + 1) % len(f.shown)
		}
		return 0
	})
	d.table[methodGetSlideshowOptions] = syscall.NewCallback(func(this uintptr, options, interval *uint32) uintptr {
		*options, *interval = 1, 3600000
		return 0
	})
	d.table[methodSetSlideshowOptions] = syscall.NewCallback(func(this, options, interval uintptr) uintptr {
		note("options " + strconv.Itoa(int(options)) + " " + strconv.Itoa(int(interval)))
		return 0
	})
	d.table[methodGetStatus] = syscall.NewCallback(func(this uintptr, s *uint32) uintptr { *s = f.status; return 0 })
	runtime.SetFinalizer(d, func(*desktopWallpaper) { runtime.KeepAlive(item); runtime.KeepAlive(array) })
	return d
}

func TestRefreshDesktop(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "ReadyWallpapers")
	_ = os.MkdirAll(folder, 0o755)
	own, other := filepath.Join(folder, "a.jpg.png"), filepath.Join(t.TempDir(), "x.png")
	for _, f := range []string{own, other} {
		_ = os.WriteFile(f, nil, 0o644)
	}
	defer func(f func() map[string]time.Time, t, p time.Duration) {
		shownPictures, slideTimeout, slidePause = f, t, p
	}(shownPictures, slideTimeout, slidePause)
	slideTimeout, slidePause = 0, 0

	const restart = ", restart, options 1 3600000"
	for _, c := range []struct {
		name    string
		desktop fakeDesktop
		want    string
		changed int
	}{
		{"one screen", fakeDesktop{status: 3, slideshow: folder, advances: true, screens: 1}, "next", 1},
		{"two screens", fakeDesktop{status: 3, slideshow: folder, advances: true, screens: 2}, "next, next", 2},
		{"request ignored by Windows", fakeDesktop{status: 3, slideshow: folder, advances: true, ignored: 1, screens: 2}, "next, next, next", 2},
		{"only one of two screens changes", fakeDesktop{status: 3, slideshow: folder, advances: true, stuck: true, screens: 2}, "next, next, next, next" + restart, 2},
		{"advancing not supported", fakeDesktop{status: 3, slideshow: folder, screens: 2}, "next" + restart, 2},
		{"slideshow of something else", fakeDesktop{status: 3, slideshow: filepath.Dir(other), picture: other, advances: true, screens: 1}, "", 0},
		{"single picture", fakeDesktop{status: 1, picture: own, screens: 1}, "set M1 a.jpg.png", 1},
		{"picture of something else", fakeDesktop{status: 1, picture: other, slideshow: folder, screens: 1}, "", 0},
	} {
		f := &c.desktop
		f.shown = make([]int, f.screens)
		shownPictures = f.pictures
		changed, err := f.object().refresh(folder, f.screens)
		if got := strings.Join(f.log, ", "); got != c.want || err != nil || changed != c.changed {
			t.Errorf("%s: %q, changed %d, %v", c.name, got, changed, err)
		}
	}
}

func TestShownPictures(t *testing.T) {
	d := t.TempDir()
	t.Setenv("APPDATA", d)
	themes := filepath.Join(d, `Microsoft\Windows\Themes`)
	_ = os.MkdirAll(filepath.Join(themes, "TranscodedWallpaperCache"), 0o755)
	write := func(name string, age time.Duration) {
		p := filepath.Join(themes, name)
		_ = os.WriteFile(p, nil, 0o644)
		_ = os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
	}
	write("TranscodedWallpaper", time.Hour)
	if len(shownPictures()) != 1 {
		t.Error("one screen:", shownPictures())
	}
	write("Transcoded_000", time.Hour)
	write("Transcoded_001", time.Hour)
	before := shownPictures()
	if len(before) != 2 || countChanges(before, shownPictures()) != 0 {
		t.Error("two screens:", before)
	}
	write("Transcoded_001", 5*time.Hour) // an older picture used again
	if countChanges(before, shownPictures()) != 1 {
		t.Error("change not noticed")
	}
}
