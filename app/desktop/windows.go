package main

// Running the app window and the overlay as child processes (see webwin_windows.go for why), and the overlay's
// event queue that its page reads from this app.

import (
	"cmp"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"poecrew/app/core"
	"poecrew/media"
	"poecrew/triggers"
)

// webviewDataDir is where WebView2 keeps its cache and settings for this app.
func (a *app) webviewDataDir() string { return filepath.Join(filepath.Dir(a.settingsPath), "webview2") }

// startChild starts this program again as a window process. The returned command is running.
func (a *app) startChild(kind, url string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "-webwin", kind, "-url", url, "-settings", a.settingsPath)
	a.mu.Lock()
	style := a.set.OverlayStyle
	corner, size, _, _ := a.set.OverlayLook()
	lang := a.set.Lang
	a.mu.Unlock()
	cmd.Env = append(os.Environ(), "POECREW_OVERLAY_STYLE="+strconv.Itoa(style), "POECREW_OVERLAY_CORNER="+corner,
		"POECREW_OVERLAY_SIZE="+strconv.Itoa(size), "POECREW_LANG="+lang)
	perfChild(cmd) // a Mac's window tells this program its helper processes (the page "Performance")
	err = cmd.Start()
	if err == nil {
		perfNote(cmd.Process.Pid, kind) // which window this process is
		if !overlayKind(kind) {         // the overlay never takes the focus from the game
			allowForeground(cmd.Process.Pid)
		}
	}
	return cmd, err
}

// showAppWindow opens the app's page: in its own WebView2 window if possible, else in the default browser.
// Closing the window keeps the app in the notification area (tray icon) unless the player chose "quit on close".
func (a *app) showAppWindow(url string) {
	if webView2Version() == "" {
		openBrowser(url)
		return
	}
	a.mu.Lock()
	if a.appWin {
		a.mu.Unlock()
		focusAppWindow()
		return
	}
	a.appWin = true
	a.mu.Unlock()
	cmd, err := a.startChild("app", url)
	if err != nil {
		a.mu.Lock()
		a.appWin = false
		a.mu.Unlock()
		log.Printf("app window: %v – using the browser", err)
		openBrowser(url)
		return
	}
	go func() {
		t0 := time.Now()
		err := cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		a.mu.Lock()
		a.appWin = false
		keep := trayRunning() && !a.set.QuitOnClose
		hint := keep && !a.set.TrayHint
		if hint {
			a.set.TrayHint = true
			a.save()
		}
		de := a.set.Lang == "de"
		a.mu.Unlock()
		if err != nil && time.Since(t0) < 15*time.Second { // the window could not start: fall back
			log.Printf("app window failed (%v) – using the browser", err)
			openBrowser(url)
			return
		}
		if !keep {
			log.Printf("app window closed – quitting")
			a.quit()
			return
		}
		log.Printf("app window closed – still running in the notification area")
		if hint {
			if de {
				trayBalloon("Crew läuft weiter", "Spiel-Log, Overlay und Crew laufen im Infobereich weiter. Rechtsklick auf das Symbol: öffnen oder beenden.")
			} else {
				trayBalloon("Crew keeps running", "Game log, overlay and crew go on in the notification area. Right-click the icon to open or quit.")
			}
		}
	}()
}

// showDashWindow opens the dashboard in its own WebView2 window, where sounds play without a click first (the
// welcome tune, previews): a browser keeps a page silent until it is clicked, localhost too. A second call brings
// the open window to the front; a jump to a page (page) opens it anew there. Without WebView2 (or not on Windows)
// the default browser shows it, as before.
func (a *app) showDashWindow(url string, page bool) {
	if webView2Version() == "" {
		openBrowser(url)
		return
	}
	// One at a time: the look at the open window and the start of a new one were two steps, so ten calls at once
	// opened six windows (the Mac session's check, 22.12.).
	a.dashWinMu.Lock()
	defer a.dashWinMu.Unlock()
	a.mu.Lock()
	old := a.dashWin
	if old != nil && page {
		// Replaced: it is no longer the app's dashboard window from here on. Before, its end (killed just below)
		// came while it still was, looked like a window that could not start, and the browser opened as well.
		a.dashWin = nil
	}
	a.mu.Unlock()
	if old != nil {
		if !page {
			focusWindow("dash")
			return
		}
		old.Process.Kill() // its Wait sees it was replaced and does nothing more
	}
	cmd, err := a.startChild("dash", url)
	if err != nil {
		log.Printf("dashboard window: %v – using the browser", err)
		openBrowser(url)
		return
	}
	a.mu.Lock()
	a.dashWin = cmd
	a.mu.Unlock()
	go func() {
		t0 := time.Now()
		err := cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		a.mu.Lock()
		mine := a.dashWin == cmd
		if mine {
			a.dashWin = nil
		}
		a.mu.Unlock()
		if mine && err != nil && time.Since(t0) < 15*time.Second { // the window could not start: fall back
			log.Printf("dashboard window failed (%v) – using the browser", err)
			openBrowser(url)
		}
	}()
}

// openWindow shows the app window again (from the tray icon or a second start).
func (a *app) openWindow() {
	a.mu.Lock()
	url := a.pageURL
	a.mu.Unlock()
	if url != "" {
		a.showAppWindow(url)
	}
}

// quit ends the app; the solo server ends with it (its input pipe closes).
func (a *app) quit() {
	a.p2pStop()
	a.mu.Lock()
	srv := a.solo
	a.solo = nil // asked for: soloWatch neither logs a crash nor starts it again
	a.soloRun++
	a.save()
	a.mu.Unlock()
	if srv != nil {
		srv.Stop()
	}
	trayRemove()
	os.Exit(0)
}

