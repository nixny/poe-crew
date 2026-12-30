package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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
		if got := w.look(c.n, func() bool { return c.front }); got != c.want {
			t.Errorf("look %d: %v", i, got)
		}
	}
}

// copyTest is an app with the overlay's window there, the game in front, and a file as the clipboard.
func copyTest(t *testing.T) (a *app, copies func(string)) {
	a = craftTest(t)
	a.set.Overlay = true
	a.overlayCmd = &exec.Cmd{}
	a.gate.seen(&a.gate.polled)
	a.tools.craft.front.Store(true)
	front, changed, grace := core.GameFocused, hotkeysChanged, itemGrace
	itemGrace = 0
	core.GameFocused = func() (bool, bool) { return a.tools.craft.front.Load(), true }
	hotkeysChanged = func(*app) {}
	t.Cleanup(func() { core.GameFocused, hotkeysChanged, itemGrace = front, changed, grace })
	f := filepath.Join(t.TempDir(), "clip.txt")
	t.Setenv("POECREW_DEV_CLIP", f)
	n := time.Now()
	return a, func(s string) { // each copy has a number of its own
		os.WriteFile(f, []byte(s), 0o600)
		n = n.Add(time.Second)
		os.Chtimes(f, n, n)
	}
}

// page is one question of the overlay's page.
func (a *app) page(after int64) (events []overlayEvent, craft map[string]any, enter bool) {
	m := a.handleOverlayEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/overlay/events?wait&after="+strconv.FormatInt(after, 10), nil)).(map[string]any)
	craft, _ = m["craft"].(map[string]any)
	return m["events"].([]overlayEvent), craft, m["enter"].(bool)
}

// nextCard asks as the page does until an item's card comes.
func nextCard(t *testing.T, a *app, after int64) overlayEvent {
	t.Helper()
	for t0 := time.Now(); time.Since(t0) < 20*time.Second; {
		if ev, _, _ := a.page(after); len(ev) > 0 {
			return ev[len(ev)-1]
		}
	}
	t.Fatal("no card comes")
	return overlayEvent{}
}

const ringText = "Item Class: Rings\nRarity: Normal\nSapphire Ring\n--------\nItem Level: 82\n"

// Copying an item in the game brings its card, with Enter for the trade site and the crafting key on it. What is no item
// stays without an answer, and so does everything while the switch is off or another program is in front.
func TestCopyShowsCard(t *testing.T) {
	a, copies := copyTest(t)
	opened := make(chan string, 4)
	old := openBrowser
	openBrowser = func(u string) error { opened <- u; return nil }
	t.Cleanup(func() { openBrowser = old })
	st, now := &a.tools.item, time.Now()
	quiet := func(why, text string) {
		t.Helper()
		copies(text)
		seq := st.seq.Load()
		if a.copied(copyCount(), now); st.seq.Load() != seq || a.tools.craft.auto.Load() != 0 {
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

	copies(bootsText(t))
	a.copied(copyCount(), now)
	for t0 := time.Now(); !a.cards.newer(0) && time.Since(t0) < 20*time.Second; time.Sleep(5 * time.Millisecond) {
	}
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("Enter is taken before there is a card to see")
	}
	e := nextCard(t, a, 0)
	if !e.Enter || e.CraftKey == "" || !e.Price.Craft {
		t.Fatalf("the card says nothing of its keys: %+v", e)
	}
	if got := a.heldKeys(); !slices.Equal(got, []string{"enter"}) {
		t.Fatalf("the card holds %v", got)
	}
	quiet("the same text written again by another program", bootsText(t))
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
	if _, _, enter := a.page(e.ID); enter {
		t.Error("the page still names Enter")
	}
}

// The privacy policy: what is no item is forgotten at once, also where a key has read it.
func TestCopyForgetsWhatIsNoItem(t *testing.T) {
	a, copies := copyTest(t)
	st := &a.tools.item
	for name, read := range map[string]func(){"copying": func() { a.copied(copyCount(), time.Now()) }, "item key": a.itemKey, "crafting key": a.craftKey} {
		for _, text := range []string{"a password", bootsText(t) + strings.Repeat("x", itemTextMax)} {
			st.took(1, bootsText(t), time.Now())
			copies(text)
			read()
			st.mu.Lock()
			if st.lastN == 1 || st.lastText != "" {
				t.Errorf("%s: kept %.20q", name, st.lastText)
			}
			st.mu.Unlock()
		}
	}
}

// The page misses nothing between two of its questions, and waits only for what it has not seen.
func TestOverlayAnswerWaits(t *testing.T) {
	a, copies := copyTest(t)
	ask := func(wait any, after int64) (map[string]any, time.Duration) {
		t0 := time.Now()
		m := a.handleOverlayEvents(httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("/api/overlay/events?wait=%v&after=%d", wait, after), nil)).(map[string]any)
		return m, time.Since(t0)
	}
	m, _ := ask("", 0)
	if _, d := ask(m["seen"], 0); d < overlayWait {
		t.Errorf("nothing new, and yet the answer comes after %v", d)
	}
	a.bump() // while the page is not asking
	if _, d := ask(m["seen"], 0); d >= overlayWait {
		t.Error("a change between two questions is seen late")
	}
	// A note of the crafting key goes when a card comes, and a card that was overtaken does not come again and again.
	copies("no item")
	a.craftKey()
	copies(ringText)
	if a.copied(copyCount(), time.Now()); a.craftCard(time.Now()) != nil {
		t.Error("the note lies over the item's card")
	}
	for t0 := time.Now(); !a.cards.newer(0) && time.Since(t0) < 20*time.Second; time.Sleep(5 * time.Millisecond) {
	}
	a.itemDone()
	if m, _ = ask("", 0); len(m["events"].([]overlayEvent)) != 0 || m["last"].(int64) == 0 {
		t.Errorf("the overtaken card: %v, last %v", m["events"], m["last"])
	}
}

