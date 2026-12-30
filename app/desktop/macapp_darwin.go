//go:build darwin && cgo

package main

// The Go side of the Mac app (Cocoa part: mac_darwin.go): window processes, the menu bar icon in the main process,
// global keys, a single running app, and how the processes find each other.

// #include <stdlib.h>
import "C"

import (
	_ "embed"
	"encoding/xml"
	"errors"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"poecrew/app/core"
)

// Cocoa wants all window work on the process's first thread: keep main() there.
func init() { runtime.LockOSThread() }

// webView2Version stands for "a web view for the app's windows is there": on the Mac that is WKWebView, always.
func webView2Version() string { return "WKWebView" }

// runWebWindow shows url in a window of this process and returns when the window is closed (app, dash) or the app
// ends (overlay). dataDir is not used: WKWebView keeps its data in the app's own place.
func runWebWindow(kind, url, dataDir string) error {
	go exitWithParent()
	go answerPerf(os.Stdin, os.Stdout, macHelpers) // the page "Performance" (perf_darwin.go)
	front := make(chan os.Signal, 1)               // the app asks for this window (a second start, "open window")
	signal.Notify(front, syscall.SIGUSR1)
	go func() {
		for range front {
			macFront()
		}
	}()
	size, err := strconv.Atoi(os.Getenv("POECREW_OVERLAY_SIZE"))
	if err != nil || size == 0 {
		size = 100
	}
	size = min(max(size, 50), 200)
	side := 0 // right
	switch c := os.Getenv("POECREW_OVERLAY_CORNER"); {
	case strings.HasSuffix(c, "l"):
		side = 1
	case strings.HasSuffix(c, "c"): // top or bottom centre
		side = 2
	}
	macRunWindow(kind, url, size, side, os.Getenv("POECREW_DEVTOOLS") == "1")
	return nil
}

// exitWithParent ends this window process when the app that started it ends, however it ended, so no overlay is
// left behind on its own. Without its app a process belongs to launchd (1): from the start, if the app ended while this
// window was only just starting. Such an overlay stayed until the player logged out, unseen.
func exitWithParent() {
	for parent := os.Getppid(); parent != 1 && os.Getppid() == parent; {
		time.Sleep(time.Second)
	}
	os.Exit(0)
}

// ── Main process ──

// The menu bar icon: the small mark (the red C), drawn 18 points high (32 pixels for Retina).
//
//go:embed icons/zeichen-32.png
var menuBarIcon []byte

var (
	macApp  *app
	macTray bool
	showReq = make(chan os.Signal, 1) // a second start asks this app to show its window (singleInstance)
)

// mainLoop shows the menu bar icon, holds the global keys and runs Cocoa's event loop until the app quits.
func (a *app) mainLoop() {
	macApp = a
	go func() {
		for range showReq {
			a.openWindow()
		}
	}()
	a.endOnTerm()
	if exe, err := os.Executable(); err == nil && autostartAvailable() {
		followAutostart(exe, a.settingsPath)
	}
	macMainInit(menuBarIcon)
	macTray = true
	registerMacKeys(a)
	macMainRun()
}

// endOnTerm: when the player logs out or shuts the Mac down, an app started at login (setAutostart) gets SIGTERM.
// Unhandled that ends it on the spot, without what "Quit" writes down (the crew's copy with the place in the game
// log, the settings) and with its own server cut off. So it quits as from the menu. Quitting can have to wait, for a
// Tailscale that is just starting: after termWait, or at a second SIGTERM, the app ends anyway.
func (a *app) endOnTerm() {
	term := make(chan os.Signal, 2)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		<-term
		log.Printf("asked to end (logging out, shutting down)")
		go a.quit()
		select {
		case <-term:
		case <-time.After(termWait):
			log.Printf("quitting took too long, ending now")
		}
		os.Exit(0)
	}()
}

const termWait = 4 * time.Second // the system waits a little longer before it ends the app itself

func (a *app) runTray() {} // the menu bar icon belongs to mainLoop, on the main thread

func trayRunning() bool { return macTray }

func trayRemove() {} // the icon goes with the process

// trayBalloon: the Mac app shows no notices (yet); the menu bar icon says the app still runs.
func trayBalloon(title, text string) { log.Printf("notice: %s – %s", title, text) }