// overlayLoop keeps the overlay window running while "Overlay & sounds" is on, and restarts it if it ends
// unexpectedly (with growing pauses, so a broken setup does not loop fast). This is the watchdog version 1 lacked.
func (a *app) overlayLoop(pageURL string) {
	pause := 3 * time.Second
	for {
		a.mu.Lock()
		want := a.set.Overlay
		a.mu.Unlock()
		if !want || webView2Version() == "" {
			time.Sleep(5 * time.Second)
			continue
		}
		if !a.overlayWanted() { // at rest no window runs; netLoop closes the one that does (live.go)
			time.Sleep(2 * time.Second)
			continue
		}
		a.mu.Lock()
		corner, size, _, _ := a.set.OverlayLook()
		a.mu.Unlock()
		cmd, err := a.startChild("overlay", pageURL)
		if err != nil {
			log.Printf("overlay: %v", err)
			time.Sleep(pause)
			continue
		}
		a.mu.Lock()
		a.overlayCmd = cmd
		corner2, size2, _, _ := a.set.OverlayLook()
		a.mu.Unlock()
		// Changed while it was starting (places clicked quickly one after another): stopOverlay found no window to close
		// then, and this one would stay on the side of before.
		if corner2[1] != corner[1] || size2 != size {
			a.stopOverlay()
		}
		t0 := time.Now()
		err = cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		a.mu.Lock()
		a.overlayCmd = nil
		still, onPurpose := a.set.Overlay, a.overlayStopped
		a.overlayStopped = false
		a.mu.Unlock()
		if !still {
			continue // switched off on purpose
		}
		if onPurpose { // closed by the app for a new look, corner or size: back at once, not counted as a crash
			pause = 3 * time.Second
			continue
		}
		if time.Since(t0) > 2*time.Minute {
			pause = 3 * time.Second // it ran fine for a while: restart quickly
		} else if pause < time.Minute {
			pause *= 2
		}
		log.Printf("overlay ended (%v) – restarting in %s", err, pause)
		time.Sleep(pause)
	}
}

// hotkey switches what Shift+F8 (show) and Shift+F9 (sound) stand for; the overlay page notices the change and
// says so on a short card.
func (a *app) hotkey(id int) {
	a.gate.seen(&a.gate.show) // outside the game the overlay window comes for the key (live.go)
	if id == hotkeyItemID {
		a.cardKey("") // itemcard.go
		return
	}
	if id == hotkeyCraftID {
		a.cardKey(pickCraft)
		return
	}
	none, now := false, glanceSteps{}
	if id == hotkeyGlanceID { // reads the folder: not while everything waits for a.mu
		_, f, who, all := a.buildNow()
		none, now = f == nil, glanceSteps{chars: all, who: who.Name, level: who.Level}
	}
	if id == hotkeyMenuID || id == hotkeyGlanceID { // opened just after leaving the game it is not taken for one that was left there
		if front, known := core.GameFocused(); known {
			a.craftFrontNow(front, true)
		}
	}
	a.mu.Lock()
	if try := a.trying(); try && (id == hotkeyShowID || id == hotkeySoundID) {
		e := overlayEvent{Kind: "info", Key: "try_show", Arg: a.hotkeysNow()["show"]}
		if id == hotkeyShowID {
			a.menuUsed.Show++
		} else {
			a.menuUsed.Sound++
			e.Key, e.Arg = "try_sound", a.hotkeysNow()["sound"]
		}
		a.mu.Unlock()
		a.cards.push(e) // a card says that the key works and what it does in the game
		return
	}
	switch id {
	case hotkeyShowID:
		a.set.OverlayHidden = !a.set.OverlayHidden
	case hotkeySoundID:
		a.set.OverlayMuted = !a.set.OverlayMuted
	case hotkeyMenuID, hotkeyGlanceID:
		glance := id == hotkeyGlanceID
		if glance && a.trying() {
			a.mu.Unlock()
			return // the assistant's page tries out the settings
		}
		if a.menu.Open && a.menu.Rest && a.menu.Glance == glance { // it has given its keys to a card beside it: here they are again
			a.menu.Rest, a.menu.away = false, false
			defer a.cardsRest()
			break
		}
		// Only where its window can come: open without one, it held the arrow keys, Enter and Esc of the whole computer,
		// also in the game's chat, and nothing on the screen said why.
		if a.trying() && (!a.menu.Open || a.menu.Glance) { // the key works, also where no menu can come: the assistant waits for it
			a.menuUsed.Menu++
		}
		a.menu = overlayMenu{Glance: glance, Open: !(a.menu.Open && a.menu.Glance == glance) && a.set.Overlay && (runtime.GOOS != "windows" || webView2Version() != ""), Page: a.menu.Page}
		if glance {
			if a.glanceKeys.who == now.who { // the page may still have its build and not ask again: the steps it noted hold
				a.glanceKeys.chars, a.glanceKeys.level = now.chars, now.level
			} else {
				a.glanceKeys = now
			}
			a.menu.None, a.menu.Chars, a.menu.Who = none, len(now.chars), now.who
			a.menu.unfold(a.set.MenuFold)
		}
		a.menu.Guide = a.menu.Open && !(glance && (none || a.set.GlanceSeen) || !glance && a.set.MenuSeen)
		if a.menu.Open && a.trying() {
			a.menu.try, a.menu.tryAt = true, time.Now()
			a.trySet = *a.set
		}
		if a.menu.Open {
			defer a.cardsRest()
		}
	default:
		a.mu.Unlock()
		return
	}
	a.save()
	a.mu.Unlock()
	a.changes.Add(1)
}

