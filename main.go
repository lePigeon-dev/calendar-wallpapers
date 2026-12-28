// Calendar Wallpapers draws a calendar on copies of your photos.
// The original photos are never modified.
package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const renderVersion = "6" // increase after changing the rendering, so that all copies are made again

var photoExts = map[string]bool{".jpg": true, ".jpeg": true, ".jfif": true, ".png": true,
	".bmp": true, ".gif": true, ".webp": true, ".tif": true, ".tiff": true, ".heic": true, ".heif": true, ".hif": true}

type entry struct {
	Copy    string
	Bytes   int64
	ModTime int64
	Key     string // month, resolution, version and look the copy was made for
}

type appState struct {
	W, H  int
	Files map[string]entry // key: full path of the original
}

type userSettings struct {
	Folders  []string
	CleanUp  bool   // remove unneeded copies automatically
	Auto     bool   // run when Windows starts and check for changes
	Minutes  int    // how often to check; 0 = only when Windows starts
	TrayIcon bool   // show the icon near the clock
	Language string // code from languages
	Theme    string // themeSystem, themeLight or themeDark
	Output   string // folder for ready wallpapers, relative to Pictures
	Calendar calendar

	PerMonitor   bool   // separate wallpapers for each screen resolution
	SlideMinutes int    // how often photos change with PerMonitor
	CheckUpdates bool   // look for new versions on GitHub
	AutoUpdate   bool   // install them without asking
	LastNotice   string // version that the user was already told about
}

func defaultSettings() userSettings {
	return userSettings{CleanUp: true, Auto: true, Minutes: 15, TrayIcon: true, Theme: themeSystem, Calendar: defaultCalendar(), SlideMinutes: 30, CheckUpdates: true}
}

const (
	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"
)

const outputExt = ".png" // of ready wallpapers

const maxMinutes = 7 * 24 * 60 // one week

type updateResult struct {
	Total, Created, Removed int
	Failed                  []string // skipped photos
	Unavailable             []string // folders that could not be (fully) read
}

// loadSettings returns the saved settings, or the defaults in the system
// language on the first run. The wallpaper folder is stored, because the
// Windows slideshow points to it.
func loadSettings(path, systemLanguage string) (userSettings, error) {
	u := defaultSettings()
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &u)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if u.Language == "" {
		u.Language = systemLanguage
	}
	if u.Output == "" {
		u.Output = defaultOutput
	}
	u.Calendar = u.Calendar.normalized()
	u.Minutes = min(max(u.Minutes, 0), maxMinutes)
	u.SlideMinutes = min(max(u.SlideMinutes, 1), maxMinutes)
	return u, err
}

