package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"poecrew/app/core"
)

func init() { installSelf, olderQuit = winInstall, winOlderQuit }

const appsKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PoE Crew`

// winProgram is where the app belongs: the folder Windows has for programs of one user.
func winProgram() (string, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		return "", errors.New("no folder for programs (LOCALAPPDATA)")
	}
	return filepath.Join(dir, "Programs", "PoE Crew", "PoE Crew.exe"), nil
}

// winShortcut is the entry in the player's own start menu.
func winShortcut() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "Microsoft", "Windows", "Start Menu", "Programs", "Crew.lnk"), err
}

func sameProgram(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// installedHere tells whether exe is the installed program, not a copy somewhere else.
func installedHere(exe string) bool {
	target, err := winProgram()
	return err == nil && sameProgram(exe, target)
}

func winInstall(a *app) (bool, error) {
	target, err := winProgram()
	if err != nil {
		return false, err
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	if sameProgram(exe, target) {
		listApp(target, a.version) // an update changes the version shown there
		return false, nil
	}
	if err := placeProgram(exe, target, a.version, programVersion); err != nil {
		return false, err
	}
	// The list of installed apps gets its entry from the installed program itself, with its own version. A failure here
	// costs an entry, not the app.
	if lnk, err := winShortcut(); err != nil {
		log.Printf("install: start menu: %v", err)
	} else if err := writeShortcut(lnk, target); err != nil {
		log.Printf("install: start menu: %v", err)
	}
	if err := followAutostart(target, a.settingsPath); err != nil {
		log.Printf("install: autostart: %v", err)
	}
	a.set.InstalledFrom = exe
	a.save()
	releaseInstance() // the new one asks at once whether another runs
	pAllowSetForegroundWindow.Call(asfwAny)
	cmd := exec.Command(target, os.Args[1:]...)
	cmd.Dir = filepath.Dir(target) // not the download's folder, which could not be deleted while the app runs
	if err := cmd.Start(); err != nil {
		singleInstance(a.settingsPath) // this one goes on after all
		a.set.InstalledFrom = ""
		a.save()
		return false, err
	}
	log.Printf("install: %s is in place, going on there", target)
	return true, nil
}

// winOlderQuit asks for as long as an older version runs from another file and the player presses OK. "Cancel" leaves
// all as it is: the running one shows its window.
func winOlderQuit(version, settingsPath string) {
	own, err := os.Executable()
	if err != nil {
		return
	}
	for {
		running := runningProgram()
		if running == "" || sameProgram(own, running) {
			return
		}
		old, err := programVersion(running)
		if err != nil || !core.VersionNewer(version, old) {
			return
		}
		text := "Crew " + old + " is still running. Quit it first: right-click the Crew icon at the bottom right next to the clock, then \"Quit Crew\".\n\nThen click OK, and Crew " + version + " will be installed."
		var set struct{ Lang string } // read here only: LoadSettings would put a damaged file aside
		if b, err := os.ReadFile(settingsPath); err == nil && json.Unmarshal(b, &set) == nil && set.Lang == "de" {
			text = "Crew " + old + " läuft noch. Beende sie zuerst: Rechtsklick auf das Crew-Symbol unten rechts neben der Uhr, dann „Crew beenden“.\n\nKlick danach auf OK, dann wird Crew " + version + " installiert."
		}
		msg, _ := windows.UTF16PtrFromString(text)
		title, _ := windows.UTF16PtrFromString("Crew")
		if r, err := windows.MessageBox(0, msg, title, windows.MB_OKCANCEL|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND); err != nil || r != 1 {
			return
		}
		for t0 := time.Now(); runningProgram() != "" && time.Since(t0) < 5*time.Second; time.Sleep(200 * time.Millisecond) {
		} // it says goodbye to its crew first
	}
}

// runningProgram is the file of the Crew app that runs ("" = none, or not to be read).
func runningProgram() string {
	cls, _ := windows.UTF16PtrFromString(windowClass("tray"))
	hwnd, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err != nil {
		return ""
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(p, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// programVersion asks a Crew program for its version.
func programVersion(exe string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // a virus scanner may read it first
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	v := strings.TrimSpace(string(out))
	if err == nil && v == "" {
		err = errors.New("no version")
	}
	return v, err
}

// followAutostart points "start with Windows" to the program's new place, if it is on.
func followAutostart(exe, settingsPath string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if _, _, err := k.GetStringValue("PoE Crew"); err == registry.ErrNotExist {
		return nil
	} else if err != nil {
		return err
	}
	return k.SetStringValue("PoE Crew", autostartCommand(exe, settingsPath))
}

// listApp enters the program into Windows' list of installed apps, where people look to remove one.
func listApp(exe, version string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appsKey, registry.SET_VALUE)
	if err != nil {
		log.Printf("install: list of apps: %v", err)
		return
	}
	defer k.Close()
	for name, v := range map[string]string{"DisplayName": "Crew", "DisplayVersion": version, "DisplayIcon": exe, "Publisher": "nixny",
		"InstallLocation": filepath.Dir(exe), "UninstallString": `"` + exe + `" -uninstall`, "URLInfoAbout": "https://github.com/nixny/poe-crew"} {
		if err := k.SetStringValue(name, v); err != nil {
			log.Printf("install: list of apps: %v", err)
		}
	}
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	if st, err := os.Stat(exe); err == nil {
		k.SetDWordValue("EstimatedSize", uint32(st.Size()/1024))
	}
}

// uninstallEntries takes back the start menu entry and the one in the list of apps.
func uninstallEntries() {
	if lnk, err := winShortcut(); err == nil {
		os.Remove(lnk)
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, appsKey); err != nil && err != registry.ErrNotExist {
		log.Printf("uninstall: list of apps: %v", err)
	}
}

var pCoCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

// shellObject is any COM object: a pointer to its table of functions. Every interface used here has fewer than 21.
type shellObject struct{ table *[21]uintptr }

func (o *shellObject) call(n int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.table[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("shortcut: function %d: %#x", n, uint32(r))
	}
	return nil
}

// writeShortcut writes the shortcut file lnk to the program exe (IShellLinkW, IPersistFile).
func writeShortcut(lnk, exe string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil || err == syscall.Errno(1) { // 1: it was already
		defer windows.CoUninitialize()
	}
	if err := os.MkdirAll(filepath.Dir(lnk), 0o755); err != nil {
		return err
	}
	guid := func(s string) *windows.GUID { g, _ := windows.GUIDFromString(s); return &g }
	var link, file *shellObject
	r, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(guid("{00021401-0000-0000-C000-000000000046}"))), 0, 1, // in this process
		uintptr(unsafe.Pointer(guid("{000214F9-0000-0000-C000-000000000046}"))), uintptr(unsafe.Pointer(&link)))
	if int32(r) < 0 || link == nil {
		return fmt.Errorf("shortcut: %#x", uint32(r))
	}
	const release, setDir, setPath, save = 2, 9, 20, 6
	defer link.call(release)
	path, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(lnk)
	if err != nil {
		return err
	}
	if err := link.call(setPath, uintptr(unsafe.Pointer(path))); err != nil {
		return err
	}
	if err := link.call(setDir, uintptr(unsafe.Pointer(dir))); err != nil {
		return err
	}
	if err := link.call(0, uintptr(unsafe.Pointer(guid("{0000010B-0000-0000-C000-000000000046}"))), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer file.call(release)
	return file.call(save, uintptr(unsafe.Pointer(to)), 1)
}