// menuOver closes a menu that is still open when the overlay's window goes (switched off, or the game is over), and has
// its keys given back.
func (a *app) menuOver() {
	a.mu.Lock()
	open := a.menu.Open
	a.menu = overlayMenu{Page: a.menu.Page}
	a.mu.Unlock()
	if open {
		a.bump()
		hotkeysChanged(a)
	}
}

const hotkeyShowID, hotkeySoundID, hotkeyMenuID, hotkeyItemID, hotkeyGlanceID, hotkeyCraftID = 1, 2, 3, 4, 5, 6

// The overlay menu (design: Shift+F10): a card over the stack with rows the arrow keys change. While it is open the
// app holds ↑ ↓ ← → Enter Esc (so they do not reach the game); the game keeps the focus.
// The glance (Shift+F6; nixny, 29.12.: "das overlay mit dem der einstellungen trennen") is a card of its own in the same
// window: its rows fold out, one at a time (glance.go). What was open last is open again the next time, so one key is
// enough for a look. Only one of the two cards is open: the other's key changes over.
var (
	menuRows   = []string{"volume", "size", "opacity", "sounds", "corner", "defaults", "dashboard", "app"}
	glanceFold = []string{"char", "level", "gear", "skills", "tree", "item"} // the first only with several characters (player.go)
	glanceNone = []string{"char", "add", "item"}                             // without a build: what is missing stands above them
)

type overlayMenu struct {
	Open   bool           `json:"open"`
	lent   bool           // and it had them until then
	Alone  bool           `json:"alone,omitempty"` // set for the page: nothing beside it has Esc
	Rest   bool           `json:"rest,omitempty"`  // the glance is only seen: the card or the plan beside it has the keys (menuMakesRoom)
	away   bool           // the player has left the game with it open: it has no keys (craftFrontNow)
	Glance bool           `json:"glance,omitempty"` // the glance, not the settings
	Row    int            `json:"row"`
	Fold   string         `json:"fold,omitempty"`  // the glance's row that is folded out
	Page   [6]int         `json:"page"`            // per row of the glance: how often → was pressed in it, less ←; the page knows how many things there are
	Level  int            `json:"level,omitempty"` // the level the build is looked at with; 0: the character's own
	Act    int            `json:"act,omitempty"`   // which of the build's acts, from 1; 0: the one the player is in
	Set    int            `json:"set,omitempty"`   // 1: the second weapon set
	None   bool           `json:"none,omitempty"`  // the glance has no build to show: it says which ones work and leads to them (nixny, 29.12.)
	Guide  bool           `json:"guide,omitempty"` // opened for the first time: how its keys work, large (nixny, 29.12.)
	Look   map[string]any `json:"look,omitempty"`  // opened to try it out: the values to show in it
	Chars  int            `json:"chars,omitempty"` // how many characters the profile has; from two on they can be gone through
	Who    string         `json:"who,omitempty"`   // the one the overview is about
	Sound  string         `json:"sound,omitempty"` // the last key had the window made again: the new one lets it be heard (overlay.js menuSound)
	try    bool
	tryAt  time.Time // when it was opened to try it out, or last used since
}

func (m *overlayMenu) rows() []string {
	if m.Glance && m.None {
		return glanceNone
	}
	if m.Glance {
		return glanceFold
	}
	return menuRows
}

// unfold opens the glance's part that was open last ("-": none) and puts the choice on it.
func (m *overlayMenu) unfold(last string) {
	if m.None {
		m.Row, m.Fold = 1, ""
		return
	}
	m.Row = max(slices.Index(glanceFold, last), 2) // character and level fold nothing out
	if m.Fold = glanceFold[m.Row]; last == "-" {
		m.Fold = ""
	}
}

// menuMakesRoom: an item was copied, and its card or the plan gets the keys. The glance stays open beside it (nixny, 30.12.:
// "was ist wenn man beide overlay gleichzeitig öffnen möchte?"), the settings go.
func (a *app) menuMakesRoom() {
	a.mu.Lock()
	glance := a.menu.Open && a.menu.Glance
	a.mu.Unlock()
	if glance {
		st, c := &a.tools.item, &a.tools.craft
		st.mu.Lock()
		kept := (st.card.due || !st.card.until.IsZero()) && !st.card.chat // the one before still has the keys, not the game
		st.mu.Unlock()
		c.mu.Lock()
		kept = kept || c.plan && !c.chat
		c.mu.Unlock()
		lent := a.menuRest(true)
		a.mu.Lock()
		a.menu.lent = lent || a.menu.lent && kept
		a.mu.Unlock()
	} else {
		a.menuOver()
	}
}

// menuRest takes the keys off an open glance or gives them back.
func (a *app) menuRest(rest bool) bool {
	a.mu.Lock()
	news := a.menu.Open && a.menu.Rest != rest
	if news {
		a.menu.Rest = rest
	}
	a.mu.Unlock()
	if news {
		a.bump()
		hotkeysChanged(a)
	}
	return news
}

// menuGoesOn: what took the glance's keys is closed. It gets them back, unless something else beside it is still there, or it had
// none before: then the player is at the game.
func (a *app) menuGoesOn() {
	a.mu.Lock()
	lent := a.menu.lent
	a.mu.Unlock()
	st := &a.tools.craft
	st.mu.Lock()
	plan := st.plan
	st.mu.Unlock()
	if lent && st.front.Load() && !plan { // the pinned card only stands there
		a.menuRest(false)
	}
}

