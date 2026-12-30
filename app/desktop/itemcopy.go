package main

// The card of a copied item comes by itself (nixny, 30.12.: "cmd c sollte direkt den wert öffnen nicht?"). While the game
// is in front the app asks the system several times a second whether something was copied; the system answers with a
// number that goes up, not with what it was. Only after a new copy the text is read, once, and what is no item is
// forgotten at once. The player's own Ctrl+C is the press everything here answers to: the app presses nothing in the game
// and does nothing without it.
//
// The card says what goes on from there: Enter opens the trade site, the crafting key the crafting helper. Enter opens the
// game's chat as well, so Crew has it only from a moment after the overlay's page has taken the card (itemGrace) until the
// card goes, only while the game is in front, and never for a card that does not name it.

import (
	"runtime"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	copyLook = 50 * time.Millisecond
	copyEcho = time.Second     // another program (a clipboard history) may write the same text again
	itemHold = 9 * time.Second // as long as the card stays (KINDS.price in overlay.js)
	itemLate = 3 * time.Second // an answer that took longer does not take Enter: the player is on to something else, maybe the chat
)

// itemGrace: nobody answers to a card that has just appeared, so an Enter that early is for the chat, and it takes Enter off
// the card (Windows test, 30.12.). A variable for the tests.
var itemGrace = 300 * time.Millisecond

// copyWatch finds a new copy. A held Ctrl+C and a program that writes in several steps count up more than once: it waits
// until the number stands still.
type copyWatch struct {
	at   int64     // the number at the last look
	when time.Time // it went up
	news bool      // with the game in front
}

func (w *copyWatch) look(n int64, front func() bool) bool {
	if n != w.at {
		w.at, w.when, w.news = n, time.Now(), front()
		return false
	}
	news := w.news
	w.news = false
	return news
}

// lookCopy is one look, many times a second while the game runs.
func (a *app) lookCopy(w *copyWatch) {
	st := &a.tools.item
	st.lookEnter()
	if st.named.Load() || a.tools.craft.held.Load() { // what they hold is missed in another program at once
		a.craftFrontNow(core.GameFocused())
		a.craftKeys(time.Now())
		a.itemKeys(time.Now())
	}
	if !w.look(copyCount(), gameFront) {
		return
	}
	if !st.reading.CompareAndSwap(false, true) {
		w.news = true // the one before is still being read: this one is next
		return
	}
	go func(n int64, when time.Time) { // reading may wait for the system's question whether Crew may
		defer st.reading.Store(false)
		a.copied(n, when)
	}(w.at, w.when)
}

// lastEnter is when Enter was pressed last, if that was since it was asked last (tray_windows.go; on a Mac any key,
// macapp_darwin.go). enterLead: a press that long before the copy was seen may have come after it, for the game takes a
// moment to copy and the app one to see it.
var (
	lastEnter = func() (time.Time, bool) { return time.Time{}, false }
	enterLead time.Duration
)

func (st *itemState) lookEnter() {
	if t, ok := lastEnter(); ok {
		st.enterAt.Store(t.UnixNano())
	}
}

func gameFront() bool {
	front, _ := core.GameFocused()
	return front
}

// copyCards tells whether copying an item shows its card.
func (a *app) copyCards() bool {
	a.mu.Lock()
	on := a.set.Overlay && !a.set.OverlayHidden && !a.set.CopyCardOff
	a.mu.Unlock()
	return on && (runtime.GOOS != "windows" || webView2Version() != "")
}

