package main

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// The overlay settings reach the overlay page with defaults, stay in their ranges, and "Defaults" resets them;
// the keys Shift+F8 / Shift+F9 switch hidden and muted.
func TestOverlayLook(t *testing.T) {
	a := testApp(t)
	look := func() map[string]any {
		return a.handleOverlayEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/events?after=0", nil)).(map[string]any)
	}
	if l := look(); l["corner"] != "tr" || l["size"] != 100 || l["opacity"] != 100 || l["volume"] != 80 || l["muted"] != false {
		t.Fatalf("defaults: %v", l)
	}
	set := func(body string) {
		a.handleSettings(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
	}
	set(`{"overlay_corner":"bl","overlay_size":500,"overlay_opacity":10,"overlay_volume":40}`)
	if l := look(); l["corner"] != "bl" || l["size"] != 200 || l["opacity"] != 30 || l["volume"] != 40 {
		t.Fatalf("after setting: %v", l)
	}
	a.hotkey(hotkeyShowID)
	a.hotkey(hotkeySoundID)
	if l := look(); l["hidden"] != true || l["muted"] != true {
		t.Fatalf("after the keys: %v", l)
	}
	set(`{"overlay_reset":true}`)
	if l := look(); l["corner"] != "tr" || l["size"] != 100 || l["hidden"] != false || l["muted"] != false {
		t.Fatalf("after reset: %v", l)
	}
}

// The overlay menu: Shift+F10 opens it, the arrows choose and change rows, Esc closes.
func TestOverlayMenu(t *testing.T) {
	a := testApp(t)
	a.hotkey(hotkeyMenuID)
	if !a.menu.Open || a.menu.Row != 0 {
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
	if want := "const MENU_ROWS = ['" + strings.Join(menuRows, "', '") + "'];"; !strings.Contains(string(js), want) {
		t.Fatalf("the overlay page draws other rows than %v", menuRows)
	}
	if e := a.openDashboard(""); e != "server.missing" {
		t.Fatalf("a dashboard without a crew: %q", e)
	}
	a.hotkey(hotkeyMenuID)
	for range row {
		a.menuKey("down")
	}
	if a.menuKey("enter") || a.menu.Open {
		t.Fatal("Enter on the dashboard row left the menu open")
	}
}
