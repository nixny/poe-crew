package main

// The crafting key. The player copies the item in the game (Ctrl+C over it, the game's own function) and presses this
// key; Crew reads the clipboard once for that press and presses nothing in the game (nixny, 30.12.: two steps, "aber dann
// muss es ein wirklich einfacher keybind sein"). So it is a single key by default, F3, on a Mac ⌥C. A key that simple
// belongs to other programs too: Crew takes it from the system only while the game is in front.

import (
	"os"
	"time"

	"poecrew/app/core"
)

const (
	craftLook  = 400 * time.Millisecond // how often it is asked whether the game is in front, while it runs
	craftSleep = 3 * time.Second        // and whether it runs
)

// craftFront keeps the crafting key only while the game is in front.
func (a *app) craftFront() {
	for {
		if running, known := a.gameNow(); running || !known {
			a.craftFrontNow(core.GameFocused())
			a.craftKeys(time.Now())
			time.Sleep(craftLook)
			continue
		}
		a.craftFrontNow(false, true)
		a.craftKeys(time.Now())
		time.Sleep(craftSleep)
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
	n := copyCount()
	a.craftPressed(clipboard(), a.tools.craft.copied.Swap(n) != n)
	a.craftKeys(time.Now())
	a.awaitOverlay()
}