// cardsRest gives the keys of card and plan to a menu that has just opened. Both stay beside it.
func (a *app) cardsRest() {
	a.planKeys(time.Now())
	a.itemKeys(time.Now())
}

// menuUse counts the overlay's keys pressed on the assistant's page about them: the app holds these keys for the whole
// computer, so the page cannot see them itself.
type menuUse struct {
	Show  int `json:"show"`
	Sound int `json:"sound"`
	Menu  int `json:"menu"`
}

// tryTime: the assistant's page asks every 300 ms; this long after its last question the keys work for real again.
const tryTime = 2 * time.Second

// tryMenu: a menu opened there to try it out goes by itself this long after its last key: it lies over the page, and the
// next key is waiting (nixny, 31.12.).
const tryMenu = 3 * time.Second

// trying tells whether the assistant's page about the keys is open: then they only show that they work, and the menu
// changes nothing but what stands in it (nixny, 28.12.). a.mu is held.
func (a *app) trying() bool { return time.Now().Before(a.tryUntil) }

// handleOverlayMenu answers that page. While it asks, the overlay's window stays, so cards and menu come at once.
func (a *app) handleOverlayMenu(w http.ResponseWriter, r *http.Request) any {
	a.gate.seen(&a.gate.show)
	a.mu.Lock()
	a.tryUntil, a.tryAway = time.Now().Add(tryTime), r.URL.Query().Has("away")
	used, over := a.menuUsed, a.menu.Open && a.menu.try && time.Since(a.menu.tryAt) > tryMenu
	a.mu.Unlock()
	if over {
		a.menuOver()
	}
	return map[string]any{"used": used}
}

// menuKey handles a key while the menu is open: up, down, left, right, enter, esc. It returns whether the menu is
// still open.
func (a *app) menuKey(key string) bool {
	a.mu.Lock()
	rests := a.menu.Open && a.menu.Rest
	menu := a.menu.Open && !rests
	a.mu.Unlock()
	a.gate.seen(&a.gate.show) // used: its window stays (live.go)
	it, plan := &a.tools.item, &a.tools.craft
	it.ownAt.Store(time.Now().UnixNano())
	if !menu && (plan.held.Load() || key == "esc" && plan.esc.Load()) {
		return a.planMenuKey(key)
	}
	if !menu && (it.held.Load() || it.named.Load() || key == "esc" && it.esc.Load()) {
		return a.cardMenuKey(key)
	}
	if rests && key == "esc" { // nothing else is left to close
		a.menuOver()
		return false
	}
	if !menu { // pressed as the keys were given back: there is nothing it could mean
		return false
	}
	a.mu.Lock()
	a.menuPress++
	m, set := &a.menu, a.set
	if m.Guide && !m.try && key != "esc" { // used: the next time without
		set.MenuSeen, set.GlanceSeen = set.MenuSeen || !m.Glance, set.GlanceSeen || m.Glance
	}
	if m.Sound = ""; m.try {
		set, m.tryAt = &a.trySet, time.Now()
	}
	defer func() {
		if set == a.set {
			a.save()
		}
		a.mu.Unlock()
		a.changes.Add(1)
	}()
	corner, size, opacity, volume := set.OverlayLook()
	stop := func(sound string) { // a new width or side: the window is made again
		if c, s, _, _ := set.OverlayLook(); !m.try && (s != size || c[1] != corner[1]) {
			m.Sound = sound
			go a.overlayAnew()
		}
	}
	rows := m.rows()
	fold := func(open bool) {
		if m.Fold = ""; open {
			m.Fold = rows[m.Row]
		}
		if m.None { // what was open last is about a build
			return
		}
		if set.MenuFold = m.Fold; !open {
			set.MenuFold = "-"
		}
	}
	step := 0
	move := func(by int) {
		if m.Row = (m.Row + by + len(rows)) % len(rows); rows[m.Row] == "char" && m.Chars < 2 { // not there
			m.Row = (m.Row + by + len(rows)) % len(rows)
		}
	}
	switch key {
	case "up":
		move(-1)
	case "down":
		move(1)
	case "left":
		step = -1
	case "right":
		step = 1
	case "esc":
		m.Open = false
	case "enter":
		switch rows[m.Row] {
		case "char":
			a.switchChar(1)
		case "level":
			a.glanceStep(a.glanceKeys.all)
		case "gear", "skills", "tree", "item": // open: Enter goes on to the other weapons, the next level or act (nixny, 29.12.)
			switch open, k := m.Fold == rows[m.Row], a.glanceKeys; {
			case open && k.all == nil && m.Fold != "item": // the page has not asked yet: what Enter goes through is not known
			case open && m.Fold == "gear" && k.sets:
				m.Set = 1 - m.Set
			case open && m.Fold == "skills" && len(k.skills) > 1:
				a.glanceStep(k.skills)
			case open && m.Fold == "tree" && k.acts > 1:
				at := k.act
				switch { // pressed again before the page has asked: not what it showed last
				case m.Act > 0:
					at = m.Act - 1
				case m.Level == 0:
					at = k.own
				}
				if m.Act = (at+1)%k.acts + 1; m.Act == k.own+1 && m.Level == 0 {
					m.Act = 0
				}
			default:
				fold(!open)
			}
		case "sounds":
			set.OverlayMuted = !set.OverlayMuted
		case "defaults":
			set.OverlayCorner, set.OverlaySize, set.OverlayOpacity, set.OverlayVolume = "", 0, 0, 0
			set.OverlayMuted, set.UISoundVolume = false, 0
			sideLook(set)
			stop("ok")
		case "add":
			m.Open = false
			go a.openBuilds("")
		case "dashboard": // without a crew or a server there is none yet: then the app window, where one is set up
			m.Open = false
			if m.try {
				break
			}
			go func() {
				if a.openDashboard("") != "" {
					a.openWindow()
				}
			}()
		case "app":
			m.Open = false
			if !m.try {
				go a.openWindow()
			}
		}
	}
	if step != 0 {
		switch rows[m.Row] {
		case "char":
			a.switchChar(step)
		case "level":
			a.glanceLevel(func(from int) int { return from + step })
			go a.holdLevel(key, step, a.menuPress)
		case "gear", "skills", "tree", "item": // on whichever of them: what is open turns, only Enter folds (nixny, 30.12.)
			if m.Fold != "" && m.Fold != "item" {
				m.Page[slices.Index(rows, m.Fold)] += step
			}
		case "volume":
			set.OverlayVolume = min(max(volume+10*step, 1), 100)
		case "size":
			set.OverlaySize = min(max(size+10*step, 50), 200)
			stop("step")
		case "opacity":
			set.OverlayOpacity = min(max(opacity+10*step, 30), 100)
		case "sounds":
			set.OverlayMuted = !set.OverlayMuted
		case "corner":
			order := []string{"tr", "br", "bc", "bl", "tl", "tc"}
			i := 0
			for k, c := range order {
				if c == corner {
					i = k
				}
			}
			set.OverlayCorner = order[(i+len(order)+step)%len(order)]
			stop("nav")
		}
	}
	return m.Open
}

