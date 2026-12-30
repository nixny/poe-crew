package main

// The first-start assistant creates nothing for good before its last step (wish from the Mac test, 21.12.): a solo
// server started, a crew without a server made or joined, a sign-in to a server – all of it is undone when the
// player goes back and picks another way to play, skips the assistant, or closes the app in the middle of it.
// Only "Finish" on the last step keeps it.
//
// How: when the assistant starts, the app writes down where it stood (wizard-begin.json next to the settings: the
// settings and which data folders existed). Undoing ends what runs, removes the folders the assistant made and
// puts the settings back.

import (
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"

	"poecrew/app/core"
)

// wizardBegin is where the app stood when the assistant started.
type wizardBegin struct {
	Settings core.Settings   `json:"settings"`
	Existed  map[string]bool `json:"existed"` // data folders there before the assistant
}

// wizardDirs are the folders the assistant's steps may create.
var wizardDirs = []string{"solo", "p2p", "tailnet-server", "mirror"}

func (a *app) wizardBeginPath() string {
	return filepath.Join(filepath.Dir(a.settingsPath), "wizard-begin.json")
}

func (a *app) loadWizardBegin() *wizardBegin {
	b, err := os.ReadFile(a.wizardBeginPath())
	if err != nil {
		return nil
	}
	var wb wizardBegin
	if json.Unmarshal(b, &wb) != nil {
		return nil
	}
	return &wb
}

// setupDone tells whether the assistant is finished: before that nothing is live (agreed with nixny: only "Finish"
// on the last step makes it so). No crew cards in the overlay (its own quick test still shows examples), the game
// log is not read and nothing is sent. Must not hold a.mu.
func (a *app) setupDone() bool {
	a.mu.Lock()
	done := a.set.Onboarded
	a.mu.Unlock()
	if !done {
		return false
	}
	_, err := os.Stat(a.wizardBeginPath()) // the assistant runs again ("set up again")
	return err != nil
}

// handleWizardBegin notes the starting point; a second call while the assistant runs keeps the first one.
func (a *app) handleWizardBegin(w http.ResponseWriter, r *http.Request) any {
	if a.loadWizardBegin() != nil {
		return map[string]bool{"ok": true}
	}
	a.hostTailnetDone() // nothing of an earlier time is brought back
	dir := filepath.Dir(a.settingsPath)
	wb := wizardBegin{Existed: map[string]bool{}}
	for _, d := range wizardDirs {
		if _, err := os.Stat(filepath.Join(dir, d)); err == nil {
			wb.Existed[d] = true
		}
	}
	a.mu.Lock()
	wb.Settings = *a.set
	a.mu.Unlock()
	b, _ := json.Marshal(wb)
	if err := os.WriteFile(a.wizardBeginPath(), b, 0o600); err != nil {
		return map[string]string{"error": "settings.save"}
	}
	return map[string]bool{"ok": true}
}

// handleWizardUndo undoes the assistant's steps. keep_identity (another way to play was picked, the assistant goes
// on): language and the Discord name and picture stay, and the starting point stays noted. keep_lang (the player
// went back from the sign-in step, the assistant goes on): only the language stays, the sign-ins made in the
// assistant end, at the server and at Discord (nixny, 23.12.: "jedes zurück resetten das wovon es zurück geht").
// Otherwise (skipped): everything goes back and the assistant is over.
func (a *app) handleWizardUndo(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		KeepIdentity bool `json:"keep_identity"`
		KeepLang     bool `json:"keep_lang"`
	}
	readBody(r, &in)
	keep := ""
	switch {
	case in.KeepIdentity:
		keep = "identity"
	case in.KeepLang:
		keep = "lang"
	}
	a.wizardUndo(keep, true)
	if keep == "" {
		os.Remove(a.wizardBeginPath())
	}
	return map[string]bool{"ok": true}
}

// handleWizardDone keeps what the assistant made.
func (a *app) handleWizardDone(w http.ResponseWriter, r *http.Request) any {
	os.Remove(a.wizardBeginPath())
	a.hostTailnetDone()
	a.mu.Lock()
	if a.lastErr == "settings.reset" { // the settings were damaged, and the player has just set the app up anew
		a.lastErr = ""
		a.bump()
	}
	a.mu.Unlock()
	go a.soloDiscord() // held back while the assistant ran (solo.go)
	a.charFromLog()
	return map[string]bool{"ok": true}
}

