package main

// The card of a copied item comes by itself (nixny, 30.12.: "cmd c sollte direkt den wert öffnen nicht?"). While the game
// is in front the app asks the system several times a second whether something was copied; the system answers with a
// number that goes up, not with what it was. Only after a new copy the text is read, once, and what is no item is
// forgotten at once. The player's own Ctrl+C is the press everything here answers to: the app presses nothing in the game
// and does nothing without it.
//
// The card says what goes on from there: Enter opens the trade site, the crafting key the crafting helper. Crew has Enter
// only as long as the card is to be seen and the game is in front, as Enter opens the game's chat.

import (
	"runtime"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	copyLook = 80 * time.Millisecond
	copyEcho = time.Second     // another program (a clipboard history) may write the same text again
	itemHold = 9 * time.Second // as long as the card stays (KINDS.price in overlay.js)
)

// copyWatch finds a new copy. A held Ctrl+C and a program that writes in several steps count up more than once: it waits
// until the number stands still.
type copyWatch struct {
	at   int64 // the number at the last look
	news bool  // it went up with the game in front
	text string
	read time.Time
}

func (w *copyWatch) look(n int64, front bool) bool {
	if n != w.at {
		w.at, w.news = n, front
		return false
	}
	news := w.news
	w.news = false
	return news
}

// copyCards tells whether copying an item shows its card.
func (a *app) copyCards() bool {
	a.mu.Lock()
	on := a.set.Overlay && !a.set.OverlayHidden && !a.set.CopyCardOff
	a.mu.Unlock()
	return on && (runtime.GOOS != "windows" || webView2Version() != "")
}

// copied answers to a copy in the game.
func (a *app) copied(w *copyWatch, now time.Time) {
	if front, _ := core.GameFocused(); !front || !a.copyCards() {
		return
	}
	text := clipboard()
	if text == w.text && now.Sub(w.read) < copyEcho {
		return
	}
	w.text, w.read = text, now
	if _, ok := parseItem(text); !ok || len(text) > itemTextMax {
		w.text = ""
		return
	}
	if a.craftGoesOn(text, now) {
		go a.craftCopied(text, w.at)
		return
	}
	n := a.tools.item.seq.Add(1)
	go func() {
		if out := a.checkText(text); a.tools.item.seq.Load() == n { // else something newer was copied meanwhile
			a.itemShow(out)
		}
	}()
}

// craftGoesOn: the crafting card is to be seen, and this is the item it is about. After a click copying is enough then.
func (a *app) craftGoesOn(text string, now time.Time) bool {
	f, err := craft.Read(text)
	if err != nil {
		return false
	}
	st := &a.tools.craft
	st.mu.Lock()
	same := st.shown(now) && !st.try && st.demo == nil && st.item != nil && st.item.Base == f.Base
	st.mu.Unlock()
	return same && len(craftGoals(a.planNow(f.Base), f.Base)) > 0
}

func (a *app) craftCopied(text string, count int64) {
	st := &a.tools.craft
	if !st.busy.CompareAndSwap(false, true) {
		return // the key was pressed at the same moment and reads it
	}
	defer st.busy.Store(false)
	a.itemDone()
	st.copied.Store(count)
	st.auto.Store(time.Now().UnixMilli())
	a.craftPressed(text, true)
	a.craftKeys(time.Now())
	a.awaitOverlay()
}

// ── The card's keys ──

// itemCard is the card on the screen; itemState.mu guards it.
type itemCard struct {
	x     *itemAnswer // where Enter leads; nil: nowhere
	until time.Time
}

// itemShow puts the answer on the screen, with what can be done from there.
func (a *app) itemShow(out *itemAnswer) {
	a.awaitOverlay()
	now, st := time.Now(), &a.tools.item
	st.mu.Lock()
	st.card = itemCard{until: now.Add(itemHold)}
	if out.tradeable() {
		st.card.x = out
	}
	st.mu.Unlock()
	a.craftLets()
	a.itemKeys(now)
	e := overlayEvent{Kind: "price", Price: out.in(a.itemLang()), Enter: st.held.Load()}
	if out.Craft {
		a.mu.Lock()
		e.CraftKey = a.hotkeysHeld()["craft"]
		a.mu.Unlock()
	}
	a.cards.push(e)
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

// itemKeys takes Enter for the card or gives it back, as things are now.
func (a *app) itemKeys(now time.Time) {
	st := &a.tools.item
	st.mu.Lock()
	on := st.card.x != nil && now.Before(st.card.until)
	st.mu.Unlock()
	a.mu.Lock()
	on = on && a.set.Overlay && !a.set.OverlayHidden && !a.menu.Open && !a.keysFree && a.tools.craft.front.Load() && !a.tools.craft.held.Load()
	a.mu.Unlock()
	if st.held.Swap(on) != on {
		hotkeysChanged(a)
	}
}

// itemDone gives Enter back.
func (a *app) itemDone() {
	st := &a.tools.item
	st.mu.Lock()
	st.card = itemCard{}
	st.mu.Unlock()
	a.itemKeys(time.Now())
}

func (a *app) itemEnter() {
	st := &a.tools.item
	st.mu.Lock()
	x := st.card.x
	st.card = itemCard{}
	st.mu.Unlock()
	st.held.Store(false) // the caller gives the key back
	if x != nil {
		go openBrowser(x.trade())
	}
}

// itemShown: the crafting card makes room for this one, both have the same place.
func (a *app) itemShown(now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return now.Before(st.card.until)
}

// craftLets gives the menu keys of the crafting card back to make room for the value's; the full plan keeps them.
func (a *app) craftLets() {
	st := &a.tools.craft
	st.mu.Lock()
	if !st.plan {
		st.until = time.Time{}
	}
	st.mu.Unlock()
	a.craftKeys(time.Now())
}
