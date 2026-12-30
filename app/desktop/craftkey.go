package main

// The crafting key. The player copies the item in the game (Ctrl+C over it, the game's own function) and presses this
// key; Crew presses nothing in the game (nixny, 30.12.: two steps, "aber dann muss es ein wirklich einfacher keybind
// sein"). So it is a single key by default, F3, on a Mac ⌥C. A key that simple belongs to other programs too: Crew takes it
// from the system only while the game is in front. Once the item is on the card, copying it again is enough (itemcopy.go).

import (
	"os"
	"time"

	"poecrew/app/core"
)

const (
	craftLook  = 400 * time.Millisecond // how often it is asked whether the game is in front, while it runs
	craftSleep = 3 * time.Second        // and whether it runs
	craftEcho  = 3 * time.Second        // a press right after a copy that the card has already answered does nothing
)

// craftFront keeps the crafting key only while the game is in front.
func (a *app) craftFront() {
	w := copyWatch{at: copyCount()}
	for {
		running, known := a.gameNow()
		running = running || !known
		if running {
			a.craftFrontNow(core.GameFocused())
		} else {
			a.craftFrontNow(false, true)
		}
		a.craftKeys(time.Now())
		a.itemKeys(time.Now())
		if !running {
			time.Sleep(craftSleep)
			w = copyWatch{at: copyCount()}
			continue
		}
		for range craftLook / copyLook { // what is copied is looked at more often: its card should be there at once
			time.Sleep(copyLook)
			a.lookCopy(&w)
		}
	}
}

// craftFrontNow takes or gives back the key if that changed. Where the system does not tell what is in front, it is kept.
func (a *app) craftFrontNow(front, known bool) {
	front = front || !known
	if a.tools.craft.front.Swap(front) == front {
		return
	}
	a.mu.Lock()
	has := a.hotkeysNow()["craft"] != ""
	a.mu.Unlock()
	if has {
		hotkeysChanged(a)
	}
}

// copyCount tells apart copies of the same text; a test copy (itemcheck.go, clipboard) has a file for it.
func copyCount() int64 {
	if f := os.Getenv("POECREW_DEV_CLIP"); f != "" {
		if i, err := os.Stat(f); err == nil {
			return i.ModTime().UnixNano()
		}
		return 0
	}
	return clipboardCount()
}

// craftKey reads what the player copied, right now: a moment later something else may be in the clipboard.
func (a *app) craftKey() {
	if !a.tools.craft.busy.CompareAndSwap(false, true) {
		return
	}
	defer a.tools.craft.busy.Store(false)
	a.menuOver() // only one of the three cards is open
	st, now, n := &a.tools.craft, time.Now(), copyCount()
	value := a.itemShown(now) || a.tools.item.waits.Load() // there, or on its way
	a.itemDone()                                           // the value's card has led here
	st.mu.Lock()
	shown, own := st.shown(now), st.text
	st.mu.Unlock()
	if shown && value && st.copied.Load() == n { // the value of the item on the card was looked at: the card comes back
		st.mu.Lock()
		st.at, st.until, st.with = now, now.Add(craftHold), now
		st.mu.Unlock()
		a.bump()
	} else if shown && !value && own != "" && st.copied.Load() != n && a.tools.item.copied.Load() == n {
		a.craftPressed(own, false) // another item was looked at in between, its card has gone: this one is meant
	} else if fresh := st.copied.Swap(n) != n; fresh || !shown || now.Sub(time.UnixMilli(st.auto.Load())) >= craftEcho {
		text := clipboard()
		a.tools.item.took(n, text, now)
		a.craftPressed(text, fresh)
	} // else pressed out of habit after copying: the card is there already
	a.craftKeys(time.Now())
	a.awaitOverlay()
}
