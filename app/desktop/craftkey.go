package main

// Is the game in front? Only then a copy is looked at (itemcopy.go), and only then the card and the plan have keys. The
// card's own two keys, for those who set them, are taken from the system only then as well: one may be as simple as F3,
// which belongs to other programs too.

import (
	"os"
	"time"

	"poecrew/app/core"
)

const (
	craftLook  = 400 * time.Millisecond // how often it is asked whether the game is in front, while it runs
	craftSleep = 3 * time.Second        // and whether it runs
)

// craftFront keeps the card's keys only while the game is in front.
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
		a.planKeys(time.Now())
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

// craftFrontNow takes or gives back the keys if that changed. Where the system does not tell what is in front, it is kept.
func (a *app) craftFrontNow(front, known bool) {
	if !known { // but an open menu that has its keys outside the game keeps them
		a.mu.Lock()
		menu := a.menu.Open
		a.mu.Unlock()
		if menu {
			return
		}
	}
	front = front || !known
	if a.tools.craft.front.Swap(front) == front {
		return
	}
	if front {
		go a.cardSoon()
	}
	a.mu.Lock()
	keys := a.hotkeysNow()
	has := keys["item"] != "" || keys["craft"] != "" || a.menu.Open
	a.menu.away = !a.tools.craft.front.Load() && a.menu.Open && !a.menu.try // another program gets its arrow keys, Enter and Esc back, until the player is in the game again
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
