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
			if w.look(copyCount(), a.tools.craft.front.Load()) {
				a.copied(&w, time.Now())
			}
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
	a.itemDone() // and the value's card has led here
	n := copyCount()
	fresh := a.tools.craft.copied.Swap(n) != n
	if !fresh && time.Since(time.UnixMilli(a.tools.craft.auto.Load())) < craftEcho {
		return // pressed out of habit after copying: the card is there already
	}
	a.craftPressed(clipboard(), fresh)
	a.craftKeys(time.Now())
	a.awaitOverlay()
}