// stopOverlay closes the overlay window (when the player turns it off).
func (a *app) stopOverlay() {
	a.mu.Lock()
	cmd := a.overlayCmd
	if cmd != nil && cmd.Process != nil {
		a.overlayStopped = true
		a.gate.polled.Store(0) // the window is going: its last question must not pass for a running one (awaitOverlay)
	}
	a.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
	}
}

// ── Overlay events ───────────────────────────────────────────────────────────

// overlayEvent is one card for the overlay page.
type overlayEvent struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"` // death, level or example
	Name      string `json:"name"`
	Character string `json:"character"`
	Level     int    `json:"level,omitempty"`
	Area      string `json:"area,omitempty"`
	Sound     string `json:"sound,omitempty"`   // crew file to play (its fingerprint); empty = built-in tone
	Example   string `json:"example,omitempty"` // kind "example": the overlay shows its example cards for this key
	Key       string `json:"key,omitempty"`     // info and error cards: which text (overlay.info.<key> in the language files)
	Arg       string `json:"arg,omitempty"`     // filled into that text, e.g. the key "Shift+F8"
	Pic       string `json:"pic,omitempty"`     // the player's picture: fingerprint of a crew file (crew without a server)
	// From the card decision (package triggers): badge numbers, built-in tone or song, the line to show and read.
	Count     int            `json:"count,omitempty"`
	Milestone int            `json:"milestone,omitempty"`
	Tone      string         `json:"tone,omitempty"`
	Song      string         `json:"song,omitempty"`
	Gif       string         `json:"gif,omitempty"` // "builtin": the occasion's built-in animation (with a song)
	Line      *triggers.Line `json:"line,omitempty"`
	Part      string         `json:"part,omitempty"`  // act card
	First     bool           `json:"first,omitempty"` // act card: first of the crew
	Msg       string         `json:"msg,omitempty"`   // map card: deadly, tier, unique, maps, best; crash: reason
	Num       int            `json:"num,omitempty"`
	Was       int            `json:"was,omitempty"`
	With      string         `json:"with,omitempty"`       // best time equalled: whose it is, if somebody else's
	Silent    bool           `json:"silent,omitempty"`     // the card without sound (soundPrefs)
	NoSay     bool           `json:"no_say,omitempty"`     // the player switched the lines read aloud off: the line shows, unread
	NoStd     bool           `json:"no_std,omitempty"`     // the crew switched the app's sounds off (its setting): no sound or song of the app's
	NoStdGif  bool           `json:"no_std_gif,omitempty"` // and its GIFs: no picture of the app's, nor its animation
	GifAlt    string         `json:"gif_alt,omitempty"`    // with a GIF from Giphy: the standard GIF shown if that one does not come
	Solo      bool           `json:"solo,omitempty"`       // solo mode: the card's words do not speak of a crew (overlay.js)
	// Title card: the title's id (the overlay names it in the player's language), version 1's name as a fallback,
	// its rarity and version 1's icon name.
	TitleID string `json:"title_id,omitempty"`
	Title   string `json:"title,omitempty"`
	Rarity  string `json:"rarity,omitempty"`
	Icon    string `json:"icon,omitempty"`
}

