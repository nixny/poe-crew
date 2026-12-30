package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
)

func TestCopyWatch(t *testing.T) {
	w := copyWatch{at: 5}
	for i, c := range []struct {
		n     int64
		front bool
		want  bool
	}{
		{5, true, false},  // from before
		{6, true, false},  // it may still be writing
		{7, true, false},  //
		{7, true, true},   // now it stands still
		{7, true, false},  // once
		{8, false, false}, // copied in another program …
		{8, true, false},  // … stays unread when the game comes to the front
	} {
		if got := w.look(c.n, c.front); got != c.want {
			t.Errorf("look %d: %v", i, got)
		}
	}
}

// copyTest is an app with the overlay's window there, the game in front, and a file as the clipboard.
func copyTest(t *testing.T) (a *app, write func(string)) {
	a = craftTest(t)
	a.set.Overlay = true
	a.overlayCmd = &exec.Cmd{}
	a.gate.seen(&a.gate.polled)
	a.tools.craft.front.Store(true)
	front, changed := core.GameFocused, hotkeysChanged
	core.GameFocused = func() (bool, bool) { return a.tools.craft.front.Load(), true }
	hotkeysChanged = func(*app) {}
	t.Cleanup(func() { core.GameFocused, hotkeysChanged = front, changed })
	f := filepath.Join(t.TempDir(), "clip.txt")
	t.Setenv("POECREW_DEV_CLIP", f)
	return a, func(s string) { os.WriteFile(f, []byte(s), 0o600) }
}

func priceCards(a *app) (out []overlayEvent) {
	for _, e := range a.cards.after(0) {
		if e.Kind == "price" {
			out = append(out, e)
		}
	}
	return out
}

func waitCards(t *testing.T, a *app, n int) []overlayEvent {
	t.Helper()
	for t0 := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		a.gate.seen(&a.gate.polled)
		if c := priceCards(a); len(c) >= n {
			return c
		}
		if time.Since(t0) > 20*time.Second {
			t.Fatalf("card %d does not come", n)
		}
	}
}

// Copying an item in the game brings its card, with Enter for the trade site and the crafting key on it. What is no item
// stays without an answer, and so does everything while the switch is off or another program is in front.
func TestCopyShowsCard(t *testing.T) {
	a, write := copyTest(t)
	opened := make(chan string, 4)
	old := openBrowser
	openBrowser = func(u string) error { opened <- u; return nil }
	t.Cleanup(func() { openBrowser = old })
	w, now := &copyWatch{}, time.Now()

	quiet := func(why, text string) {
		t.Helper()
		write(text)
		seq := a.tools.item.seq.Load()
		if a.copied(w, now); a.tools.item.seq.Load() != seq || a.tools.craft.auto.Load() != 0 {
			t.Errorf("answered: %s", why)
		}
	}
	quiet("no item", "hello, a line from the chat\nand one more")
	a.set.CopyCardOff = true
	quiet("switched off", bootsText(t))
	a.set.CopyCardOff, a.set.OverlayHidden = false, true
	quiet("overlay hidden", bootsText(t))
	a.set.OverlayHidden = false
	a.tools.craft.front.Store(false)
	quiet("another program in front", bootsText(t))
	a.tools.craft.front.Store(true)

	write(bootsText(t))
	a.copied(w, now)
	e := waitCards(t, a, 1)[0]
	if !e.Enter || e.CraftKey == "" || !e.Price.Craft {
		t.Fatalf("the card says nothing of its keys: %+v", e)
	}
	quiet("the same text written again by another program", bootsText(t))
	if got := a.heldKeys(); !slices.Equal(got, []string{"enter"}) {
		t.Fatalf("the card holds %v", got)
	}
	// Only while it is to be seen and the game is in front.
	if a.itemKeys(time.Now().Add(itemHold + time.Second)); a.keysHeld() {
		t.Error("Enter stays away from the game's chat")
	}
	if a.itemKeys(time.Now()); !a.keysHeld() {
		t.Error("Enter is gone too early")
	}
	a.tools.craft.front.Store(false)
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("another program lacks Enter")
	}
	a.tools.craft.front.Store(true)
	a.itemKeys(time.Now())
	if a.menuKey("enter") || a.keysHeld() {
		t.Error("the key is not given back after the press")
	}
	select {
	case u := <-opened:
		if !strings.HasPrefix(u, "https://www.pathofexile.com/trade2/search/poe2") {
			t.Error(u)
		}
	case <-time.After(5 * time.Second):
		t.Error("Enter opens nothing")
	}
}

// While the crafting card is there, copying its item again is enough for the next step, and the key pressed right after it
// out of habit does not close the card. Another item has the value's card.
func TestCopyGoesOnCrafting(t *testing.T) {
	a, write := copyTest(t)
	st := &a.tools.craft
	write(bootsText(t))
	a.craftKey()
	craftWaits(t, a)
	w := &copyWatch{at: copyCount()}
	if a.craftGoesOn(bootsText(t), time.Now()) {
		t.Error("nothing is wanted on it yet")
	}
	f, _, _ := craftSample("en")
	if a.keepPlan(core.CraftPlan{Base: f.Base.En, Goals: []string{"FireResist5", "ColdResist5"}}); !a.craftGoesOn(bootsText(t), time.Now()) {
		t.Fatal("the card's own item is not known")
	}
	if a.craftGoesOn(itemUQ, time.Now()) {
		t.Error("a unique item in the crafting card")
	}
	write(bootsText(t))
	w.look(copyCount(), true)
	a.copied(w, time.Now())
	for t0 := time.Now(); st.auto.Load() == 0 || st.busy.Load(); time.Sleep(5 * time.Millisecond) {
		if time.Since(t0) > 10*time.Second {
			t.Fatal("the crafting card does not follow")
		}
	}
	if len(priceCards(a)) != 0 {
		t.Error("the value's card as well")
	}
	// Another item: its card takes the place for as long as it is there.
	a.itemShow(a.checkText("Item Class: Rings\nRarity: Normal\nSapphire Ring\n--------\nItem Level: 82\n"))
	if a.craftCard(time.Now()) != nil || a.craftCard(time.Now().Add(itemHold+time.Second)) == nil {
		t.Error("the two cards do not take turns")
	}
	a.craftKey()
	st.mu.Lock()
	open := st.open
	st.mu.Unlock()
	if !open {
		t.Error("the key out of habit closes the card")
	}
	st.auto.Store(1)
	a.craftKey() // first the menu keys come back, which the other item's card had taken
	a.craftKey()
	st.mu.Lock()
	open = st.open
	st.mu.Unlock()
	if open {
		t.Error("the key does not close the card any more")
	}
	st.mu.Lock()
	st.open = false
	st.mu.Unlock()
	if a.craftGoesOn(bootsText(t), time.Now()) {
		t.Error("closed, it still takes the item")
	}
}
