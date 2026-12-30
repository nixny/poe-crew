package main

// The card of a copied item (nixny, 30.12.: "strg c als only shortcut", one card "nähe mouse", "mit pfeiltasten auswählen ob
// craftingseite oder handelsseite"): what it is worth, what it rolled and what is free on it, and below that the two ways
// on, one under the other. ↑ ↓ choose one, Enter opens it, Esc closes the card. While the player crafts that item, Crafting is chosen already
// and the next click stands there; Enter opens the full plan over the game (craftmenu.go).
//
// These four keys are Crew's only as long as the card is there, and it is there only while the game is in front. Only a new
// copy or a key of the player's brings a card: one that is gone never comes back by itself. Enter opens the game's chat as
// well: a card that found it pressed since the copy names no keys and has none, one that has just appeared leaves them to the
// game for a moment (itemGrace), and a chat opened while it is there takes them back (lookEnter).
//
// The card has a window of its own, a narrow column that goes beside the mouse for every new card (webwin_windows.go,
// mac_darwin.go): the crew's cards stay in their corner, and nothing ever covers the whole game.

import (
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	cardKind  = "card"                 // the window's kind ("-webwin card")
	cardLook  = 12 * time.Second       // how long the card stays after the last key
	cardCraft = 45 * time.Second       // and at the item that is crafted: its next click is done meanwhile
	cardNote  = 6 * time.Second        // and where there is nothing to choose: it is only read
	cardLate  = 5 * time.Second        // an answer that took longer names no keys: the player is on to something else, maybe the chat
	cardPoll  = 20 * time.Second       // how long the page's question waits for something new
	cardStep  = 25 * time.Millisecond  // and how often it looks
	cardIdle  = 100 * time.Millisecond // the same while the game is not in front
	cardAgain = time.Minute            // a window that ended right after its start is not started again for so long
)

// itemGrace: nobody answers to a card that has just appeared, so a key that early is for the game, and an Enter takes the keys
// off the card (Windows test, 30.12.). A variable for the tests.
var itemGrace = 300 * time.Millisecond

const (
	pickTrade = "trade"
	pickCraft = "craft"
)

// itemCard is the card on the screen; itemState.mu guards it.
type itemCard struct {
	n      int64 // which one: the page puts every new one beside the mouse
	x      *itemAnswer
	f      *craft.Found // nil: nothing the crafting helper knows
	why    string       // and that is worth a word: its tiers are missing ("short"), or it is not identified ("unknown")
	picks  []string     // the ways on, in their order
	pick   string       // the chosen one
	crafts bool         // the crafting helper is at it: its next click is on the card
	try    bool         // the example from the settings: there without the game
	quiet  bool         // it has no keys
	chat   bool         // Enter was pressed since asked: the chat is open, and it needs the next one; or the game was clicked
	asked  time.Time    // copied, or the key pressed; also the last press that was Crew's own (mine)
	due    bool         // on its way to its page
	from   time.Time    // since when it can have the keys
	until  time.Time    // how long it is there, or while it is due how long it is waited for
}

func (c *itemCard) there(now time.Time) bool { return !c.due && now.Before(c.until) }

func (c *itemCard) hold(now time.Time) {
	if c.until = now.Add(cardLook); len(c.picks) == 0 {
		c.until = now.Add(cardNote)
	} else if c.crafts && !c.try { // the example has the keys everywhere: not longer than it must
		c.until = now.Add(cardCraft)
	}
}

// mine: this press was the player's copying once more, or an arrow the card has. On a Mac nobody can tell it from Enter
// (lastEnter), so what was pressed until now is no reason to leave the keys to the chat.
func (c *itemCard) mine(now time.Time) { c.asked, c.chat = now, false }