// Enter goes back to the game with the card, and once back it stays there: the card has stopped naming it.
func TestCopyGivesEnterBack(t *testing.T) {
	a, copies := copyTest(t)
	last := int64(0)
	card := func() overlayEvent {
		t.Helper()
		copies(ringText + strings.Repeat("\n", int(last)))
		a.copied(copyCount(), time.Now())
		e := nextCard(t, a, last)
		last = e.ID
		return e
	}
	if card(); !a.keysHeld() {
		t.Fatal("no Enter")
	}
	if a.itemKeys(time.Now().Add(itemHold + time.Second)); a.keysHeld() {
		t.Error("Enter stays away from the game's chat")
	}
	card()
	a.tools.craft.front.Store(false)
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("another program lacks Enter")
	}
	a.tools.craft.front.Store(true)
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("Enter is taken for a card that has stopped naming it")
	}
	a.menu.Open = true
	if e := card(); e.Enter {
		t.Error("the open menu has Enter, not the card")
	}
	a.menu.Open = false
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("Enter is taken for a card that never named it")
	}
	old, lead := lastEnter, enterLead
	t.Cleanup(func() { lastEnter, enterLead = old, lead })
	for _, c := range []struct {
		name  string
		looks int // at the copy before Enter is pressed: the second one reads it
		ago   time.Duration
		lead  time.Duration
		enter bool
	}{
		{"after the copy is read", 2, 0, 0, false},
		{"before it is read (Windows test, 30.12.)", 1, 0, 0, false},
		{"before it is seen", 0, 0, 200 * time.Millisecond, false},
		{"long before", 0, 5 * time.Second, 200 * time.Millisecond, true},
		{"Mac: the copying key itself", 0, time.Millisecond, 0, true},
	} {
		w := copyWatch{at: copyCount()}
		var at time.Time
		lastEnter, enterLead = func() (time.Time, bool) { t := at; at = time.Time{}; return t, !t.IsZero() }, c.lead // tells of each press once
		a.tools.item.enterAt.Store(0)
		copies(ringText + strings.Repeat("\n", int(last)))
		for i := range 3 {
			if i == c.looks {
				at = time.Now().Add(-c.ago)
			}
			a.lookCopy(&w)
		}
		e := nextCard(t, a, last)
		if last = e.ID; e.Enter != c.enter || a.keysHeld() != c.enter {
			t.Errorf("Enter pressed %s: the card has it: %v", c.name, e.Enter)
		}
		a.itemDone()
	}
	// The card has just appeared: it says Enter and does not have it yet. Pressed then, it was for the chat.
	itemGrace = time.Hour
	for _, early := range []bool{false, true} {
		lastEnter = func() (time.Time, bool) { return time.Time{}, false }
		if e := card(); !e.Enter || a.keysHeld() {
			t.Fatalf("a card that has just come: says Enter %v, has it %v", e.Enter, a.keysHeld())
		}
		w := copyWatch{at: copyCount()}
		if early {
			lastEnter = func() (time.Time, bool) { return time.Now(), true }
		}
		a.lookCopy(&w)
		a.tools.item.mu.Lock()
		a.tools.item.card.from = time.Now()
		a.tools.item.mu.Unlock()
		a.lookCopy(&w)
		if _, _, says := a.page(last); says == early || a.keysHeld() == early {
			t.Errorf("Enter pressed early %v: the card says it %v, has it %v", early, says, a.keysHeld())
		}
		a.itemDone()
	}
	itemGrace, lastEnter = 0, func() (time.Time, bool) { return time.Time{}, false }

	// The game is left with the card there: the next look gives Enter back, and one pressed before that opens nothing.
	opened, browser := make(chan string, 1), openBrowser
	openBrowser = func(u string) error { opened <- u; return nil }
	t.Cleanup(func() { openBrowser = browser })
	card()
	focused := core.GameFocused
	core.GameFocused = func() (bool, bool) { return false, true }
	w := copyWatch{at: copyCount()}
	if a.lookCopy(&w); a.keysHeld() {
		t.Error("another program lacks Enter until the slow look")
	}
	core.GameFocused = focused
	a.tools.craft.front.Store(true)
	card()
	core.GameFocused = func() (bool, bool) { return false, true }
	a.menuKey("enter")
	select {
	case <-opened:
		t.Error("Enter in another program opens the trade site")
	case <-time.After(100 * time.Millisecond):
	}
}

