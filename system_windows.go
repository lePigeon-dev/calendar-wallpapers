package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	taskName     = appName // name in Task Scheduler
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\CalendarWallpapers`
	exeName      = "CalendarWallpapers.exe"
)

func resolvePaths() (appPaths, error) {
	var s appPaths
	localAppData, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return s, err
	}
	pictures, err := windows.KnownFolderPath(windows.FOLDERID_Pictures, 0)
	if err != nil {
		return s, err
	}
	s.programDir = filepath.Join(localAppData, "CalendarWallpapers")
	s.exe = filepath.Join(s.programDir, exeName)
	s.stateFile = filepath.Join(s.programDir, "state.json")
	s.logFile = filepath.Join(s.programDir, "log.txt")
	s.settingsFile = filepath.Join(s.programDir, "settings.json")
	s.pictures = pictures
	return s, nil
}

func systemLanguage() string {
	r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	for _, l := range languages {
		if uint16(r)&0x3FF == l.windowsID {
			return l.code
		}
	}
	return "en"
}

// regionFromWindows returns the country chosen in Windows, for example "PL".
func regionFromWindows() string {
	var b [16]uint16
	id, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserGeoID").Call(16)                                           // GEOCLASS_NATION
	windows.NewLazySystemDLL("kernel32.dll").NewProc("GetGeoInfoW").Call(id, 4, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0) // GEO_ISO2
	return strings.ToUpper(windows.UTF16ToString(b[:]))
}

// load also sets the language and the folder for ready wallpapers.
func (p *appPaths) load() (userSettings, error) {
	u, err := loadSettings(p.settingsFile, systemLanguage())
	setLanguage(u.Language)
	p.output = filepath.Join(p.pictures, u.Output)
	return u, err
}

func showMessage(text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	n, _ := windows.UTF16PtrFromString(appName)
	if rightToLeft() {
		flags |= 0x00080000 | 0x00100000 // MB_RIGHT, MB_RTLREADING
	}
	r, _ := windows.MessageBox(windows.HWND(mainWindow), t, n, flags|windows.MB_SETFOREGROUND)
	return r
}

// lock makes sure only one instance works at a time. The thread must be locked
// (runtime.LockOSThread), because a mutex belongs to a thread.
func lock(waitMs uint32) (release func(), ok bool) {
	return lockNamed(`Local\CalendarWallpapers`, waitMs)
}

func lockNamed(name string, waitMs uint32) (release func(), ok bool) {
	n, _ := windows.UTF16PtrFromString(name)
	h, _ := windows.CreateMutex(nil, false, n)
	if h == 0 {
		return nil, false
	}
	r, _ := windows.WaitForSingleObject(h, waitMs)
	if r != windows.WAIT_OBJECT_0 && r != windows.WAIT_ABANDONED {
		windows.CloseHandle(h)
		return nil, false
	}
	return func() { windows.ReleaseMutex(h); windows.CloseHandle(h) }, true
}

func writeLog(s appPaths, text string) {
	if i, err := os.Stat(s.logFile); err == nil && i.Size() > 200_000 {
		os.Remove(s.logFile)
	}
	f, err := os.OpenFile(s.logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s\r\n", time.Now().Format("2006-01-02 15:04"), text)
}

func run() {
	runtime.LockOSThread()
	setLanguage(systemLanguage())
	systemRegion = regionFromWindows()
	s, err := resolvePaths()
	if err != nil {
		showMessage(tr("Nie udało się znaleźć folderu Obrazy:\n", "Could not find the Pictures folder:\n")+err.Error(), windows.MB_ICONERROR)
		os.Exit(1)
	}
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	switch mode {
	case "--auto":
		runCheck(s)
	case "--uninstall":
		uninstall(s)
	default:
		if startNewerInstalled(s) {
			return
		}
		menu(s, mode == "--tray")
	}
}

func runCheck(s appPaths) {
	release, ok := lock(0)
	if !ok {
		return
	}
	defer release()
	_ = windows.SetPriorityClass(windows.CurrentProcess(), windows.BELOW_NORMAL_PRIORITY_CLASS)
	u, err := s.load()
	if err != nil {
		writeLog(s, "cannot read settings: "+err.Error())
		return
	}
	if !u.Auto {
		return
	}
	res, err := s.updateAll(u, currentSizes(), time.Now(), nil)
	logResult(s, res, err)
	if u.PerMonitor && fileExists(slidesMarker()) {
		return // the running program changes the wallpapers
	}
	if err := refreshDesktop(s, res.Key); err != nil {
		writeLog(s, "refreshing the desktop: "+err.Error())
	}
}

func logResult(s appPaths, res updateResult, err error) {
	if err != nil {
		writeLog(s, "error: "+err.Error())
	}
	for _, f := range res.Unavailable {
		writeLog(s, "cannot fully read folder "+f)
	}
	for _, b := range res.Failed {
		writeLog(s, "skipped "+b)
	}
	if res.Created+res.Removed > 0 {
		writeLog(s, fmt.Sprintf("created %d, removed unneeded %d", res.Created, res.Removed))
	}
}

func openInShell(target string) {
	o, _ := windows.UTF16PtrFromString("open")
	c, _ := windows.UTF16PtrFromString(target)
	_ = windows.ShellExecute(0, o, c, nil, nil, windows.SW_SHOWNORMAL)
}

// install copies the program to a fixed place and turns on automatic work.
// It does not need administrator rights.
func install(s appPaths, u userSettings) (warning string, err error) {
	for _, d := range []string{s.programDir, s.output} {
		if err = os.MkdirAll(d, 0o755); err != nil {
			return
		}
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	if !strings.EqualFold(filepath.Clean(self), filepath.Clean(s.exe)) {
		if err = copyFile(self, s.exe); err != nil {
			return
		}
	}
	if k, _, e := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE); e == nil {
		_ = k.SetStringValue("DisplayName", appName)
		_ = k.SetStringValue("DisplayVersion", appVersion)
		_ = k.SetStringValue("Publisher", "lepigeon-dev")
		_ = k.SetStringValue("UninstallString", `"`+s.exe+`" --uninstall`)
		_ = k.SetStringValue("DisplayIcon", s.exe)
		_ = k.SetDWordValue("NoModify", 1)
		_ = k.SetDWordValue("NoRepair", 1)
		k.Close()
	}
	if !u.Auto {
		if e := disableAutostart(); e != nil {
			warning = e.Error()
		}
		return warning, nil
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	err = k.SetStringValue("CalendarWallpapers", `"`+s.exe+`" --tray`)
	k.Close()
	if err != nil {
		return
	}
	var err2 error
	if u.Minutes > 0 {
		err2 = createTask(s, u.Minutes)
	} else {
		err2 = deleteTask(taskName)
	}
	if err2 != nil {
		warning = err2.Error()
	}
	return warning, nil
}

func disableAutostart() error {
	if k, e := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); e == nil {
		_ = k.DeleteValue("CalendarWallpapers")
		k.Close()
	}
	return deleteTask(taskName)
}

func deleteTask(name string) error {
	if schtasks("/Query", "/TN", name) != nil {
		return nil // there is no task
	}
	return schtasks("/Delete", "/F", "/TN", name)
}

func copyFile(z, do string) error {
	if a, e := os.ReadFile(z); e == nil {
		if b, e := os.ReadFile(do); e == nil && bytes.Equal(a, b) {
			return nil // this version is already installed
		}
	}
	in, err := os.Open(z)
	if err != nil {
		return err
	}
	defer in.Close()
	// A running program cannot be overwritten, but it can be renamed.
	os.Remove(do + ".old")
	dest, err := os.Create(do)
	if err != nil && os.Rename(do, do+".old") == nil {
		dest, err = os.Create(do)
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(dest, in)
	if e := dest.Close(); err == nil {
		err = e
	}
	return err
}

func schtasks(arg ...string) error {
	c := exec.Command("schtasks.exe", arg...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if b, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks: %v %s", err, strings.ToValidUTF8(strings.TrimSpace(string(b)), "?"))
	}
	return nil
}

// createTask schedules checks at the given interval, also on battery. Missed runs
// are made up for.
func createTask(s appPaths, minutes int) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	x := func(t string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(t))
		return b.String()
	}
	taskXML := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>` + tr("Aktualizuje kalendarz na tapetach.", "Keeps the calendar on your wallpapers up to date.") + `</Description></RegistrationInfo>
  <Triggers><TimeTrigger>
    <Repetition><Interval>` + fmt.Sprintf("P%dDT%dH%dM", minutes/1440, minutes/60%24, minutes%60) + `</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition>
    <StartBoundary>` + time.Now().Format("2006-01-02") + `T00:01:00</StartBoundary>
    <Enabled>true</Enabled>
  </TimeTrigger></Triggers>
  <Principals><Principal id="Author">
    <UserId>` + x(u.Uid) + `</UserId>
    <LogonType>InteractiveToken</LogonType>
    <RunLevel>LeastPrivilege</RunLevel>
  </Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT2H</ExecutionTimeLimit>
  </Settings>
  <Actions Context="Author"><Exec>
    <Command>` + x(s.exe) + `</Command>
    <Arguments>--auto</Arguments>
  </Exec></Actions>
</Task>`
	var b bytes.Buffer
	b.Write([]byte{0xFF, 0xFE})
	_ = binary.Write(&b, binary.LittleEndian, utf16.Encode([]rune(taskXML)))
	path := filepath.Join(s.programDir, "task.xml")
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		return err
	}
	defer os.Remove(path)
	return schtasks("/Create", "/F", "/TN", taskName, "/XML", path)
}