// itemAsk looks the item up and shows its card, unless something newer was asked for meanwhile (then seq is not n any
// more). pick: the way on that is asked for; "": as things are. again: this copy had its answer already.
func (a *app) itemAsk(text string, n int64, asked time.Time, pick string, again bool) {
	c := &a.tools.craft
	f, err := craft.Read(text)
	crafts := err == nil && (pick == pickCraft || pick == "" && a.craftGoesOn(f, asked))
	if crafts && !(again && a.craftKept(text, asked)) { // looked at once more it is no click that changed nothing
		a.craftPressed(f, text)
	}
	c.mu.Lock()
	plan := c.plan
	c.mu.Unlock()
	if plan {
		if crafts { // the plan lies over the game and goes on with it
			return
		}
		a.planShut()
	}
	card := itemCard{n: n, asked: asked, crafts: crafts, due: true}
	if err == nil {
		if card.f = f; crafts && pick == "" && craftDone(f, craftGoals(a.planNow(f.Base), f.Base)) {
			card.pick = pickTrade // nothing is left to click: now it is about what it brings
		}
	} else if why := craftError(err); why == "short" || why == "unknown" {
		card.why = why
	}
	go func() {
		card.x = a.checkText(text)
		a.awaitCard()
		a.cardPut(card, n)
	}()
}

// cardPut puts a card on its way to its page, unless seq has gone on.
func (a *app) cardPut(card itemCard, n int64) {
	st := &a.tools.item
	st.mu.Lock()
	defer a.bump()
	defer st.mu.Unlock()
	if st.seq.Load() != n {
		return
	}
	now := time.Now()
	if card.x.tradeable() {
		card.picks = append(card.picks, pickTrade)
	}
	if card.f != nil && card.x.Craft && card.f.Stuck == "" { // a corrupted one takes no click any more
		card.picks = append(card.picks, pickCraft)
	}
	if slices.Contains(card.picks, card.pick) { // asked for
	} else if card.crafts && slices.Contains(card.picks, pickCraft) {
		card.pick = pickCraft
	} else if len(card.picks) > 0 {
		card.pick = card.picks[0]
	}
	card.quiet = card.quiet || len(card.picks) == 0 || now.Sub(card.asked) >= cardLate
	if st.twice.After(card.asked) {
		card.asked = st.twice
	}
	card.until = now.Add(cardLate) // nobody asked for it by then: there is no page
	st.card = card
}

// tradeable: worth a look at the trade site. What the exchange trades is bought there, in the game.
func (x *itemAnswer) tradeable() bool {
	return x.Craft || x.How == "unique" || x.How == "rare" || x.How == "none" || x.unique // its price may be out of reach
}

// trade is the trade site's page for it.
func (x *itemAnswer) trade() string {
	if x == nil {
		return tradeURL("", soldItem{})
	}
	return tradeURL(x.League, x.sold)
}

// ── The keys ──

// The card has ↑ ↓ (where there is something to choose), Enter and Esc of the menu keys (heldKeys); ← → stay the game's.
// Esc closes the card and nothing else (nixny, 30.12.).

// itemKeys takes the keys for the card or gives them back, as things are now, and takes the card away once its time is
// over or the game is no longer in front.
func (a *app) itemKeys(now time.Time) {
	st, c := &a.tools.item, &a.tools.craft
	if st.named.Load() && !st.held.Load() { // the last look for Enter comes right before the keys are taken
		a.lookEnter()
	}
	a.mu.Lock()
	free := a.set.Overlay && !a.set.OverlayHidden && !a.menu.Open
	choosing := a.keysFree // a new key is being chosen in the app: it has to get them all
	a.mu.Unlock()
	st.mu.Lock()
	card, gone, wait := &st.card, false, false
	if c.front.Load() {
		card.try = false // from here on as in the game
	}
	free = free && (c.front.Load() || card.try)
	if !card.until.IsZero() && (!now.Before(card.until) || !card.due && !free) {
		*card, gone = itemCard{}, true
	}
	if card.there(now) && !st.held.Load() && !card.try && !card.chat && st.enterAt.Load() >= card.asked.Add(-enterLead).UnixNano() {
		if card.chat = now.UnixNano()-st.enterAt.Load() >= int64(enterVague); !card.chat {
			wait = true // it may be an arrow of the card's own, which is on its way (cardPick)
		}
	}
	if card.there(now) && !card.try && st.clickAt.Load() > card.asked.UnixNano() {
		card.chat = true // the player is at the game again: copying once more brings the keys back
	}
	named := card.there(now) && !card.quiet && !card.chat && !choosing
	on := named && !wait && !now.Before(card.from)
	news, changed, two := st.named.Swap(named) != named, st.held.Swap(on) != on, len(card.picks) > 1
	changed = st.choice.Swap(two) != two || changed
	st.mu.Unlock()
	if gone || news {
		a.bump()
	}
	if changed || news {
		hotkeysChanged(a)
	}
}

