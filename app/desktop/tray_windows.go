package main

// The icon in the notification area (FUNKTIONSPLAN.md, decision A): closing the app window keeps the app running
// there, so the game log, overlay and crew go on; a click on the icon opens the window again, its menu toggles the
// overlay or ends the app for good. "Quit when the window closes" in the settings turns this off.

import (
	"embed"
	"fmt"
	"log"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"poecrew/app/core"

	"golang.org/x/sys/windows"
)

var (
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	pShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenuW              = user32.NewProc("AppendMenuW")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pPostMessageW             = user32.NewProc("PostMessageW")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
)

const (
	nimAdd, nimModify, nimDelete = 0, 1, 2
	nifMessage, nifIcon, nifTip  = 0x1, 0x2, 0x4
	nifInfo                      = 0x10
	wmTrayCallback               = 0x8000 + 1 // WM_APP+1: clicks on the icon
	wmTrayShow                   = 0x8000 + 2 // WM_APP+2: a second start asks to show the window
	wmHotkeysAgain               = 0x8000 + 3 // WM_APP+3: the player chose other overlay keys
	wmLButtonUp, wmRButtonUp     = 0x0202, 0x0205
	wmContextMenu                = 0x007B
	mfString, mfChecked          = 0x0, 0x8
	mfSeparator                  = 0x800
	tpmReturnCmd, tpmRightButton = 0x100, 0x2
	menuOpen, menuOverlay        = 1, 2
	menuQuit                     = 3
)

// notifyIconData is NOTIFYICONDATAW (Vista and later); Go's alignment gives the same layout as the C struct.
type notifyIconData struct {
	size            uint32
	wnd             uintptr
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            [16]byte
	balloonIcon     uintptr
}

var tray struct {
	mu      sync.Mutex
	app     *app
	hwnd    uintptr
	icon    uintptr
	created uint32 // "TaskbarCreated": Explorer restarted, the icon must be added again
}

// trayRunning tells whether the icon is there (so closing the window need not end the app).
func trayRunning() bool {
	tray.mu.Lock()
	defer tray.mu.Unlock()
	return tray.hwnd != 0
}

// runTray adds the icon and handles its clicks; it returns only when the app ends.
func (a *app) runTray() {
	runtime.LockOSThread()
	inst, err := getModuleHandle()
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	cls, _ := windows.UTF16PtrFromString(windowClass("tray"))
	wc := wndClassEx{wndProc: windows.NewCallback(trayProc), instance: inst, className: cls}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		log.Printf("tray: register class: %v", err)
		return
	}
	// A hidden top-level window (not message-only): only those hear "TaskbarCreated".
	hwnd, _, err := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0, 0, 0, uintptr(inst), 0)
	if hwnd == 0 {
		log.Printf("tray: window: %v", err)
		return
	}
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	created, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
	tray.mu.Lock()
	tray.app, tray.hwnd, tray.icon, tray.created = a, hwnd, trayIcon(), uint32(created)
	tray.mu.Unlock()
	trayAdd()
	registerHotkeys(a, hwnd)
	var m winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func trayData() notifyIconData {
	d := notifyIconData{wnd: tray.hwnd, id: 1, flags: nifMessage | nifIcon | nifTip, callbackMessage: wmTrayCallback, icon: tray.icon}
	d.size = uint32(unsafe.Sizeof(d))
	tip := "Crew"
	if sideName != "" {
		tip = sideName
	}
	copy(d.tip[:], windows.StringToUTF16(tip))
	return d
}

func trayAdd() {
	d := trayData()
	pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
}

// trayRemove takes the icon away (when the app ends), so no dead icon stays until the mouse passes over it.
func trayRemove() {
	tray.mu.Lock()
	defer tray.mu.Unlock()
	if tray.hwnd == 0 {
		return
	}
	d := trayData()
	pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	tray.hwnd = 0
}

