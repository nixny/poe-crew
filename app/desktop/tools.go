package main

// The tools (nixny, 29.12.): prices of the currency exchange, what a copied item is worth, builds, the crafting
// helper, and the status in Discord. Each but the last has a window of its own, independent of the dashboard and of the app window
// (web/tools.html). They work without a crew. Nothing of them runs in the background: prices are fetched when a window
// asks or a key is pressed, the clipboard is read once per key press, and the status only sends while the game runs.

import (
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// winSize is the page area a window opens in, as large as what it shows (nixny, 29.12.). The app's own is in winsize.go.
func winSize(kind string) (w, h int) {
	switch kind {
	case "dash":
		return 1360, 960
	case toolKind + "item":
		return 820, 600
	case toolKind + "builds":
		return 1180, 840
	case toolKind + "craft":
		return 1180, 860
	}
	return 900, 760
}

// toolNames are the tools with a window, with their names in the title bar.
var toolNames = map[string][2]string{
	"prices": {"Exchange prices", "Börsenpreise"},
	"item":   {"Check an item", "Gegenstand prüfen"},
	"builds": {"Builds", "Builds"},
	"craft":  {"Crafting", "Crafting"},
}

// toolKind is a tool's window kind ("-webwin tool-prices").
const toolKind = "tool-"

// toolTitle is what the title bar of a window of this kind says, "" if it is no tool's.
func toolTitle(kind, lang string) string {
	if len(kind) <= len(toolKind) || kind[:len(toolKind)] != toolKind {
		return ""
	}
	n := toolNames[kind[len(toolKind):]]
	if lang == "de" {
		return n[1]
	}
	return n[0]
}

type toolState struct {
	winMu    sync.Mutex // one opening of a tool's window at a time
	wins     map[string]*exec.Cmd
	cardFell time.Time   // the card's window ended right after its start (itemcard.go)
	cardAnew bool        // it is being made again (overlayAnew)
	prices   priceCache  // prices.go
	uniq     uniqueCache // itemcheck.go
	trend    trendCache  // trend.go
	art      artState    // buildart.go
	item     itemState   // itemcheck.go
	find     findState   // itemfind.go
	status   statusState // status.go
	craft    craftState  // crafthelp.go
	gear     gearState   // gear.go
	sim      simState    // craftsim.go
	rolls    rollState   // craftrolls.go
}

func (a *app) toolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tools", a.api(func(w http.ResponseWriter, r *http.Request) any {
		a.mu.Lock()
		_, _, _, vol := a.set.OverlayLook()
		sound := !a.set.OverlayMuted // for the welcome animation, as in the dashboard (dash.go)
		items, clicks, clickVol := a.itemLangNow(), sound && !a.set.UISoundOff, a.set.ClickVolume()
		a.mu.Unlock()
		return map[string]any{"lang": a.toolLang(), "items": items, "sample": itemSample[items], "platform": runtime.GOOS, "sound": sound, "ui_sound": clicks, "ui_volume": clickVol, "volume": vol}
	}))
	mux.HandleFunc("POST /api/tools/open", a.api(a.handleToolOpen))
	mux.HandleFunc("GET /api/prices", a.api(a.handlePrices))
	mux.HandleFunc("GET /api/item", a.api(a.handleItem))
	mux.HandleFunc("POST /api/item", a.api(a.handleItemCheck))
	mux.HandleFunc("GET /api/item/card", a.api(a.handleItemCard))
	mux.HandleFunc("GET /api/item/names", a.api(a.handleItemNames))
	mux.HandleFunc("POST /api/item/trade", a.api(a.handleItemTrade))
	mux.HandleFunc("POST /api/item/craft", a.api(a.handleItemCraft))
	mux.HandleFunc("GET /api/builds", a.api(a.handleBuilds))
	mux.HandleFunc("GET /api/builds/one", a.api(a.handleBuild))
	mux.HandleFunc("GET /api/builds/tree", a.api(a.handleBuildTree))
	mux.HandleFunc("GET /api/art", a.raw(a.handleArt))
	mux.HandleFunc("POST /api/builds/import", a.api(a.handleBuildImport))
	mux.HandleFunc("POST /api/builds/asked", a.api(a.handleBuildsAsked))
	mux.HandleFunc("POST /api/builds/add", a.api(a.handleBuildAdd))
	mux.HandleFunc("POST /api/builds/for", a.api(a.handleBuildFor))
	mux.HandleFunc("POST /api/builds/give", a.api(a.handleBuildGive))
	mux.HandleFunc("POST /api/builds/dir", a.api(a.handleBuildDir))
	mux.HandleFunc("POST /api/builds/folder", a.api(a.handleBuildFolder))
	mux.HandleFunc("POST /api/builds/site", a.api(a.handleBuildSite))
	mux.HandleFunc("GET /api/craft", a.api(a.handleCraft))
	mux.HandleFunc("POST /api/craft", a.api(a.handleCraftSet))
	mux.HandleFunc("GET /api/craft/gear", a.api(a.handleGear))
	mux.HandleFunc("POST /api/craft/gear", a.api(a.handleGearSet))
	mux.HandleFunc("GET /api/craft/ladder", a.api(a.handleLadder))
	mux.HandleFunc("GET /api/craft/less", a.api(a.handleLess))
	mux.HandleFunc("GET /api/craft/bought", a.api(a.handleBought))
	mux.HandleFunc("GET /api/craft/sim", a.api(a.handleSim))
	mux.HandleFunc("POST /api/craft/sim", a.api(a.handleSimSet))
	mux.HandleFunc("POST /api/craft/sim/run", a.api(a.handleSimRun))
	mux.HandleFunc("GET /api/craft/over", a.api(a.handleCraftOver))
	mux.HandleFunc("POST /api/craft/trade", a.api(a.handleCraftTrade))
	mux.HandleFunc("GET /api/craft/bases", a.api(a.handleCraftBases))
	mux.HandleFunc("GET /api/craft/choices", a.api(a.handleCraftChoices))
	mux.HandleFunc("GET /api/glance", a.api(a.handleGlance))
	mux.HandleFunc("GET /api/status", a.api(a.handleStatus))
}