func uninstall(s appPaths) {
	_, _ = s.load()
	if showMessage(tr("Wyłączyć automatyczny kalendarz na tapetach?\n\nZdjęcia i gotowe tapety zostaną na dysku.",
		"Turn off the automatic calendar on your wallpapers?\n\nYour photos and the ready wallpapers will stay on the disk."),
		windows.MB_YESNO|windows.MB_ICONQUESTION) != 6 {
		return
	}
	quitOthers([]string{windowClass})
	err := disableAutostart()
	_ = registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	if err != nil {
		showMessage(tr("Program wyłączono, ale nie udało się usunąć zadania z Harmonogramu zadań. Usuń je tam ręcznie.",
			"The program is off, but its task could not be removed from Task Scheduler. Please remove it there.")+"\n\n"+err.Error(), windows.MB_ICONWARNING)
		return
	}
	showMessage(tr("Kalendarz został wyłączony. W ustawieniach tła wybierz teraz inną tapetę.",
		"The calendar is off. Now choose another wallpaper in the background settings."), windows.MB_ICONINFORMATION)
}

// quitOthers asks running instances to close.
func quitOthers(classes []string) {
	for _, k := range classes {
		if h, _, _ := user32.NewProc("FindWindowW").Call(u16(k), 0); h != 0 {
			postMsg.Call(h, msgQuit, 0, 0)
		}
	}
}