// cardEvents turns the decided cards of one feed entry into overlay cards, with the crew's own file where one was
// picked (songs, fun sounds, playlists); else the overlay plays its own.
// own: the entry is this player's own (cards meant only for the player, like the map chime, show only then);
// me: this player's ID, for cards meant for one other player ("you were overtaken").
func (a *app) cardEvents(own bool, me, name, pic, character string, level int, area string, cards []triggers.Card) []overlayEvent {
	a.mu.Lock()
	hears := hearsNow(a.set)
	noSounds, noGifs, noLines := a.stdOff.Has(media.StdSounds), a.stdOff.Has(media.StdGifs), a.stdOff.Has(media.StdLines)
	lang := "en" // the overlay's language (overlay.js langFor): what was chosen, else English
	if a.set.Lang == "de" {
		lang = "de"
	}
	a.mu.Unlock()
	var out []overlayEvent
	for _, c := range cards {
		if (c.Own && !own) || (c.For != "" && c.For != me) {
			continue
		}
		mine := own || c.Own || c.For != ""
		c = hears.tune(c, mine)
		e := overlayEvent{NoSay: !hears.hears("lines", mine), Kind: c.Kind, Name: name, Pic: pic, Character: character, Level: level, Area: area, Count: c.Count,
			Milestone: c.Milestone, Tone: c.Tone, Song: c.Song, Line: c.Line, Part: c.Part, First: c.First, Msg: c.Msg,
			Num: c.Num, Was: c.Was, With: c.With, Solo: c.Solo, TitleID: c.TitleID, Title: c.Title, Rarity: c.Rarity, Icon: c.Icon}
		if c.Area != "" {
			e.Area = c.Area
		}
		// What the app brings along, off for the whole crew (nixny, 27.12.), its sounds, GIFs and lines each by itself
		// (28.12.): the card still comes, without them. A standard line (one without the crew's own text) is neither
		// shown nor read.
		e.NoStd, e.NoStdGif = noSounds, noGifs
		if noLines && c.Line != nil && c.Line.Text == "" {
			e.Line = nil
		}
		if c.Silent {
			e.Silent = true
			out = append(out, e)
			continue
		}
		if s := a.mediaSum(c.File); s != "" { // the crew's own file, picked by whoever decided the card
			e.Sound = s
		}
		if core.GiphyRef(c.Gif) {
			// A GIF the crew keeps on Giphy is no file of the crew's: the overlay fetches it there by its id. It used
			// to be looked up as a file and never reached the card (found by the Mac session in 2.0.0-test.11).
			e.Gif = c.Gif
			if !noGifs {
				e.GifAlt = a.mediaSum(c.GifAlt) // a standard GIF of the same stage (triggers.Pick)
			}
		} else if g := a.mediaSum(c.Gif); g != "" {
			e.Gif = g
		}
		if noSounds && e.Sound == "" {
			e.Song = "" // no song of the crew's own (or not here yet): the GIF comes without one (nixny, 28.12.)
		}
		if c.Kind != "test" && e.Gif == "" && !noGifs && (c.Gif != "" || c.Song != "" && c.File == "") {
			// The built-in animation stands in where a GIF was named and is not there, or where no song was named
			// at all. A stage the crew emptied stays empty, as the media page says (the infrastructure session).
			e.Gif = "builtin"
		}
		if c.Kind == "test" { // a test card for a file of the starter pack names it in the app's language
			if it := media.StdOf(cmp.Or(c.File, c.Gif)); it != nil {
				e.Area = cmp.Or(it.Title[lang], it.Title["en"], e.Area)
			}
		}
		out = append(out, e)
	}
	return out
}

// setStdOff keeps what the crew switched off of what the app brings along, as the feed last told it.
func (a *app) setStdOff(off media.StdOff) {
	a.mu.Lock()
	a.stdOff = off
	a.mu.Unlock()
}

// soundPrefs is whose sounds the player hears, by occasion and by kind of sound (core.SoundEvents, core.SoundKinds; "" for
// a card that belongs to no occasion): "all" (or nothing), "me", "others" or "off".
type soundPrefs map[string]string

func hearsNow(set *core.Settings) soundPrefs {
	p := soundPrefs{"": set.SoundScope}
	for _, k := range slices.Concat(core.SoundEvents, core.SoundKinds) {
		p[k] = set.SoundWhose(k)
	}
	if set.Solo { // alone every card is one's own: "only others", chosen in a crew, would silence them all
		for k, v := range p {
			if v != "off" {
				p[k] = "all"
			}
		}
	}
	return p
}

func (p soundPrefs) hears(key string, mine bool) bool {
	switch p[key] {
	case "off":
		return false
	case "me":
		return mine
	case "others":
		return !mine
	}
	return true
}

// soundEvent is the occasion a card belongs to (core.SoundEvents), "" if to none.
func soundEvent(card string) string {
	switch card {
	case "death", "streak", "crew":
		return "death"
	case "level":
		return "level"
	case "act", "ascend":
		return "progress"
	case "map", "crash":
		return "map"
	case "record", "overtake", "title":
		return "record"
	}
	return ""
}

// tune applies the player's own choices to one decided card. mine: the card is about the player themselves.
// Where the player does not want to hear the occasion the card is silent. A kind of sound not wanted is taken from the card, which then
// plays what it would play without it: no songs means no GIFs either, also where the crew has no song, and the card's
// short tone; no fun sound or announcer playlist means the app's own tone for the occasion.
func (p soundPrefs) tune(c triggers.Card, mine bool) triggers.Card {
	if c.Kind == "test" {
		return c // the player's own click on "play": a choice about other people's cards does not silence it
	}
	if !p.hears(soundEvent(c.Kind), mine) {
		c.Silent = true
		return c
	}
	if !p.hears("music", mine) && (c.Song != "" || c.Gif != "") {
		c.Song, c.File, c.Gif, c.GifAlt = "", "", "", ""
	}
	if !p.hears("fun", mine) && c.Fun {
		c.Fun, c.File = false, ""
	}
	if !p.hears("streak", mine) && c.Playlist {
		c.Playlist, c.File = false, ""
	}
	return c
}

// overlayQueue keeps the latest cards; the page asks for everything after the last id it has shown.
type overlayQueue struct {
	mu     sync.Mutex
	nextID int64
	items  []overlayEvent
	onPush func() // the app page shows the same news: tell it (set before use)
}

func (q *overlayQueue) push(e overlayEvent) {
	if q.onPush != nil {
		defer q.onPush()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.nextID++
	e.ID = q.nextID
	q.items = append(q.items, e)
	if len(q.items) > 50 {
		q.items = q.items[len(q.items)-50:]
	}
}

// newer tells whether there is a card after that one.
func (q *overlayQueue) newer(id int64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items) > 0 && q.items[len(q.items)-1].ID > id
}

