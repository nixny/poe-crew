package main

// The card of a copied item (nixny, 30.12.: "strg c als only shortcut", "mit pfeiltasten auswählen ob craftingseite oder
// handelsseite"): what it is worth, what it rolled and what is free on it, and below that the two ways on, one under the
// other. ↑ ↓ choose one, Enter opens it, Esc closes the card. While the player crafts that item, Crafting is chosen already
// and the next click stands there; Enter opens the full plan over the game (craftmenu.go).
//
// A card that is only read goes by itself. The one of the item that is crafted stays until Esc or until something else is
// copied (nixny, 30.12.: "das overlay wird nicht auto geschlossen vom crafting oder? das wäre dumm"): over another program
// it is hidden, and it is back with the game. ↑ ↓ and Enter are Crew's only for a moment after a copy or a key (cardLook), and
// a click into the game or the chat takes them back at once: only copying again, or a key of the player's, brings them back.
// Esc is the card's as long as such a card can be seen. Enter opens the game's chat as well: a card that found it pressed
// since the copy names no keys and has none, one that has just appeared leaves them to the game for a moment (itemGrace),
// and a chat opened while it is there takes them back (lookEnter).
//
// The card has a window of its own at the overlay's place (nixny, 30.12.: "nicht beim mauszeiger, sondern immer da hin wo auch
// das overlay ansonsten ist"). It is wide enough for the card beside the overlay's column too (web/card.js): there it stands while
// a menu is open. The crew's cards make room for it (cardHigh).

import (
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	cardKind  = "card"                 // the window's kind ("-webwin card")
	cardLook  = 12 * time.Second       // how long the card stays after the last key; the one of the item that is crafted has its keys so long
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
	n      int64 // which one
	x      *itemAnswer
	f      *craft.Found // nil: nothing the crafting helper knows
	why    string       // and that is worth a word: its tiers are missing ("short"), or it is not identified ("unknown")
	picks  []string     // the ways on, in their order
	pick   string       // the chosen one
	crafts bool         // the crafting helper is at it: its next click is on the card
	try    bool         // the example from the settings: there without the game
	demo   bool         // that example, also once the game is in front: it goes by itself
	quiet  bool         // it has no keys
	chat   bool         // Enter was pressed since asked: the chat is open, and it needs the next one; or the game was clicked
	asked  time.Time    // copied, or the key pressed; also the last press that was Crew's own (mine)
	due    bool         // on its way to its page
	from   time.Time    // since when it can have the keys
	until  time.Time    // how long it is there, or while it is due how long it is waited for; one that stays has its keys so long
	told   bool         // its page has it: a window made again shows it without a sound
	over   bool         // one was there before it: until its page has it the crew's cards stay where they are
	off    bool         // one that stays is hidden: the game is not in front, or the overlay is off
}

// stays: it does not go by itself. The example does.
func (c *itemCard) stays() bool { return c.crafts && !c.demo && len(c.picks) > 0 }

func (c *itemCard) there(now time.Time) bool {
	return !c.due && !c.off && !c.until.IsZero() && (c.stays() || now.Before(c.until))
}

