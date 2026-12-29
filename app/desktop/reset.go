package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"poecrew/app/core"
)

// resetDirs are the app's own data folders next to the settings that belong to a setup: the crew without a
// server, the solo server, the tailnet of a server, and the copies of a crew. "webview2" and "updates" stay: they
// belong to the PC, not to a setup.
var resetDirs = []string{"p2p", "solo", "tailnet-server", "mirror", "media-cache", "art"}

// handleReset puts the app back to its first start (wish from the Mac test, 21.12.): it ends what runs (crew
// without a server, solo server, tailnet), signs out of the server, and starts with fresh settings. Nothing is
// deleted: the old settings and folders go into a folder "reset-<time>" next to them, so a mistake can be undone
// by hand. What belongs to the PC stays: language, the key of the dashboard on this PC, autostart, close button,
// updates.
func (a *app) handleReset(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	a.mu.Lock()
	c := a.client()
	a.endLogin()
	a.mu.Unlock()
	if c != nil && c.Token != "" {
		c.Logout() // best effort: the session on the server ends
	}
	a.p2pStop()
	a.ghostStop()
	a.stopSolo()
	a.stopHostTailnet()

	dir := filepath.Dir(a.settingsPath)
	keep := filepath.Join(dir, "reset-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(keep, 0o700); err != nil {
		return map[string]string{"error": "settings.save"}
	}
	if b, err := os.ReadFile(a.settingsPath); err == nil {
		os.WriteFile(filepath.Join(keep, "settings.json"), b, 0o600)
	}
	os.RemoveAll(a.hostTailnetDir() + ".old")
	for _, d := range resetDirs {
		if err := os.Rename(filepath.Join(dir, d), filepath.Join(keep, d)); err != nil && !os.IsNotExist(err) {
			log.Printf("reset: %s: %v", d, err)
		}
	}

	a.mu.Lock()
	old := a.set
	fresh := core.DefaultSettings()
	sideLook(fresh)
	fresh.Lang, fresh.DashKey = old.Lang, old.DashKey
	fresh.Autostart, fresh.QuitOnClose, fresh.TrayHint, fresh.WelcomeSeen = old.Autostart, old.QuitOnClose, old.TrayHint, old.WelcomeSeen
	// A version that did not start here is not fetched again; and the place in the game's log goes on: the app reads on
	// in it, and without its name the next start took the log for a new one and skipped what happened meanwhile.
	fresh.UpdateMode, fresh.SkipUpdate, fresh.JustUpdated = old.UpdateMode, old.SkipUpdate, old.JustUpdated
	fresh.InstalledFrom = old.InstalledFrom
	fresh.LogFile, fresh.LogOffset = old.LogFile, old.LogOffset
	before := *old
	*a.set = *fresh // in place: whoever holds the settings sees the fresh ones
	a.lookChanged(before)
	if d := a.discord; d != nil && d.srv != nil {
		go d.srv.Close()
	}
	a.me, a.lastErr, a.discord = nil, "", nil
	a.save()
	a.mu.Unlock()
	log.Printf("reset: back to the first start, old setup kept in %s", filepath.Base(keep))
	a.nudge()
	return map[string]any{"ok": true, "kept": keep}
}
