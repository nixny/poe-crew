package main

// Updates in the app (decision B, 18.12.): look for a new version every 6 hours, download and verify it in the
// background, and install it at the next app start. If an update was waiting while the app ran (with the overlay
// during the game), the next start shows a longer, special notice that it was installed.

import (
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"poecrew/app/core"
)

// How this platform updates itself. The defaults replace the program file (Windows); another platform sets its own
// in an init(), e.g. the Mac app, which replaces its whole app bundle (update_darwin.go).
var (
	// updateAsset is the release file for this platform, or "" where the app does not update itself.
	updateAsset = func() string {
		if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
			return "poecrew-app-windows-amd64.exe"
		}
		return ""
	}
	// updateTarget is what an update replaces and what StartGuard puts back (target+".prev") after a broken one.
	updateTarget = os.Executable
	// applyStaged installs a downloaded update (stagingDir/<asset>.new) over target and returns its version, or ""
	// if none is waiting. It checks the file once more before (core.Staged); running is this program's version.
	applyStaged = core.ApplyStaged
	// appCopy tells whether the system runs the app from a temporary copy (macOS, a downloaded app that was never moved,
	// update_darwin.go): it cannot update itself there, and the page says what to do.
	appCopy = func() bool { return false }
	// appLoose names the folder the app runs from if that is one people tidy up, "downloads" or "desktop" (macOS, a
	// bundle dragged there from the disk image, move_darwin.go): everything works there, until somebody clears it.
	appLoose = func() string { return "" }
	// restartSelf starts the (now new) app again; the caller ends the current one when it returns nil.
	restartSelf = func() error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return exec.Command(exe, os.Args[1:]...).Start()
	}
)

// assetName is the release file for this platform, or "" where self-update is not available.
func assetName() string { return updateAsset() }

func (a *app) stagingDir() string { return filepath.Join(filepath.Dir(a.settingsPath), "updates") }

func (a *app) guard() core.StartGuard {
	target, _ := updateTarget()
	return core.StartGuard{Exe: target, File: filepath.Join(a.stagingDir(), "starting")}
}

// updateAtStart rolls back a broken update, or installs a waiting one and restarts.
func (a *app) updateAtStart() {
	if assetName() == "" {
		return
	}
	g := a.guard()
	if g.Starting() {
		// The version that did not start is left alone from now on; the one after it is offered again. Without
		// this the app fetched and installed the same broken version over and over.
		log.Printf("the new version %s failed to start twice; went back to the previous one", a.set.JustUpdated)
		a.set.SkipUpdate, a.set.JustUpdated = a.set.JustUpdated, ""
		a.save()
		a.restart()
	}
	ver, err := applyStaged(g.Exe, a.stagingDir(), assetName(), a.version)
	if err != nil {
		log.Printf("update could not be installed: %v", err)
		return
	}
	if ver != "" {
		log.Printf("installed version %s, restarting", ver)
		a.set.JustUpdated = ver // shown as a special notice after the restart
		a.save()
		a.restart()
	}
}

// restart starts this program again (now the new one) and ends the current one.
func (a *app) restart() {
	err := restartSelf()
	if err == nil {
		os.Exit(0)
	}
	log.Printf("restart failed: %v – please start Crew again", err)
}

// updateLoop looks for updates and stages them. "notify" only reports them; "auto" downloads them right away
// (installation still waits for the next start).
func (a *app) updateLoop() {
	if assetName() == "" {
		return
	}
	hc := countedClient("other", 5*time.Minute)
	for {
		a.mu.Lock()
		mode := a.set.UpdateMode
		a.mu.Unlock()
		u, err := core.CheckForUpdate(hc, a.version, core.ChannelOf(a.version), assetName())
		a.mu.Lock()
		if u != nil && u.Version == a.set.SkipUpdate {
			u = nil // it did not start on this computer (updateAtStart)
		}
		a.update = u
		if err != nil {
			a.updateErr = "update.check"
		} else {
			a.updateErr = ""
		}
		a.mu.Unlock()
		if u != nil && mode == "auto" {
			a.download(hc, u)
		}
		time.Sleep(core.UpdateCheckEvery)
		for !a.awake() { // at rest nobody is asked (live.go): the next look comes with the game or the dashboard
			time.Sleep(time.Minute)
		}
	}
}

// download stages an update and reports progress for the app page.
func (a *app) download(hc *http.Client, u *core.Update) {
	a.mu.Lock()
	if a.updateBusy { // one at a time: two would write the same file
		a.mu.Unlock()
		return
	}
	if core.StagedVersion(a.stagingDir(), u.FileName) == u.Version { // it waits already (checked again when installed)
		a.updateReady = u.Version
		a.mu.Unlock()
		return
	}
	a.updateBusy = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.updateBusy = false
		a.mu.Unlock()
	}()
	_, err := u.Download(hc, a.stagingDir(), func(done, total int64) {
		a.mu.Lock()
		a.updateDone, a.updateTotal = done, total
		a.mu.Unlock()
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.updateErr = "update.verify"
		log.Printf("update %s refused: %v", u.Version, err)
		return
	}
	a.updateReady = u.Version
}