// copied answers to the copy with the number n in the game, seen at now.
func (a *app) copied(n int64, now time.Time) {
	st, c := &a.tools.item, &a.tools.craft
	if c.copied.Load() == n || st.copied.Load() == n { // a key was quicker and has answered it
		return
	}
	if !gameFront() || !a.copyCards() {
		return
	}
	seq := st.seq.Load()
	text := clipboard()
	if copyCount() != n || !gameFront() { // something newer comes next, or the player has left
		return
	}
	if st.seq.Load() != seq || c.copied.Load() == n || st.copied.Load() == n { // a key has answered it meanwhile
		return
	}
	was, again := st.took(n, text, now)
	if again { // the keys know it by the new number as well
		c.copied.CompareAndSwap(was, n)
		st.copied.CompareAndSwap(was, n)
		return
	}
	if !isItem(text) {
		return
	}
	if a.craftGoesOn(text, now) {
		a.craftCopied(text, n)
		return
	}
	if st.seq.CompareAndSwap(seq, seq+1) {
		st.copied.Store(n)
		a.itemAsk(text, seq+1, now)
	}
}

// took notes the copy that is answered now, by a key or by itself. was is the one before, again: it had the same text a
// moment ago. What is no item is not kept: it may be anything, a password too.
func (st *itemState) took(n int64, text string, now time.Time) (was int64, again bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	was, again = st.lastN, st.lastText == text && now.Sub(st.lastAt) < copyEcho
	if !isItem(text) {
		text = ""
	}
	st.lastN, st.lastText, st.lastAt = n, text, now
	return was, again
}

func isItem(text string) bool {
	if len(text) > itemTextMax {
		return false
	}
	_, ok := parseItem(text)
	return ok
}

// ── Going on with crafting ──

// craftWith is how long the item last crafted counts as the one that is worked on, where its window is closed.
const craftWith = 15 * time.Minute

// craftFollows tells whether the player is at the item of the crafting helper: then copying it again is enough for the next
// step, also where its card is not there yet, because the goals were just chosen in the window. Closing the card ends it.
func (a *app) craftFollows(now time.Time) bool {
	a.tools.winMu.Lock()
	window := a.tools.wins["craft"] != nil
	a.tools.winMu.Unlock()
	st := &a.tools.craft
	st.mu.Lock()
	base, on := (*craft.Base)(nil), !st.with.IsZero() && (window || now.Sub(st.with) < craftWith) && !st.try && st.demo == nil
	if on && st.item != nil {
		base = st.item.Base
	}
	st.mu.Unlock()
	return base != nil && len(craftGoals(a.planNow(base), base)) > 0
}

// craftGoesOn: this is the item the player is at.
func (a *app) craftGoesOn(text string, now time.Time) bool {
	f, err := craft.Read(text)
	if err != nil || !a.craftFollows(now) {
		return false
	}
	st := &a.tools.craft
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.item != nil && st.item.Base == f.Base
}

func (a *app) craftCopied(text string, n int64) {
	st := &a.tools.craft
	if !st.busy.CompareAndSwap(false, true) {
		return // the key was pressed at the same moment and reads it
	}
	defer st.busy.Store(false)
	if st.copied.Swap(n) == n {
		return
	}
	a.itemDone()
	a.mu.Lock()
	menu := a.menu.Open
	a.mu.Unlock()
	if menu {
		a.menuOver() // only one of the three cards is open
	}
	st.auto.Store(time.Now().UnixMilli())
	a.craftPressed(text, true)
	a.craftKeys(time.Now())
	a.awaitOverlay()
}

// ── The card and its keys ──

// itemCard is the card on the screen; itemState.mu guards it.
type itemCard struct {
	x     *itemAnswer // where Enter leads; nil: nowhere
	asked time.Time   // copied, or the key pressed
	due   bool        // on its way to the overlay's page
	from  time.Time   // since when it can have Enter
	until time.Time   // how long it is there, or while it is due how long it is waited for
}