func (q *overlayQueue) after(id int64) []overlayEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := []overlayEvent{}
	for _, e := range q.items {
		if e.ID > id {
			out = append(out, e)
		}
	}
	return out
}

// feedState is what the feed loop keeps from one look at the crew's feed to the next.
type feedState struct {
	last  int64           // time of the newest entry seen; -1 before the first look, which only sets the starting point
	seen  map[string]bool // entries already looked at
	whose string          // the server, login and crew the starting point belongs to
	rev   string          // the crew's revision the profile was last fetched for, and when
	revAt time.Time
}

// feedLoop reads the crew's feed from the server and turns new entries into overlay cards.
// The first read only sets the starting point, so old events are not shown again after a restart.
func (a *app) feedLoop() {
	st := feedState{last: -1, seen: map[string]bool{}}
	for {
		time.Sleep(3 * time.Second)
		a.feedOnce(&st)
	}
}

// feedOnce is one look at the crew's feed.
func (a *app) feedOnce(st *feedState) {
	if !a.online() { // at rest nobody is asked (live.go); asked before the client is made
		return
	}
	a.mu.Lock()
	c, want, known := a.client(), a.set.Overlay, a.me != nil
	a.mu.Unlock()
	if c == nil || c.Token == "" || !want {
		return
	}
	// The own profile says which cards are one's own and which crew the starting point belongs to. The app page
	// fetches it when it is open (handleState); after a quiet start (autostart, -tray) nobody has, and every card
	// that is only for the player themself was left out: "… zieht an Tim vorbei", the own clean map (found by the
	// Mac session, 23.12.). So the loop fetches it itself, once. Until it is there the feed waits: read without it,
	// its entries would count as seen, and the starting point would move again once the crew is known.
	if !known {
		a.fetchMe(c)
	}
	a.mu.Lock()
	me, crew, crewRev := "", "", ""
	if a.me != nil {
		me = a.me.ID
		if a.me.Crew != nil {
			crew, crewRev = a.me.Crew.ID, a.me.Crew.Rev
		}
	}
	a.mu.Unlock()
	if me == "" {
		return
	}
	// Another server, login or crew (joined in the assistant, say): start again at the end of its feed, as after
	// a restart; what was there before is not news (version 1's rule).
	if w := c.Server + "|" + c.Token + "|" + crew; w != st.whose {
		st.whose, st.last = w, -1
		clear(st.seen)
	}
	a.refreshServerSounds(c) // at most every five minutes
	items, rev, stdOff, err := c.FeedAll()
	if err != nil {
		// "No crew" while the profile still names one: removed, or the crew was deleted. There is no feed to carry
		// a revision any more, so the profile is fetched at once, and the page and the overlay know.
		var refused *core.APIError
		if crew != "" && errors.As(err, &refused) && refused.Code == "crew.none" {
			a.mirror().changed() // what the local dashboard kept is from before
			if a.fetchMe(c) {
				a.bump()
			}
		}
		return
	}
	// The crew changed (someone joined, left or was removed, the role, a name): the feed says so with another
	// revision than the profile has. The profile is fetched, and the open crew page loads its list again (its
	// signature has the revision). Until then the page learned it with the profile's next look, up to a minute
	// later (found by the Mac session, 23.12.: the new creator's role after 27 s). The same revision is not asked
	// for twice within a minute, should the two ever disagree for longer.
	if rev != "" && rev != crewRev && (rev != st.rev || time.Since(st.revAt) > time.Minute) {
		st.rev, st.revAt = rev, time.Now()
		// What the local dashboard kept of the crew is from before the change: the page that loads its list again
		// now has to get it from the server, not the copy of up to 15 s ago (found by the Mac session, 23.12.: the
		// open crew page kept showing the old role).
		a.mirror().changed()
		if a.fetchMe(c) {
			a.bump()
		}
	}
	a.setStdOff(stdOff) // before this answer's cards are made
	show := a.cardsNow() && a.setupDone()
	var fresh []core.FeedItem
	keys := feedKeys(len(items))
	// The first look only sets the starting point. It used to be "first" for the feed's first entry alone: that one
	// set st.last, and every entry after it of the last 150 seconds came up as a card again after a restart (found
	// by the Mac session, 26.12.).
	first := st.last < 0
	for _, it := range items {
		key := keys(strconv.FormatInt(it.At, 10) + "|" + it.Kind + "|" + it.Account + "|" + it.Character + "|" + strconv.Itoa(it.Level))
		if show && !first && it.At >= st.last && !st.seen[key] && it.At >= time.Now().Unix()-cardMaxAge {
			fresh = append(fresh, it)
		}
		st.seen[key] = true
		if it.At > st.last {
			st.last = it.At
		}
	}
	for _, it := range lastCards(fresh) {
		for _, e := range a.cardEvents(me == it.Account, me, it.Name, "", it.Character, it.Level, it.Area, it.Cards) {
			a.cards.push(e)
		}
	}
	if st.last < 0 {
		st.last = 0
	}
	if len(st.seen) > 2000 {
		st.seen = map[string]bool{}
	}
}

// feedKeys tells equal feed entries apart (simulation test 22.12.): two deaths of the same character in the same second
// are two entries, so the n-th equal one gets "#n". The order of a feed stays the same between looks, so the keys do.
func feedKeys(n int) func(base string) string {
	count := make(map[string]int, n)
	return func(base string) string {
		count[base]++
		return base + "#" + strconv.Itoa(count[base])
	}
}