// itemDone takes the card away, and one that is still on its way.
func (a *app) itemDone() {
	st := &a.tools.item
	st.mu.Lock()
	st.seq.Add(1)
	was := !st.card.until.IsZero()
	st.card = itemCard{}
	st.mu.Unlock()
	a.itemKeys(time.Now())
	if was {
		a.bump()
	}
}

// cardShut is itemDone for a key of the player's: that is heard.
func (a *app) cardShut() {
	a.tools.item.shut.Add(1)
	a.itemDone()
}

// itemShown: the card is there.
func (a *app) itemShown(now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.card.there(now)
}

// cardPick chooses a way on. Crafting lets the helper look at the item: only then, so what is only looked at takes nothing
// from the item the player is at.
func (a *app) cardPick(pick string) {
	st, now := &a.tools.item, time.Now()
	st.mu.Lock()
	card := &st.card
	if !card.there(now) || !slices.Contains(card.picks, pick) {
		st.mu.Unlock()
		return
	}
	card.pick = pick
	card.mine(now)
	take := pick == pickCraft && !card.crafts
	card.crafts = card.crafts || take
	card.hold(now)
	f, x := card.f, card.x
	st.mu.Unlock()
	if take {
		a.craftPressed(f, x.text)
	}
	a.bump()
}

// cardMenuKey is a key while the card has them. It returns whether it keeps them.
func (a *app) cardMenuKey(key string) bool {
	st, now := &a.tools.item, time.Now()
	st.mu.Lock()
	card := st.card
	st.mu.Unlock()
	switch {
	case !card.there(now):
	case key == "up" || key == "down":
		if n := len(card.picks); n > 0 { // it stops at the ends: copy, down and Enter is the same way every time
			i := slices.Index(card.picks, card.pick) + 1
			if key == "up" {
				i -= 2
			}
			card.pick = card.picks[max(0, min(i, n-1))]
		}
		a.cardPick(card.pick)
	case key == "enter":
		a.cardOpen(card)
	default:
		a.cardShut()
	}
	a.itemKeys(time.Now())
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.keysHeld()
}

// cardOpen opens what is chosen: the trade site, the plan over the game, or the window to say first what is wanted.
func (a *app) cardOpen(card itemCard) {
	if front, known := core.GameFocused(); known && !front && !card.try { // the player has left the game a moment ago
		a.itemDone()
		return
	}
	if card.pick == "" { // the next card has taken the place a moment ago, and it has nothing to open
		return
	}
	if card.pick == pickTrade {
		a.cardShut()
		go openBrowser(card.x.trade())
		return
	}
	if !card.crafts {
		a.craftPressed(card.f, card.x.text)
	}
	a.cardShut()
	if len(craftGoals(a.planNow(card.f.Base), card.f.Base)) == 0 {
		go a.openTool("craft")
		return
	}
	a.planShow(card.try)
}

// cardKey is one of the two keys a player may set for the card (hotkeys.go; they have none by default): it shows the card for
// what is in the clipboard, and pressed again closes it. The crafting key chooses Crafting on it.
func (a *app) cardKey(pick string) {
	st := &a.tools.item
	if !st.busy.CompareAndSwap(false, true) {
		return
	}
	defer st.busy.Store(false)
	a.menuOver()                           // only one of them is open
	if a.planShut() && pick == pickCraft { // asked for its card the plan makes way for it
		return
	}
	now, n := time.Now(), copyCount()
	st.mu.Lock()
	card := st.card
	st.mu.Unlock()
	again := st.copied.Load() == n
	if card.there(now) && again && card.n == st.seq.Load() && !card.try { // the one of this copy, not of the one before
		if pick == pickCraft && card.pick != pickCraft && slices.Contains(card.picks, pickCraft) {
			a.cardPick(pickCraft)
		} else {
			a.cardShut()
		}
		a.itemKeys(time.Now())
		return
	}
	st.copied.Store(n)
	seq, text := st.seq.Add(1), clipboard() // read right now: a moment later something else may have been copied
	st.took(n, text, now)
	a.itemAsk(text, seq, now, pick, again)
}

