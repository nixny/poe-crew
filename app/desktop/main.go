// Crew desktop app, version 2 (prototype, Windows first).
//
// The app's own screens are a small local web page that this program serves on 127.0.0.1 (ui.go, web/).
// For now it opens in the default browser; the planned WebView2 window (decision B) will show the very same page,
// so nothing has to be built twice. Deliberately without styling, like the dashboard: functions first, design later.
//
// What it does today:
//   - first-start wizard: server address, Discord login (with the code fallback), crew status
//   - settings: overlay & sounds on/off (decision A), update mode, update channel, language
//   - heartbeat every 5 minutes with "game running", which keeps the crew from being cleaned up
//
// Not yet: game-log reader, overlay, sounds, signed self-update.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/server"
)

// version is set by the release build: -ldflags "-X main.version=2.0.1".
var version = "2.0.0-dev"

func main() {
	// "--server" runs the crew server built into the app (solo mode, or hosting on one's own PC) instead of the app.
	if len(os.Args) > 1 && os.Args[1] == "--server" {
		os.Args = append(os.Args[:1], os.Args[2:]...)
		server.Main()
		return
	}
	showVersion := flag.Bool("version", false, "print the version and exit")
	noBrowser := flag.Bool("no-browser", false, "do not open the app page (for tests)")
	inTray := flag.Bool("tray", false, "start in the notification area without opening the window (autostart)")
	settingsFile := flag.String("settings", "", "settings file (default: user config folder)")
	uninstall := flag.Bool("uninstall", false, "open the app with its question whether to uninstall (Windows' list of apps)")
	webwin := flag.String("webwin", "", "internal: run as the \"app\", \"dash\" or \"overlay\" window process")
	winURL := flag.String("url", "", "internal: page for -webwin")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	path := *settingsFile
	if path == "" {
		p, err := usualSettings()
		if err != nil {
			log.Fatalf("settings: %v", err)
		}
		path = p
	}
	if *webwin != "" { // child process: one WebView2 window (webwin_windows.go)
		logToFile(filepath.Join(filepath.Dir(path), "window-"+*webwin+".log"))
		if err := runWebWindow(*webwin, *winURL, filepath.Join(filepath.Dir(path), "webview2")); err != nil {
			log.Printf("%s window: %v", *webwin, err)
			os.Exit(1)
		}
		return
	}
	logFile := filepath.Join(filepath.Dir(path), "app.log")
	startedToUninstall = *uninstall
	if !*noBrowser && !*inTray && !*uninstall && installsItself(version, path) {
		olderQuit(version, path)
	}
	if !singleInstance(path) {
		logAppend(logFile) // the running app's: nothing of it is put aside
		log.Printf("already running: asked it to show its window")
		return
	}
	logToFile(logFile)
	set, err := core.LoadSettings(path)
	broken := errors.Is(err, core.ErrSettingsBroken)
	if err != nil && !broken {
		log.Fatalf("settings: %v", err)
	}

	a := &app{settingsPath: path, set: set, version: version, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	a.gate.wake = make(chan struct{}, 1)
	a.updateLook = make(chan struct{}, 1)
	a.cards.onPush = a.bump
	if broken { // the crew without a server lives in its own folder: pick it up again
		log.Printf("settings: %v (kept as settings.json.broken)", err)
		a.lastErr = "settings.reset"
		_, storePath, _ := a.p2pPaths()
		if _, err := os.Stat(storePath); err == nil {
			a.set.P2P = true
		}
		a.save()
	}
	a.uninstallAsked = *uninstall
	if !*noBrowser {
		a.installAtStart() // Windows: the download puts itself in its place (install.go)
	}
	a.updateAtStart() // decision B: updates are installed when the app starts, never during the game
	// Before the page is there and anything is resumed: an assistant left in the middle creates nothing. The window that
	// came up first went on with the assistant, and its sign-in was taken back behind it.
	a.wizardRecover()
	url, err := a.startUI()
	if err != nil {
		log.Fatalf("ui: %v", err)
	}
	a.guard().Started()                 // this version works; forget the failed-start counter
	page, _, _ := strings.Cut(url, "#") // the part after # is the page's key: it stays out of the log
	log.Printf("Crew %s – app page: %s", version, page)
	a.pageURL = url
	go a.runTray()
	if !*noBrowser && !*inTray {
		a.showAppWindow(url)
	}
	go a.overlayLoop(a.overlayURL())
	go a.feedLoop()
	go a.mirrorLoop()
	go a.resumeSolo()
	go a.resumeP2P()
	go a.netLoop() // the built-in Tailscale to a tailnet-only server and the overlay window: only while awake (live.go)
	go a.heartbeatLoop()
	go a.updateLoop()
	go a.eventLoop()
	go a.craftFront() // the crafting key is Crew's only while the game is in front (craftkey.go)
	go a.statusLoop() // the status in Discord, off unless the player switches it on (status.go)
	a.mainLoop()      // runs until the user quits: the window closes without the tray icon, or "Quit" in its menu
}

// heartbeatLoop looks every 15 seconds whether the game runs (the one look everything else goes by, live.go) and
// reports that and whether the player is away (AFK, as in version 1): to a crew server every 5 minutes while the
// app is awake, right away after a login or a waking (a.wake), and within 15 seconds when either changes; to a crew
// without a server as an event when away changes. At rest nothing is reported. Errors are kept for the app page.
func (a *app) heartbeatLoop() {
	const step = 15 * time.Second // AFK shows within AFKAfter + 15 s
	var sent, looked time.Time
	var afk core.AFK // version 1's rules: game in front, controller, the whole pause
	playing, away := false, false
	lastPlaying, lastAway, crewAway := false, false, false
	for {
		// The look and what it counts happen once per step. A waking in between (a login, the app leaving its
		// rest) only reports: it must not count another 15 seconds of play.
		if time.Since(looked) >= step {
			looked = time.Now()
			playing, _ = a.lookForGame()
			away = false
			if playing {
				now := time.Now()
				var add time.Duration
				kbm, pad := afk.KBM, afk.Pad
				away, add = afk.Step(now, step)
				counting := a.setupDone() // before the assistant is done nothing counts (counters.go)
				a.mu.Lock()
				if add > 0 && a.tracker != nil { // time away in a map is not map time
					a.tracker.AFK(now.Add(-add), now)
				}
				if counting {
					a.playTimes(step, away, add, afk.KBM-kbm, afk.Pad-pad, afk.Max)
				}
				a.mu.Unlock()
			} else {
				afk.Closed() // the next start begins as active
			}
			// A crew without a server has no heartbeat: there the change itself is an event (signed and sent to
			// everyone, so only on a change; the game ending counts as back). Without such a crew p2pEvent does nothing.
			if away != crewAway && a.setupDone() { // nothing goes to the crew before the assistant is finished
				crewAway = away
				v := int64(0)
				if away {
					v = 1
				}
				a.p2pEvent(&core.LogEvent{Kind: "afk", Value: v})
			}
		}
		if !a.online() {
			sent = time.Time{} // at rest nothing is reported; the next waking reports at once
		} else if c := a.dashClient(); c != nil {
			if time.Since(sent) >= 5*time.Minute || playing != lastPlaying || away != lastAway {
				err := c.Heartbeat(playing, away)
				sent, lastPlaying, lastAway = time.Now(), playing, away
				a.mu.Lock()
				a.playing = playing
				if a.lastBeat.IsZero() { // the first one makes "no connection" on the overview "connected"
					a.bump()
				}
				a.lastBeat = time.Now()
				if a.serverSaid(c, err) && err == core.ErrAuth {
					a.meAt = time.Time{} // the session ran out: the profile is asked for at once, and that forgets the token (fetchMe)
				}
				a.mu.Unlock()
			}
		}
		select {
		case <-time.After(max(step-time.Since(looked), 0)):
		case <-a.wake: // a login or a waking: report at once, unless this very look just did
			if time.Since(sent) > 5*time.Second {
				sent = time.Time{}
			}
		}
	}
}

// openBrowser opens a URL in the user's default browser (a variable for the tests).
var openBrowser = func(u string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		return exec.Command("open", u).Start()
	default:
		return exec.Command("xdg-open", u).Start()
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	switch err {
	case core.ErrOutdated:
		return "app.outdated"
	case core.ErrAuth:
		return "auth.required"
	}
	if ae, ok := err.(*core.APIError); ok && ae.Code != "" {
		return ae.Code
	}
	return "network"
}

// logToFile writes the log to a file next to the settings as well (the Windows app has no console),
// keeping it small: a log over 1 MB starts fresh. The one before stays beside it: what a crash wrote is at its very end,
// and was gone with the next start.
func logToFile(p string) {
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		os.Rename(p, p+".old")
	}
	logAppend(p)
}

func logAppend(p string) {
	os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	// The file first: a Windows GUI program has no usable standard error, and MultiWriter stops at the first error.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	// A crash goes there too: it is written past the log, to that standard error nobody sees.
	debug.SetCrashOutput(f, debug.CrashOptions{})
}
