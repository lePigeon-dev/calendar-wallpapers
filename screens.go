package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- wallpapers for several screen resolutions ----------

type screenSizes [][2]int // the main screen first, without repetitions

// outputSet is a folder with ready wallpapers of one resolution.
type outputSet struct {
	dir, stateFile string
	w, h           int
}

// extraKept is how long wallpapers of a disconnected monitor are kept.
const extraKept = 30 * 24 * time.Hour

func (p appPaths) set(w, h int) outputSet {
	size := fmt.Sprintf("%dx%d", w, h)
	return outputSet{p.output + " " + size, filepath.Join(p.programDir, "state-"+size+".json"), w, h}
}

// outputs lists the folders to fill. The main one always has the resolution of
// the main screen.
func (p appPaths) outputs(u userSettings, sizes screenSizes) []outputSet {
	list := []outputSet{{p.output, p.stateFile, 0, 0}}
	for i, s := range sizes {
		if i == 0 {
			list[0].w, list[0].h = s[0], s[1]
		} else if u.PerMonitor {
			list = append(list, p.set(s[0], s[1]))
		}
	}
	return list
}

// extraOutputs lists the existing folders for additional resolutions.
func (p appPaths) extraOutputs() (list []outputSet) {
	files, _ := os.ReadDir(p.programDir)
	for _, f := range files {
		var w, h int
		if n, _ := fmt.Sscanf(f.Name(), "state-%dx%d.json", &w, &h); n == 2 && p.set(w, h).stateFile == filepath.Join(p.programDir, f.Name()) {
			list = append(list, p.set(w, h))
		}
	}
	return
}

// updateAll updates the wallpapers for all screens and removes those that are no
// longer needed, so that nobody keeps copies for a single resolution twice.
func (p appPaths) updateAll(u userSettings, sizes screenSizes, today time.Time, progress func(i, n int)) (total updateResult, err error) {
	if len(u.Folders) == 0 {
		return
	}
	active := map[string]bool{}
	for i, s := range p.outputs(u, sizes) {
		active[s.dir] = true
		res, e := updateWallpapers(u, s.dir, s.stateFile, s.w, s.h, today, progress)
		total.Created += res.Created
		total.Removed += res.Removed
		if i == 0 {
			total.Total, total.Failed, total.Unavailable, total.Key = res.Total, res.Failed, res.Unavailable, res.Key
		}
		if e != nil && err == nil {
			err = e
		}
	}
	for _, s := range p.extraOutputs() {
		if active[s.dir] {
			continue
		}
		if i, e := os.Stat(s.stateFile); u.PerMonitor && e == nil && time.Since(i.ModTime()) < extraKept {
			continue
		}
		total.Removed += s.remove()
	}
	return
}

// remove deletes the ready wallpapers of an additional resolution.
func (s outputSet) remove() (n int) {
	files, _ := os.ReadDir(s.dir)
	for _, f := range files {
		if p := filepath.Join(s.dir, f.Name()); !f.IsDir() && isOurFile(p) && os.Remove(p) == nil {
			n++
		}
	}
	_ = os.Remove(s.dir) // only works if empty
	_ = os.Remove(s.stateFile)
	return
}

// readyWallpapers lists the finished files in a folder.
func readyWallpapers(dir string) (files []string) {
	l, _ := os.ReadDir(dir)
	for _, d := range l {
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), outputExt) {
			files = append(files, d.Name())
		}
	}
	return
}

// nextPhotos picks a photo for each of n monitors: at random, but not the ones
// shown now and, if possible, a different one on each monitor.
func nextPhotos(files, now []string, n int, random func(int) int) []string {
	pool := make([]string, 0, len(files))
	for _, f := range files {
		used := false
		for _, s := range now {
			used = used || s == f
		}
		if !used {
			pool = append(pool, f)
		}
	}
	res := make([]string, n)
	for i := range res {
		if len(pool) == 0 {
			pool = append(pool, files...)
		}
		if len(pool) == 0 {
			return nil
		}
		j := random(len(pool))
		res[i] = pool[j]
		pool = append(pool[:j:j], pool[j+1:]...)
	}
	return res
}
