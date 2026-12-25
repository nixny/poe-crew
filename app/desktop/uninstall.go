package main

// Uninstalling from the app itself (wish from the Mac test, 22.12.): after one clear question the app signs out of
// the server, ends what runs (crew without a server, solo server, tailnet), takes back its autostart, and then
// removes its data folder and itself, so nothing is left. The crew itself stays for the others; an account on a
// server stays too (its operator removes it, or the player deletes it in the dashboard first).
//
// Nothing is left in the crew's network either (nixny, 25.12.: "kann man beim deinstall einen haken setzen das
// diese mit weg sind inklusive tailscale?"): the app's own devices leave the tailnets it is in, the one of the
// crew without a server and the one of a server reached only through Tailscale. Only the app's built-in
// Tailscale: a Tailscale the player installed is never touched. Without a connection uninstalling still goes
// through; the device then stays in the list until its access runs out or the creator's app tidies it away. A device
// logged out of a server's tailnet stays in the operator's list too, until they remove it.

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

var errNoUninstall = errors.New("uninstall is not available on this system")

// uninstallApp removes the data folder ("" = leave it) and the program once the app has ended; set by the system's
// part (uninstall_windows.go, the Mac version). It must not wait for the app to end: the app exits right after it.
var uninstallApp = func(dataDir, exe string) error { return errNoUninstall }

// exitApp ends the app after uninstalling (a variable for the tests).
var exitApp = func() { trayRemove(); os.Exit(0) }

// uninstallHere tells whether this system has a part that removes the app (uninstall_windows.go, the Mac version).
// Where it has none the app keeps running and says so, and must not have left the crew's network for that.
var uninstallHere = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// uninstallNetLimit is how long uninstalling waits for the app's devices to leave their tailnets. Logging out needs
// the way to be open, which takes a moment after a rest and never comes without a connection.
var uninstallNetLimit = 20 * time.Second

// quitTailnets takes the app's own devices out of the tailnets it is in (a variable for the tests): the crew without
// a server, a crew just left whose farewell is still under way, and a server reached only through Tailscale.
var quitTailnets = func(a *app) {
	a.mu.Lock()
	run, ghost := a.p2p, a.ghost
	a.mu.Unlock()
	if run != nil {
		a.p2pQuitTailnet(run, true)
	}
	if ghost != nil {
		a.p2pQuitTailnet(ghost, false)
	}
	a.quitHostTailnet()
}

// uninstallQuitNet runs quitTailnets, but no longer than uninstallNetLimit.
func (a *app) uninstallQuitNet() {
	done, quit := make(chan struct{}), quitTailnets
	go func() { defer close(done); quit(a) }()
	select {
	case <-done:
	case <-time.After(uninstallNetLimit):
		log.Printf("uninstall: the devices did not leave the tailnet in time, going on")
	}
}

// One run at a time, and none after one that went through: while the devices leave the tailnet the question could be
// answered again, and the second run wrote settings into the folder the first had just removed (found by the Mac
// session, 25.12.). Whoever asks meanwhile or afterwards hears that it is being done.
var (
	uninstallRun  sync.Mutex
	uninstallDone atomic.Bool
)

func (a *app) handleUninstall(w http.ResponseWriter, r *http.Request) any {
	if uninstallDone.Load() || !uninstallRun.TryLock() {
		return map[string]bool{"ok": true}
	}
	defer uninstallRun.Unlock()
	a.wakeForPage()
	exe, err := os.Executable()
	if err != nil {
		return map[string]string{"error": "uninstall.failed"}
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	dataDir := filepath.Dir(a.settingsPath)
	if filepath.Base(dataDir) != "PoE Crew" { // settings in a folder of the player's (-settings): that folder is not ours to remove
		dataDir = ""
	}
	a.mu.Lock()
	c := a.client()
	solo := a.solo != nil
	a.mu.Unlock()
	if c != nil && c.Token != "" && !solo {
		c.Logout() // the app's session on the server ends; the account stays
	}
	if uninstallHere {
		a.uninstallQuitNet() // before the stops below: logging a device out needs its connection
	}
	a.p2pStop()
	a.ghostStop()
	a.stopSolo()
	a.stopHostTailnet()
	a.stopOverlay()
	if autostartAvailable() {
		if err := setAutostart(false, a.settingsPath); err != nil {
			log.Printf("uninstall: autostart: %v", err)
		}
	}
	if err := uninstallApp(dataDir, exe); err != nil {
		log.Printf("uninstall: %v", err)
		if errors.Is(err, errNoUninstall) {
			return map[string]string{"error": "uninstall.unavailable"}
		}
		return map[string]string{"error": "uninstall.failed"}
	}
	uninstallDone.Store(true)
	log.Printf("uninstall: removing %s and the program, then ending", dataDir)
	go func() { // the page gets its answer first
		time.Sleep(500 * time.Millisecond)
		exitApp()
	}()
	return map[string]bool{"ok": true}
}
