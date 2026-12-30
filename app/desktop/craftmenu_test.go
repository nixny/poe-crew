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

// The plan has the menus' keys as long as it is open, and nobody has them while another program is in front.
func TestPlanKeys(t *testing.T) {
	a, _ := cardTest(t)
	st, opened := &a.tools.craft, opens(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	show := func() { t.Helper(); aWindow(t, a, planKind); a.planShow(false) }
	show()
	if a.planKeys(time.Now().Add(10 * time.Minute)); !st.plan || strings.Join(a.heldKeys(), " ") != "esc" {
		t.Error("the plan goes while it is read, or keeps the game's keys")
	}
	a.planMine(time.Now())
	a.handleCraftOver(nil, httptest.NewRequest("GET", "/api/craft/over?rows=3", nil))
	for range 5 {
		a.menuKey("down")
	}
	if st.row != 2 {
		t.Errorf("past the last row: %d", st.row)
	}
	for range 5 {
		a.menuKey("up")
	}
	if st.row != 0 {
		t.Errorf("above the first row: %d", st.row)
	}

	// Right and left go through the ways and come back.
	base := st.item.Base
	if len(st.res.Ways) < 2 {
		t.Fatalf("%d ways", len(st.res.Ways))
	}
	was := craftChosen(st.res.Ways, a.planNow(base).Way)
	if a.menuKey("right"); craftChosen(st.res.Ways, a.planNow(base).Way) == was {
		t.Error("right: the same way")
	}
	if a.menuKey("left"); craftChosen(st.res.Ways, a.planNow(base).Way) != was {
		t.Error("left: not the way before")
	}

	if held := a.menuKey("esc"); held || st.plan || a.windowRuns(planKind) {
		t.Error("esc does not lead back to the game")
	}
	show()
	st.front.Store(false)
	if a.planKeys(time.Now()); a.keysHeld() || !st.plan || a.windowRuns(planKind) {
		t.Error("the plan is to be seen over another program, or is closed")
	}
	st.front.Store(true)
	show()
	if held := a.menuKey("enter"); !held || !st.plan { // pressed once more while the window starts: nothing is to be seen yet
		t.Error("the plan goes before it was there")
	}
	a.handleCraftOver(nil, httptest.NewRequest("GET", "/api/craft/over?rows=3", nil))
	if held := a.menuKey("enter"); held || !st.plan {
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
	var handed atomic.Int32
	hotkeysChanged = func(*app) { handed.Add(1) }
	show()
	before := handed.Load()
	if a.cardsClose(); st.plan || a.keysHeld() || handed.Load() == before {
		t.Error("the plan stays without the overlay, or nobody heard that the keys are free again")
	}

	// The example from the settings, without the game: nobody goes through it, so it goes; in the game it is like any other.
	st.front.Store(false)
	aWindow(t, a, planKind)
	if a.planShow(true); !st.plan {
		t.Fatal("the example opens no plan")
	}
	if a.planKeys(time.Now().Add(planTry - time.Second)); !st.plan {
		t.Error("the example's plan goes while it is read")
	}
	if a.planKeys(time.Now().Add(planTry + time.Second)); st.plan || a.keysHeld() {
		t.Error("the example's plan stays for good")
	}
	aWindow(t, a, planKind)
	a.planShow(true)
	st.front.Store(true)
	if a.planKeys(time.Now()); st.try {
		t.Error("in the game it is still an example")
	}
	a.planShut()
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
	if st := &a.tools.craft; st.item == nil || st.item.Base.En != "Sekhema Sandals" {
		t.Errorf("the window has %+v", st.item)
	}
	if x := a.checkText("Item Class: Stackable Currency\nRarity: Currency\nDivine Orb\n--------\nStack Size: 1/10\n"); x.Craft {
		t.Error("an orb to craft with")
	}
	if d := a.handleItemCraft(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/item/craft", nil)); d.(map[string]string)["error"] == "" {
		t.Errorf("an orb was taken: %v", d)
	}
}