// cardTry shows an example from the settings, without the game; asked for again it goes.
func (a *app) cardTry() {
	st, now := &a.tools.item, time.Now()
	st.mu.Lock()
	open := st.card.try && st.card.there(now)
	st.mu.Unlock()
	a.planShut()
	a.itemDone()
	f, text, plan := craftSample(a.itemLang())
	if open || f == nil {
		return
	}
	n := st.seq.Load()
	a.craftTake(f, text, plan)
	a.craftAsk()
	x := a.checkText(text)
	a.awaitCard()
	a.cardPut(itemCard{n: n, x: x, f: f, crafts: true, try: true, due: true, asked: time.Now()}, n)
}

// ── The page ──

// cardView is what the card's page shows; nil: nothing. It takes a card that is on its way.
func (a *app) cardView(now time.Time) map[string]any {
	st := &a.tools.item
	a.lookEnter()
	st.mu.Lock()
	if st.card.due && st.card.n == st.seq.Load() && now.Before(st.card.until) { // else the next one is on its way already
		st.card.due, st.card.from = false, now.Add(itemGrace)
		st.card.hold(now)
	}
	st.mu.Unlock()
	a.itemKeys(now)
	st.mu.Lock()
	card, named := st.card, st.named.Load()
	st.mu.Unlock()
	if !card.there(now) {
		return nil
	}
	out := map[string]any{"n": card.n, "price": card.x.in(a.itemLang()), "picks": card.picks, "pick": card.pick, "keys": named, "why": card.why}
	switch {
	case card.crafts:
		out["craft"] = a.craftView(false)
	case card.f != nil:
		goals := craftGoals(a.planNow(card.f.Base), card.f.Base)
		out["item"], _ = a.craftItem(card.f, goals)
		out["aims"] = len(goals) > 0 // chosen for its kind before: Crafting goes on with them
	}
	return out
}

// handleItemCard is the question of the card's page. It is answered when there is something new, so a card is there at once
// and the page asks next to nothing while there is none.
func (a *app) handleItemCard(w http.ResponseWriter, r *http.Request) any {
	st := &a.tools.item
	st.pages.Add(1)
	defer st.pages.Add(-1)
	if seen, err := strconv.ParseInt(r.URL.Query().Get("wait"), 10, 64); err == nil {
		for t0 := time.Now(); int64(a.changes.Load()) == seen && r.Context().Err() == nil && time.Since(t0) < cardPoll; {
			if a.tools.craft.front.Load() || a.itemShown(time.Now()) {
				time.Sleep(cardStep)
			} else {
				time.Sleep(cardIdle)
			}
			a.itemKeys(time.Now())
		}
	}
	if r.Context().Err() != nil { // the window has gone: a card on its way waits for the next one
		return nil
	}
	seen := a.changes.Load() // before looking: what changes from here on is new to the page
	card := a.cardView(time.Now())
	a.mu.Lock()
	defer a.mu.Unlock()
	_, size, opacity, volume := a.set.OverlayLook()
	return map[string]any{"seen": seen, "card": card, "shut": st.shut.Load(), "lang": a.set.Lang, "size": size, "opacity": opacity, "volume": volume,
		"ui_sound": !a.set.UISoundOff && !a.set.OverlayMuted, "ui_volume": a.set.ClickVolume()}
}

// ── The window ──

