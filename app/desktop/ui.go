package main

// The app's local page: a tiny HTTP server on 127.0.0.1 with a random port.
//
// Security: other websites must not be able to drive the app through this port. Two checks:
//   - every API call needs the X-PoeCrew-UI header with a random secret that only the app page knows
//     (it gets it from the URL fragment when the app opens it; fragments are never sent to servers),
//   - the Host header must be exactly 127.0.0.1:<port>, which blocks DNS-rebinding tricks.

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"poecrew/app/core"
	"poecrew/media"
	"poecrew/tailnet"

	"poecrew/triggers"

	"poecrew/gameplay"
)

//go:embed web
var webFS embed.FS

type app struct {
	mu           sync.Mutex
	settingsPath string
	set          *core.Settings
	version      string
	secret       string
	host         string

	pageURL   string     // the app page, to open the window again from the tray icon
	appWin    bool       // the app window is open
	dashWin   *exec.Cmd  // the dashboard window's process while it is open (windows.go showDashWindow)
	dashWinMu sync.Mutex // one opening of the dashboard window at a time
	dashMu    sync.Mutex // one start of the local dashboard at a time (dash.go ensureDash)
	me        *core.Me
	meAt      time.Time // when me was fetched; it is fetched again after a minute (characters change in the dashboard)
	meBusy    bool      // a background refresh of me is running
	playing   bool
	lastBeat  time.Time
	lastErr   string
	endedAt   time.Time // since when the page says that the crew's creator deleted it (serverSaid)
	loggingIn bool
	loginStop context.CancelFunc // stops the Discord login in progress ("Cancel" on the page)
	loginRun  int                // counts the logins: one that was ended does not touch what came after it (endLogin)
	wake      chan struct{}      // nudges the heartbeat loop, e.g. right after logging in

	update      *core.Update // newer version found, or nil
	updateReady string       // version downloaded and verified, installed at the next start
	updateBusy  bool         // a download is running
	// updateLooked: when the app last looked for an update; updateLook makes it look now (lookSoon).
	updateLooked   time.Time
	updateLook     chan struct{}
	uninstallAsked bool      // the page is to ask whether to uninstall (install.go)
	buildsAsked    time.Time // the page is to show where a build is added (tools.go), for the character buildsFor
	buildsFor      string
	buildLook      string // whose build the window "Builds" is to show; buildLooks counts these wishes
	buildLooks     int
	updateDone     int64 // download progress
	updateTotal    int64
	updateErr      string

	p2p        *p2pRun           // crew without a server, when on
	ghost      *p2pRun           // a crew this player deleted, still passing the deletion on (p2pghost.go)
	crewFile   sync.Mutex        // one writing of the crew's copy at a time (p2pSave)
	turn       crewTurn          // one making, joining, moving or ending of that crew at a time (p2pturn.go)
	discord    *discordLogin     // Discord login in progress or just finished (crew without a server)
	tracker    *gameplay.Tracker // acts, map runs and crashes in the player's log (track.go)
	afkMax     int64             // the longest pause so far, in seconds (counters.go)
	afkSent    int64             // the longest pause reported
	menu       overlayMenu       // the overlay menu (Shift+F10), see windows.go
	menuPress  int               // counts the keys pressed in the overlay menu: a held one ends with the next (glance.go holdLevel)
	glanceKeys glanceSteps       // what Enter goes through in the overview (glance.go)
	menuUsed   menuUse           // the overlay's keys tried out in the assistant (windows.go)
	tryUntil   time.Time         // until then they are only tried out
	tryAway    bool              // the player is in another program meanwhile, perhaps writing (keywatch.go)
	keysFree   bool              // the player chooses a key: the app holds none (hotkeys.go)
	keysBack   *time.Timer       // when it takes them again without a word from the page
	keysTold   []string          // keys another program has: said already
	trySet     core.Settings     // what the menu changes meanwhile
	sounds     *soundCache       // crew sounds from the server, for the overlay
	host2      *hostTailnet      // connection to a crew server that is only in the tailnet
	hostMu     sync.Mutex        // one start of that connection at a time (hosttailnet.go startHostTailnet)
	gate       liveGate          // whether the app is needed now or rests (live.go)
	dash       *dashRun          // the crew's dashboard on this PC, while it is open (dash.go)
	mir        *mirror           // the app's copy of the crew's data on its server (mirror.go)
	solo       *core.SoloServer  // running local server in solo mode
	soloBusy   bool
	soloWait   time.Duration // before a solo server that ended by itself is started again (soloWatch)
	soloRun    int           // counts the times solo mode ended: a start still on its way then is not wanted any more

	tools          toolState     // the windows and data of the tools (tools.go)
	cards          *overlayQueue // cards for the overlay page
	stdOff         media.StdOff  // what the crew switched off of what the app brings along (cardEvents); told with the feed
	netw           netWatch      // since when the crew's way over Tailscale is missing (overlaynet.go)
	queueNew       bool          // the queue for the server changed since the settings were written (events.go)
	changes        atomic.Int64  // counts changes the app page shows (crew data, game events, cards); see handleChanges
	perf           perfState     // the page "Performance": its readings since it was opened (perf.go)
	overlayCmd     *exec.Cmd     // the running overlay window process, if any
	overlayStopped bool          // the app closed the overlay itself (new look or size): restart it without a pause

	logFile   string // game log being read, "" if not found yet
	logLooked bool   // the app has looked for the game log once (only then "not found" is worth a warning)
	// The game log read again (logread.go): what the page shows of it, and when it was last tried by itself.
	logAgain      *logReadState
	logAgainTried time.Time
	logSoon       *time.Timer // a reading that waits a moment after the profile's characters changed (logReadSoon)
	lastEvent     string      // kind of the last recognised event, for the status line
	// What the crew was told, for the game's count of deaths (withLogins in events.go): everything the log said since
	// its last "login", nothing skipped or dropped (heardAll); and that "login" was the last of it (loginTold). Whom it
	// was told: the crew without a server, or the owner of the queue.
	heardAll, loginTold bool
	toldRun             *p2pRun
	toldOwner           string
}