func (a *app) handleToolOpen(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Tool string `json:"tool"`
		Char string `json:"char"` // builds: whose
	}
	if !readBody(r, &in) || toolNames[in.Tool][0] == "" {
		return map[string]string{"error": "input.invalid"}
	}
	if in.Tool == "builds" {
		a.mu.Lock()
		a.buildLook, a.buildLooks = in.Char, a.buildLooks+1
		a.mu.Unlock()
		a.bump() // the window may be open already, at another character
	}
	if in.Tool == "craft" { // from the app it begins with the item (nixny, 30.12.: "crafting sollte immer bei 1 starten"); one that is open stays where it is
		a.openToolAt(in.Tool, "&start=1")
		return map[string]bool{"ok": true}
	}
	a.openTool(in.Tool)
	return map[string]bool{"ok": true}
}

// openBuilds shows the app window with the place in the profile where a build is added, for that character or else the one
// who plays: asked for in the overlay's menu and in the window "Builds". The page takes the wish back at once (goBuilds in
// charbuild.js).
func (a *app) openBuilds(char string) {
	a.mu.Lock()
	a.buildsAsked, a.buildsFor = time.Now(), char
	a.mu.Unlock()
	a.openWindow()
	a.bump()
}

// wantsBuilds: that was asked for and not taken up yet. Later than half a minute nobody expects the page to jump. a.mu is held.
func (a *app) wantsBuilds() bool { return time.Since(a.buildsAsked) < 30*time.Second }

func (a *app) handleBuildAdd(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Char string `json:"char"`
	}
	if !readBody(r, &in) {
		return map[string]string{"error": "input.invalid"}
	}
	a.openBuilds(in.Char)
	return map[string]bool{"ok": true}
}

func (a *app) handleBuildsAsked(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.buildsAsked = time.Time{}
	return map[string]bool{"ok": true}
}

// toolURL is a tool's page with the page secret.
func (a *app) toolURL(tool string) string { return a.toolURLAt(tool, "") }

// more: what else its page is told, "&name=value".
func (a *app) toolURLAt(tool, more string) string {
	return "http://" + a.host + "/tools.html?w=" + tool + more + "#" + a.secret
}

var toolFront = focusWindow // a variable for the tests

// openTool shows a tool's window, or brings it to the front; without a web view the browser shows it, like the
// dashboard (showDashWindow).
func (a *app) openTool(tool string) { a.openToolAt(tool, "") }

func (a *app) openToolAt(tool, more string) {
	url, kind := a.toolURLAt(tool, more), toolKind+tool
	t := &a.tools
	t.winMu.Lock()
	defer t.winMu.Unlock()
	if t.wins[tool] != nil {
		toolFront(kind)
		return
	}
	if webView2Version() == "" { // no windows of its own here: the browser
		openBrowser(url)
		return
	}
	cmd, err := a.startChild(kind, url)
	if err != nil {
		log.Printf("%s window: %v – using the browser", tool, err)
		openBrowser(url)
		return
	}
	if t.wins == nil {
		t.wins = map[string]*exec.Cmd{}
	}
	t.wins[tool] = cmd
	go func() {
		t0 := time.Now()
		err := cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		t.winMu.Lock()
		delete(t.wins, tool)
		t.winMu.Unlock()
		if err != nil && time.Since(t0) < 15*time.Second { // the window could not start: fall back
			log.Printf("%s window failed (%v) – using the browser", tool, err)
			openBrowser(url)
		}
	}()
}
