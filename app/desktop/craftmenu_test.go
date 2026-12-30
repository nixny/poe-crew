package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The small card has the keys of the menus for a while, the full plan as long as it is open, and nobody has them while
// another program is in front.
func TestCraftMenuKeys(t *testing.T) {
	a := craftTest(t)
	a.set.Overlay = true
	st := &a.tools.craft
	var handed atomic.Int32
	changed := hotkeysChanged
	hotkeysChanged = func(*app) { handed.Add(1) }
	t.Cleanup(func() { hotkeysChanged = changed })
	opened := make(chan string, 4)
	old := openBrowser
	openBrowser = func(u string) error { opened <- u; return nil }
	t.Cleanup(func() { openBrowser = old })
	// No real window opens: the plan's place is taken by a process that ends at once.
	window := func() {
		exe, _ := os.Executable()
		c := exec.Command(exe, "-test.run=^$")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Wait() })
		a.tools.winMu.Lock()
		a.tools.wins = map[string]*exec.Cmd{planKind: c}
		a.tools.winMu.Unlock()
	}
	state := func() (open, plan bool, row int) {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.open, st.plan, st.row
	}
	now := time.Now()
	a.craftPressed(bootsText(t), true)
	craftWaits(t, a)
	if a.craftKeys(now); a.keysHeld() {
		t.Fatal("the keys are taken while the game is not in front")
	}
	st.front.Store(true)
	if a.craftKeys(now); !a.keysHeld() {
		t.Fatal("the card in the game does not have the keys")
	}
	if a.craftKeys(now.Add(craftHold + time.Second)); a.keysHeld() {
		t.Error("the card keeps Enter from the game's chat")
	}

	// Without a goal there is no plan to open, and Enter leads to the window that asks for one.
	window()
	if a.craftMenuKey("down"); st.plan {
		t.Error("a plan without a goal")
	}
	if _, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"goals":["FireResist5","ColdResist5"]}`))).(map[string]any); !ok {
		t.Fatal("goals refused")
	}
	craftWaits(t, a)

	if held := a.craftMenuKey("down"); !held {
		t.Error("the plan opens and the keys are gone")
	}
	if _, plan, row := state(); !plan || row != 0 {
		t.Fatalf("down: plan %v, row %d", plan, row)
	}
	if a.craftKeys(time.Now().Add(10 * time.Minute)); !a.keysHeld() {
		t.Error("the plan loses the keys while it is read")
	}
	a.handleCraftOver(nil, httptest.NewRequest("GET", "/api/craft/over?rows=3", nil))
	for range 5 {
		a.craftMenuKey("down")
	}
	if _, _, row := state(); row != 2 {
		t.Errorf("past the last row: %d", row)
	}
	for range 5 {
		a.craftMenuKey("up")
	}
	if _, _, row := state(); row != 0 {
		t.Errorf("above the first row: %d", row)
	}

	// Right and left go through the ways and come back.
	a.handleCraftOver(nil, httptest.NewRequest("GET", "/api/craft/over?rows=3", nil))
	base := st.item.Base
	first := a.planNow(base).Way
	if len(st.res.Ways) < 2 {
		t.Fatalf("%d ways", len(st.res.Ways))
	}
	was := craftChosen(st.res.Ways, first)
	if a.craftMenuKey("right"); craftChosen(st.res.Ways, a.planNow(base).Way) == was {
		t.Error("right: the same way")
	}
	if a.craftMenuKey("left"); craftChosen(st.res.Ways, a.planNow(base).Way) != was {
		t.Error("left: not the way before")
	}

	// Another program in front: the plan does not stay over it.
	if a.craftMenuKey("esc"); st.plan || !st.open {
		t.Error("esc leads from the plan back to the card")
	}
	window()
	a.craftMenuKey("down")
	st.front.Store(false)
	if a.craftKeys(time.Now()); a.keysHeld() || st.plan || a.tools.wins[planKind] != nil {
		t.Error("the plan stays over another program")
	}
	st.front.Store(true)
	a.craftMenuKey("up")
	if held := a.craftMenuKey("enter"); held {
		t.Error("the browser is in front and the game's keys are still taken")
	}
	select {
	case u := <-opened:
		if !strings.HasPrefix(u, "https://www.pathofexile.com/trade2/") {
			t.Errorf("enter opened %s", u)
		}
	case <-time.After(5 * time.Second):
		t.Error("enter opened nothing")
	}
	if a.craftPressed(bootsText(t), false); !st.open || !a.keysHeld() {
		a.craftKeys(time.Now())
		if !st.open || !a.keysHeld() {
			t.Error("the first press after that does not bring the keys back")
		}
	}
	if a.craftPressed(bootsText(t), false); st.open {
		t.Error("the next one does not close the card")
	}
	a.craftPressed(bootsText(t), true)
	if held := a.craftMenuKey("esc"); held || st.open {
		t.Error("esc closes the card")
	}

	// A note in the card's place names no keys, so Enter is the game's; and a hidden overlay hides the card too.
	a.craftPressed(bootsText(t), true)
	if a.craftKeys(time.Now()); !a.keysHeld() {
		t.Fatal("the card has no keys")
	}
	a.craftPressed(strings.Replace(bootsText(t), "Rarity: Rare", "Rarity: Unique", 1), true)
	if a.craftKeys(time.Now()); a.craftCard(time.Now())["note"] == nil || a.keysHeld() {
		t.Error("the note takes the game's keys")
	}
	a.craftPressed(bootsText(t), true)
	a.set.OverlayHidden = true
	if _, c, _ := a.page(0); c != nil {
		t.Error("the crafting card stays in a hidden overlay")
	}
	a.set.OverlayHidden = false
	if _, c, _ := a.page(0); c == nil {
		t.Error("no crafting card")
	}
	a.craftClose()

	// One of the menus opens: the card makes room, and the keys are the menu's.
	a.craftPressed(bootsText(t), true)
	a.craftKeys(time.Now())
	before := handed.Load()
	if a.craftClose(); st.open || a.keysHeld() {
		t.Error("the card stays beside a menu")
	}
	if handed.Load() == before {
		t.Error("nobody heard that the keys are free again")
	}

	// The example from the settings, without the game: nobody goes through it, so it goes; in the game it is like any other.
	st.front.Store(false)
	a.craftPressed(bootsText(t), true)
	window()
	st.mu.Lock()
	st.try = true
	st.mu.Unlock()
	a.craftKeys(time.Now())
	if a.craftMenuKey("down"); !st.plan {
		t.Fatal("the example opens no plan")
	}
	if a.craftKeys(time.Now().Add(liveAfterShow - time.Second)); !st.plan {
		t.Error("the example's plan goes while it is read")
	}
	if a.craftKeys(time.Now().Add(liveAfterShow + time.Second)); st.plan || a.keysHeld() {
		t.Error("the example's plan stays for good")
	}
	st.front.Store(true)
	if a.craftKeys(time.Now()); st.try {
		t.Error("in the game it is still an example")
	}
	a.craftClose()
}

// The plan covers neither stash nor inventory on usual screens, and can always be read.
func TestPlanWidth(t *testing.T) {
	for _, c := range []struct {
		w, h, size int
		one        float64
		want       int
	}{
		{1920, 1080, 100, 1, 603},
		{2560, 1440, 100, 1, 760},
		{3840, 2160, 100, 2, 1205},
		{3440, 1440, 100, 1, 760},
		{1280, 1024, 100, 1, 600},
		{500, 400, 100, 1, 500},
	} {
		if got := planWidth(c.w, c.h, c.size, c.one); got != c.want {
			t.Errorf("%d × %d: %d, want %d", c.w, c.h, got, c.want)
		}
	}
}

// The item checked last goes to the crafting helper as it was copied; what cannot be crafted is not offered.
func TestItemToCraft(t *testing.T) {
	a := craftTest(t)
	if x := a.checkText(bootsText(t)); x == nil || !x.Craft {
		t.Fatalf("rare boots: %+v", x)
	}
	a.tools.winMu.Lock()
	exe, _ := os.Executable()
	c := exec.Command(exe, "-test.run=^$")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Wait()
	a.tools.wins = map[string]*exec.Cmd{"craft": c} // it is open already
	a.tools.winMu.Unlock()
	if d, ok := a.handleItemCraft(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/item/craft", nil)).(map[string]bool); !ok || !d["ok"] {
		t.Fatalf("not taken: %v", d)
	}
	if st := &a.tools.craft; st.item == nil || st.item.Base.En != "Sekhema Sandals" || st.open {
		t.Errorf("the window has %+v", st.item)
	}
	if x := a.checkText("Item Class: Stackable Currency\nRarity: Currency\nDivine Orb\n--------\nStack Size: 1/10\n"); x.Craft {
		t.Error("an orb to craft with")
	}
	if d := a.handleItemCraft(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/item/craft", nil)); d.(map[string]string)["error"] == "" {
		t.Errorf("an orb was taken: %v", d)
	}
}
