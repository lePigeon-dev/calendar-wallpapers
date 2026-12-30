package main

import (
	"os"
	"path/filepath"
	"runtime"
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
	log       []string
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
		return 0
	})
	d.table[methodGetSlideshow] = syscall.NewCallback(func(this uintptr, out **shellObject) uintptr { *out = array; return 0 })
	d.table[methodAdvanceSlideshow] = syscall.NewCallback(func(this, monitor, direction uintptr) uintptr {
		note("next")
		if !f.advances {
			return comFailure
		}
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
	slides := true
	defer func(f func(time.Time, time.Duration) bool) { slideChanged = f }(slideChanged)
	slideChanged = func(time.Time, time.Duration) bool { return slides }

	for _, c := range []struct {
		name    string
		desktop fakeDesktop
		screens int
		slides  bool
		want    string
	}{
		{"slideshow", fakeDesktop{status: 3, slideshow: folder, advances: true}, 1, true, "next"},
		{"slideshow on two screens", fakeDesktop{status: 3, slideshow: folder, advances: true}, 2, true, "next, next"},
		{"slide did not change", fakeDesktop{status: 3, slideshow: folder, advances: true}, 1, false, "next, restart"},
		{"advancing not supported", fakeDesktop{status: 3, slideshow: folder}, 2, true, "next, restart"},
		{"slideshow of something else", fakeDesktop{status: 3, slideshow: filepath.Dir(other), picture: other, advances: true}, 1, true, ""},
		{"single picture", fakeDesktop{status: 1, picture: own}, 1, true, "set M1 a.jpg.png"},
		{"picture of something else", fakeDesktop{status: 1, picture: other, slideshow: folder}, 1, true, ""},
	} {
		slides = c.slides
		changed, err := c.desktop.object().refresh(folder, c.screens, 0)
		if got := strings.Join(c.desktop.log, ", "); got != c.want || err != nil || changed != (c.want != "") {
			t.Errorf("%s: %q, changed %v, %v", c.name, got, changed, err)
		}
	}
}

func TestSlideChanged(t *testing.T) {
	d := t.TempDir()
	t.Setenv("APPDATA", d)
	themes := filepath.Join(d, `Microsoft\Windows\Themes`)
	_ = os.MkdirAll(themes, 0o755)
	start := time.Now().Add(-time.Second)
	if slideChanged(start, 0) {
		t.Error("no file")
	}
	_ = os.WriteFile(filepath.Join(themes, "Transcoded_000"), nil, 0o644)
	if !slideChanged(start, 0) || slideChanged(time.Now().Add(time.Minute), 0) {
		t.Error("wrong time comparison")
	}
}
