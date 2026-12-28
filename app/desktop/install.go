package main

// The downloaded file sets itself up (nixny, 28.12., who had expected exactly that: "alles andere ist quatsch und
// ungewohnt für user"): there is no installer, so started from anywhere else the app puts itself into the player's own
// folder for programs, with an entry in the start menu and among the installed apps, and goes on from there. The
// download can then be deleted. No admin rights, and settings and data stay where they are. The system's part is
// install_windows.go; a Mac app is dragged to its place (move.go).

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"poecrew/app/core"
)

// installSelf puts the running program in its place and starts it there; true = this one ends now. After an error the
// app goes on from where it is, as it did before.
var installSelf = func(a *app) (bool, error) { return false, nil }

// olderQuit has the player quit an older Crew that still runs, before this newer download takes its place. Without it a
// second start only brought the old one's window to the front, and nothing was installed (the Windows session, 28.12.).
var olderQuit = func(version, settingsPath string) {}

// installsItself tells whether this start is a player's: a build of one's own and one with settings of its own
// (-settings, also the way to keep the app in a folder of one's choice) stay where they are.
func installsItself(version, settingsPath string) bool {
	usual, err := core.SettingsPath()
	return err == nil && !strings.HasSuffix(version, "-dev") && strings.EqualFold(filepath.Clean(settingsPath), filepath.Clean(usual))
}

// installAtStart does it before an update waiting is installed, so that one goes to the right place.
func (a *app) installAtStart() {
	if !installsItself(a.version, a.settingsPath) {
		return
	}
	gone, err := installSelf(a)
	if err != nil {
		log.Printf("install: %v – going on from here", err)
	}
	if gone {
		os.Exit(0)
	}
}

// placeProgram puts the program from into target, unless the same or a newer version is there already. An older one is
// replaced as by an update: it stays beside it as target.prev. One that does not say its version is replaced.
func placeProgram(from, target, version string, versionOf func(string) (string, error)) error {
	if _, err := os.Stat(target); err == nil {
		if v, err := versionOf(target); err == nil && !core.VersionNewer(version, v) {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := core.PutProgram(from, target); err != nil {
		return err
	}
	for _, end := range []string{".prev", ".bad"} { // what the app's own updates left beside the download
		os.Remove(from + end)
	}
	return nil
}

// handleInstallSeen hides "Crew is installed, the download can go" once the player has read it.
func (a *app) handleInstallSeen(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.set.InstalledFrom = ""
	a.save()
	return map[string]bool{"ok": true}
}

// askUninstall shows the app's own question whether to uninstall: Windows' list of installed apps starts the app with
// -uninstall. The page asks (uninstallAsk in app.js) and takes the wish back at once (handleUninstallAsked).
var startedToUninstall bool

func (a *app) askUninstall() {
	a.mu.Lock()
	a.uninstallAsked = true
	a.mu.Unlock()
	a.bump()
}

func (a *app) handleUninstallAsked(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.uninstallAsked = false
	return map[string]bool{"ok": true}
}
