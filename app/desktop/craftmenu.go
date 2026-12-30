package main

// The crafting helper over the game (nixny, 30.12.: "eine quick view als 3. overlay ingame", and for those who want all of
// it the same page as in the window, over the game): the small card with the next click, and the full plan in a wide
// overlay window of its own. Both are used with the keys of the overlay's menus, ↑ ↓ ← → Enter Esc: the plan holds them
// while it is open, the card only for craftHold after the last press, since it stays while the player goes on in the game,
// whose chat opens with Enter. Neither holds them while another program is in front.

import (
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"time"
)

const (
	craftHold = 30 * time.Second
	planKind  = "plan" // the wide overlay's window kind ("-webwin plan")
)

// overlayKind: a window that lies over the game, lets clicks through and never takes the focus.
func overlayKind(kind string) bool { return kind == "overlay" || kind == planKind }

// craftKeys takes the menu keys for the card or gives them back, as things are now.
func (a *app) craftKeys(now time.Time) {
	a.mu.Lock()
	on := a.set.Overlay && !a.set.OverlayHidden && !a.menu.Open
	a.mu.Unlock()
	st := &a.tools.craft
	st.mu.Lock()
	if st.front.Load() {
		st.try = false // from here on as in the game
	}
	front := st.front.Load() || st.try
	// Over the trade site or another program it would only be in the way, and an example nobody goes through is not left lying.
	if st.plan && (!on || !front || st.try && now.Sub(st.at) >= liveAfterShow) {
		st.plan = false
	}
	noted := !st.plan && st.note != "" && now.Sub(st.noteAt) < craftNoted                                                                      // a note is in the card's place and names no keys
	on = on && !noted && front && st.shown(now) && (st.plan || now.Before(st.until)) && (runtime.GOOS != "windows" || webView2Version() != "") // without it there is no card to see
	plan := st.plan
	st.mu.Unlock()
	on = on && (plan || !a.itemShown(now)) // the value's card is in its place
	if !plan {
		a.planClose()
	}
	if st.held.Swap(on) != on {
		a.bump()
		hotkeysChanged(a)
	}
}

// shown tells whether the card is to be seen: craftShown after the last press, with the full plan open for as long as that is.
// st.mu is held.
func (st *craftState) shown(now time.Time) bool {
	return st.open && (st.plan || now.Sub(st.at) < craftShown)
}

var menuKeyNames = []string{"up", "down", "left", "right", "enter", "esc"}

// heldKeys are the menu keys the app holds now: all of them while one of the two menus is open or the crafting card has
// them, Enter alone for the card with an item's value (itemcopy.go). a.mu is held.
func (a *app) heldKeys() []string {
	if a.menu.Open || a.tools.craft.held.Load() {
		return menuKeyNames
	}
	if a.tools.item.held.Load() {
		return []string{"enter"}
	}
	return nil
}

func (a *app) keysHeld() bool { return len(a.heldKeys()) > 0 }

// craftClose takes card and plan away, for one of the two menus: only one of the three is open.
func (a *app) craftClose() {
	st := &a.tools.craft
	st.mu.Lock()
	st.open, st.plan, st.try = false, false, false
	st.mu.Unlock()
	a.planClose()
	if st.held.Swap(false) {
		a.bump()
		hotkeysChanged(a)
	}
}

// craftMenuKey is a key while the card has them. It returns whether it keeps them.
func (a *app) craftMenuKey(key string) bool {
	st, now := &a.tools.craft, time.Now()
	st.mu.Lock()
	st.at, st.until = now, now.Add(craftHold)
	item, ways, plan := st.item, st.res.Ways, st.plan
	st.mu.Unlock()
	goals := item != nil && len(craftGoals(a.planNow(item.Base), item.Base)) > 0
	switch key {
	case "esc": // from the plan back to the card, from there back to the game
		st.mu.Lock()
		if !st.plan {
			st.open, st.try, st.with = false, false, time.Time{}
		}
		st.plan = false
		st.mu.Unlock()
	case "enter": // the browser comes to the front, and with it the keys go back
		st.mu.Lock()
		st.plan, st.until = false, time.Time{}
		if !goals {
			st.open = false
		}
		st.mu.Unlock()
		if goals {
			go openBrowser(tradeURL(a.craftLeague(), [2]string{}))
		} else {
			go a.openTool("craft")
		}
	case "down", "up":
		st.mu.Lock()
		switch {
		case plan && key == "down":
			st.row = min(st.row+1, max(st.rows-1, 0))
		case plan:
			st.row = max(st.row-1, 0)
		case key == "down" && goals:
			st.plan, st.row, st.rows, st.planSeen = true, 0, 0, time.Time{}
		}
		open := st.plan && !plan
		st.mu.Unlock()
		if open {
			go a.planOpen()
		}
	case "left", "right":
		if len(ways) > 1 && goals {
			p, step := a.planNow(item.Base), 1
			if key == "left" {
				step = len(ways) - 1
			}
			p.Way = ways[(slices.Index(ways, craftChosen(ways, p.Way))+step)%len(ways)].Kind
			a.keepPlan(p)
		}
	}
	a.craftKeys(now)
	a.bump()
	return st.held.Load()
}

// planOpen shows the full plan over the game: the window's page (crafting.js) in an overlay window, which runs only while it
// is open. Without a web view the browser shows the page as it is.
func (a *app) planOpen() {
	t := &a.tools
	url := "http://" + a.host + "/tools.html?w=craft&over=1#" + a.secret
	if webView2Version() == "" {
		a.planGone()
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
		go a.planGone()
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
		if mine { // it ended by itself: the card is there again
			log.Printf("crafting plan over the game ended: %v", err)
			a.planGone()
		}
	}()
}

func (a *app) planGone() {
	st := &a.tools.craft
	st.mu.Lock()
	st.plan = false
	st.mu.Unlock()
	a.craftKeys(time.Now())
	a.bump()
}

func (a *app) planClose() {
	t := &a.tools
	t.winMu.Lock()
	cmd := t.wins[planKind]
	delete(t.wins, planKind)
	t.winMu.Unlock()
	if cmd != nil {
		cmd.Process.Kill()
	}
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
	if rows > 0 {
		st.rows, st.row = rows, min(st.row, rows-1)
		if st.planSeen.IsZero() { // drawn: the card makes room for it
			st.planSeen = time.Now()
			a.bump()
		}
	}
	return map[string]any{"n": a.changes.Load(), "row": st.row, "size": size, "opacity": opacity}
}

// handleCraftTrade opens the official trade site from the window, as Enter does in the game.
func (a *app) handleCraftTrade(w http.ResponseWriter, r *http.Request) any {
	go openBrowser(tradeURL(a.craftLeague(), [2]string{}))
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