func (c *itemCard) hold(now time.Time) {
	if c.until = now.Add(cardLook); len(c.picks) == 0 {
		c.until = now.Add(cardNote)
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
			a.planMine(asked)
			return
		}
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
	st, now := &a.tools.item, time.Now()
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
	st.mu.Lock()
	if st.seq.Load() != n {
		st.mu.Unlock()
		return
	}
	card.quiet = card.quiet || len(card.picks) == 0 || now.Sub(card.asked) >= cardLate
	if st.twice.After(card.asked) {
		card.asked = st.twice
	}
	card.until = now.Add(cardLate) // nobody asked for it by then: there is no page
	if st.card.stays() && !st.card.due {
		st.under = st.card
	}
	card.over = st.card.there(now)
	if len(card.picks) > 0 {
		st.under = itemCard{}
	}
	st.card = card
	st.mu.Unlock()
	if len(card.picks) > 0 { // the price of an orb is only looked up: the plan stays, and so does the card (itemState.under)
		a.planShut()
	}
	a.bump()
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
// over or the game is no longer in front; one that stays is only hidden.
func (a *app) itemKeys(now time.Time) {
	st, c := &a.tools.item, &a.tools.craft
	if st.named.Load() && !st.held.Load() { // the last look for Enter comes right before the keys are taken
		a.lookEnter()
	}
	a.mu.Lock()
	free, menu := a.set.Overlay && !a.set.OverlayHidden, a.menu.Open && !a.menu.Rest // a menu has the keys, and the card stands beside it
	choosing := a.keysFree                                                           // a new key is being chosen in the app: it has to get them all
	a.mu.Unlock()
	st.mu.Lock()
	card, gone, wait, back := &st.card, false, false, false
	if c.front.Load() {
		card.try = false // from here on as in the game
	}
	free = free && (c.front.Load() || card.try)
	switch {
	case card.until.IsZero():
	case card.due || !card.stays():
		if !now.Before(card.until) || !card.due && !free {
			back = !card.chat // read to its end: a menu that rests beside it goes on
			*card, gone = st.under, true
			card.chat, card.off, st.under = true, !free && card.stays(), itemCard{}
		}
	case card.off == free: // hidden or shown again; the keys do not come back by themselves, for the chat may be open
		card.off, gone = !free, true
		card.chat = card.chat || card.off
	}
	if menu && card.there(now) {
		card.chat = true
	}
	if card.there(now) && !st.held.Load() && !card.try && !card.chat && st.enterAt.Load() >= card.asked.Add(-enterLead).UnixNano() {
		if card.chat = now.UnixNano()-st.enterAt.Load() >= int64(enterVague); !card.chat {
			wait = true // it may be an arrow of the card's own, which is on its way (cardPick)
		}
	}
	if card.there(now) && !card.try && st.clickAt.Load() > card.asked.UnixNano() {
		card.chat = true // the player is at the game again: copying once more brings the keys back
	}
	named := card.there(now) && !card.quiet && !card.chat && !choosing && now.Before(card.until)
	esc := named || card.there(now) && card.stays() && !menu && !choosing
	on := named && !wait && !now.Before(card.from)
	news, changed, two, was := st.named.Swap(named) != named, st.held.Swap(on) != on, len(card.picks) > 1, st.esc.Swap(esc)
	changed = st.choice.Swap(two) != two || changed
	changed = was != esc || changed
	st.mu.Unlock()
	if back {
		a.menuGoesOn()
	}
	if gone || news || was != esc {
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
	st.card, st.under = itemCard{}, itemCard{}
	st.mu.Unlock()
	a.itemKeys(time.Now())
	if was {
		a.bump()
	}
}

// itemLate: Esc went to the game, so what was copied is closed and its card would only come late, or the price of an orb has been
// read. The card of the item that is crafted stays: it is hidden, or under that price.
func (a *app) itemLate() {
	st := &a.tools.item
	st.mu.Lock()
	st.seq.Add(1)
	if st.card.stays() && !st.card.due {
		st.card.n = st.seq.Load()
		st.mu.Unlock()
		return
	}
	was := !st.card.until.IsZero()
	st.card, st.under = st.under, itemCard{}
	st.card.chat = true
	st.mu.Unlock()
	a.itemKeys(time.Now())
	if was {
		a.bump()
	}
}

// cardShut is itemDone for a key of the player's: that is heard. A menu that rests beside it goes on, unless the game had the
// keys already: then the chat may be open.
func (a *app) cardShut() {
	st := &a.tools.item
	st.mu.Lock()
	chat, under := st.card.chat, st.under.stays()
	st.mu.Unlock()
	st.shut.Add(1)
	if under { // it was the price of an orb: the card of the item that is crafted comes back
		a.itemLate()
		return
	}
	if a.itemDone(); !chat {
		a.menuGoesOn()
	}
}

// cardFollows takes the card of an item away when another one was taken in the window: it shows what the helper is at.
func (a *app) cardFollows() {
	c, st := &a.tools.craft, &a.tools.item
	c.mu.Lock()
	text := c.text
	c.mu.Unlock()
	st.mu.Lock()
	card := &st.card
	if st.under.stays() {
		card = &st.under
	}
	other := card.stays() && card.x != nil && card.x.text != text
	st.mu.Unlock()
	if other {
		a.itemDone()
	}
}

// itemShown: the card is there.
func (a *app) itemShown(now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.card.there(now)
}

// itemHas: there is a card, also one that is hidden.
func (a *app) itemHas() bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.card.due && !st.card.until.IsZero()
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
		a.craftFrontNow(false, true)
		return
	}
	if card.pick == "" { // the next card has taken the place a moment ago, and it has nothing to open
		return
	}
	if card.pick == pickTrade {
		if a.cardLeave(); !card.stays() { // without cardShut: the browser comes to the front, and a menu beside it gets no keys
			a.tools.item.shut.Add(1)
			a.itemDone()
		}
		go openBrowser(card.x.trade())
		return
	}
	if !card.crafts {
		a.cardPick(pickCraft)
	}
	if len(craftGoals(a.planNow(card.f.Base), card.f.Base)) == 0 { // chosen in the window; the card has the next click when the game is back
		if a.cardLeave(); card.try {
			a.cardShut()
		}
		a.craftGoOn()
		go a.openTool("craft")
		return
	}
	a.tools.item.shut.Add(1)
	a.itemDone() // the plan takes its place
	a.planShow(card.try)
}

// cardLeave: something else comes to the front, and with it the keys go.
func (a *app) cardLeave() {
	st := &a.tools.item
	st.mu.Lock()
	st.card.chat = true
	st.mu.Unlock()
}