// The crafting key pressed quickly after copying: one answer, and it is the key's.
func TestCopyAndKeyQuickly(t *testing.T) {
	a, copies := copyTest(t)
	st := &a.tools.craft
	news := func() *craftNews { st.mu.Lock(); defer st.mu.Unlock(); return st.news }
	copies(bootsText(t))
	a.craftKey()
	seq := a.tools.item.seq.Load()
	if a.copied(copyCount(), time.Now()); a.tools.item.seq.Load() != seq {
		t.Error("the value's card comes over the crafting card")
	}
	f, _, _ := craftSample("en")
	a.keepPlan(core.CraftPlan{Base: f.Base.En, Goals: []string{"FireResist5", "ColdResist5"}})
	copies(bootsText(t, "{ Suffix Modifier \"of the Walrus\" (Tier: 4) — Elemental, Cold, Resistance }\n+28(26-30)% to Cold Resistance\n"))
	a.craftKey()
	if n := news(); n == nil || len(n.Gained) == 0 {
		t.Fatalf("the key does not see the click: %+v", n)
	}
	if a.copied(copyCount(), time.Now()); news().Same {
		t.Error("the same copy is answered twice: the click's news is lost")
	}

	n := time.Now().Add(time.Hour) // a clipboard history writes the same text again: a new number, but nothing new
	craftNow := a.tools.craft.copied.Load()
	os.Chtimes(os.Getenv("POECREW_DEV_CLIP"), n, n)
	copies(bootsText(t, "{ Suffix Modifier \"of the Walrus\" (Tier: 4) — Elemental, Cold, Resistance }\n+28(26-30)% to Cold Resistance\n"))
	if a.copied(copyCount(), time.Now()); news().Same || st.copied.Load() == craftNow {
		t.Error("the same text written again by another program loses the click's news")
	}

	// The value of the item on the card, asked for with its key, leads back to the card.
	a.itemKey()
	if e := nextCard(t, a, 0); e.CraftKey == "" {
		t.Fatal("the card does not name the crafting key")
	}
	a.craftKey()
	if c := a.craftCard(time.Now()); c["item"] == nil || !slices.Equal(a.heldKeys(), menuKeyNames) {
		t.Errorf("the crafting card does not come back: %v", a.heldKeys())
	}

	// The value was asked for and is not there yet when the key is pressed: it does not come any more.
	copies(ringText)
	a.copied(copyCount(), time.Now())
	a.craftKey()
	time.Sleep(300 * time.Millisecond)
	if ev, c, _ := a.page(a.cards.items[len(a.cards.items)-1].ID); len(ev) != 0 || c["away"] != nil || c["item"] == nil {
		t.Errorf("the late value takes the crafting card's place: %d %v", len(ev), c)
	}
	st.mu.Lock()
	if st.item.Base.En != "Sapphire Ring" {
		t.Error("the key does not take the item copied last")
	}
	st.mu.Unlock()
}