// wizardRecover runs at app start, before anything is resumed: an assistant left in the middle (app closed or
// crashed) is undone. The first one starts again. One that was run again later leaves the app as it was before it,
// set up: it used to come back as "not set up" with its crew, showed the overview and counted nothing, without a
// word (found by the Mac session, 26.12.). Who stands like that from an older version is healed here too.
func (a *app) wizardRecover() {
	wb := a.loadWizardBegin()
	if wb == nil {
		a.mu.Lock()
		if !a.set.Onboarded && (a.set.P2P || a.set.Solo || a.set.Token != "") {
			log.Printf("assistant: set up but not marked so, marking it")
			a.set.Onboarded = true
			a.save()
		}
		a.mu.Unlock()
		return
	}
	log.Printf("assistant: left unfinished last time, undoing its steps")
	a.wizardUndo("", false)
	a.mu.Lock()
	a.set.Onboarded = wb.Settings.Onboarded
	a.save()
	a.mu.Unlock()
	os.Remove(a.wizardBeginPath())
}

// wizardUndo ends what the assistant started, removes the folders it made and puts the settings back. keep: what
// of the assistant's stays ("identity": language, Discord name and picture, the name in the crew; "lang": the
// language; "": nothing). running says whether the app's parts run already (not at start): then what ran before
// the assistant is started again.
func (a *app) wizardUndo(keep string, running bool) {
	wb := a.loadWizardBegin()
	if wb == nil {
		return
	}
	a.mu.Lock()
	c := a.client()
	signedInHere := a.set.Token != "" && (a.set.Token != wb.Settings.Token || a.set.Server != wb.Settings.Server)
	a.endLogin()
	a.discordStop() // it wrote its name into the settings put back below, or said "took too long" minutes later
	a.mu.Unlock()
	if signedInHere && c != nil && !a.soloRunning() { // a sign-in the assistant made ends on the server too
		if running {
			c.Logout()
		} else {
			go c.Logout() // the app is just starting: nothing waits for a server that may not answer
		}
	}
	if running {
		a.p2pStop()
		a.stopSolo()
		a.stopHostTailnet()
	}

	dir := filepath.Dir(a.settingsPath)
	if wb.Existed["tailnet-server"] {
		a.hostTailnetBack()
	} else {
		os.RemoveAll(a.hostTailnetDir() + ".old")
	}
	for _, d := range wizardDirs {
		if wb.Existed[d] {
			continue
		}
		if d == "p2p" { // the files (e.g. the Discord picture) stay; the crew and the player key go
			entries, _ := os.ReadDir(filepath.Join(dir, d))
			for _, e := range entries {
				if e.Name() != "files" {
					os.RemoveAll(filepath.Join(dir, d, e.Name()))
				}
			}
			continue
		}
		os.RemoveAll(filepath.Join(dir, d))
	}

	a.mu.Lock()
	old := wb.Settings
	if keep != "" {
		old.Lang = a.set.Lang
	}
	if keep == "identity" {
		old.DiscordID, old.DiscordName, old.DiscordPic, old.SoloDiscord = a.set.DiscordID, a.set.DiscordName, a.set.DiscordPic, a.set.SoloDiscord
		old.P2PName = a.set.P2PName
	}
	old.Onboarded, old.WelcomeSeen = a.set.Onboarded, a.set.WelcomeSeen
	// The place in the game log and the numbering of the events are no steps of the assistant. Put back to where
	// they stood when it began, an event read in between would be read again or the next one get a number that is
	// counted already.
	old.LogFile, old.LogOffset = a.set.LogFile, a.set.LogOffset
	old.EventEpoch, old.EventSeq, old.EventQueue, old.EventQueueFor = a.set.EventEpoch, a.set.EventSeq, a.set.EventQueue, a.set.EventQueueFor
	// Nor are the key the dashboard on this computer runs with (with the old one it refused the app's own link until the
	// next start) and what is known about a version that did not start here.
	old.DashKey, old.SkipUpdate, old.JustUpdated, old.InstalledFrom = a.set.DashKey, a.set.SkipUpdate, a.set.JustUpdated, a.set.InstalledFrom
	before := *a.set
	*a.set = old
	a.me, a.lastErr = nil, ""
	a.save()
	if running {
		a.lookChanged(before)
	}
	a.bump()
	a.mu.Unlock()
	if running { // what ran before the assistant runs again
		go a.resumeSolo()
		go a.resumeP2P()
		go a.resumeHostTailnet()
	}
	a.nudge()
}

// lookChanged puts other keys and another corner or size of the overlay in force after the settings were replaced as a
// whole: the page showed the ones put back, and the ones before went on until the next start. a.mu is held.
func (a *app) lookChanged(before core.Settings) {
	if !maps.Equal(before.Hotkeys, a.set.Hotkeys) {
		go hotkeysChanged(a)
	}
	if before.OverlayStyle != a.set.OverlayStyle {
		go a.windowStop(cardKind)
	}
	c0, s0, _, _ := before.OverlayLook()
	c1, s1, _, _ := a.set.OverlayLook()
	if c0[1] != c1[1] || s0 != s1 || before.OverlayStyle != a.set.OverlayStyle || !a.set.Overlay {
		go a.stopOverlay()
	}
}

func (a *app) soloRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.solo != nil
}
