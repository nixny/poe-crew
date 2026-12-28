package main

// Solo mode in the app (decision F): "Play solo" starts the server built into the app (the same program, run with
// --server) locally and logs in. On later starts the app starts the local server again by itself.

import (
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"time"

	"poecrew/app/core"
)

func (a *app) soloDir() string { return filepath.Join(filepath.Dir(a.settingsPath), "solo") }

// startSolo makes sure the local server runs and the app is logged in to it. Safe to call again.
func (a *app) startSolo() error {
	a.mu.Lock()
	if a.solo != nil || a.soloBusy { // it runs, or is just being started
		a.mu.Unlock()
		return nil
	}
	a.soloBusy = true
	name, run := a.set.SoloName, a.soloRun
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
	if a.soloRun != run { // the player went another way while it started: its address and sign-in stay as they are
		a.mu.Unlock()
		srv.Stop()
		perfNote(srv.PID(), "")
		return nil
	}
	a.endLogin() // one that still waited at a crew's server would bring its token here
	a.solo = srv
	go a.soloWatch(srv)
	a.set.Solo, a.set.Server, a.set.Token, a.me = true, srv.URL, tok, nil
	a.serverErrOver()
	a.save()
	a.mu.Unlock()
	a.stopHostTailnet()
	a.mirror().soon() // the address for OBS and the dashboard (mirror.go)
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
	a.soloRun++
	a.set.Solo, a.me = false, nil
	if !keepServer {
		a.set.Server, a.set.Token = "", ""
	}
	a.serverErrOver() // "solo could not start" is no news on another way to play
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
// ends solo mode, and a crew's server is asked for nothing any more.
func (a *app) handleP2PLeavingSolo(w http.ResponseWriter, r *http.Request) any {
	out := a.handleP2P(w, r)
	if act := r.PathValue("action"); act == "create" || act == "join" {
		if m, failed := out.(map[string]string); !failed || m["error"] == "" {
			a.soloGivesWay(false)
			a.serverGivesWay()
		}
	}
	return out
}

// serverGivesWay leaves the crew's server alone once the player has a crew without one: it used to go on being asked,
// its "no connection" or "sign in again" stood over the new crew for good, and the old crew's cards came up beside the
// new one's. The sign-in stays for the way back; until then nobody asks that server (online).
func (a *app) serverGivesWay() {
	a.mu.Lock()
	a.endLogin()
	a.serverErrOver()
	a.me, a.meAt = nil, time.Time{} // asked for anew after the way back
	a.mu.Unlock()
	a.bump()
	a.stopHostTailnet()
}

// soloRetry is the first pause before a solo server that did not start is tried again; it doubles up to 5 minutes.
var soloRetry = 15 * time.Second

// resumeSolo starts the local server at app start if solo mode was on. One that does not come up in time (the computer
// is just starting, a virus scanner looks at the program) is tried again: there was no way on but starting the app anew.
func (a *app) resumeSolo() {
	for pause := soloRetry; ; {
		a.mu.Lock()
		want, run := a.set.Solo && a.solo == nil, a.soloRun
		a.mu.Unlock()
		if !want {
			return
		}
		if err := a.startSolo(); err != nil {
			a.soloFailed(err, run)
			time.Sleep(pause)
			pause = min(2*pause, 5*time.Minute)
		} else {
			time.Sleep(100 * time.Millisecond) // it runs, or another start was on its way: look again
		}
	}
}

// soloWatch waits for the solo server's end. One nobody asked for (a crash, a virus scanner, the task manager) starts
// it again: the page went on saying that it runs, beside "no connection to the server".
func (a *app) soloWatch(srv *core.SoloServer) {
	began := time.Now()
	<-srv.Ended()
	a.mu.Lock()
	gone := a.solo == srv
	if gone {
		a.solo = nil
		// One that never lasts is started ever more rarely, up to every 5 minutes.
		if time.Since(began) > 2*time.Minute {
			a.soloWait = 0
		}
		a.soloWait = min(max(2*a.soloWait, time.Second), 5*time.Minute)
		a.bump()
	}
	pause := a.soloWait
	a.mu.Unlock()
	if gone {
		log.Printf("solo: the server ended by itself, starting it again in %v", pause)
		perfNote(srv.PID(), "")
		time.Sleep(pause)
		a.resumeSolo()
	}
}

// soloFailed notes for the page that the solo server did not start, unless the player has gone another way meanwhile.
func (a *app) soloFailed(err error, run int) {
	log.Printf("solo: %v", err)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.soloRun == run {
		a.lastErr = "solo.start"
		a.bump()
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
	if in.Name != "" { // started again without one, the name from before stays
		a.set.SoloName = in.Name
	}
	run := a.soloRun
	a.mu.Unlock()
	go func() {
		if err := a.startSolo(); err != nil {
			a.soloFailed(err, run)
		}
	}()
	return map[string]bool{"ok": true}
}