// nudge makes the heartbeat loop run now instead of waiting for its timer.
func (a *app) nudge() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// client returns a server client for the current settings, or nil without a server. Must hold a.mu.
func (a *app) client() *core.Client {
	if a.set.Server == "" {
		return nil
	}
	c := core.NewClient(a.set.Server, a.set.Token, a.version)
	if a.host2 != nil && a.tailnetServerLocked() { // the server is only in the tailnet: talk through the built-in Tailscale
		c.HTTP = a.host2.tn.HTTPClient(20 * time.Second)
		c.HTTP.Transport = overTailscale(c.HTTP.Transport)
		c.BrowserBase = dashURL()
	}
	c.HTTP.Transport = counted("server", c.HTTP.Transport) // what goes to the crew's server (netcount.go)
	return c
}

func (a *app) save() {
	if err := a.set.Save(a.settingsPath); err != nil {
		a.lastErr = "settings.save"
		return
	}
	if a.lastErr == "settings.save" { // one held up by a virus scanner, say: this one went through
		a.lastErr = ""
		a.bump()
	}
	a.queueNew = false // the queue for the server is part of the file (events.go)
}

func (a *app) startUI() (string, error) {
	b := make([]byte, 16)
	rand.Read(b)
	a.secret = hex.EncodeToString(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	a.host = "127.0.0.1:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	mux.HandleFunc("GET /api/changes", a.api(a.handleChanges))
	mux.HandleFunc("GET /api/perf", a.api(a.handlePerf))
	mux.HandleFunc("GET /api/state", a.api(a.handleState))
	mux.HandleFunc("POST /api/server", a.api(a.handleServer))
	mux.HandleFunc("POST /api/login", a.api(a.handleLogin))
	mux.HandleFunc("POST /api/login/cancel", a.api(a.handleLoginCancel))
	mux.HandleFunc("POST /api/code", a.api(a.handleCode))
	mux.HandleFunc("POST /api/logout", a.api(a.handleLogout))
	mux.HandleFunc("POST /api/settings", a.api(a.handleSettings))
	mux.HandleFunc("POST /api/open-dashboard", a.api(a.handleOpenDashboard))
	mux.HandleFunc("POST /api/open-tailscale", a.api(a.handleOpenTailscale))
	mux.HandleFunc("POST /api/open-firewall", a.api(func(w http.ResponseWriter, r *http.Request) any {
		if err := openFirewall(); err != nil { // the page offers the button on Windows only
			log.Printf("firewall settings: %v", err)
			return map[string]string{"error": "input.invalid"}
		}
		return map[string]bool{"ok": true}
	}))
	mux.HandleFunc("POST /api/open-support", a.api(func(w http.ResponseWriter, r *http.Request) any {
		openBrowser(supportURL)
		return map[string]bool{"ok": true}
	}))
	mux.HandleFunc("GET /lines/{file}", func(w http.ResponseWriter, r *http.Request) { // the crew lines, per language
		b, err := triggers.Lines.ReadFile("lines/" + r.PathValue("file"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("POST /api/discord/login", a.api(a.handleDiscordLogin))
	mux.HandleFunc("GET /api/log/characters", a.api(a.handleLogCharacters))
	mux.HandleFunc("POST /api/server/characters", a.api(a.handleServerCharacters))
	mux.HandleFunc("POST /api/onboarded", a.api(a.handleOnboarded))
	mux.HandleFunc("POST /api/chars/seen", a.api(a.handleCharSeen))
	mux.HandleFunc("POST /api/reset", a.api(a.handleReset))
	mux.HandleFunc("POST /api/pick-log", a.api(a.handlePickLog))
	mux.HandleFunc("POST /api/log/read", a.api(a.handleLogRead))
	mux.HandleFunc("POST /api/uninstall", a.api(a.handleUninstall))
	mux.HandleFunc("POST /api/app-move", a.api(a.handleAppMove)) // move.go
	// "Report a bug" in the app window (wish from the Mac test, 21.12.): the dashboard's way (report.go), behind the page key.
	mux.HandleFunc("GET /api/report", a.raw(func(w http.ResponseWriter, r *http.Request) { a.dashReportInfo(w) }))
	mux.HandleFunc("POST /api/report", a.raw(a.dashReport))
	mux.HandleFunc("POST /api/wizard/begin", a.api(a.handleWizardBegin))
	mux.HandleFunc("POST /api/wizard/undo", a.api(a.handleWizardUndo))
	mux.HandleFunc("POST /api/wizard/done", a.api(a.handleWizardDone))
	mux.HandleFunc("POST /api/discord/logout", a.api(a.handleDiscordLogout))
	mux.HandleFunc("POST /api/discord/cancel", a.api(a.handleDiscordCancel))
	mux.HandleFunc("POST /api/update/seen", a.api(a.handleUpdateSeen))
	mux.HandleFunc("POST /api/solo", a.api(a.handleSolo))
	mux.HandleFunc("POST /api/p2p/{action}", a.api(a.handleP2PLeavingSolo))
	mux.HandleFunc("GET /api/crew/", a.raw(a.handleCrewBridge)) // the dashboard's crew API for the app page (crewbridge.go)
	mux.HandleFunc("POST /api/crew/", a.raw(a.handleCrewBridge))
	mux.HandleFunc("POST /api/p2p-media", a.api(a.handleP2PMediaUpload))
	mux.HandleFunc("POST /api/media/probe", a.api(a.handleSongProbe)) // songcut.go
	mux.HandleFunc("POST /api/media/cut", a.raw(a.handleSongCut))
	mux.HandleFunc("POST /api/giphy/id", a.api(a.handleGiphyID))                        // giphylink.go
	mux.HandleFunc("GET /api/std", a.raw(func(w http.ResponseWriter, r *http.Request) { // the starter pack's list for the media page; its files lie under /std/
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(media.StdJSON)
	}))
	mux.HandleFunc("GET /api/p2p-blob/{sum}", a.handleP2PBlob)
	mux.HandleFunc("GET /api/overlay/events", a.api(a.handleOverlayEvents))
	mux.HandleFunc("GET /api/overlay/menu", a.api(a.handleOverlayMenu))
	mux.HandleFunc("POST /api/overlay/keys", a.api(a.handleKeysFree))
	mux.HandleFunc("POST /api/overlay/test", a.api(a.handleOverlayTest))
	mux.HandleFunc("POST /api/webview2/install", a.api(a.handleWebView2Install))
	mux.HandleFunc("POST /api/update/download", a.api(a.handleUpdateDownload))
	mux.HandleFunc("POST /api/install/seen", a.api(a.handleInstallSeen))
	mux.HandleFunc("POST /api/uninstall/asked", a.api(a.handleUninstallAsked))
	mux.HandleFunc("POST /api/update/look", a.api(a.handleUpdateLook))
	mux.HandleFunc("POST /api/obs-links", a.api(a.handleObsKeep))
	a.toolRoutes(mux) // tools.go
	srv := &http.Server{Handler: a.hostCheck(mux), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	return "http://" + a.host + "/#" + a.secret, nil
}

// overlayURL is the overlay page with the page secret.
func (a *app) overlayURL() string { return "http://" + a.host + "/overlay.html#" + a.secret }

// hostCheck refuses requests that were not addressed to 127.0.0.1:<port> (DNS rebinding).
func (a *app) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Pictures from Giphy: a crew may keep GIFs there by their id, and every app fetches them from Giphy itself
		// (nixny, 27.12.: "wie in 1.0"; giphylink.go). The page fetches them rather than naming them as a picture's
		// address: for a GIF that is gone Giphy answers 404 with a picture of its own, which would be shown.
		// Pictures from Discord: a crew server names the Discord picture of a member who has none of their own by
		// its address there (server/crew.go, avatarURL), as its dashboard shows it. Nothing else comes from outside.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' https://media.giphy.com; media-src 'self' blob:; img-src 'self' blob: data: https://cdn.discordapp.com; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// api checks the page secret and runs the handler with the app locked.
func (a *app) api(h func(w http.ResponseWriter, r *http.Request) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-PoeCrew-UI") != a.secret {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		out := h(w, r)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(out)
	}
}

// raw is api for handlers that write their own answer.
func (a *app) raw(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-PoeCrew-UI") != a.secret {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func readBody(r *http.Request, v any) bool {
	return json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(v) == nil
}

// withoutFellows is the player's profile for the page, without the found characters that belong to somebody else.
func withoutFellows(me *core.Me) *core.Me {
	if me == nil || !slices.ContainsFunc(me.Suggested, func(c core.Found) bool { return isFellow(c.Name) }) {
		return me
	}
	out := *me
	out.Suggested = slices.DeleteFunc(slices.Clone(me.Suggested), func(c core.Found) bool { return isFellow(c.Name) })
	return &out
}

// asks tells whether c is still the app's client: the same server and sign-in as in the settings. What was asked before
// a sign-out, a new sign-in or a change of server is answered after it, and that answer is about nobody any more.
// a.mu is held.
func (a *app) asks(c *core.Client) bool {
	return c.Token == a.set.Token && c.Server == strings.TrimRight(a.set.Server, "/")
}

// serverSaid keeps for the page how the last question to the crew's server went, and tells the page when that changed.
// "No connection" used to stand there for up to two minutes after the server was back: the profile that came was the
// same as before, so nobody told the page. An answer the app does not wait for any more counts for nothing (asks): then
// it returns false. a.mu is held.
func (a *app) serverSaid(c *core.Client, err error) bool {
	if !a.asks(c) {
		return false
	}
	// That the crew's creator deleted it is said for a minute: beside it an old sign-in rests, and its server's first
	// answer wiped the message before the page had seen it.
	if a.lastErr != "p2p.crew_ended" {
		a.endedAt = time.Time{}
	} else if a.endedAt.IsZero() {
		a.endedAt = time.Now()
	}
	if e := errText(err); e != a.lastErr && time.Since(a.endedAt) > time.Minute {
		a.lastErr = e
		a.bump()
	}
	return true
}

// serverErrOver takes a problem with the crew's server, the sign-in there or solo off the page: the player has signed
// out, moved on, or the server has just answered. Nobody else did: signed out, the app asks no server any more, and
// "no connection" stood there until the app was started anew. What is not about a server stays. a.mu is held.
func (a *app) serverErrOver() {
	if a.lastErr == "" || strings.HasPrefix(a.lastErr, "p2p.") || strings.HasPrefix(a.lastErr, "settings.") {
		return
	}
	a.lastErr = ""
	a.bump()
}

// infoErr is why a server did not say what it offers: this app may be too old for it, which no other address cures.
func infoErr(err error) map[string]string {
	if err == core.ErrOutdated {
		return map[string]string{"error": "app.outdated"}
	}
	return map[string]string{"error": "server.unreachable"}
}

// fetchMe asks the server for the player's profile and tells whether it differs from the one before. A failed
// refresh keeps the profile shown so far.
func (a *app) fetchMe(c *core.Client) (changed bool) {
	me, err := c.Me()
	if err != nil && err != core.ErrAuth {
		a.mu.Lock()
		none := a.me == nil && a.asks(c)
		a.mu.Unlock()
		if none { // just started and the server is out of reach: the profile kept from last time
			me = a.keptMe(c)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.meBusy = false
	if !a.serverSaid(c, err) {
		return false
	}
	if err == nil || a.me == nil {
		was, _ := json.Marshal(a.me)
		now, _ := json.Marshal(me)
		changed = !bytes.Equal(was, now)
		a.me = me
	}
	a.meAt = time.Now()
	if err == core.ErrAuth { // session ran out: forget the token, the wizard asks to log in again
		a.set.Token, a.me = "", nil
		a.save()
		changed = true
	}
	return changed
}

// keptMe is the player's profile from the copy the local dashboard keeps (mirror.go), nil if there is none. Only for
// an app that starts while its server is out of reach: it knew no profile then, and the pages said "you are in no
// crew yet" above the members of that crew (found by the Mac session, 24.12.). The server's next answer replaces it.
func (a *app) keptMe(c *core.Client) *core.Me {
	m := a.mirror()
	m.use(mirrorOwner(c.Server, c.Token))
	it := m.get("/api/v2/me")
	if it == nil || it.Status >= 300 {
		return nil
	}
	var me core.Me
	if json.Unmarshal(it.Body, &me) != nil || me.ID == "" {
		return nil
	}
	return &me
}

// liveMe: the local dashboard just fetched the profile from the server (a page asked for it, or the kept copy was
// refreshed). That answer is the app's profile too, without asking a second time: someone removed from their crew
// read "Mitglied" on the crew page for a minute while its list already said there was no crew (found by the Mac
// session, 23.12.). Only an answer that came from the server right now: a kept one may be older than what the app
// has, and taking it brought the role from before a hand-over back (also found by the Mac session). And only for the
// account the app has a profile of: with a server or solo; a crew without a server keeps none.
func (a *app) liveMe(body []byte) {
	var me core.Me
	if json.Unmarshal(body, &me) != nil || me.ID == "" {
		return
	}
	a.mu.Lock()
	changed := false
	if c := a.client(); c != nil && c.Token != "" && a.me != nil && a.me.ID == me.ID {
		was, _ := json.Marshal(a.me)
		now, _ := json.Marshal(&me)
		if changed = !bytes.Equal(was, now); changed {
			a.me = &me
		}
		a.meAt = time.Now()
	}
	a.mu.Unlock()
	if changed {
		a.bump()
	}
}

// overlayLookView is the overlay settings for the app page.
func (a *app) overlayLookView() map[string]any {
	s := a.set
	corner, size, opacity, volume := s.OverlayLook()
	scope := s.SoundScope
	if scope == "" {
		scope = "all"
	}
	whose := map[string]string{} // by occasion and by kind of sound: all, me, others or off
	for _, k := range slices.Concat(core.SoundEvents, core.SoundKinds) {
		whose[k] = s.SoundWhose(k)
	}
	return map[string]any{"corner": corner, "size": size, "opacity": opacity, "volume": volume, "ui_volume": s.ClickVolume(), "muted": s.OverlayMuted, "hidden": s.OverlayHidden,
		"keys": a.hotkeysNow(), "scope": scope, "for": whose}
}

// meRetry is how long after a failed question to the server the page's next look asks again.
const meRetry = 10 * time.Second

// handleState is everything the app page shows. The token itself never leaves the app.
func (a *app) handleState(w http.ResponseWriter, r *http.Request) any {
	// The profile is fetched outside the lock (a network call): the first time right here, later once a minute in
	// the background, so a server that does not answer never holds up the page.
	// An open window alone asks the server for nothing (live.go): the profile is refreshed only while the app is
	// awake anyway. Without any profile the page has nothing to show, so the first one wakes the app; with a
	// tailnet-only server it comes once the built-in Tailscale is up (the page is told then and asks again).
	awake, ready := a.awake(), a.serverReady()
	a.mu.Lock()
	c := a.client()
	in := c != nil && c.Token != "" && !a.set.P2P // in a crew without a server an old sign-in rests (online)
	first := in && a.me == nil
	every := time.Minute
	if a.lastErr != "" { // the page says that something is wrong: look sooner whether it is over
		every = meRetry
	}
	stale := in && !first && !a.meBusy && awake && ready && time.Since(a.meAt) > every
	a.meBusy = a.meBusy || stale
	a.mu.Unlock()
	if first {
		a.gate.seen(&a.gate.asked)
		if ready {
			a.fetchMe(c)
		}
	} else if stale {
		// Fetched beside the answer; when it brought something new the page is told, or it would show the old
		// profile until its next look half a minute later (found by the Mac session, 23.12.: a crew renamed by
		// someone else, the open crew page still old after a minute).
		go func() {
			if a.fetchMe(c) {
				a.bump()
			}
		}()
	}
	playing, known := a.gameNow()
	p2pState := a.p2pState()
	_, noBegin := os.Stat(a.wizardBeginPath())
	wizardOpen := noBegin == nil
	a.mu.Lock()
	defer a.mu.Unlock()
	beat := ""
	if !a.lastBeat.IsZero() {
		beat = a.lastBeat.Format(time.RFC3339)
	}
	// "The crew could not start" holds only while a crew is switched on and does not run. After leaving that crew, or
	// once a crew runs again, the note stayed on the overview until the app was started anew (found by the Mac session).
	if (a.lastErr == "p2p.start" || a.lastErr == "p2p.outdated") && (!a.set.P2P || a.p2p != nil) {
		a.lastErr = ""
	}
	// The same for a reading of the game's log that found no crew (or no answer about it), once there is one.
	if l := a.logAgain; l != nil && !l.Busy && l.noCrew && (a.p2p != nil || a.me != nil && a.me.Crew != nil) {
		a.logAgain = nil
	}
	return map[string]any{
		"version":         a.version,
		"server":          a.set.Server,
		"logged_in":       a.set.Token != "",
		"logging_in":      a.loggingIn,
		"me":              withoutFellows(a.me),
		"game":            map[string]bool{"running": playing, "known": known},
		"resting":         !awake, // nothing is connected until the game starts (live.go)
		"last_beat":       beat,
		"error":           a.lastErr,
		"p2p":             p2pState,
		"p2p_name":        a.set.P2PName, // the player's name in a crew without a server, also while that crew does not run
		"discord":         a.discordView(),
		"solo":            map[string]any{"on": a.set.Solo, "running": a.solo != nil, "busy": a.soloBusy},
		"log_file":        a.logFile,
		"log_looked":      a.logLooked,
		"log_read":        a.logAgain,
		"log_path":        a.set.LogPath,
		"last_event":      a.lastEvent,
		"overlay":         a.set.Overlay,
		"watcher":         a.set.Watcher,
		"char_seen":       a.set.CharSeen, // notices of found characters the player closed (handleCharSeen)
		"overlay_style":   a.set.OverlayStyle,
		"overlay_look":    a.overlayLookView(),
		"any_time":        a.set.OverlayAnyTime,
		"discord_status":  a.set.DiscordStatus, // status.go
		"copy_card":       !a.set.CopyCardOff,  // itemcopy.go
		"welcome_seen":    a.set.WelcomeSeen,
		"support":         supportURL != "", // the developer's Discord invitation (report.go)
		"last_char":       a.set.LastChar,
		"installed_from":  a.set.InstalledFrom, // the download, which can be deleted now (install.go)
		"uninstall_asked": a.uninstallAsked,
		"builds_asked":    a.wantsBuilds(),
		"builds_for":      a.buildsFor,
		"dash_url":        dashURL(),     // the local dashboard (OBS on this PC opens its page there)
		"obs_links":       a.set.ObsKept, // the links made here, to copy them again (dashobs.go)
		"tray":            trayRunning(),
		"quit_on_close":   a.set.QuitOnClose,
		"ui_sound":        !a.set.UISoundOff, // the app's click sounds and trackpad pulses (web/klick.js)
		"ui_haptic":       !a.set.UIHapticOff,
		"autostart":       autostartAvailable() && a.set.Autostart,
		"autostart_ok":    autostartAvailable(),
		"webview2":        webView2Version(),
		"self_update":     assetName() != "",
		"app_copy":        appCopy(),  // macOS runs a read-only copy: no updates until the player moves the app
		"app_loose":       appLoose(), // it works, but lies in "downloads" or on the "desktop"
		"update_mode":     a.set.UpdateMode,
		"lang":            a.set.Lang,
		"items":           a.itemLangNow(), // the language of the names from the game
		"onboarded":       a.set.Onboarded,
		"wizard_open":     wizardOpen, // the assistant was begun and not finished: nothing is live until it is (wizardtx.go)
		"platform":        runtime.GOOS,
		"update": map[string]any{
			"available":    updateVersion(a.update),
			"ready":        a.updateReady,
			"busy":         a.updateBusy,
			"done":         a.updateDone,
			"total":        a.updateTotal,
			"error":        a.updateErr,
			"just_updated": a.set.JustUpdated,
		},
	}
}

// handleServer checks an entered address really is a Crew server, then keeps it.
func (a *app) handleServer(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Server  string `json:"server"`
		Consent bool   `json:"consent"` // access code: the player confirmed switching on the built-in Tailscale
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	if tailnet.IsServerAccess(in.Server) { // an operator's access code for a server that is only in the tailnet
		if !in.Consent {
			return map[string]string{"error": "tailnet.consent"}
		}
		if _, err := tailnet.DecodeServerAccess(in.Server); err != nil {
			return map[string]string{"error": "server.access_bad"}
		}
		if err := a.useAccessCode(in.Server); err != nil {
			log.Printf("access code: %v", err)
			if tailnet.IsKeyRefused(err) {
				return map[string]string{"error": "server.access_expired"}
			}
			return map[string]string{"error": "server.tailnet"}
		}
		a.soloGivesWay(true) // the settings hold a crew server's address now (solo.go)
		a.mu.Lock()
		c := a.client()
		a.mu.Unlock()
		if c == nil { // "Back" in the assistant while the built-in Tailscale was still connecting
			return map[string]string{"error": "server.missing"}
		}
		info, err := c.Info()
		if err != nil {
			return infoErr(err)
		}
		return map[string]any{"ok": true, "discord": info.Discord}
	}
	u := strings.TrimRight(strings.TrimSpace(in.Server), "/")
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		u = "https://" + u
	}
	if pu, err := url.Parse(u); err != nil || pu.Host == "" || strings.ContainsAny(u, " \t\"<>") {
		return map[string]string{"error": "server.address_bad"}
	}
	c := core.NewClient(u, "", a.version)
	a.mu.Lock()
	known := a.set.Server == u
	a.mu.Unlock()
	if known {
		// The address of a server that is only in the tailnet stands in the field once its access code was taken. It
		// has to be asked the way the app talks to it: past the built-in Tailscale nothing answers there, and a second
		// try to sign in, or the code from the browser, ended in "no crew server answers at this address".
		a.wakeForPage()
		a.mu.Lock()
		if own := a.client(); own != nil {
			own.Token = "" // what a server offers it says to everybody, also after the sign-in ran out
			c = own
		}
		a.mu.Unlock()
	}
	info, err := c.Info()
	if err != nil {
		return infoErr(err)
	}
	a.mu.Lock()
	other := a.set.Server != u
	if other { // another server: the old login does not apply there
		a.endLogin() // nor does one that still waits: its token would be the old server's
		a.set.Token, a.me = "", nil
		// Nor does the way through the old server's tailnet: with it left open the sign-in went through the app's own
		// address, where the new server's cookie was lost, and never came back.
		a.set.ServerTSKey, a.set.ServerTSControl = "", ""
	}
	a.set.Server = u
	a.serverErrOver()
	a.save()
	a.mu.Unlock()
	if other {
		a.stopHostTailnet()
		a.hostTailnetAside()
		a.hostTailnetDone()
		a.soloGivesWay(true) // not the solo server's address: a crew's server now (solo.go)
	}
	return map[string]any{"ok": true, "discord": info.Discord}
}

// loginWait is how long a login waits for the browser. The tests make it short.
var loginWait = 5 * time.Minute

// endLogin ends the login that waits for the browser, if there is one; the app is locked. The page stops waiting at
// once, and whatever the ended login still brings is not taken any more: it may run on for a moment, and by then the
// player can be signed in another way or have started a new one.
func (a *app) endLogin() {
	if a.loginStop != nil {
		a.loginStop()
	}
	a.loggingIn, a.loginStop = false, nil
	a.loginRun++
}

// handleLogin starts the Discord flow in the background; the page polls /api/state until it is done.
func (a *app) handleLogin(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	a.mu.Lock()
	c := a.client()
	if c == nil {
		a.mu.Unlock()
		return map[string]string{"error": "server.missing"}
	}
	if a.loggingIn { // asked twice: it waits already, and the page shows that
		a.mu.Unlock()
		return map[string]bool{"ok": true}
	}
	a.loggingIn = true
	a.loginRun++
	run := a.loginRun
	if strings.HasPrefix(a.lastErr, "auth.") {
		a.lastErr = "" // what the sign-in before ended with is not this one's news ("Cancel" here would show it again)
	}
	a.mu.Unlock()
	// A server without Discord would only show an error page in the browser while the app waits:
	// ask first and say so at once.
	if info, err := c.Info(); err != nil || !info.Discord {
		a.mu.Lock()
		if a.loginRun == run {
			a.loggingIn = false
		}
		a.mu.Unlock()
		if err != nil {
			return infoErr(err)
		}
		return map[string]string{"error": "login.no_discord"}
	}
	if c.BrowserBase != "" { // a tailnet-only server: Discord comes back through the dashboard's address (dash.go)
		if err := a.ensureDash(); err != nil {
			log.Printf("dashboard: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), loginWait)
	a.mu.Lock()
	if a.loginRun != run { // ended while the server was asked: no browser any more
		a.mu.Unlock()
		cancel()
		return map[string]bool{"ok": true}
	}
	a.loginStop = cancel
	a.serverErrOver() // the server has just answered
	lang := a.set.Lang
	a.mu.Unlock()
	// The browser gets the same page as after the login without a server, in the app's language (Design, 26.12.).
	c.LoginPage = func(w http.ResponseWriter, ok bool) { discordPage(w, lang, ok, "") }
	go func() {
		defer cancel()
		tok, err := c.LoginWithDiscord(ctx, openBrowser)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.loginRun != run { // "Cancel", or signed in with the code from the browser: not an error (endLogin)
			if err == nil {
				go c.Logout() // came through all the same: nobody uses this session
			}
			return
		}
		a.loggingIn, a.loginStop = false, nil
		a.lastErr = errText(err)
		if err != nil && ctx.Err() != nil { // the time is up; a server that does not answer keeps its own error
			a.lastErr = "auth.expired" // nobody confirmed it in the browser; the server is there (found by the Mac session, 28.12.)
		}
		if err == nil {
			a.set.Token, a.me = tok, nil
			a.save()
			a.gate.seen(&a.gate.asked) // logged in: the profile and the first report follow (live.go)
			a.nudge()
		}
	}()
	return map[string]bool{"ok": true}
}

// handleLoginCancel stops a Discord login that is still waiting for the browser.
func (a *app) handleLoginCancel(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	a.endLogin()
	a.mu.Unlock()
	return map[string]bool{"ok": true}
}

// handleCode is the fallback when the browser could not hand the login back: the user types the shown code.
func (a *app) handleCode(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	var in struct {
		Code string `json:"code"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	a.mu.Lock()
	c := a.client()
	a.mu.Unlock()
	if c == nil {
		return map[string]string{"error": "server.missing"}
	}
	tok, err := c.ExchangeCode(in.Code)
	if err != nil {
		return map[string]string{"error": errText(err)}
	}
	a.mu.Lock()
	if strings.TrimRight(a.set.Server, "/") != c.Server { // another one was set while this one was asked
		a.mu.Unlock()
		go c.Logout()
		return map[string]string{"error": "auth.cancelled"}
	}
	a.endLogin() // it still waited for the browser: at its end it said "no connection" to a player who was signed in (Mac session, 28.12.)
	a.set.Token, a.me = tok, nil
	a.serverErrOver()
	a.save()
	a.mu.Unlock()
	a.nudge()
	return map[string]bool{"ok": true}
}

func (a *app) handleLogout(w http.ResponseWriter, r *http.Request) any {
	a.wakeForPage()
	a.mu.Lock()
	c := a.client()
	a.endLogin()
	a.set.Token, a.me = "", nil
	a.serverErrOver()
	a.save()
	a.mu.Unlock()
	a.bump() // a server that does not answer takes its time to hear of it; the page need not wait for that
	if c != nil && c.Token != "" {
		c.Logout()
	}
	return map[string]bool{"ok": true}
}

func (a *app) handleSettings(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Overlay      *bool             `json:"overlay"`
		Watcher      *bool             `json:"watcher"`
		UpdateMode   *string           `json:"update_mode"`
		Lang         *string           `json:"lang"`
		LogPath      *string           `json:"log_path"`
		OverlayStyle *int              `json:"overlay_style"`
		Corner       *string           `json:"overlay_corner"`
		Size         *int              `json:"overlay_size"`
		Opacity      *int              `json:"overlay_opacity"`
		Volume       *int              `json:"overlay_volume"`
		Muted        *bool             `json:"overlay_muted"`
		Hidden       *bool             `json:"overlay_hidden"`
		SoundScope   *string           `json:"sound_scope"`   // all, me or others
		SoundOff     map[string]bool   `json:"sound_off"`     // kind of sound → switched off (only the kinds named change)
		SoundFor     map[string]string `json:"sound_for"`     // occasion or kind of sound → all, me, others or off (only those named change)
		Reset        bool              `json:"overlay_reset"` // all overlay settings back to the defaults
		Hotkeys      map[string]string `json:"hotkeys"`
		AnyTime      *bool             `json:"overlay_any_time"`
		QuitOnClose  *bool             `json:"quit_on_close"`
		UISound      *bool             `json:"ui_sound"`
		UIHaptic     *bool             `json:"ui_haptic"`
		UIVolume     *int              `json:"ui_sound_volume"`
		Autostart    *bool             `json:"autostart"`
		WelcomeSeen  *bool             `json:"welcome_seen"`
		Status       *bool             `json:"discord_status"`
		CopyCard     *bool             `json:"copy_card"`
		ItemLang     *string           `json:"item_lang"` // of the names from the game: de or en
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.Overlay != nil {
		a.set.Overlay = *in.Overlay
		if !a.set.Overlay {
			go a.stopOverlay()
		}
	}
	if in.Watcher != nil {
		a.set.Watcher = *in.Watcher
	}
	if in.OverlayStyle != nil && *in.OverlayStyle >= 1 && *in.OverlayStyle <= 3 && *in.OverlayStyle != a.set.OverlayStyle {
		a.set.OverlayStyle = *in.OverlayStyle
		go a.overlayAnew() // the watchdog restarts it with the new variant
	}
	// Overlay look: the page follows at once; a new side or size moves the window (the watchdog restarts it).
	oldCorner, oldSize, _, _ := a.set.OverlayLook()
	if in.Reset {
		a.set.OverlayCorner, a.set.OverlaySize, a.set.OverlayOpacity, a.set.OverlayVolume = "", 0, 0, 0
		a.set.OverlayMuted, a.set.OverlayHidden, a.set.UISoundVolume = false, false, 0
		sideLook(a.set)
		a.set.SoundScope, a.set.SoundOff, a.set.SoundFor = "", nil, nil
		if a.set.Hotkeys != nil {
			a.set.Hotkeys = nil
			go hotkeysChanged(a)
		}
	}
	if in.AnyTime != nil {
		a.set.OverlayAnyTime = *in.AnyTime
	}
	if in.WelcomeSeen != nil {
		a.set.WelcomeSeen = *in.WelcomeSeen
	}
	if in.Status != nil {
		a.set.DiscordStatus = *in.Status
	}
	if in.CopyCard != nil {
		a.set.CopyCardOff = !*in.CopyCard
	}
	if in.Hotkeys != nil {
		a.keysDone()
		go hotkeysChanged(a) // reads them once this is through; also with an error: the app holds its keys again
		if err := a.setHotkeys(in.Hotkeys); err != nil {
			return map[string]string{"error": err.Error()}
		}
	}
	if in.Corner != nil {
		a.set.OverlayCorner = *in.Corner
	}
	if in.Size != nil {
		a.set.OverlaySize = min(max(*in.Size, 50), 200)
	}
	if in.Opacity != nil {
		a.set.OverlayOpacity = min(max(*in.Opacity, 30), 100)
	}
	if in.Volume != nil {
		a.set.OverlayVolume = min(max(*in.Volume, 1), 100)
	}
	if in.UIVolume != nil {
		a.set.UISoundVolume = min(max(*in.UIVolume, 1), 100)
	}
	if in.Muted != nil {
		a.set.OverlayMuted = *in.Muted
	}
	if in.Hidden != nil {
		a.set.OverlayHidden = *in.Hidden
	}
	if in.SoundScope != nil && slices.Contains([]string{"all", "me", "others"}, *in.SoundScope) {
		a.set.SoundScope = strings.TrimPrefix(*in.SoundScope, "all") // everything is the default and is not written
		a.set.SoundFor, a.set.SoundOff = nil, nil                    // for everything at once: a single choice is over
	}
	for k, off := range in.SoundOff { // the page sends sound_for; this stays for what was made for it before
		if off {
			a.set.SetSoundWhose(k, "off")
		} else {
			a.set.SetSoundWhose(k, "all")
		}
	}
	for k, whose := range in.SoundFor {
		a.set.SetSoundWhose(k, whose)
	}
	if newCorner, newSize, _, _ := a.set.OverlayLook(); newCorner[1] != oldCorner[1] || newSize != oldSize {
		go a.overlayAnew()
	}
	if in.UpdateMode != nil && (*in.UpdateMode == "auto" || *in.UpdateMode == "notify") {
		if u := a.update; u != nil && *in.UpdateMode == "auto" && a.set.UpdateMode != "auto" {
			go a.download(countedClient("other", 5*time.Minute), u) // found already: the next look is hours away
		}
		a.set.UpdateMode = *in.UpdateMode
	}
	if in.Lang != nil && len(*in.Lang) <= 10 {
		a.set.Lang = *in.Lang
	}
	if in.ItemLang != nil && slices.Contains([]string{"de", "en"}, *in.ItemLang) {
		a.set.ItemLang = *in.ItemLang
	}
	if in.QuitOnClose != nil {
		a.set.QuitOnClose = *in.QuitOnClose
	}
	if in.UISound != nil {
		a.set.UISoundOff = !*in.UISound
	}
	if in.UIHaptic != nil {
		a.set.UIHapticOff = !*in.UIHaptic
	}
	if in.Autostart != nil && autostartAvailable() {
		if err := setAutostart(*in.Autostart, a.settingsPath); err != nil {
			log.Printf("autostart: %v", err)
			a.save()
			return map[string]string{"error": "settings.autostart"}
		}
		a.set.Autostart = *in.Autostart
	}
	if in.LogPath != nil && len(*in.LogPath) < 1024 {
		p := strings.Trim(strings.TrimSpace(*in.LogPath), `"`) // "" = find automatically
		if p != "" {
			if st, err := os.Stat(p); err != nil || st.IsDir() { // saved as typed: say at once when it is not there
				return map[string]string{"error": "settings.log_missing"}
			}
		}
		a.set.LogPath = p
		go a.nudge()
	}
	a.save()
	a.bump() // the tools' windows show the language and the keys too
	return map[string]bool{"ok": true}
}

// handleOpenDashboard opens the crew's dashboard (it shows; everything that changes something is in the app).
// soloLang hands the app's language to the solo server's profile before its dashboard opens: that dashboard is the
// solo server's own page and takes its language from the profile. The window's page did this only on some of the
// ways to the dashboard; after an assistant run in German its last step opened the dashboard in English (found
// 22.12.). Here every way passes: the window's button, the assistant, the tray.
func (a *app) soloLang() {
	a.mu.Lock()
	c, lang := a.client(), a.set.Lang
	a.mu.Unlock()
	if c == nil || c.Token == "" {
		return
	}
	if lang == "" {
		lang = "en"
	}
	if err := c.Do("POST", "/api/v2/me", map[string]string{"lang": lang}, nil); err != nil {
		log.Printf("solo dashboard language: %v", err)
	}
}

func (a *app) handleOpenDashboard(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Page string `json:"page"` // optional: one of dashPages, the app window's jumps into the dashboard
	}
	readBody(r, &in)
	if e := a.openDashboard(in.Page); e != "" {
		return map[string]string{"error": e}
	}
	return map[string]bool{"ok": true}
}

// openDashboard shows the dashboard of the crew in use in its window (page: at that page). It returns an error key,
// or "" when the window is on its way. Also behind the overlay menu's row (windows.go menuKey).
func (a *app) openDashboard(page string) string {
	a.mu.Lock()
	server, solo, crew := a.set.Server, a.solo, a.p2p != nil
	a.mu.Unlock()
	if !crew { // a crew without a server needs none: the same dashboard on this PC, from the app's own copy (dashp2p.go)
		if server == "" {
			return "server.missing"
		}
		if solo != nil {
			a.soloLang()
		}
	}
	// Every crew with a server: the dashboard on this PC, only the app talks to the server (dash.go). Playing solo
	// too, although that server is the app's own: opened at the solo server itself, the dashboard knew nothing of
	// the app (its sound switches and volume, its language while open), so it made no click sounds at all (nixny,
	// 23.12.: "im dashboard fehlen auch sounds, generell").
	if err := a.ensureDash(); err != nil {
		log.Printf("dashboard: %v", err)
		return "dash.port"
	}
	a.lookSoon(false)
	a.showDashWindow(a.dashOpenURL(page), page != "")
	return ""
}

// handleOpenTailscale opens one of the Tailscale pages the setup guide needs; the page names only these.
func (a *app) handleOpenTailscale(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Page string `json:"page"`
	}
	u := ""
	if readBody(r, &in) {
		u = tailnet.ConsoleURL[in.Page]
	}
	if u == "" {
		return map[string]string{"error": "input.invalid"}
	}
	openBrowser(u)
	return map[string]bool{"ok": true}
}

func updateVersion(u *core.Update) string {
	if u == nil {
		return ""
	}
	return u.Version
}

// handleUpdateSeen hides the "was updated" notice once the user has read it.
func (a *app) handleUpdateSeen(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.set.JustUpdated = ""
	a.save()
	return map[string]bool{"ok": true}
}

// handleUpdateDownload downloads a found update in "notify" mode, when the user asks for it.
func (a *app) handleUpdateDownload(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	u := a.update
	a.mu.Unlock()
	if u == nil {
		return map[string]string{"error": "update.none"}
	}
	go a.download(countedClient("other", 5*time.Minute), u)
	return map[string]bool{"ok": true}
}

// bump tells the app page that something it shows has changed.
func (a *app) bump() { a.changes.Add(1) }

// handleChanges is what the app page asks every 2 seconds: a counter that grows with every change it shows, so the
// page reloads its state only when there is something new (live, but without reloading everything all the time).
func (a *app) handleChanges(w http.ResponseWriter, r *http.Request) any {
	if r.URL.Query().Get("here") != "" { // the window "Crafting" is in front
		a.cardReady()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]any{"n": a.changes.Load(), "builds": a.wantsBuilds()} // builds: at once, also while a field has the focus
}
