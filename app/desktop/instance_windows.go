package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var instanceMutex windows.Handle // held for the life of the app

// singleInstance makes sure only one app runs per settings file: two would read the same game log twice and write
// the same crew copy from two places. A second start brings the running app's window to the front and ends.
func singleInstance(settingsPath string) bool {
	sum := sha256.Sum256([]byte(strings.ToLower(settingsPath)))
	name, _ := windows.UTF16PtrFromString(`Local\PoECrew-` + hex.EncodeToString(sum[:8]))
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			windows.CloseHandle(h)
		}
		// This second start may come to the front (the player just started it); the running app and the window
		// process it starts may not, and the window opened behind whatever was on the screen (Windows test, 24.12.).
		// So the right is handed on before the running app is asked; the window takes it once it is shown
		// (windowToFront).
		pAllowSetForegroundWindow.Call(asfwAny)
		if !showRunningApp() { // the running app opens its window again (or brings it to the front)
			focusAppWindow()
		}
		return false
	}
	instanceMutex = h // on any other error the app just runs
	return true
}

// releaseInstance lets another start of the app take over: the installed one, started by the download (install.go).
func releaseInstance() {
	if instanceMutex != 0 {
		windows.CloseHandle(instanceMutex)
		instanceMutex = 0
	}
}

var pFindWindowW, pSetForegroundWindow = user32.NewProc("FindWindowW"), user32.NewProc("SetForegroundWindow")
var pAllowSetForegroundWindow, pGetForegroundWindow = user32.NewProc("AllowSetForegroundWindow"), user32.NewProc("GetForegroundWindow")

const asfwAny = ^uintptr(0) // ASFW_ANY: whichever process asks next

// allowForeground lets a window process this app just started come to the front: it works while this process may
// itself (after a click on its tray icon, or with the right a second start handed on) and does nothing otherwise.
func allowForeground(pid int) { pAllowSetForegroundWindow.Call(uintptr(pid)) }

// windowToFront puts a window of this process in front of the others. Where Windows does not let it take the
// keyboard (no right to), the window is at least laid on top instead of opening behind another one.
func windowToFront(hwnd uintptr) {
	pSetForegroundWindow.Call(hwnd)
	if fg, _, _ := pGetForegroundWindow.Call(); fg == hwnd {
		return
	}
	const swpNoMoveSizeAct = 0x0013         // SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
	top, notTop := ^uintptr(0), ^uintptr(1) // HWND_TOPMOST, HWND_NOTOPMOST
	pSetWindowPos.Call(hwnd, top, 0, 0, 0, 0, swpNoMoveSizeAct)
	pSetWindowPos.Call(hwnd, notTop, 0, 0, 0, 0, swpNoMoveSizeAct)
}

// focusAppWindow shows the running app's window (restored if it was minimized) in front.
func focusAppWindow() { focusWindow("app") }

// focusWindow shows one of the app's windows ("app", "dash") in front, restored if it was minimized.
func focusWindow(kind string) {
	cls, _ := windows.UTF16PtrFromString(windowClass(kind))
	hwnd, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if hwnd == 0 {
		return
	}
	pShowWindow.Call(hwnd, 9) // SW_RESTORE
	pSetForegroundWindow.Call(hwnd)
}
