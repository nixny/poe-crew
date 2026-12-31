package main

import (
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
)

// The overlay settings reach the overlay page with defaults, stay in their ranges, and "Defaults" resets them;
// the keys Shift+F8 / Shift+F9 switch hidden and muted.
func TestOverlayLook(t *testing.T) {
	a := testApp(t)
	look := func() map[string]any {
		return a.handleOverlayEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/events?after=0", nil)).(map[string]any)
	}
	if l := look(); l["corner"] != "tr" || l["size"] != 100 || l["opacity"] != 100 || l["volume"] != 80 || l["muted"] != false || l["ui_sound"] != true || l["ui_volume"] != 70 {
		t.Fatalf("defaults: %v", l)
	}
	set := func(body string) {
		a.handleSettings(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
	}
	set(`{"overlay_corner":"bl","overlay_size":500,"overlay_opacity":10,"overlay_volume":40,"ui_sound_volume":0}`)
	if l := look(); l["ui_volume"] != 1 || l["corner"] != "bl" || l["size"] != 200 || l["opacity"] != 30 || l["volume"] != 40 {
		t.Fatalf("after setting: %v", l)
	}
	a.hotkey(hotkeyShowID)
	a.hotkey(hotkeySoundID)
	if l := look(); l["hidden"] != true || l["muted"] != true {
		t.Fatalf("after the keys: %v", l)
	}
	set(`{"overlay_reset":true}`)
	if l := look(); l["ui_volume"] != 70 || l["corner"] != "tr" || l["size"] != 100 || l["hidden"] != false || l["muted"] != false {
		t.Fatalf("after reset: %v", l)
	}
}

// The overlay menu: Shift+F10 opens it, the arrows choose and change rows, Esc closes.
func TestOverlayMenu(t *testing.T) {
	a := testApp(t)
	a.hotkey(hotkeyMenuID)
	if a.menu.Open {
		t.Fatal("open without an overlay: its keys would be taken from every program")
	}
	a.set.Overlay = true
	a.hotkey(hotkeyMenuID)
	if !a.menu.Open || a.menu.Glance || menuRows[a.menu.Row] != "volume" {
		t.Fatalf("open: %+v", a.menu)
	}
	a.menuKey("left") // volume 80 → 70
	a.menuKey("down")
	a.menuKey("right") // size 100 → 110
	a.menuKey("down")
	a.menuKey("down")
	a.menuKey("enter") // sounds off
	_, size, _, volume := a.set.OverlayLook()
	if volume != 70 || size != 110 || !a.set.OverlayMuted {
		t.Fatalf("after the keys: volume %d size %d muted %v", volume, size, a.set.OverlayMuted)
	}
	if a.menuKey("esc") || a.menu.Open {
		t.Fatal("Esc did not close")
	}
	a.menuKey("left") // still on its way when the menu closed
	if _, _, _, volume := a.set.OverlayLook(); volume != 70 {
		t.Errorf("a key without a menu changes the volume to %d", volume)
	}
}

// On the assistant's page about them the three keys only show that they work: they count, a card says what they do, and
// the menu changes what stands in it, never a setting. Once the page is gone they work for real, and a menu left open
// goes.
func TestOverlayKeysTriedOut(t *testing.T) {
	a := testApp(t)
	a.set.Overlay = true
	before := *a.set
	events := func() map[string]any {
		return a.handleOverlayEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/events?after=0", nil)).(map[string]any)
	}
	if a.handleOverlayMenu(nil, httptest.NewRequest("GET", "/api/overlay/menu?away=1", nil)); !a.trying() || !a.tryAway {
		t.Fatal("the player is in another program: a letter alone must not count there")
	}
	a.handleOverlayMenu(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/menu", nil))
	if a.tryAway {
		t.Fatal("back on the page")
	}
	for _, id := range []int{hotkeyShowID, hotkeySoundID, hotkeyMenuID} {
		a.hotkey(id)
	}
	if want := (menuUse{Show: 1, Sound: 1, Menu: 1}); a.menuUsed != want {
		t.Fatalf("used: %+v, want %+v", a.menuUsed, want)
	}
	for range menuRows {
		a.menuKey("right")
		a.menuKey("down")
	}
	d := events()
	cards, m := d["events"].([]overlayEvent), d["menu"].(overlayMenu)
	if len(cards) != 2 || cards[0].Key != "try_show" || cards[1].Key != "try_sound" {
		t.Fatalf("cards: %+v", cards)
	}
	if !m.Open || m.Look["volume"] != 90 || m.Look["muted"] != true || d["volume"] != 80 || d["muted"] != false {
		t.Fatalf("the menu shows %+v, the overlay has %v", m, d)
	}
	a.menu.Row = slices.Index(menuRows, "defaults")
	a.menuKey("enter")
	if !reflect.DeepEqual(*a.set, before) {
		t.Fatalf("a setting changed: %+v, before %+v", *a.set, before)
	}
	page := func() {
		a.handleOverlayMenu(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/menu", nil))
	}
	a.menu.tryAt = time.Now().Add(-tryMenu - time.Second)
	a.menuKey("down") // used: it stays
	if page(); !a.menu.Open {
		t.Fatal("the menu went while it was used")
	}
	a.menu.tryAt = time.Now().Add(-tryMenu - time.Second)
	if page(); a.menu.Open || events()["menu"].(overlayMenu).Open {
		t.Fatal("the menu does not go by itself")
	}
	a.hotkey(hotkeyMenuID)
	if !a.menu.Open {
		t.Fatal("the menu does not come again")
	}
	a.tryUntil = time.Time{} // the page is gone
	if m := events()["menu"].(overlayMenu); m.Open || a.menu.Open {
		t.Fatal("the menu stayed open")
	}
	a.hotkey(hotkeySoundID)
	if !a.set.OverlayMuted {
		t.Fatal("the key does nothing after the assistant")
	}
}

// With the overlay switched off no menu can come, but the key counts: "Next" waited for it for ever.
func TestMenuKeyTriedOutWithoutOverlay(t *testing.T) {
	a := testApp(t)
	a.set.Overlay = false
	a.handleOverlayMenu(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/menu", nil))
	a.hotkey(hotkeyMenuID)
	if a.menuUsed.Menu != 1 || a.menu.Open {
		t.Fatalf("used %d, open %v", a.menuUsed.Menu, a.menu.Open)
	}
}

// The menu opens the dashboard too (nixny, 25.12.): its row stands before "open the app", Enter closes the menu,
// and the overlay page draws the same rows in the same order. Without a crew or a server there is no dashboard.
func TestOverlayMenuDashboard(t *testing.T) {
	a := testApp(t)
	row := slices.Index(menuRows, "dashboard")
	if row < 0 || row+1 >= len(menuRows) || menuRows[row+1] != "app" {
		t.Fatalf("rows: %v", menuRows)
	}
	js, _ := webFS.ReadFile("web/overlay.js")
	for name, rows := range map[string][]string{"MENU_ROWS": menuRows, "GLANCE_ROWS": glanceFold} {
		if want := "const " + name + " = ['" + strings.Join(rows, "', '") + "'];"; !strings.Contains(string(js), want) {
			t.Fatalf("the overlay page draws other rows than %v", rows)
		}
	}
	if e := a.openDashboard(""); e != "server.missing" {
		t.Fatalf("a dashboard without a crew: %q", e)
	}
	a.set.Overlay = true
	a.hotkey(hotkeyMenuID)
	for a.menu.Row != row {
		a.menuKey("down")
	}
	if a.menuKey("enter") || a.menu.Open {
		t.Fatal("Enter on the dashboard row left the menu open")
	}
}

// A menu left open goes with the overlay's window, and its keys are given back: Enter, Esc and the arrows were dead in
// every program after the game had ended.
func TestOverlayMenuEndsWithItsWindow(t *testing.T) {
	keys := 0
	old := hotkeysChanged
	hotkeysChanged = func(*app) { keys++ }
	defer func() { hotkeysChanged = old }()
	for _, why := range []string{"the game is over", "switched off"} {
		a := liveApp(t, &core.Settings{Overlay: true})
		keys = 0
		a.hotkey(hotkeyMenuID)
		a.netStep(&netRun{})
		if !a.menu.Open || keys != 0 {
			t.Fatal("closed while its window is there")
		}
		if why == "switched off" {
			a.set.Overlay = false
		} else {
			a.gate.show.Store(time.Now().Add(-10 * time.Minute).UnixNano())
			a.menuKey("down")
			a.netStep(&netRun{})
			if !a.menu.Open {
				t.Fatal("closed although it is being used")
			}
			a.gate.show.Store(time.Now().Add(-10 * time.Minute).UnixNano())
		}
		a.netStep(&netRun{})
		if a.menu.Open || keys != 1 {
			t.Fatalf("%s: open %v, keys given back %d times", why, a.menu.Open, keys)
		}
	}
}
