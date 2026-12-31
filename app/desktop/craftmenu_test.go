package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"poecrew/app/craft"
)

// The plan has the menus' keys as long as it is open, and nobody has them while another program is in front.
func TestPlanKeys(t *testing.T) {
	a, _ := cardTest(t)
	st, opened := &a.tools.craft, opens(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	show := func() { t.Helper(); aWindow(t, a, planKind); a.planShow() }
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

// Without a choice the balanced way is followed (nixny, 31.12.), also with plans from before; what was chosen stays, "cheap" too.
func TestBalancedWayFirst(t *testing.T) {
	ways := func(kinds ...string) (out []*craft.Way) {
		for _, k := range kinds {
			out = append(out, &craft.Way{Kind: k})
		}
		return out
	}
	for _, c := range []struct {
		ways         []*craft.Way
		chosen, want string
	}{
		{ways("best", "on", "cheap", "fast"), "", "best"},
		{ways("best", "cheap", "fast"), "cheap", "cheap"},
		{ways("best", "cheap", "fast"), "fast", "fast"},
		{ways("best", "cheap"), "safe", "best"}, // not to be had any more
		{ways("cheap", "fast"), "", "cheap"},    // it takes the balanced one's place
	} {
		if got := craftChosen(c.ways, c.chosen); got.Kind != c.want {
			t.Errorf("chosen %q: %q, want %q", c.chosen, got.Kind, c.want)
		}
	}
	if craftChosen(nil, "") != nil {
		t.Error("a way out of nothing")
	}
}
