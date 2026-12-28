package main

// Solo mode in the app (decision F): "Play solo" starts the server built into the app (the same program, run with
// --server) locally and logs in. On later starts the app starts the local server again by itself.

import (
	"errors"
	"log"
	"net/http"
	"path/filepath"

	"poecrew/app/core"
)

func (a *app) soloDir() string { return filepath.Join(filepath.Dir(a.settingsPath), "solo") }

// startSolo makes sure the local server runs and the app is logged in to it. Safe to call again.
func (a *app) startSolo() error {
	a.mu.Lock()
	if a.solo != nil {
		a.mu.Unlock()
		return nil
	}
	a.soloBusy = true
	name := a.set.SoloName
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.soloBusy = false; a.mu.Unlock() }()

	cmdline, err := core.SoloCommand()
	if err != nil {
		return err
	}
	srv, err := core.StartSolo(cmdline, filepath.Join(a.soloDir(), "data"))
	if err != nil {
		return err
	}
	perfNote(srv.PID(), "solo") // a process of the app's (the page "Performance")
	c := core.NewClient(srv.URL, "", a.version)
	tok, err := srv.Login(c, name)
	if err != nil {
		srv.Stop()
		perfNote(srv.PID(), "")
		return err
	}
	a.mu.Lock()
	a.solo = srv
	a.set.Solo, a.set.Server, a.set.Token, a.me = true, srv.URL, tok, nil
	a.save()
	a.mu.Unlock()
	go a.soloDiscord()
	a.nudge()
	return nil
}

// soloDiscord gives the solo server the Discord name and picture the app knows (wish from the Mac test, 21.12.:
// playing solo with one's own picture). The solo server has no Discord login of its own; the app connects to
// Discord itself (discord.go) and hands the result on, once for each sign-in: it used to do so at every start, and an
// own picture was gone after the next one, an own name a week later. Best effort: a name changed too recently stays.
func (a *app) soloDiscord() {
	// Not while the assistant runs: a sign-in made in it and then cancelled left its name in the solo profile, the
	// solo server keeps what it is given (found by the Mac session, 26.12.). It follows when the assistant is done.
	if a.loadWizardBegin() != nil {
		return
	}
	a.mu.Lock()
	on, c := a.solo != nil && a.set.Token != "" && !a.set.SoloDiscord, a.client()
	name, pic := a.set.DiscordName, a.set.DiscordPic
	a.mu.Unlock()
	if !on || c == nil || name == "" {
		return
	}
	given := true
	heard := func(what string, err error) {
		if err == nil {
			return
		}
		log.Printf("solo: %s from Discord: %v", what, err)
		if refused := (*core.APIError)(nil); !errors.As(err, &refused) {
			given = false // it did not arrive: again with the next start. What the server refused stays refused.
		}
	}
	heard("name", c.Do("POST", "/api/v2/me", map[string]string{"name": name}, nil))
	if pic != "" {
		if b, err := a.mediaFile(pic); err == nil {
			heard("picture", c.PostFile("/api/v2/me/avatar", b))
		}
	}
	a.mu.Lock()
	if given && a.set.DiscordName == name && a.set.DiscordPic == pic { // no other sign-in meanwhile
		a.set.SoloDiscord = true
		a.save()
	}
	a.me = nil // the next round fetches the profile with the new name
	a.mu.Unlock()
	a.nudge()
	a.bump()
}

// stopSolo ends solo mode; the local data stays, so it can be resumed later.
func (a *app) stopSolo() { a.soloOff(false) }

// soloOff ends solo mode. keepServer: the address and the sign-in in the settings are a crew server's already and
// stay; otherwise they are the solo server's and go with it.
func (a *app) soloOff(keepServer bool) {
	a.mu.Lock()
	srv := a.solo
	a.solo = nil
	a.set.Solo, a.me = false, nil
	if !keepServer {
		a.set.Server, a.set.Token = "", ""
	}
	a.save()
	a.mu.Unlock()
	if srv != nil {
		srv.Stop()
		perfNote(srv.PID(), "")
	}
}

// soloGivesWay ends solo mode when the player moves on to a crew: one made or joined without a server, or a crew
// server's address entered. Solo stayed on beside the crew before: the side bar and the crew page went on showing
// solo, nobody could be invited, and after the next start the app was back on its solo server, the crew server's
// address and sign-in overwritten (found by the Windows session, 24.12.). The solo data stays where it is; "alone"
// in the assistant takes it up again. Inside the assistant this is undone like its other steps (wizardtx.go: the
// settings noted at its start say solo was on, and it is started again).
func (a *app) soloGivesWay(keepServer bool) {
	a.mu.Lock()
	on := a.set.Solo || a.solo != nil
	a.mu.Unlock()
	if !on {
		return
	}
	log.Printf("solo: ends, the player moves on to a crew")
	a.soloOff(keepServer)
	a.nudge()
}

// handleP2PLeavingSolo is the crew's route without a server (handleP2P) with one addition: a crew made or joined
// ends solo mode.
func (a *app) handleP2PLeavingSolo(w http.ResponseWriter, r *http.Request) any {
	out := a.handleP2P(w, r)
	if act := r.PathValue("action"); act == "create" || act == "join" {
		if m, failed := out.(map[string]string); !failed || m["error"] == "" {
			a.soloGivesWay(false)
		}
	}
	return out
}

// resumeSolo starts the local server at app start if solo mode was on.
func (a *app) resumeSolo() {
	a.mu.Lock()
	on := a.set.Solo
	a.mu.Unlock()
	if !on {
		return
	}
	if err := a.startSolo(); err != nil {
		log.Printf("solo: %v", err)
		a.mu.Lock()
		a.lastErr = "solo.start"
		a.mu.Unlock()
	}
}

func (a *app) handleSolo(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		On   bool   `json:"on"`
		Name string `json:"name"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	if !in.On {
		a.stopSolo()
		return map[string]bool{"ok": true}
	}
	a.mu.Lock()
	a.set.SoloName = in.Name
	a.mu.Unlock()
	go func() {
		if err := a.startSolo(); err != nil {
			log.Printf("solo: %v", err)
			a.mu.Lock()
			a.lastErr = "solo.start"
			a.mu.Unlock()
		}
	}()
	return map[string]bool{"ok": true}
}