// trayBalloon shows a short notice next to the icon.
func trayBalloon(title, text string) {
	tray.mu.Lock()
	defer tray.mu.Unlock()
	if tray.hwnd == 0 {
		return
	}
	d := trayData()
	d.flags |= nifInfo
	copy(d.infoTitle[:63], windows.StringToUTF16(title))
	copy(d.info[:255], windows.StringToUTF16(text))
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

// showRunningApp asks an already running app (from a second start) to show its window; false if there is none.
func showRunningApp() bool {
	cls, _ := windows.UTF16PtrFromString(windowClass("tray"))
	hwnd, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if hwnd == 0 {
		return false
	}
	what := uintptr(0)
	if startedToUninstall {
		what = 1
	}
	pPostMessageW.Call(hwnd, wmTrayShow, what, 0)
	return true
}

// Global keys (design, „Overlay & Töne“; the player may choose others, hotkeys.go): Shift+F8 shows or hides the
// overlay, Shift+F9 switches its sound, Shift+F10 opens its menu, Shift+F6 the glance. They reach the app wherever the focus is, also in the game; the two
// a player may set for the card of a copied item only there. A key another program holds is reported once on the overlay.
const (
	wmHotkey    = 0x0312
	modShift    = 0x0004
	modNoRepeat = 0x4000
)

var (
	pRegisterHotKey   = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey = user32.NewProc("UnregisterHotKey")
)

// The keys the open overlay menu holds (no modifier), ids from menuKeyBase.
const menuKeyBase = 10

const craftTooID = 30 // the crafting key with Ctrl still down from copying (craftToo)

var (
	clickMu   sync.Mutex
	clickDown [2]bool // as lastClick saw them last
)

// In the order of menuKeyNames (craftmenu.go).
var menuKeyCodes = []uintptr{0x26, 0x28, 0x25, 0x27, 0x0D, 0x1B}

// menuKeys takes these of the menu keys (heldKeys) and gives the others back. Runs on the tray's thread, which owns the window the keys are registered for.
func menuKeys(hwnd uintptr, names []string) {
	menuHeld.Store(slices.Contains(names, "enter"))
	for i, vk := range menuKeyCodes {
		id := uintptr(menuKeyBase + i)
		if slices.Contains(names, menuKeyNames[i]) {
			pRegisterHotKey.Call(hwnd, id, modNoRepeat, vk)
		} else {
			pUnregisterHotKey.Call(hwnd, id)
		}
	}
}

func init() {
	lastEnter = func() (time.Time, bool) { r, _, _ := pGetAsyncKeyState.Call(0x0D); return time.Now(), r&0x8001 != 0 }
	enterLead = 200 * time.Millisecond
	enterMods = func() bool {
		ctrl, _, _ := pGetAsyncKeyState.Call(0x11)
		shift, _, _ := pGetAsyncKeyState.Call(0x10)
		return (ctrl|shift)&0x8001 != 0
	}
	escSeen = func() bool { r, _, _ := pGetAsyncKeyState.Call(0x1B); return r&0x8001 != 0 }
	lastClick = func() time.Time {
		clickMu.Lock()
		defer clickMu.Unlock()
		news := false
		for i := range clickDown { // the left and the right button: the press counts, not that it is still held
			r, _, _ := pGetAsyncKeyState.Call(uintptr(i + 1))
			down := r&0x8000 != 0
			news = news || r&1 != 0 || down && !clickDown[i]
			clickDown[i] = down
		}
		if !news {
			return time.Time{}
		}
		return time.Now()
	}
	menuKeyDown = func(key string) bool {
		i := slices.Index(menuKeyNames, key)
		if i < 0 {
			return false
		}
		r, _, _ := pGetAsyncKeyState.Call(menuKeyCodes[i])
		return r&0x8000 != 0
	}
	hotkeysChanged = func(a *app) { // the keys belong to the tray's thread: it registers them again
		tray.mu.Lock()
		hwnd := tray.hwnd
		tray.mu.Unlock()
		if hwnd != 0 {
			pPostMessageW.Call(hwnd, wmHotkeysAgain, 0, 0)
		}
	}
}

// winKeyCodes are the virtual key codes of soloKeys (hotkeys.go).
var winKeyCodes = map[string]uintptr{"Insert": 0x2D, "Delete": 0x2E, "Home": 0x24, "End": 0x23, "PageUp": 0x21, "PageDown": 0x22, "Pause": 0x13, "ScrollLock": 0x91,
	"Mouse3": 0x04, "Mouse4": 0x05, "Mouse5": 0x06,
	"Num0": 0x60, "Num1": 0x61, "Num2": 0x62, "Num3": 0x63, "Num4": 0x64, "Num5": 0x65, "Num6": 0x66, "Num7": 0x67, "Num8": 0x68, "Num9": 0x69,
	"NumAdd": 0x6B, "NumSubtract": 0x6D, "NumMultiply": 0x6A, "NumDivide": 0x6F, "NumDecimal": 0x6E}

// Windows has no hotkeys for the mouse, and one for a letter would take it from every program. A hook would sit in the way
// of every movement in the game, so the app only looks whether the chosen key is down, and only while there is one
// (keywatch.go).
var (
	pGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	watchRun          atomic.Int64 // the run of watchKeys that counts
	watchChat         atomic.Int64 // since when the chat is open (UnixMilli, 0: closed): the keys are taken anew whenever the game comes to the front (craftkey.go)
	menuHeld          atomic.Bool  // the menu holds Enter and Esc
	menuLet           atomic.Int64 // when it got one of the two last (UnixMilli): that press is not the game's
)

func watchKeys(a *app, hwnd uintptr, run int64, keys []watchedKey) {
	down := func(vk, bits uintptr) bool { r, _, _ := pGetAsyncKeyState.Call(vk); return r&bits != 0 }
	w := &keyWatch{keys: keys, enter: watchedKey{code: 0x0D}, esc: watchedKey{code: 0x1B}, alt: 0x0001,
		pressed: func(vk uintptr) bool {
			d := down(vk, 0x8001)
			if d && vk == 0x0D { // the system tells of a short press only once: lookEnter would miss it
				a.tools.item.enterAt.Store(time.Now().UnixNano())
			}
			return d
		},
		held: func() (mods uintptr) {
			for _, m := range [][2]uintptr{{0x12, 0x0001}, {0x11, 0x0002}, {0x10, modShift}, {0x5B, 0x0008}, {0x5C, 0x0008}} { // VK_MENU, VK_CONTROL, VK_SHIFT; the Windows keys: Win+G is not G
				if down(m[0], 0x8000) {
					mods |= m[1]
				}
			}
			return mods
		},
		inGame: func() bool { focused, _ := core.GameFocused(); return focused },
		trying: func(plain bool) bool { a.mu.Lock(); defer a.mu.Unlock(); return a.trying() && !(plain && a.tryAway) },
		menu:   func() bool { return menuHeld.Load() || time.Now().UnixMilli()-menuLet.Load() < 300 },
		press:  func(id uintptr) { pPostMessageW.Call(hwnd, wmHotkey, id, 0) },
	}
	if t := watchChat.Load(); t != 0 {
		w.chat = time.UnixMilli(t)
	}
	w.start(time.Now())
	for watchRun.Load() == run {
		wait, t := w.look(time.Now()), int64(0)
		if !w.chat.IsZero() {
			t = w.chat.UnixMilli()
		}
		watchChat.Store(t)
		time.Sleep(wait)
	}
}

// winKey turns a key as the app writes it into Windows' modifiers and virtual key code.
func winKey(k hotkey) (mods, vk uintptr) {
	if k.Alt {
		mods |= 0x0001 // MOD_ALT
	}
	if k.Ctrl {
		mods |= 0x0002 // MOD_CONTROL
	}
	if k.Shift {
		mods |= modShift
	}
	if vk := winKeyCodes[k.Key]; vk != 0 {
		return mods, vk
	}
	if k.Key[0] == 'F' && len(k.Key) > 1 {
		n, _ := strconv.Atoi(k.Key[1:])
		return mods, uintptr(0x70 + n - 1) // VK_F1 …
	}
	return mods, uintptr(k.Key[0]) // 'A'–'Z' and '0'–'9' are their own codes
}

// registerHotkeys takes the overlay's keys (the player's choice or the default), and gives back the old ones first.
func registerHotkeys(a *app, hwnd uintptr) {
	a.mu.Lock()
	keys, held := a.hotkeysHeld(), a.heldKeys()
	a.mu.Unlock()
	menuKeys(hwnd, nil)  // closed by the app itself (menuOver)
	menuKeys(hwnd, held) // opened by a button of the app (handleOverlayTest), or a card has them
	var watched []watchedKey
	for i, name := range hotkeyNames {
		id := uintptr(hotkeyShowID + i)
		pUnregisterHotKey.Call(hwnd, id)
		k, err := parseHotkey(keys[name])
		if err != nil {
			continue
		}
		mods, vk := winKey(k)
		if k.mouse() || k.plain() {
			watched = append(watched, watchedKey{id: id, mods: mods, code: vk, plain: k.plain()})
			continue
		}
		if r, _, err := pRegisterHotKey.Call(hwnd, id, mods|modNoRepeat, vk); r == 0 {
			a.keyTaken(k.String(), err)
		}
	}
	pUnregisterHotKey.Call(hwnd, craftTooID)
	for _, k := range craftToo(keys) {
		mods, vk := winKey(k)
		pRegisterHotKey.Call(hwnd, craftTooID, mods|modNoRepeat, vk) // silent: an extra
	}
	if run := watchRun.Add(1); len(watched) > 0 {
		go watchKeys(a, hwnd, run, watched)
	}
}

func trayProc(hwnd, msg, wp, lp uintptr) uintptr {
	tray.mu.Lock()
	a, created := tray.app, tray.created
	tray.mu.Unlock()
	switch {
	case msg == wmTrayShow:
		if wp == 1 {
			go a.askUninstall()
		}
		go a.openWindow()
		return 0
	case msg == wmHotkeysAgain:
		registerHotkeys(a, hwnd)
		return 0
	case msg == wmTrayCallback:
		switch uint32(lp & 0xFFFF) {
		case wmLButtonUp:
			go a.openWindow()
		case wmRButtonUp, wmContextMenu:
			trayMenu(a, hwnd)
		}
		return 0
	case msg == wmHotkey:
		switch id := int(wp); {
		case id == hotkeyMenuID || id == hotkeyGlanceID:
			a.hotkey(id)
			a.mu.Lock()
			held := a.heldKeys()
			a.mu.Unlock()
			menuKeys(hwnd, held)
		case id == craftTooID:
			go a.hotkey(hotkeyCraftID)
		case id >= menuKeyBase:
			let := func() {
				if vk := menuKeyCodes[id-menuKeyBase]; vk == 0x0D || vk == 0x1B {
					menuLet.Store(time.Now().UnixMilli())
				}
			}
			let()
			keeps := a.menuKey(menuKeyNames[id-menuKeyBase])
			if let(); !keeps { // the menu is closed; a card may have its keys
				a.mu.Lock()
				held := a.heldKeys()
				a.mu.Unlock()
				menuKeys(hwnd, held)
			}
		default:
			go a.hotkey(id)
		}
		return 0
	case created != 0 && uint32(msg) == created:
		trayAdd()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// trayMenu shows the icon's menu at the mouse and does what was chosen.
func trayMenu(a *app, hwnd uintptr) {
	a.mu.Lock()
	de, overlay := a.set.Lang == "de", a.set.Overlay
	a.mu.Unlock()
	text := func(de1, en string) *uint16 {
		s := en
		if de {
			s = de1
		}
		p, _ := windows.UTF16PtrFromString(s)
		return p
	}
	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	pAppendMenuW.Call(m, mfString, menuOpen, uintptr(unsafe.Pointer(text("Fenster öffnen", "Open window"))))
	ov := uintptr(mfString)
	if overlay {
		ov |= mfChecked
	}
	// "&&" shows one "&": a single "&" would mark a menu shortcut.
	pAppendMenuW.Call(m, ov, menuOverlay, uintptr(unsafe.Pointer(text("Overlay && Töne", "Overlay && sounds"))))
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	pAppendMenuW.Call(m, mfString, menuQuit, uintptr(unsafe.Pointer(text("Crew beenden", "Quit Crew"))))
	var pt struct{ x, y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(hwnd) // else the menu does not close when clicking elsewhere
	cmd, _, _ := pTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightButton, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	pPostMessageW.Call(hwnd, 0, 0, 0)
	switch cmd {
	case menuOpen:
		go a.openWindow()
	case menuOverlay:
		a.mu.Lock()
		a.set.Overlay = !a.set.Overlay
		off := !a.set.Overlay
		a.save()
		a.mu.Unlock()
		if off {
			go a.stopOverlay()
		}
		a.bump()
	case menuQuit:
		go a.quit()
	}
}

// The icon (provisional design proposal, icons/README.md) in the sizes Windows uses for the notification area.
//
//go:embed icons/zeichen-16.png icons/zeichen-24.png icons/zeichen-32.png icons/zeichen-48.png
var trayIcons embed.FS

// trayIcon loads the icon in the size of a small icon at the screen's scale (16 at 100 %, 24 at 150 %, …).
func trayIcon() uintptr { return appIcon(49) } // SM_CXSMICON

// appIcon loads the icon in the size Windows wants for a system metric (SM_CXSMICON: title bar and notification
// area, SM_CXICON: Alt+Tab and the taskbar), the next one up of those there are.
func appIcon(metric uintptr) uintptr {
	want, _, _ := pGetSystemMetrics.Call(metric)
	size := 48
	for _, n := range []int{16, 24, 32} {
		if int(want) <= n {
			size = n
			break
		}
	}
	b, err := trayIcons.ReadFile(fmt.Sprintf("icons/zeichen-%d.png", size))
	if err != nil {
		return 0
	}
	h, _, _ := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return h
}