// itemAsk looks the item up and shows its card, unless something newer was copied or crafted meanwhile (then seq is not n
// any more).
func (a *app) itemAsk(text string, n int64, asked time.Time) {
	st := &a.tools.item
	a.tools.craft.mu.Lock()
	a.tools.craft.note = "" // it would lie over the card
	a.tools.craft.mu.Unlock()
	st.waits.Store(true)
	go func() {
		out := a.checkText(text)
		a.awaitOverlay()
		st.mu.Lock()
		if st.seq.Load() != n {
			st.mu.Unlock()
			return
		}
		now := time.Now()
		st.card = itemCard{due: true, asked: asked, until: now.Add(itemLate)}
		if out.tradeable() && now.Sub(asked) < itemLate {
			st.card.x = out
		}
		st.mu.Unlock()
		a.itemKeys(now)
		a.craftKeys(now) // the crafting card makes room
		a.cards.push(overlayEvent{Kind: "price", Price: out.in(a.itemLang()), seq: n})
	}()
}

// itemEvents are the cards the overlay's page takes now. With an item's it takes Enter, and the card says so; one that
// something newer has overtaken is left out.
func (a *app) itemEvents(events []overlayEvent, now time.Time) []overlayEvent {
	out := events[:0]
	for _, e := range events {
		if e.seq != 0 {
			if a.tools.item.seq.Load() != e.seq {
				continue
			}
			e.Enter = a.itemSeen(now)
			if e.Price.Craft {
				a.mu.Lock()
				e.CraftKey = a.hotkeysHeld()["craft"]
				a.mu.Unlock()
			}
		}
		out = append(out, e)
	}
	return out
}

func (a *app) itemSeen(now time.Time) bool {
	st := &a.tools.item
	st.lookEnter()
	st.mu.Lock()
	if st.card.due {
		st.card.due, st.card.from, st.card.until = false, now.Add(itemGrace), now.Add(itemHold)
	}
	st.mu.Unlock()
	st.waits.Store(false)
	a.itemKeys(now)
	return st.named.Load()
}

// tradeable: worth a look at the trade site. What the exchange trades is bought there, in the game.
func (x *itemAnswer) tradeable() bool {
	return x.Craft || x.How == "unique" || x.How == "rare" || x.How == "none"
}

// trade is the trade site's page for it.
func (x *itemAnswer) trade() string {
	if x == nil {
		return tradeURL("", [2]string{})
	}
	return tradeURL(x.League, x.sold)
}

// itemKeys takes Enter for the card or gives it back, as things are now. Given back it stays back: the card has stopped
// naming it.
func (a *app) itemKeys(now time.Time) {
	a.mu.Lock()
	free := a.set.Overlay && !a.set.OverlayHidden && !a.menu.Open && !a.keysFree && a.tools.craft.front.Load() && !a.tools.craft.held.Load()
	a.mu.Unlock()
	st := &a.tools.item
	st.mu.Lock()
	named := free && st.card.x != nil && !st.card.due && now.Before(st.card.until)
	if named && !st.held.Load() && st.enterAt.Load() >= st.card.asked.Add(-enterLead).UnixNano() {
		named = false // Enter was pressed since the copy: the chat is open, and it needs the next one
	}
	if !named && !st.card.due {
		st.card.x = nil
	}
	on := named && !now.Before(st.card.from)
	news, changed := st.named.Swap(named) != named, st.held.Swap(on) != on
	st.mu.Unlock()
	if news || changed {
		a.bump()
	}
	if changed {
		hotkeysChanged(a)
	}
}

// itemDone ends the card, and one that is still on its way.
func (a *app) itemDone() {
	st := &a.tools.item
	st.mu.Lock()
	st.seq.Add(1)
	st.card = itemCard{}
	st.mu.Unlock()
	st.waits.Store(false)
	a.itemKeys(time.Now())
}

func (a *app) itemEnter() {
	st := &a.tools.item
	front, known := core.GameFocused()
	st.mu.Lock()
	x := st.card.x
	st.card.x = nil
	st.named.Store(false)
	st.held.Store(false) // the caller gives the key back
	st.mu.Unlock()
	a.bump()
	if x != nil && (front || !known) { // the player may have left the game a moment ago
		go openBrowser(x.trade())
	}
}

// itemShown: the card is there or about to be. The crafting card makes room for it, both have the same place.
func (a *app) itemShown(now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return now.Before(st.card.until)
}
