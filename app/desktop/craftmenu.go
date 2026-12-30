package main

// The full plan of the crafting helper over the game (nixny, 30.12.: for those who want all of it the same page as in the
// window, over the game), in a wide overlay window of its own. It is opened from the card of the item (itemcard.go) and used
// with the keys of the overlay's menus, ↑ ↓ ← → Enter Esc, which it holds while it is open and the game is in front.

import (
	"log"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"time"
)

const (
	planKind = "plan"           // the wide overlay's window kind ("-webwin plan")
	planTry  = 20 * time.Second // how long the example has the keys after the last one: they are missing everywhere meanwhile
)

// overlayKind: a window that lies over the game, lets clicks through and never takes the focus.
func overlayKind(kind string) bool { return kind == "overlay" || kind == planKind || kind == cardKind }

// planKeys takes the menu keys for the plan or gives them back, as things are now.
func (a *app) planKeys(now time.Time) {
	a.mu.Lock()
	on := a.set.Overlay && !a.set.OverlayHidden && !a.menu.Open
	choosing := a.keysFree // a new key is being chosen in the app: it has to get them all
	a.mu.Unlock()
	st := &a.tools.craft
	st.mu.Lock()
	if st.front.Load() {
		st.try = false // from here on as in the game
	}
	// Over the trade site or another program it would only be in the way, and an example nobody goes through is not left lying.
	if st.plan && (!on || !st.front.Load() && !st.try || st.try && now.Sub(st.at) >= planTry) {
		st.plan = false
	}
	on = st.plan
	st.mu.Unlock()
	if !on {
		a.windowStop(planKind)
	}
	on = on && !choosing
	if st.held.Swap(on) != on {
		a.bump()
		hotkeysChanged(a)
	}
}

var menuKeyNames = []string{"up", "down", "left", "right", "enter", "esc"}

// heldKeys are the menu keys the app holds now: all of them while one of the two menus or the plan is open, four for the card
// of a copied item. a.mu is held.
func (a *app) heldKeys() []string {
	if a.menu.Open || a.tools.craft.held.Load() {
		return menuKeyNames
	}
	it, keys := &a.tools.item, []string(nil)
	if !it.named.Load() {
		return nil
	}
	if it.choice.Load() {
		keys = append(keys, "up", "down")
	}
	if it.held.Load() { // only Enter waits (itemGrace): it could have been meant for the chat
		keys = append(keys, "enter")
	}
	return append(keys, "esc")
}

func (a *app) keysHeld() bool { return len(a.heldKeys()) > 0 }

// planShow opens the plan; try: without the game, for the example.
func (a *app) planShow(try bool) {
	st, now := &a.tools.craft, time.Now()
	st.mu.Lock()
	st.plan, st.shown, st.try, st.at, st.row, st.rows = true, false, try, now, 0, 0
	st.mu.Unlock()
	a.planKeys(now)
	go a.planOpen()
}

// planShut closes it and tells whether it was open.
func (a *app) planShut() bool {
	st := &a.tools.craft
	st.mu.Lock()
	was := st.plan
	st.plan, st.try = false, false
	st.mu.Unlock()
	if was {
		a.planKeys(time.Now())
	}
	return was
}

// planMenuKey is a key while the plan has them. It returns whether it keeps them.
func (a *app) planMenuKey(key string) bool {
	st := &a.tools.craft
	st.mu.Lock()
	st.at = time.Now()
	if key != "esc" && !st.shown { // its window takes a moment to start: nobody sees yet what a key would do
		st.mu.Unlock()
		return st.held.Load()
	}
	item, ways := st.item, st.res.Ways
	switch key {
	case "down":
		st.row = min(st.row+1, max(st.rows-1, 0))
	case "up":
		st.row = max(st.row-1, 0)
	case "enter", "esc":
		st.plan = false
	}
	st.mu.Unlock()
	switch key {
	case "enter": // the browser comes to the front, and with it the keys go back
		go openBrowser(tradeURL(a.craftLeague(), soldItem{}))
	case "left", "right":
		if len(ways) > 1 {
			p, step := a.planNow(item.Base), 1
			if key == "left" {
				step = len(ways) - 1
			}
			p.Way = ways[(slices.Index(ways, craftChosen(ways, p.Way))+step)%len(ways)].Kind
			a.keepPlan(p)
		}
	}
	a.planKeys(time.Now())
	a.bump()
	return st.held.Load()
}

// planOpen shows the full plan over the game: the window's page (crafting.js) in an overlay window, which runs only while it
// is open. Without a web view the browser shows the page as it is.
func (a *app) planOpen() {
	t := &a.tools
	url := "http://" + a.host + "/tools.html?w=craft&over=1#" + a.secret
	if webView2Version() == "" {
		a.planShut()
		a.openTool("craft")
		return
	}
	t.winMu.Lock()
	defer t.winMu.Unlock()
	t.craft.mu.Lock()
	want := t.craft.plan
	t.craft.mu.Unlock()
	if !want || t.wins[planKind] != nil {
		return
	}
	cmd, err := a.startChild(planKind, url)
	if err != nil {
		log.Printf("crafting plan over the game: %v", err)
		go a.planShut()
		return
	}
	if t.wins == nil {
		t.wins = map[string]*exec.Cmd{}
	}
	t.wins[planKind] = cmd
	go func() {
		err := cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		t.winMu.Lock()
		mine := t.wins[planKind] == cmd
		if mine {
			delete(t.wins, planKind)
		}
		t.winMu.Unlock()
		if mine { // it ended by itself
			log.Printf("crafting plan over the game ended: %v", err)
			a.planShut()
		}
	}()
}

// handleCraftOver is what the plan over the game asks for many times a second while it is open: which row the keys are on.
// rows: how many it has.
func (a *app) handleCraftOver(w http.ResponseWriter, r *http.Request) any {
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	a.mu.Lock()
	_, size, opacity, _ := a.set.OverlayLook()
	a.mu.Unlock()
	st := &a.tools.craft
	st.mu.Lock()
	defer st.mu.Unlock()
	st.shown = true
	if rows > 0 {
		st.rows, st.row = rows, min(st.row, rows-1)
	}
	return map[string]any{"n": a.changes.Load(), "row": st.row, "size": size, "opacity": opacity}
}

// handleCraftTrade opens the official trade site from the window, as Enter does in the game.
func (a *app) handleCraftTrade(w http.ResponseWriter, r *http.Request) any {
	go openBrowser(tradeURL(a.craftLeague(), soldItem{}))
	return map[string]bool{"ok": true}
}

// craftLeague is the league of the answer's prices.
func (a *app) craftLeague() string {
	st := &a.tools.craft
	st.mu.Lock()
	defer st.mu.Unlock()
	if p := st.res.prices; p != nil && p.leaguePrices != nil {
		return p.Name
	}
	return ""
}

// planWidth is how wide the plan is on a screen of that size, in the same unit: as far as it goes the gap the game leaves
// between stash and inventory, each about 0.61 times as wide as the screen is high. one is a pixel at 100 %.
func planWidth(screenW, screenH, size int, one float64) int {
	px := func(n int) int { return int(float64(n) * one) }
	gap := screenW - screenH*122/100
	return min(max(min(px(760*size/100), gap), px(600)), screenW)
}