// cardWindow starts the card's window if there is none. It stays while the overlay's does: starting one takes a second.
func (a *app) cardWindow() {
	if !a.overlayWanted() || webView2Version() == "" {
		return
	}
	a.mu.Lock()
	on := a.set.Overlay
	a.mu.Unlock()
	t := &a.tools
	t.winMu.Lock()
	defer t.winMu.Unlock()
	if !on || t.wins[cardKind] != nil || time.Since(t.cardFell) < cardAgain {
		return
	}
	began := time.Now()
	cmd, err := a.startChild(cardKind, "http://"+a.host+"/card.html#"+a.secret)
	if err != nil {
		log.Printf("item card: %v", err)
		return
	}
	if t.wins == nil {
		t.wins = map[string]*exec.Cmd{}
	}
	t.wins[cardKind] = cmd
	go func() {
		err := cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		a.cardEnded(cmd, began, err)
	}()
}

// cardEnded: the card's window is gone, by itself or stopped. Without one there is no card to see, so its keys go back.
func (a *app) cardEnded(cmd *exec.Cmd, began time.Time, err error) {
	t := &a.tools
	t.winMu.Lock()
	if t.wins[cardKind] == cmd { // by itself: the next card starts another one
		log.Printf("item card ended: %v", err)
		delete(t.wins, cardKind)
		if time.Since(began) < 5*time.Second {
			t.cardFell = time.Now()
		}
	}
	none := t.wins[cardKind] == nil
	t.winMu.Unlock()
	if none && a.itemShown(time.Now()) { // one that is still on its way waits for the next window
		a.itemDone()
	}
}

// awaitCard gives the card's window the moment it needs to come.
func (a *app) awaitCard() {
	a.cardWindow()
	for t0 := time.Now(); a.tools.item.pages.Load() == 0 && time.Since(t0) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
		if !a.windowRuns(cardKind) {
			return // there is none to wait for
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.set.CardUsed { // from now on the window comes with the game (cardSoon)
		a.set.CardUsed = true
		a.save()
	}
}

// cardSoon has the window ready before the first copy, for a player who has used the card before.
func (a *app) cardSoon() {
	a.mu.Lock()
	used := a.set.CardUsed
	a.mu.Unlock()
	if used && a.copyCards() {
		a.cardWindow()
	}
}

func (a *app) windowRuns(kind string) bool {
	a.tools.winMu.Lock()
	defer a.tools.winMu.Unlock()
	return a.tools.wins[kind] != nil
}

// windowStop ends a window that lies over the game.
func (a *app) windowStop(kind string) {
	t := &a.tools
	t.winMu.Lock()
	cmd := t.wins[kind]
	delete(t.wins, kind)
	t.winMu.Unlock()
	if cmd != nil {
		cmd.Process.Kill()
	}
}

// cardsClose takes card and plan away, for one of the two menus.
func (a *app) cardsClose() {
	a.itemDone()
	a.planShut()
}

// cardAside is how far beside the mouse the card's column begins, in percent of the whole screen's height, for that is what the game fills: half the width of the
// game's own box about the item. Estimated, not yet measured in the game (Design, 30.12.).
const cardAside = 21

// cardPlace is where the card's column of width w goes, on a screen from left to right and top to bottom with the mouse at
// mx, my, all in the same unit; high: the height of the whole screen, with the bars that are left out of top to bottom. Beside the game's own box about the item. That one hangs over the mouse and never past an
// edge. The card goes to the side with more room. y: how far down the mouse is, 0 to 1.
func cardPlace(mx, my, left, top, right, bottom, high, w int) (x int, y float64) {
	half := high * cardAside / 100
	mid := max(min(mx, right-half), left+half)
	if x = mid + half; mx-left > right-mx {
		x = mid - half - w
	}
	return max(min(x, right-w), left), min(max(float64(my-top)/float64(max(bottom-top, 1)), 0), 1)
}

// cardWidth reads the page's word to its window, "place 380": put yourself beside the mouse, that wide (web/card.js). 0: it
// is something else.
func cardWidth(word string) int {
	var w int
	if len(word) < 7 || word[:6] != "place " {
		return 0
	}
	w, _ = strconv.Atoi(word[6:])
	return min(max(w, 0), 1200)
}

// hasWebView: without one there is no card to see.
func hasWebView() bool { return runtime.GOOS != "windows" || webView2Version() != "" }
