package main

// Updates in the app (decision B, 18.12.): look for a new version every 6 hours, download and verify it in the
// background, and install it at the next app start. If an update was waiting while the app ran (with the overlay
// during the game), the next start shows a longer, special notice that it was installed.

import (
	"encoding/json"
	"errors"
	"io"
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
func assetName() string {
	if sideName != "" { // a build at the side would turn into the released app
		return ""
	}
	return updateAsset()
}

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

// updateRetry is the first pause after a look or a download that failed; it doubles up to the usual 6 hours. The app
// started with the computer looks before the network is there, and said "could not look for updates" for 6 hours.
var updateRetry = 10 * time.Minute

// checkForUpdate asks for the newest version; tests answer it themselves.
var checkForUpdate = core.CheckForUpdate

// updateLoop looks for updates and stages them. "notify" only reports them; "auto" downloads them right away
// (installation still waits for the next start).
func (a *app) updateLoop() {
	if assetName() == "" {
		return
	}
	hc := countedClient("other", 5*time.Minute)
	for retry := updateRetry; ; {
		a.mu.Lock()
		mode := a.set.UpdateMode
		a.mu.Unlock()
		u, err := checkForUpdate(hc, a.version, core.ChannelOf(a.version), assetName())
		a.mu.Lock()
		if u != nil && u.Version == a.set.SkipUpdate {
			u = nil // it did not start on this computer (updateAtStart)
		}
		if err != nil { // a version found before is still there
			a.updateErr = "update.check"
		} else {
			a.update, a.updateErr = u, ""
		}
		a.updateLooked = time.Now()
		a.bump()
		a.mu.Unlock()
		if u != nil && mode == "auto" {
			err = a.download(hc, u)
		}
		if err != nil && !errors.Is(err, core.ErrSignature) { // the wrong file would only come again
			a.updateWait(retry)
			retry = min(2*retry, core.UpdateCheckEvery)
		} else {
			retry = updateRetry
			a.updateWait(core.UpdateCheckEvery)
		}
	}
}

// updateWait waits for the next look: d, and at rest (live.go) until the game or the dashboard wakes the app. lookSoon
// ends it at once.
func (a *app) updateWait(d time.Duration) {
	for wait := d; ; wait = time.Minute {
		select {
		case <-a.updateLook:
			return
		case <-time.After(wait):
		}
		if a.awake() {
			return
		}
	}
}

// updateFresh: a look this young is not repeated when the player only opens the window.
const updateFresh = 10 * time.Minute

// lookSoon has updateLoop look now. Opening the app or the dashboard does it (now: false, not again within updateFresh)
// and the button in the settings: an app that stays open said nothing of a new version for 6 hours (nixny, 28.12.).
func (a *app) lookSoon(now bool) {
	a.mu.Lock()
	fresh := !now && time.Since(a.updateLooked) < updateFresh
	a.mu.Unlock()
	if fresh {
		return
	}
	select {
	case a.updateLook <- struct{}{}:
	default:
	}
}

// handleUpdateLook looks for an update: {"now": true} is the button, which waits for the answer.
func (a *app) handleUpdateLook(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Now bool `json:"now"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in); err != nil {
		return map[string]string{"error": "input.invalid"}
	}
	a.mu.Lock()
	was, busy := a.updateLooked, a.updateBusy
	a.mu.Unlock()
	a.lookSoon(in.Now)
	if !in.Now || busy {
		return map[string]bool{"ok": true}
	}
	for t0 := time.Now(); time.Since(t0) < updateLookWait; time.Sleep(100 * time.Millisecond) {
		a.mu.Lock()
		done, found, err := a.updateLooked != was, a.update != nil, a.updateErr
		a.mu.Unlock()
		switch {
		case done && found:
			return map[string]bool{"ok": true, "found": true}
		case done && err != "":
			return map[string]string{"error": err}
		case done:
			return map[string]bool{"ok": true}
		}
	}
	return map[string]string{"error": "update.check"}
}

// updateLookWait is how long the button waits for GitHub's answer.
var updateLookWait = 30 * time.Second

// download stages an update and reports progress for the app page.
func (a *app) download(hc *http.Client, u *core.Update) error {
	a.mu.Lock()
	if a.updateBusy { // one at a time: two would write the same file
		a.mu.Unlock()
		return nil
	}
	// An earlier try's error goes.
	a.updateErr = ""
	if core.StagedVersion(a.stagingDir(), u.FileName) == u.Version { // it waits already (checked again when installed)
		a.updateReady = u.Version
		a.bump()
		a.mu.Unlock()
		return nil
	}
	a.updateBusy, a.updateDone, a.updateTotal = true, 0, 0
	a.bump()
	a.mu.Unlock()
	var told time.Time
	_, err := u.Download(hc, a.stagingDir(), func(done, total int64) {
		a.mu.Lock()
		a.updateDone, a.updateTotal = done, total
		a.mu.Unlock()
		if time.Since(told) > time.Second { // the page draws anew for each of these
			told = time.Now()
			a.bump()
		}
	})
	a.mu.Lock()
	defer a.mu.Unlock()
	a.updateBusy, a.updateDone, a.updateTotal = false, 0, 0 // the bar of a try that broke off stood there instead of the button
	a.bump()
	switch {
	case errors.Is(err, core.ErrSignature):
		a.updateErr = "update.verify"
		log.Printf("update %s refused: %v", u.Version, err)
	case err != nil:
		a.updateErr = "update.check"
		log.Printf("update %s could not be downloaded: %v", u.Version, err)
	default:
		a.updateReady = u.Version
	}
	return err
}