func showRunningApp() bool { return false }

// Autostart on the Mac: a LaunchAgent of the user's own (no admin rights) starts the app at login with -tray, in
// the menu bar without opening the window, like the Windows app. Only for the app in its bundle, not a test build.
const launchAgentLabel = "io.github.nixny.poecrew"

func launchAgentPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist")
}

func autostartAvailable() bool {
	exe, err := os.Executable()
	return err == nil && appBundle(exe) != ""
}

func setAutostart(on bool, settingsPath string) error {
	p := launchAgentPath()
	if !on {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = autostartProgram(exe); err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	return os.WriteFile(p, []byte(launchAgent(exe, settingsPath)), 0o644)
}

// autostartProgram is the program to start at login: this one or, if macOS runs it from a read-only copy that is gone by
// then, the one it comes from.
func autostartProgram(exe string) (string, error) {
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	b := appBundle(exe)
	if !inPassing(b) {
		return exe, nil
	}
	o := originalOf(b)
	if o == "" || onReadOnly(o) { // on a disk image, not there at the next login either
		return "", errors.New("the app runs from a temporary place; move Crew to Applications")
	}
	return o + strings.TrimPrefix(exe, b), nil
}

// followAutostart points an autostart that is switched on to where the app is now. The player may have moved the app
// (from "Downloads" to "Applications", as the page asks for), and the next login found nothing at the old place. Only
// this app's own entry with these settings; none is made where there is none, the player may have removed it.
func followAutostart(exe, settingsPath string) {
	p := launchAgentPath()
	old, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var set strings.Builder
	xml.EscapeText(&set, []byte(settingsPath))
	if !strings.Contains(string(old), "<string>"+set.String()+"</string>") {
		return
	}
	if exe, err = autostartProgram(exe); err != nil || string(old) == launchAgent(exe, settingsPath) {
		return
	}
	if err := os.WriteFile(p, []byte(launchAgent(exe, settingsPath)), 0o644); err != nil {
		log.Printf("autostart: %v", err)
	}
}

// launchAgent is the LaunchAgent's file: start once at login, in the user's graphical session.
func launchAgent(exe, settingsPath string) string {
	var args strings.Builder
	for _, a := range []string{exe, "-tray", "-settings", settingsPath} {
		args.WriteString("\t\t<string>")
		xml.EscapeText(&args, []byte(a))
		args.WriteString("</string>\n")
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + launchAgentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
` + args.String() + `	</array>
	<key>RunAtLoad</key><true/>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
</dict>
</plist>
`
}

//export goMacReopen
func goMacReopen() {
	if macApp != nil {
		go macApp.openWindow()
	}
}

//export goMacMenuState
func goMacMenuState() C.int {
	a := macApp
	if a == nil {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := 0
	if a.set.Lang == "de" {
		st |= 1
	}
	if a.set.Overlay {
		st |= 2
	}
	return C.int(st)
}

//export goMacMenu
func goMacMenu(cmd C.int) {
	a := macApp
	if a == nil {
		return
	}
	switch cmd {
	case 1:
		go a.openWindow()
	case 2:
		a.mu.Lock()
		a.set.Overlay = !a.set.Overlay
		off := !a.set.Overlay
		a.save()
		a.mu.Unlock()
		if off {
			go a.stopOverlay()
		}
		a.bump()
	case 3:
		go a.quit()
	}
}

// ── Global keys ──
//
// The overlay's keys are the player's choice or the default (hotkeys.go): ⌘⌥O shows or hides the overlay, ⌘⌥M
// switches its sound, ⌘⌥P opens its menu, ⌃⌥B opens the glance. While the keys are the default, Shift+F8/F9/F10/F6 work as
// well, as on Windows (on a MacBook with fn). The two keys for the card of a copied item have no default. While the overlay menu is open the app holds ↑ ↓ ← → Return Esc.

const (
	macCmd, macShift, macOption, macControl = 0x0100, 0x0200, 0x0800, 0x1000 // Carbon modifier bits
	menuKeySlot                             = 10
	craftKeySlot                            = 30 // the crafting key with ⌃ or ⌘ still down from copying
	extraKeySlot                            = 20 // Shift+F8/F9/F10/F6 next to the default keys (0–5 are hotkeyNames, 10–15 the menu's)
)

var macMenuKeyCodes = []int{0x7E, 0x7D, 0x7B, 0x7C, 0x24, 0x35} // in the order of menuKeyNames (craftmenu.go)

// macKeyCodes are the Mac's key codes (kVK_…) for the keys the app knows. Letters and digits are places on the
// keyboard, named as on a US keyboard, as the page records them (KeyboardEvent.code). A Mac has no F21–F24.
var macKeyCodes = map[string]int{
	"A": 0x00, "S": 0x01, "D": 0x02, "F": 0x03, "H": 0x04, "G": 0x05, "Z": 0x06, "X": 0x07, "C": 0x08, "V": 0x09,
	"B": 0x0B, "Q": 0x0C, "W": 0x0D, "E": 0x0E, "R": 0x0F, "Y": 0x10, "T": 0x11, "O": 0x1F, "U": 0x20, "I": 0x22,
	"P": 0x23, "L": 0x25, "J": 0x26, "K": 0x28, "N": 0x2D, "M": 0x2E,
	"1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15, "6": 0x16, "5": 0x17, "9": 0x19, "7": 0x1A, "8": 0x1C, "0": 0x1D,
	"F1": 0x7A, "F2": 0x78, "F3": 0x63, "F4": 0x76, "F5": 0x60, "F6": 0x61, "F7": 0x62, "F8": 0x64, "F9": 0x65,
	"F10": 0x6D, "F11": 0x67, "F12": 0x6F, "F13": 0x69, "F14": 0x6B, "F15": 0x71, "F16": 0x6A, "F17": 0x40,
	"F18": 0x4F, "F19": 0x50, "F20": 0x5A,
	"Insert": 0x72, "Delete": 0x75, "Home": 0x73, "End": 0x77, "PageUp": 0x74, "PageDown": 0x79,
	"Num0": 0x52, "Num1": 0x53, "Num2": 0x54, "Num3": 0x55, "Num4": 0x56, "Num5": 0x57, "Num6": 0x58, "Num7": 0x59, "Num8": 0x5B, "Num9": 0x5C,
	"NumAdd": 0x45, "NumSubtract": 0x4E, "NumMultiply": 0x43, "NumDivide": 0x4B, "NumDecimal": 0x41,
}

// macKey turns a key as the app writes it into the Mac's key code and modifiers; ok is false for a key a Mac lacks.
func macKey(k hotkey) (code, mods int, ok bool) {
	code, ok = macKeyCodes[k.Key]
	if k.Cmd {
		mods |= macCmd
	}
	if k.Alt {
		mods |= macOption
	}
	if k.Shift {
		mods |= macShift
	}
	if k.Ctrl {
		mods |= macControl
	}
	return code, mods, ok
}

// registerMacKeys takes the overlay's keys (the player's choice or the default) and gives back the old ones first.
// Runs on the main thread, like all of Carbon's key handling.
func registerMacKeys(a *app) {
	a.mu.Lock()
	keys, chosen := a.hotkeysHeld(), len(a.set.Hotkeys) > 0 || a.keysFree
	a.mu.Unlock()
	for i, name := range hotkeyNames {
		macUnhotkey(i)
		if keys[name] == "" {
			continue
		}
		k, err := parseHotkey(keys[name])
		code, mods, ok := macKey(k)
		if err != nil || !ok || !macHotkey(i, i+1, code, mods) {
			a.keyTaken(k.String(), "not available")
		}
	}
	for i, code := range []int{0x64, 0x65, 0x6D, 0, 0x61} { // Shift+F8/F9/F10/F6, only next to the default keys; the card has none
		macUnhotkey(extraKeySlot + i)
		if code != 0 && !chosen && keys[hotkeyNames[i]] != "" {
			macHotkey(extraKeySlot+i, i+1, code, macShift) // silent: these are extra
		}
	}
	too := craftToo(keys)
	for i := range 2 {
		macUnhotkey(craftKeySlot + i)
		if i < len(too) {
			if code, mods, ok := macKey(too[i]); ok {
				macHotkey(craftKeySlot+i, hotkeyCraftID, code, mods) // silent: extra as well
			}
		}
	}
	a.mu.Lock()
	held := a.heldKeys()
	a.mu.Unlock()
	macMenuKeys(nil)  // the menu went with the overlay's window (menuOver): its keys go back too
	macMenuKeys(held) // opened by a button of the app (handleOverlayTest), or a card has them
}

func init() {
	// The system does not say which key it was, not without a permission: any key counts, and the card comes without Enter.
	lastEnter = func() (time.Time, bool) {
		s := core.KeySeconds()
		t := time.Now().Add(-time.Duration(s * float64(time.Second)))
		if s < 0 || s >= 60 || t.UnixNano()-keyTold.Load() < int64(5*time.Millisecond) { // told already
			return t, false
		}
		keyTold.Store(t.UnixNano())
		return t, true
	}
	enterVague = 60 * time.Millisecond
	enterMods, replyWait = core.CtrlOrShift, 250*time.Millisecond // the game takes a moment to copy
	lastClick = func() time.Time {
		s := core.ClickSeconds()
		if s < 0 || s >= 60 {
			return time.Time{}
		}
		return time.Now().Add(-time.Duration(s * float64(time.Second)))
	}
	menuKeyDown = func(key string) bool {
		return int(macKeyDown.Load()) == menuKeyBase+slices.Index(menuKeyNames, key)
	}
	hotkeysChanged = func(a *app) { macOnMain(func() { registerMacKeys(a) }) } // the player chose new keys

	uninstallApp = macUninstall // data folder and app bundle into the Trash
	pickFile = func(title, startDir string) (string, error) {
		if startDir == "" { // where Steam keeps its games, else the home folder
			home, _ := os.UserHomeDir()
			startDir = home
			if d := filepath.Join(home, "Library", "Application Support", "Steam", "steamapps", "common"); dirExists(d) {
				startDir = d
			}
		}
		done := make(chan string, 1)
		macOnMain(func() { done <- macPickFile(title, startDir) })
		path := <-done
		go focusAppWindow() // the dialog belonged to the menu bar app: give the app window the front again
		return path, nil
	}
}

// macOnMain runs f on the main thread, where Cocoa and Carbon want their calls.
func macOnMain(f func()) {
	mainQueue.Lock()
	mainQueue.fns = append(mainQueue.fns, f)
	mainQueue.Unlock()
	macWakeMain()
}

var mainQueue struct {
	sync.Mutex
	fns []func()
}

//export goMacOnMain
func goMacOnMain() {
	mainQueue.Lock()
	fns := mainQueue.fns
	mainQueue.fns = nil
	mainQueue.Unlock()
	for _, f := range fns {
		f()
	}
}

// macMenuKeys takes these of the menu keys (heldKeys) and gives the others back.
func macMenuKeys(names []string) {
	for i, code := range macMenuKeyCodes {
		if slices.Contains(names, menuKeyNames[i]) {
			macHotkey(menuKeySlot+i, menuKeyBase+i, code, 0)
		} else {
			macUnhotkey(menuKeySlot + i)
		}
	}
}

// The keys the open overlay menu holds, ids from menuKeyBase (as in tray_windows.go).
const menuKeyBase = 10

// keyTold is the last press lastEnter has told of (UnixNano).
var keyTold atomic.Int64

// macKeyDown is the id of the menu key that is held now, 0 for none (menuKeyDown).
var macKeyDown atomic.Int32

//export goMacHotkeyUp
func goMacHotkeyUp(id C.int) { macKeyDown.CompareAndSwap(int32(id), 0) }

//export goMacHotkey
func goMacHotkey(id C.int) {
	a := macApp
	if a == nil {
		return
	}
	switch n := int(id); {
	case n == hotkeyMenuID || n == hotkeyGlanceID:
		a.hotkey(n)
		a.mu.Lock()
		held := a.heldKeys()
		a.mu.Unlock()
		macMenuKeys(held)
	case n >= menuKeyBase && n < menuKeyBase+len(menuKeyNames):
		macKeyDown.Store(int32(n))
		if !a.menuKey(menuKeyNames[n-menuKeyBase]) { // the menu is closed; a card may have its keys
			a.mu.Lock()
			held := a.heldKeys()
			a.mu.Unlock()
			macMenuKeys(held)
		}
	default:
		go a.hotkey(n)
	}
}

//export goMacCardWidth
func goMacCardWidth(word *C.char) C.int { return C.int(cardWidth(C.GoString(word))) }

//export goMacCardPlace
func goMacCardPlace(mx, my, left, top, right, bottom, high, w C.int, x *C.int, y *C.double) {
	cx, cy := cardPlace(int(mx), int(my), int(left), int(top), int(right), int(bottom), int(high), int(w))
	*x, *y = C.int(cx), C.double(cy)
}

// macUninstall (uninstallApp) puts the app bundle and the app's data folder in the Trash (the player can still get them
// back from there) and deletes for good what is left of the app elsewhere: the versions an update set aside next to it
// and what macOS keeps for it in the library (nixny, 25.12.: "das diese mit weg sind"). The bundle is derived from the
// running program (…/Crew.app/Contents/MacOS/poecrew); a program outside a bundle (a build for tests) is left alone.
// Folders that are not plainly the app's own are refused.
//
// A downloaded app that was started right where it was unpacked runs from a read-only copy, which cannot go to the Trash.
// The data was gone by then, and the app said that removing had not worked and that it kept running (nixny's Mac,
// 26.12.). So the bundle the copy comes from goes, and where that is not possible (macOS asks before an app may touch
// "Downloads", and the answer can be no) everything else still does: the app ends, and a message says what is left. An
// error means that the data is still there.
func macUninstall(dataDir, exe string) error {
	home, _ := os.UserHomeDir()
	if dataDir != "" { // "" = leave the folder alone (uninstall.go hands over only a folder named "PoE Crew")
		dataDir = filepath.Clean(dataDir)
		if dataDir == "/" || dataDir == "." || dataDir == filepath.Clean(home) {
			return errors.New("uninstall: unexpected data folder " + dataDir)
		}
	}
	running := appBundle(exe)
	b, stays := running, error(nil)
	if isCopy(running) {
		if b = originalOf(running); b == "" {
			stays = errors.New("the app runs from a temporary copy, and where it comes from is not known")
		}
	}
	if b != "" {
		// First, while the data is still there: macOS may ask the player, and until they answer the app goes on.
		if stays = toTrash(b); stays == nil {
			macRemoveOld(b)
		}
	}
	if stays != nil && dataDir == "" {
		return stays // nothing is gone
	}
	if dataDir != "" && dirExists(dataDir) {
		if err := toTrash(dataDir); err != nil {
			return err
		}
	}
	if running == "" {
		return nil
	}
	if dataDir != "" { // with other settings the library's part may belong to another app on this Mac
		if err := macSweep(os.Getpid(), home, libraryID).Start(); err != nil {
			log.Printf("uninstall: library: %v", err)
		}
	}
	if stays != nil {
		log.Printf("uninstall: the program stays: %v", stays)
		if err := macSayLeft(os.Getpid(), b, macApp != nil && macApp.set.Lang == "de").Start(); err != nil {
			log.Printf("uninstall: message: %v", err)
		}
	}
	return nil
}

// macRemoveOld deletes what updates left next to the bundle (update_darwin.go, core.StartGuard).
func macRemoveOld(bundle string) {
	for _, old := range []string{bundle + ".prev", bundle + ".bad", bundle + ".new"} {
		if err := os.RemoveAll(old); err != nil {
			log.Printf("old version: %v", err) // one that stays is no reason to stop
		}
	}
}

// isCopy tells whether macOS runs the app from a read-only copy in a temporary folder (App Translocation). It does so
// with a downloaded app until the player moves it in the Finder, e.g. to Applications.
func isCopy(bundle string) bool { return strings.Contains(bundle, "/AppTranslocation/") }

var originalOf = macOriginal // where such a copy comes from, "" = not known (a variable for the tests)

// macSay are the system's programs that show a file in the Finder and a message (a variable for the tests).
var macSay = [2]string{"/usr/bin/open", "/usr/bin/osascript"}

// macSayLeft waits for the app (pid) to end, shows the bundle that is left in the Finder ("" = where it is is not
// known) and says that the player has to remove it. Out of a disk image nothing goes to the Trash; the image goes as a
// whole.
func macSayLeft(pid int, bundle string, de bool) *exec.Cmd {
	say := "Crew is removed. Only the app file could not be deleted: "
	if de {
		say = "Crew ist entfernt. Nur die App-Datei ließ sich nicht löschen: "
	}
	switch image := bundle != "" && onReadOnly(bundle); {
	case de && image:
		say = "Crew ist entfernt. Die App-Datei liegt noch in der geöffneten DMG: Wirf „Crew“ im Finder aus und lösch die DMG. Meist liegt sie unter „Downloads“."
	case image:
		say = "Crew is removed. The app file is still in the open disk image: eject “Crew” in the Finder and delete the .dmg file. It is usually in “Downloads”."
	case de && bundle != "":
		say += "Zieh sie bitte selbst in den Papierkorb. Der Finder zeigt sie dir."
	case de:
		say += "Zieh sie bitte selbst in den Papierkorb. Meist liegt sie unter „Downloads“."
	case bundle != "":
		say += "please drag it to the Trash yourself. The Finder shows it to you."
	default:
		say += "please drag it to the Trash yourself. It is usually in “Downloads”."
	}
	const dialog = "on run a\ntell me to activate\ndisplay dialog (item 1 of a) with title \"Crew\" buttons {\"OK\"} default button 1 with icon note\nend run"
	cmd := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; [ -z "$2" ] || "$5" -R "$2"; exec "$6" -e "$4" "$3"`,
		"uninstall", strconv.Itoa(pid), bundle, say, dialog, macSay[0], macSay[1])
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // not ended with this process group
	return cmd
}

// The tests replace both: nothing of theirs in the player's Trash, and "defaults" works on the real preferences.
var toTrash = macTrash
var libraryID = macBundleID

// macLibrary lists what macOS and the web view keep for the app with this bundle id: the pages' storage, caches,
// cookies, preferences.
func macLibrary(home, id string) []string {
	lib := filepath.Join(home, "Library")
	out := []string{
		filepath.Join(lib, "WebKit", id),
		filepath.Join(lib, "Caches", id),
		filepath.Join(lib, "HTTPStorages", id),
		filepath.Join(lib, "Saved Application State", id+".savedState"),
		filepath.Join(lib, "Preferences", id+".plist"),
	}
	cookies, _ := filepath.Glob(filepath.Join(lib, "HTTPStorages", id+".binarycookies*"))
	return append(out, cookies...)
}

// macSweep deletes the library's part once the app (pid) has ended: until then its windows would write it anew. They
// end up to a second after the app (exitWithParent), so it waits a little longer. The preferences are deleted through
// the system first, which holds them in memory and would write the file again.
func macSweep(pid int, home, id string) *exec.Cmd {
	args := append([]string{"-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; sleep 3; /usr/bin/defaults delete "$2" 2>/dev/null; shift 2; exec /bin/rm -rf -- "$@"`,
		"uninstall", strconv.Itoa(pid), id}, macLibrary(home, id)...)
	cmd := exec.Command("/bin/sh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // not ended with this process group
	return cmd
}

// appBundle returns the .app bundle that holds exe, or "".
func appBundle(exe string) string {
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	i := strings.Index(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return ""
	}
	return exe[:i+len(".app")]
}

// ── One app per settings file ──

var instanceLock *os.File // held for the life of the app

// singleInstance makes sure only one app runs per settings file (two would read the same game log twice). A second
// start asks the running app to show its window and ends.
func singleInstance(settingsPath string) bool {
	p := filepath.Join(filepath.Dir(settingsPath), "app.lock")
	os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return true // cannot tell: just run
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		b, _ := os.ReadFile(p)
		f.Close()
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 1 {
			syscall.Kill(pid, syscall.SIGUSR2)
		}
		return false
	}
	signal.Notify(showReq, syscall.SIGUSR2) // before anyone can send it: unhandled, it would end the app
	f.Truncate(0)
	f.WriteString(strconv.Itoa(os.Getpid()))
	instanceLock = f
	return true
}

func focusAppWindow() { focusWindow("app") }

// focusWindow brings one of this app's windows ("app", "dash") to the front: its window process gets SIGUSR1.
func focusWindow(kind string) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,ppid=,command=").Output()
	if err != nil {
		return
	}
	me := strconv.Itoa(os.Getpid())
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || f[1] != me || !strings.Contains(l, " -webwin "+kind+" ") {
			continue
		}
		if pid, err := strconv.Atoi(f[0]); err == nil {
			syscall.Kill(pid, syscall.SIGUSR1)
		}
	}
}
