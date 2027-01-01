package main

// The full plan of the crafting helper over the game (nixny, 30.12.: for those who want all of it the same page as in the
// window, over the game), in a wide overlay window of its own. It is opened from the pinned card (itemcard.go) and used
// with the keys of the overlay's menus, ↑ ↓ ← → Enter Esc, which it holds while it is open and the game is in front.

import (
	"log"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"poecrew/app/craft"
)

const (
	planKind = "plan"           // the wide overlay's window kind ("-webwin plan")
	planTry  = 20 * time.Second // how long the plan has the keys after the last one
)

// overlayKind: a window that lies over the game, lets clicks through and never takes the focus.
func overlayKind(kind string) bool { return kind == "overlay" || kind == planKind || kind == cardKind }

// planKeys takes the menu keys for the plan or gives them back, as things are now. The plan is there until Esc (nixny, 30.12.);
// over the trade site or another program it would only be in the way, so there it is hidden. Its keys are Crew's for a while
// after a copy or a key: a click into the game or the chat takes them back, and copying the item again brings them.
func (a *app) planKeys(now time.Time) {
	a.mu.Lock()
	on, menu := a.set.Overlay && !a.set.OverlayHidden, a.menu.Open && !a.menu.Rest
	corner, _, _, _ := a.set.OverlayLook()
	under := corner[1] == 'c' && a.menu.Open && a.menu.Rest
	choosing := a.keysFree // a new key is being chosen in the app: it has to get them all
	a.mu.Unlock()
	if corner[1] == 'c' && (menu || a.itemShown(now)) { // it would lie over them there
		on = false
	}
	st, click := &a.tools.craft, a.tools.item.clickAt.Load()
	st.mu.Lock()
	seen := st.plan && on && st.front.Load()
	if !seen {
		st.shown = false
	}
	if !seen || menu || click > st.at.UnixNano() {
		st.chat = true
	}
	held := seen && !st.chat && !choosing && now.Sub(st.at) < planTry
	esc := seen && !menu && !choosing
	st.mu.Unlock()
	if seen && under { // in the middle the plan lies over the glance
		a.menuOver()
	}
	if !seen {
		a.windowStop(planKind)
	} else if !a.windowRuns(planKind) {
		go a.planOpen()
	}
	news := st.held.Swap(held) != held
	if news = st.esc.Swap(esc) != esc || news; news {
		a.bump()
		hotkeysChanged(a)
	}
}

// planMine: the item was copied again. The plan has the keys once more.
func (a *app) planMine(now time.Time) {
	if a.itemShown(now) { // beside the plan that is the price of an orb: it has been read
		a.itemDone()
	}
	st := &a.tools.craft
	st.mu.Lock()
	st.at, st.chat = now, false
	st.mu.Unlock()
	a.planKeys(time.Now())
	a.bump()
}

// planLeave gives its keys to the game.
func (a *app) planLeave() {
	st := &a.tools.craft
	st.mu.Lock()
	st.chat = true
	st.mu.Unlock()
	a.planKeys(time.Now())
}

var menuKeyNames = []string{"up", "down", "left", "right", "enter", "esc"}

// heldKeys are the menu keys the app holds now: all of them while one of the two menus is open or the plan has them, up to
// four for the card of a copied item, and Esc alone for what only waits to be closed. a.mu is held.
func (a *app) heldKeys() []string {
	st := &a.tools.craft
	if a.menu.Open && !a.menu.Rest && !a.menu.away || st.held.Load() {
		return menuKeyNames
	}
	it, keys := &a.tools.item, []string(nil)
	if it.held.Load() { // only Enter waits (itemGrace): it could have been meant for the chat
		keys = append(keys, "enter")
	}
	if it.named.Load() && it.choice.Load() {
		keys = append(keys, "up", "down")
	}
	if it.esc.Load() || st.esc.Load() || a.menu.Open && st.front.Load() && !a.keysFree {
		keys = append(keys, "esc")
	}
	return keys
}

func (a *app) keysHeld() bool { return len(a.heldKeys()) > 0 }

// planShow opens the plan.
func (a *app) planShow() {
	st, now := &a.tools.craft, time.Now()
	st.mu.Lock()
	st.plan, st.shown, st.chat, st.at, st.row, st.rows = true, false, false, now, 0, 0
	st.mu.Unlock()
	a.planKeys(now)
}

// planShut closes it and tells whether it was open.
func (a *app) planShut() bool {
	st := &a.tools.craft
	st.mu.Lock()
	was := st.plan
	st.plan = false
	st.mu.Unlock()
	if was {
		a.planKeys(time.Now())
	}
	return was
}

// planMenuKey is a key while the plan has them. It returns whether it keeps them.
func (a *app) planMenuKey(key string) bool {
	st := &a.tools.craft
	had := st.held.Load()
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
	case "enter": // the browser comes to the front, and with it the keys go back
		st.chat = true
	case "esc":
		st.plan = false
	}
	st.mu.Unlock()
	switch key {
	case "enter":
		go openBrowser(tradeURL(a.craftLeague(), a.craftSold()))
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
	if key == "esc" && had {
		a.menuGoesOn()
	}
	if key == "esc" {
		a.pinBack()
	}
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
			a.pinBack()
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
	keys := st.held.Load()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.shown = true
	if rows > 0 {
		st.rows, st.row = rows, min(st.row, rows-1)
	}
	return map[string]any{"n": a.changes.Load(), "row": st.row, "keys": keys, "size": size, "opacity": opacity}
}

// handleCraftTrade opens the official trade site from the window, as Enter does in the game.
func (a *app) handleCraftTrade(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Goal  string `json:"goal"` // one that has this goal already, to go on with (handleBought)
		Fixed bool   `json:"fixed"`
	}
	sold := a.craftSold()
	if readBody(r, &in) && in.Goal != "" {
		m := craft.ByID(in.Goal)
		if m == nil || sold.base == "" {
			return map[string]string{"error": "input.invalid"}
		}
		fixed, more := simBought(craft.FindBase(sold.base), 1, craft.Goal{Mod: m}, in.Fixed).Sought()
		sold = soldItem{base: sold.base, rarity: map[bool]string{true: "rare", false: "magic"}[in.Fixed], all: append(fixed, more...)}
	}
	go openBrowser(tradeURL(a.craftLeague(), sold))
	return map[string]bool{"ok": true}
}

// craftSold is the search for a finished one: the same kind of item with all the goals. Without goals it is for items like
// this one.
func (a *app) craftSold() soldItem {
	a.tools.craft.mu.Lock()
	f := a.tools.craft.item
	a.tools.craft.mu.Unlock()
	if f == nil {
		return soldItem{}
	}
	goals := craftGoals(a.planNow(f.Base), f.Base)
	if len(goals) == 0 {
		return soldLike(f)
	}
	out, some := soldItem{base: f.Base.En, rarity: "rare"}, []craft.Goal{}
	for _, g := range goals {
		if g.Any > 0 {
			some, out.least = append(some, g), g.Any
		}
	}
	out.all = craft.SoughtGoals(slices.DeleteFunc(goals, func(g craft.Goal) bool { return g.Any > 0 }))
	out.some = craft.SoughtGoals(some)
	return out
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