// While something is being crafted, copying it again is enough for the next step, and the key pressed right after it out of
// habit does not close the card. Another item has the value's card.
func TestCopyGoesOnCrafting(t *testing.T) {
	a, copies := copyTest(t)
	st := &a.tools.craft
	open := func() bool { st.mu.Lock(); defer st.mu.Unlock(); return st.open }
	copies(bootsText(t))
	a.craftKey()
	craftWaits(t, a)
	if a.craftGoesOn(bootsText(t), time.Now()) {
		t.Error("nothing is wanted on it yet")
	}
	// Pressed again the window opens, and there the goals are chosen: from then on copying is enough.
	st.mu.Lock()
	st.open = false
	st.mu.Unlock()
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"goals":["FireResist5","ColdResist5"]}`)))
	if a.handleCraft(nil, nil).(map[string]any)["follow"] != true {
		t.Error("the window does not say that copying is enough")
	}
	if a.craftGoesOn(itemUQ, time.Now()) || a.craftGoesOn(ringText, time.Now()) {
		t.Error("another item goes to the crafting card")
	}
	if a.craftGoesOn(bootsText(t), time.Now().Add(craftWith+time.Minute)) {
		t.Error("long over, it still takes the item")
	}
	copies(bootsText(t))
	if a.copied(copyCount(), time.Now().Add(2*copyEcho)); !open() || a.cards.newer(0) {
		t.Fatal("copying does not bring the crafting card")
	}
	if a.craftKey(); !open() {
		t.Error("the key out of habit closes the card")
	}

	// Another item: its card takes the place for as long as it is there, without the crafting card's keys.
	copies(ringText)
	a.copied(copyCount(), time.Now())
	nextCard(t, a, 0)
	if c := a.craftCard(time.Now()); c["away"] != true || !slices.Equal(a.heldKeys(), []string{"enter"}) {
		t.Errorf("the two cards do not take turns: %v, %v", c, a.heldKeys())
	}
	if c := a.craftCard(time.Now().Add(itemHold + time.Second)); c["item"] == nil {
		t.Error("the crafting card does not come back")
	}
	a.tools.item.mu.Lock()
	a.tools.item.card.until = time.Now()
	a.tools.item.mu.Unlock()
	st.mu.Lock()
	st.until = time.Time{}
	st.mu.Unlock()
	a.itemKeys(time.Now())
	if a.craftKey(); !open() || !slices.Equal(a.heldKeys(), menuKeyNames) || a.craftCard(time.Now())["note"] != nil {
		t.Errorf("the key answers the item looked at in between, not the card that is there: %v", a.heldKeys())
	}

	// Closed it is over, and the key opens it again at once.
	if a.craftMenuKey("esc"); a.craftGoesOn(bootsText(t), time.Now()) {
		t.Error("closed, it still takes the item")
	}
	copies(bootsText(t))
	st.copied.Store(copyCount())
	st.auto.Store(time.Now().UnixMilli())
	if a.craftKey(); !open() {
		t.Error("closed a moment ago, the key does not bring it back")
	}
}