type appPaths struct{ programDir, exe, stateFile, settingsFile, logFile, pictures, output string }

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// isInside reports whether path p is folder f or lies inside it.
func isInside(p, f string) bool {
	rel, err := filepath.Rel(strings.ToLower(f), strings.ToLower(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var resolutionSuffix = regexp.MustCompile(` \d+x\d+$`)

// isOutput reports whether a folder holds ready wallpapers: it is outDir, or the
// folder of another resolution, such as "ReadyWallpapers 2560x1440".
func isOutput(folder, outDir string) bool {
	base := func(p string) string {
		return resolutionSuffix.ReplaceAllString(strings.ToLower(filepath.Clean(p)), "")
	}
	return base(folder) == base(outDir)
}

// findPhotos collects photos from a folder and its subfolders, skipping the
// folder with ready wallpapers. complete is false if something is unreadable.
func findPhotos(folder, skipDir string, files map[string]os.FileInfo) (complete bool) {
	complete = true
	_ = filepath.WalkDir(folder, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			complete = false
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if isOutput(p, skipDir) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !photoExts[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			complete = false
			return nil
		}
		files[p] = info
		return nil
	})
	return complete
}

// firstPhoto finds any photo for the preview.
func firstPhoto(u userSettings, skipDir string) (res string) {
	for _, f := range u.Folders {
		_ = filepath.WalkDir(f, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				// also "ReadyWallpapers 2560x1440" and similar
				if own := strings.ToLower(filepath.Clean(skipDir)); strings.ToLower(filepath.Clean(p)) == own || strings.HasPrefix(strings.ToLower(filepath.Clean(p)), own+" ") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasPrefix(d.Name(), ".") && photoExts[strings.ToLower(filepath.Ext(p))] {
				res = p
				return filepath.SkipAll
			}
			return nil
		})
		if res != "" {
			return
		}
	}
	return
}

// scan describes what is in the folders and which copies are needed.
type scan struct {
	look        appState
	files       map[string]os.FileInfo
	names       map[string]string // original -> name of the copy
	needed      map[string]bool   // names of copies, lower case
	unavailable []string
}

func scanFolders(u userSettings, outDir, statePath string) scan {
	pr := scan{files: map[string]os.FileInfo{}, names: map[string]string{}, needed: map[string]bool{}}
	if b, err := os.ReadFile(statePath); err == nil {
		_ = json.Unmarshal(b, &pr.look)
	}
	if pr.look.Files == nil {
		pr.look.Files = map[string]entry{}
	}
	fromFolder := map[string]string{}
	for _, f := range u.Folders {
		m := map[string]os.FileInfo{}
		if !findPhotos(f, outDir, m) {
			pr.unavailable = append(pr.unavailable, f)
		}
		for p, i := range m {
			if _, found := pr.files[p]; !found {
				pr.files[p], fromFolder[p] = i, f
			}
		}
	}
	for p, e := range pr.look.Files {
		if _, found := pr.files[p]; found {
			if strings.HasSuffix(e.Copy, outputExt) {
				pr.names[p] = e.Copy
				pr.needed[strings.ToLower(e.Copy)] = true
			} // copies in another format get a new name
			continue
		}
		// For example an unplugged USB drive: its copies are still needed.
		keep := false
		for _, f := range pr.unavailable {
			keep = keep || isInside(p, f)
		}
		if keep {
			pr.needed[strings.ToLower(e.Copy)] = true
		} else {
			delete(pr.look.Files, p)
		}
	}
	var newFiles []string
	for p := range pr.files {
		if pr.names[p] == "" {
			newFiles = append(newFiles, p)
		}
	}
	sort.Strings(newFiles)
	for _, p := range newFiles {
		rel, err := filepath.Rel(fromFolder[p], p)
		if err != nil {
			rel = filepath.Base(p)
		}
		n := strings.ReplaceAll(rel, string(filepath.Separator), " - ")
		if pr.needed[strings.ToLower(n+outputExt)] { // same name in another folder
			h := fnv.New32a()
			h.Write([]byte(p))
			n = fmt.Sprintf("%s (%08x)", n, h.Sum32())
		}
		pr.names[p] = n + outputExt
		pr.needed[strings.ToLower(n+outputExt)] = true
	}
	return pr
}

// unneeded lists copies that are no longer needed. It only considers files
// with this program's marker, never anyone else's.
func (pr scan) unneeded(outDir string) (files []string, byteCount int64) {
	l, _ := os.ReadDir(outDir)
	for _, d := range l {
		p := filepath.Join(outDir, d.Name())
		unfinished := strings.HasSuffix(d.Name(), ".tmp")
		if d.IsDir() || (!unfinished && pr.needed[strings.ToLower(d.Name())]) || !isOurFile(p) {
			continue
		}
		files = append(files, p)
		if i, err := d.Info(); err == nil {
			byteCount += i.Size()
		}
	}
	return
}

func removeFiles(files []string) (n int) {
	for _, p := range files {
		if os.Remove(p) == nil {
			n++
		}
	}
	return
}

// updateWallpapers creates only missing or outdated copies. A copy for the new
// month replaces the previous one, so there is always one file per photo.
func updateWallpapers(u userSettings, outDir, statePath string, w, h int, today time.Time, progress func(i, n int)) (res updateResult, _ error) {
	if len(u.Folders) == 0 {
		return res, nil
	}
	pr := scanFolders(u, outDir, statePath)
	look := &pr.look
	if w <= 0 || h <= 0 { // screen temporarily unavailable
		w, h = look.W, look.H
	}
	if w <= 0 || h <= 0 {
		w, h = 1920, 1080
	}
	look.W, look.H = w, h
	res.Total, res.Unavailable = len(pr.files), pr.unavailable
	layoutHash := fnv.New32a()
	calendarJSON, _ := json.Marshal(u.Calendar.normalized())
	fmt.Fprint(layoutHash, string(calendarJSON), u.Calendar.arrange(w, h), language, u.Calendar.country())
	if u.Calendar.Today != todayNone { // wallpapers change every day
		fmt.Fprint(layoutHash, today.Format("2006-01-02"))
	}
	cacheKey := fmt.Sprintf("%s|%dx%d|v%s|%08x", today.Format("2006-01"), w, h, renderVersion, layoutHash.Sum32())

	if u.CleanUp {
		defer func() { // last, so that the slideshow is never left without files
			z, _ := pr.unneeded(outDir)
			res.Removed = removeFiles(z)
		}()
	}

	var todo []string
	for p, info := range pr.files {
		e, found := look.Files[p]
		if found && e.Key == cacheKey && e.Bytes == info.Size() && e.ModTime == info.ModTime().UnixNano() {
			if _, err := os.Stat(filepath.Join(outDir, e.Copy)); err == nil {
				continue
			}
		}
		todo = append(todo, p)
	}
	if len(todo) == 0 {
		return res, writeJSON(statePath, look)
	}
	sort.Strings(todo)

	months, err := renderMonths(w, h, today, u.Calendar)
	if err != nil {
		return res, err
	}
	queue := make(chan string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	finished := 0
	for i := 0; i < min(3, max(1, runtime.NumCPU()-1)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range queue {
				err := processPhoto(p, filepath.Join(outDir, pr.names[p]), w, h, months)
				mu.Lock()
				if err != nil {
					res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", filepath.Base(p), err))
				} else {
					res.Created++
					if oldName := look.Files[p].Copy; oldName != "" && oldName != pr.names[p] && isOurFile(filepath.Join(outDir, oldName)) {
						os.Remove(filepath.Join(outDir, oldName)) // copy under its previous name
					}
					info := pr.files[p]
					look.Files[p] = entry{pr.names[p], info.Size(), info.ModTime().UnixNano(), cacheKey}
				}
				finished++
				if progress != nil {
					progress(finished, len(todo))
				}
				mu.Unlock()
			}
		}()
	}
	for _, p := range todo {
		queue <- p
	}
	close(queue)
	wg.Wait()
	return res, writeJSON(statePath, look)
}

func processPhoto(source, outDir string, w, h int, months []monthImage) (err error) {
	defer func() { // a damaged file must not stop the others
		if r := recover(); r != nil {
			err = fmt.Errorf(tr("uszkodzony plik: %v", "damaged file: %v"), r)
		}
	}()
	img, err := load(source)
	if err != nil {
		return err
	}
	if img.Bounds().Empty() {
		return fmt.Errorf("%s", tr("pusty obrazek", "empty image"))
	}
	t := fitToScreen(img, w, h)
	drawMonths(t, months)
	return savePNG(outDir, t)
}

// Test mode, works on every system: --test "FOLDER;FOLDER" OUTPUT 1920x1080 2026-12-28
func runTest(a []string) error {
	if len(a) < 4 {
		return fmt.Errorf("usage: --test FOLDER;FOLDER OUTPUT 1920x1080 2026-12-28 [calendar as JSON] [pl|en]")
	}
	u := defaultSettings()
	u.Folders = strings.Split(a[0], ";")
	if len(a) > 4 {
		if err := json.Unmarshal([]byte(a[4]), &u.Calendar); err != nil {
			return err
		}
	}
	if len(a) > 5 {
		setLanguage(a[5])
	}
	var w, h int
	if _, err := fmt.Sscanf(a[2], "%dx%d", &w, &h); err != nil {
		return err
	}
	d, err := time.Parse("2006-01-02", a[3])
	if err != nil {
		return err
	}
	res, err := updateWallpapers(u, a[1], a[1]+"-state.json", w, h, d, nil)
	fmt.Printf("%+v\n", res)
	return err
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--test" {
		if err := runTest(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	run()
}