// cardBack gives a card that stays its keys again; false: there is none of this text.
func (a *app) cardBack(text string, now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	card := &st.card
	if st.under.stays() && st.under.x.text == text { // from under the price of an orb
		*card, st.under = st.under, itemCard{}
	}
	ok := card.there(now) && card.stays() && card.x.text == text
	if ok {
		card.told = card.told && !card.chat && !card.quiet && card.n == st.seq.Load() // the same copy seen twice is heard once
		card.quiet = false
		card.n = st.seq.Load() // it answers this copy
		card.mine(now)
		card.hold(now)
	}
	st.mu.Unlock()
	if ok {
		a.itemKeys(time.Now())
		a.bump()
	}
	return ok
}

// cardKey is one of the two keys a player may set for the card (hotkeys.go; they have none by default): it shows the card for
// what is in the clipboard, and pressed again closes it. The crafting key chooses Crafting on it.
func (a *app) cardKey(pick string) {
	st := &a.tools.item
	if !st.busy.CompareAndSwap(false, true) {
		return
	}
	defer st.busy.Store(false)
	a.menuMakesRoom()
	now, n := time.Now(), copyCount()
	if pick == pickCraft && st.copied.Load() == n && a.tools.craft.esc.Load() && !a.tools.craft.held.Load() { // the plan has given its keys back
		a.planMine(now)
		return
	}
	if a.planShut() && pick == pickCraft { // asked for its card the plan makes way for it
		return
	}
	st.mu.Lock()
	card := st.card
	st.mu.Unlock()
	again := st.copied.Load() == n
	if card.there(now) && again && card.n == st.seq.Load() && !card.try { // the one of this copy, not of the one before
		if pick == pickCraft && card.pick != pickCraft && slices.Contains(card.picks, pickCraft) {
			a.cardPick(pickCraft)
		} else if !st.named.Load() && a.cardBack(card.x.text, now) { // it has given its keys back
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
	a.cardPut(itemCard{n: n, x: x, f: f, crafts: true, try: true, demo: true, due: true, asked: time.Now()}, n)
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
	card, named, esc := st.card, st.named.Load(), st.esc.Load()
	st.card.told = st.card.told || card.there(now)
	st.mu.Unlock()
	if !card.there(now) {
		return nil
	}
	out := map[string]any{"n": card.n, "price": card.x.in(a.itemLang()), "picks": card.picks, "pick": card.pick, "keys": named, "esc": esc, "why": card.why, "fresh": !card.told, "copies": a.copyCards()}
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
	if high, _ := strconv.ParseInt(r.URL.Query().Get("high"), 10, 64); st.high.Swap(high) != high {
		a.bump() // the crew's cards move
	}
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
	corner, size, opacity, volume := a.set.OverlayLook()
	return map[string]any{"seen": seen, "card": card, "shut": st.shut.Load(), "lang": a.set.Lang, "corner": corner, "size": size, "opacity": opacity, "volume": volume, "menu": a.menu.Open,
		"ui_sound": !a.set.UISoundOff && !a.set.OverlayMuted, "ui_volume": a.set.ClickVolume()}
}

// cardHigh is how much of the overlay's column the card takes, in the page's pixels: the crew's cards stand beside that.
func (a *app) cardHigh() int64 {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.card.there(time.Now()) && !(st.card.due && st.card.over) {
		return 0
	}
	return st.high.Load()
}

// ── The window ──

// cardLeast: below this size (percent) the card's column is no narrower, for the card has to be read.
const cardLeast = 72

// cardColumns is how many of the overlay's columns the card's window is wide, from that corner: its own place and the one beside
// it, where it stands while a menu is open. In the middle that is on the right, and the window has to stay in the middle.
func cardColumns(corner string) int {
	if strings.HasSuffix(corner, "c") {
		return 3
	}
	return 2
}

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
	none := t.wins[cardKind] == nil && !t.cardAnew
	t.winMu.Unlock()
	if none && a.itemHas() { // one that is still on its way waits for the next window
		a.itemDone()
	}
}

// overlayAnew makes the overlay's window again for another side, size or way of drawing, and the card's as well. A card that
// is there comes back in the new one.
func (a *app) overlayAnew() {
	a.stopOverlay()
	t := &a.tools
	t.winMu.Lock()
	runs := t.wins[cardKind] != nil
	t.cardAnew = runs
	t.winMu.Unlock()
	if !runs {
		return
	}
	a.windowStop(cardKind)
	a.cardWindow()
	t.winMu.Lock()
	t.cardAnew = false
	none := t.wins[cardKind] == nil
	t.winMu.Unlock()
	if none && a.itemHas() { // it did not start: nobody sees the card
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

// cardsClose takes card and plan away: the overlay goes.
func (a *app) cardsClose() {
	a.itemDone()
	a.planShut()
}

// hasWebView: without one there is no card to see.
func hasWebView() bool { return runtime.GOOS != "windows" || webView2Version() != "" }
