package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScreens(t *testing.T) {
	d := t.TempDir()
	photos := filepath.Join(d, "photos")
	_ = os.MkdirAll(photos, 0o755)
	for _, n := range []string{"a.png", "b.png"} {
		f, _ := os.Create(filepath.Join(photos, n))
		_ = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 64, 36)))
		f.Close()
	}
	p := appPaths{programDir: filepath.Join(d, "program"), output: filepath.Join(d, "Ready"), stateFile: filepath.Join(d, "program", "state.json")}
	u := defaultSettings()
	u.Folders, u.PerMonitor = []string{d}, true // the parent folder: ready wallpapers must be skipped
	two := screenSizes{{320, 180}, {400, 300}}
	update := func(s screenSizes, created int) {
		t.Helper()
		r, err := p.updateAll(u, s, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), nil)
		if err != nil || r.Total != 2 || r.Created != created {
			t.Fatalf("%+v %v", r, err)
		}
	}
	count := func(dir string) int { return len(readyWallpapers(dir)) }
	extra := p.output + " 400x300"

	update(screenSizes{{320, 180}}, 2)
	if count(extra) != 0 {
		t.Fatal("copies for a single screen")
	}
	update(two, 2)
	update(two, 0)
	if count(p.output) != 2 || count(extra) != 2 {
		t.Fatal(count(p.output), count(extra))
	}
	f, _ := os.Open(filepath.Join(extra, readyWallpapers(extra)[0]))
	c, _, _ := image.DecodeConfig(f)
	f.Close()
	if c.Width != 400 || c.Height != 300 {
		t.Fatal(c)
	}
	update(screenSizes{{320, 180}}, 0) // monitor disconnected for a while
	if count(extra) != 2 {
		t.Fatal("removed too early")
	}
	old := time.Now().Add(-2 * extraKept)
	_ = os.Chtimes(p.set(400, 300).stateFile, old, old)
	update(screenSizes{{320, 180}}, 0)
	if _, err := os.Stat(extra); err == nil {
		t.Fatal("not removed")
	}
	update(two, 2)
	u.PerMonitor = false
	update(two, 0)
	if _, err := os.Stat(extra); err == nil {
		t.Fatal("not removed after turning off")
	}
}

func TestNextPhotos(t *testing.T) {
	first := func(int) int { return 0 }
	if r := nextPhotos([]string{"a", "b", "c"}, []string{"a"}, 2, first); strings.Join(r, "") != "bc" {
		t.Error(r)
	}
	if r := nextPhotos([]string{"a"}, []string{"a"}, 2, first); strings.Join(r, "") != "aa" {
		t.Error(r)
	}
	if r := nextPhotos(nil, nil, 1, first); r != nil {
		t.Error(r)
	}
}

func TestKeyOfTheDay(t *testing.T) {
	d := t.TempDir()
	f, _ := os.Create(filepath.Join(d, "a.png"))
	_ = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 64, 36)))
	f.Close()
	p := appPaths{programDir: filepath.Join(d, "program"), output: filepath.Join(d, "Ready"), stateFile: filepath.Join(d, "program", "state.json")}
	u := defaultSettings()
	u.Folders = []string{d}
	key := func(month time.Month, day int) string {
		r, err := p.updateAll(u, screenSizes{{320, 180}}, time.Date(2026, month, day, 0, 5, 0, 0, time.Local), nil)
		if err != nil || r.Key == "" {
			t.Fatal(r, err)
		}
		return r.Key
	}
	if key(11, 29) != key(11, 30) || key(11, 30) == key(12, 1) {
		t.Error("without highlighting only the month matters")
	}
	u.Calendar.Today = todayBackground
	if key(12, 29) == key(12, 30) {
		t.Error("a new day not noticed")
	}
}