// waveCards is how many new cards one look at the crew's feed shows at most: in a wave (a crew member dying over and
// over, many events at once) the newest ones; the overlay keeps five on screen anyway.
const waveCards = 5

// cardMaxAge: an event older than this (seconds) is never shown as a card, it is no news any more (the overlay's
// own rule 9 counts from when the card arrived; this one from when it happened).
const cardMaxAge = 150

// lastCards keeps the newest waveCards of the new entries (oldest first, as they are shown).
func lastCards[T any](fresh []T) []T {
	if len(fresh) > waveCards {
		return fresh[len(fresh)-waveCards:]
	}
	return fresh
}

// overlayWait is how long an answer to the overlay waits for something new; its page asks once a second.
const overlayWait = 800 * time.Millisecond

func (a *app) handleOverlayEvents(w http.ResponseWriter, r *http.Request) any {
	a.gate.polled.Store(time.Now().UnixNano()) // the overlay window runs (live.go awaitOverlay)
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if seen, err := strconv.ParseInt(r.URL.Query().Get("wait"), 10, 64); err == nil && a.tools.craft.front.Load() {
		// In the game a card should be there at once: the answer waits for something the page has not seen, so it asks no
		// more often.
		for t0 := time.Now(); int64(a.changes.Load()) == seen && !a.cards.newer(after) && r.Context().Err() == nil && time.Since(t0) < overlayWait; {
			time.Sleep(25 * time.Millisecond)
		}
	}
	seen, events := a.changes.Load(), a.cards.after(after) // counted first: what changes from here on is new to the page
	for _, e := range events {
		after = max(after, e.ID)
	}
	a.mu.Lock()
	lang, hidden, muted, menu, clicks := a.set.Lang, a.set.OverlayHidden, a.set.OverlayMuted, a.menu, !a.set.UISoundOff
	clickVol := a.set.ClickVolume()
	corner, size, opacity, volume := a.set.OverlayLook()
	keys, over := a.hotkeysNow(), menu.try && !a.trying()
	if menu.try {
		c, s, o, v := a.trySet.OverlayLook()
		menu.Look = map[string]any{"corner": c, "size": s, "opacity": o, "volume": v, "muted": a.trySet.OverlayMuted}
	}
	a.mu.Unlock()
	if over { // the assistant went on with the menu still open
		a.menuOver()
		menu = overlayMenu{}
	}
	menu.Alone = !a.tools.item.esc.Load() && !a.tools.craft.esc.Load()
	return map[string]any{"events": events, "last": after, "seen": seen, "lang": lang, "corner": corner, "size": size,
		"opacity": opacity, "volume": volume, "muted": muted, "ui_sound": clicks, "ui_volume": clickVol, "hidden": hidden, "menu": menu, "keys": keys,
		"copies": a.copyCards(), "card": a.cardHigh(), "net": a.overlayNet(time.Now())}
}

// cardsNow says whether the crew's cards are shown now: while the game runs, or always for someone who only watches
// or who switched on "also without PoE" (wish from the Mac test, 22.12.). Where the game cannot be seen (Linux), always.
func (a *app) cardsNow() bool {
	a.mu.Lock()
	always := a.set.OverlayAnyTime || a.set.Watcher
	a.mu.Unlock()
	if always {
		return true
	}
	running, known := a.gameNow()
	return running || !known
}

// overlayExamples are the example cards the overlay knows (demoEvents in web/overlay.js).
var overlayExamples = map[string]bool{"streak": true, "level70": true, "map1": true, "mapstreak": true, "record": true,
	"crash": true, "info": true, "error": true, "title-G": true, "title-S": true, "title-E": true, "title-L": true, "title-M": true,
	"m35": true, "s69": true, "s100": true, "slevel": true, "sact": true, "screw": true}

// handleOverlayTest shows a test card with sound, the overlay's menu, the glance, or the card of an item, so the overlay can be checked
// without the game.
func (a *app) handleOverlayTest(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Kind string `json:"kind"`
	}
	readBody(r, &in)
	a.gate.seen(&a.gate.show) // outside the game no overlay window runs: it comes for the example (live.go)
	a.awaitOverlay()
	if id := map[string]int{"menu": hotkeyMenuID, "glance": hotkeyGlanceID}[in.Kind]; id != 0 { // as its key does; pressed again it closes
		a.hotkey(id)
		a.mu.Lock()
		a.menu.Guide = a.menu.Open && !a.menu.None // to try it out: how the keys work, every time
		a.mu.Unlock()
		a.changes.Add(1)
		hotkeysChanged(a) // it holds the arrow keys while it is open
		return map[string]bool{"ok": true}
	}
	a.menuOver() // an open menu would lie over the card
	if in.Kind == "item" {
		a.cardTry()
		return map[string]bool{"ok": true}
	}
	if overlayExamples[in.Kind] {
		a.cards.push(overlayEvent{Kind: "example", Example: in.Kind})
		return map[string]bool{"ok": true}
	}
	if in.Kind != "level" {
		in.Kind = "death"
	}
	a.cards.push(overlayEvent{Kind: in.Kind, Name: "Test", Character: "TestChar", Level: 42, Area: "Clearfell"})
	return map[string]bool{"ok": true}
}

// handleWebView2Install downloads Microsoft's small WebView2 setup and starts it (point H). Windows only.
func (a *app) handleWebView2Install(w http.ResponseWriter, r *http.Request) any {
	if err := installWebView2(); err != nil {
		log.Printf("webview2 install: %v", err)
		return map[string]string{"error": "webview2.install"}
	}
	return map[string]bool{"ok": true}
}
