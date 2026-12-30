package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	ringText = "Item Class: Rings\nRarity: Normal\nSapphire Ring\n--------\nItem Level: 82\n"
	orbText  = "Item Class: Stackable Currency\nRarity: Currency\nDivine Orb\n--------\nStack Size: 1/10\n"
	coldText = "{ Suffix Modifier \"of the Walrus\" (Tier: 4) — Elemental, Cold, Resistance }\n+28(26-30)% to Cold Resistance\n"
	manaText = "{ Prefix Modifier \"Beryl\" (Tier: 10) — Mana }\n+30(25-34) to maximum Mana\n"
)

// aWindow puts a process that does nothing in the place of a window, so that no real one opens.
func aWindow(t *testing.T, a *app, kind string) {
	t.Helper()
	exe, _ := os.Executable()
	c := exec.Command(exe, "-test.run=^$")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Wait() })
	a.tools.winMu.Lock()
	defer a.tools.winMu.Unlock()
	if a.tools.wins == nil {
		a.tools.wins = map[string]*exec.Cmd{}
	}
	a.tools.wins[kind] = c
}

// cardKeys are what a card with two ways on holds.
var cardKeys = []string{"up", "down", "enter", "esc"}

// cardTest is an app with the card's window there, the game in front, and a file as the clipboard.
func cardTest(t *testing.T) (a *app, copies func(string)) {
	a = craftTest(t)
	a.set.Overlay = true
	aWindow(t, a, cardKind)
	a.tools.item.pages.Store(1)
	a.tools.craft.front.Store(true)
	front, changed, grace, vague := core.GameFocused, hotkeysChanged, itemGrace, enterVague
	enter, mods, esc, click := lastEnter, enterMods, escSeen, lastClick // nobody at the real keyboard and mouse has a say here
	lastEnter = func() (time.Time, bool) { return time.Time{}, false }
	opens(t) // nothing opens the browser of whoever runs the tests
	wait := replyWait
	replyWait = 0
	t.Cleanup(func() { replyWait = wait })
	enterMods, escSeen, lastClick = func() bool { return false }, func() bool { return false }, func() time.Time { return time.Time{} }
	t.Cleanup(func() { lastEnter, enterMods, escSeen, lastClick = enter, mods, esc, click })
	core.GameFocused = func() (bool, bool) { return a.tools.craft.front.Load(), true }
	hotkeysChanged = func(*app) {}
	itemGrace, enterVague = 0, 0
	t.Cleanup(func() { core.GameFocused, hotkeysChanged, itemGrace, enterVague = front, changed, grace, vague })
	f := filepath.Join(t.TempDir(), "clip.txt")
	t.Setenv("POECREW_DEV_CLIP", f)
	n := time.Now()
	return a, func(s string) { // each copy has a number of its own
		os.WriteFile(f, []byte(s), 0o600)
		n = n.Add(time.Second)
		os.Chtimes(f, n, n)
	}
}

// opens notes what the browser is asked to open.
func opens(t *testing.T) chan string {
	opened, old := make(chan string, 9), openBrowser
	openBrowser = func(u string) error { opened <- u; return nil }
	t.Cleanup(func() { openBrowser = old })
	return opened
}

// dueCard waits until a card is on its way to the page.
func dueCard(t *testing.T, a *app) {
	t.Helper()
	st := &a.tools.item
	for t0 := time.Now(); time.Since(t0) < 20*time.Second; time.Sleep(2 * time.Millisecond) {
		st.mu.Lock()
		due := st.card.due && st.card.n == st.seq.Load()
		st.mu.Unlock()
		if due {
			return
		}
	}
	t.Fatal("no card comes")
}

// nextCard is the page asking once the card is on its way.
func nextCard(t *testing.T, a *app) map[string]any {
	t.Helper()
	dueCard(t, a)
	c := a.cardView(time.Now())
	if c == nil {
		t.Fatal("the card does not reach its page")
	}
	return c
}

func (a *app) copyNow() { a.copied(copyCount(), time.Now()) }

func setCraft(t *testing.T, a *app, body string) {
	t.Helper()
	if _, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(body))).(map[string]any); !ok {
		t.Fatalf("%s refused", body)
	}
	craftWaits(t, a)
}

// pressed is an item looked at with Crafting chosen.
func (a *app) pressed(t *testing.T, text string) {
	t.Helper()
	f, err := craft.Read(text)
	if err != nil {
		t.Fatal(err)
	}
	a.craftPressed(f, text)
}

// Copying an item in the game brings one card with what it is, what it is worth and the two ways on. What is no item stays
// without an answer, and so does everything while the switch is off or another program is in front.
func TestCopyShowsCard(t *testing.T) {
	a, copies := cardTest(t)
	opened, st := opens(t), &a.tools.item
	quiet := func(why, text string) {
		t.Helper()
		copies(text)
		seq := st.seq.Load()
		if a.copyNow(); st.seq.Load() != seq {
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
	a.copyNow()
	dueCard(t, a)
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("the keys are taken before there is a card to see")
	}
	c := nextCard(t, a)
	if c["pick"] != pickTrade || !slices.Equal(c["picks"].([]string), []string{pickTrade, pickCraft}) || c["keys"] != true || c["craft"] != nil {
		t.Fatalf("the card: %v", c)
	}
	item := c["item"].(map[string]any)
	if item["free"] != [2]int{1, 2} || len(item["lines"].([]craftLine)) != 3 || c["price"].(*itemAnswer).How != "rare" {
		t.Errorf("what is on it: %v", c)
	}
	if got := a.heldKeys(); !slices.Equal(got, cardKeys) {
		t.Fatalf("the card holds %v", got)
	}
	if a.tools.craft.item != nil {
		t.Error("only looked at, and the crafting helper has it already")
	}
	quiet("the same text written again by another program", bootsText(t))
	if a.menuKey("enter") || a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("card or keys stay after Enter")
	}
	select {
	case u := <-opened:
		if !strings.HasPrefix(u, "https://www.pathofexile.com/trade2/search/poe2/Test") || !strings.Contains(u, "Sekhema") {
			t.Error(u)
		}
	case <-time.After(5 * time.Second):
		t.Error("Enter opens nothing")
	}

	// What the exchange trades has a price and nothing to choose, so it takes no keys.
	copies(orbText)
	a.copyNow()
	if c := nextCard(t, a); c["price"].(*itemAnswer).How != "exchange" || c["pick"] != "" || c["keys"] != false || a.keysHeld() {
		t.Errorf("an orb: %v", c)
	}
	// Corrupted, it takes no click any more.
	copies(strings.TrimSpace(bootsText(t)) + "\n--------\nCorrupted\n")
	a.copyNow()
	if c := nextCard(t, a); !slices.Equal(c["picks"].([]string), []string{pickTrade}) || c["item"].(map[string]any)["stuck"] == "" {
		t.Errorf("corrupted: %v", c)
	}
	// The prices of unique items are out of reach: the trade site is the way to one.
	if x := (&itemAnswer{How: "offline", unique: true}); !x.tradeable() || (&itemAnswer{How: "offline"}).tradeable() {
		t.Error("offline")
	}
	// Copied without its tiers the helper cannot use it, and the card says so.
	copies("Item Class: Rings\nRarity: Rare\nDoom Loop\nSapphire Ring\n--------\nItem Level: 82\n--------\n+30 to maximum Mana\n")
	a.copyNow()
	if c := nextCard(t, a); c["why"] != "short" || !slices.Equal(c["picks"].([]string), []string{pickTrade}) {
		t.Errorf("without tiers: %v", c)
	}
}

// ↑ ↓ choose, and Crafting has the helper take the item: with nothing wanted on it Enter leads to the window, else to the
// plan. Esc closes the card.
func TestCardChooses(t *testing.T) {
	a, copies := cardTest(t)
	st := &a.tools.craft
	show := func() map[string]any {
		t.Helper()
		a.itemDone()
		copies(bootsText(t))
		a.tools.item.mu.Lock()
		a.tools.item.lastAt = time.Time{} // not the echo of the one before
		a.tools.item.mu.Unlock()
		a.copyNow()
		return nextCard(t, a)
	}
	show()
	for i, want := range []string{pickCraft, pickCraft, pickTrade, pickTrade, pickCraft} { // nothing goes round
		if !a.menuKey([]string{"down", "down", "up", "up", "down"}[i]) {
			t.Fatal("choosing loses the keys")
		}
		if c := a.cardView(time.Now()); c["pick"] != want || c["craft"] == nil {
			t.Fatalf("%d: %v", i, c["pick"])
		}
	}
	if r := craftWaits(t, a); r.Err != "goals" || st.item == nil {
		t.Fatalf("Crafting chosen: %+v", r)
	}
	if a.menuKey("esc") || a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("Esc does not close the card")
	}

	show()
	aWindow(t, a, "craft") // it is open already
	opened, front := make(chan string, 1), toolFront
	toolFront = func(kind string) { opened <- kind }
	defer func() { toolFront = front }()
	a.menuKey("down")
	if a.menuKey("enter"); st.plan || !slices.Equal(a.heldKeys(), []string{"esc"}) || a.cardView(time.Now()) == nil {
		t.Error("a plan without a goal, or the card is gone")
	}
	select { // at once, with nothing in between (nixny, 30.12.: "einfach nur ein weiterer zwischenschritt")
	case kind := <-opened:
		if kind != toolKind+"craft" {
			t.Errorf("%s is opened", kind)
		}
	case <-time.After(20 * time.Second):
		t.Error("the window to choose the goals does not open")
	}
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	aWindow(t, a, planKind)
	if c := show(); c["pick"] != pickCraft || c["craft"] == nil {
		t.Fatalf("Crafting is not chosen for the item that is crafted: %v", c["pick"])
	}
	if !a.menuKey("enter") || !st.plan || !slices.Equal(a.heldKeys(), menuKeyNames) || a.cardView(time.Now()) != nil {
		t.Error("Enter does not open the plan in the card's place")
	}

	// With the plan open the same item goes on in it, and another one has its card.
	news := st.with
	copies(bootsText(t, coldText))
	if a.copyNow(); !st.plan || st.with.Equal(news) || a.cardView(time.Now()) != nil {
		t.Error("the plan does not go on with the item")
	}
	copies(ringText)
	a.copyNow()
	if c := nextCard(t, a); st.plan || c["pick"] != pickTrade || !slices.Equal(a.heldKeys(), cardKeys) {
		t.Errorf("another item: plan %v, %v", st.plan, c["pick"])
	}
	// Crafted long ago: Crafting says that it goes on with the goals from then.
	a.itemDone()
	st.mu.Lock()
	with := st.with
	st.with = time.Time{}
	st.mu.Unlock()
	if c := show(); c["pick"] != pickTrade || c["aims"] != true {
		t.Errorf("goals from before: %v, %v", c["pick"], c["aims"])
	}
	st.mu.Lock()
	st.with = with
	st.mu.Unlock()
	if st.item.Base.En != "Sekhema Sandals" {
		t.Error("an item only looked at takes the place of the one that is crafted")
	}
}

// The keys go back to the game with the card, and Enter, which opens the game's chat as well, never closes one that is open.
func TestCardGivesKeysBack(t *testing.T) {
	a, copies := cardTest(t)
	n, st := 0, &a.tools.item
	fresh := func() { n++; copies(ringText + strings.Repeat("\n", n)) }
	card := func() map[string]any { t.Helper(); fresh(); a.copyNow(); return nextCard(t, a) }
	if card(); !a.keysHeld() {
		t.Fatal("no keys")
	}
	if a.itemKeys(time.Now().Add(cardLook + time.Second)); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("nobody touches it, and it stays")
	}
	card()
	a.tools.craft.front.Store(false)
	if a.itemKeys(time.Now()); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("card or keys stay over another program")
	}
	a.tools.craft.front.Store(true)
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("the keys come back without a card")
	}
	card()
	a.menuOver()
	if a.cardsClose(); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("the card stays beside a menu")
	}
	card()
	a.set.OverlayHidden = true
	if a.itemKeys(time.Now()); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("the card stays in a hidden overlay")
	}
	a.set.OverlayHidden = false
	card()
	a.keysFree = true
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("a new key is being chosen, and the card has them")
	}
	a.keysFree = false

	old, lead := lastEnter, enterLead
	t.Cleanup(func() { lastEnter, enterLead = old, lead })
	for _, c := range []struct {
		name  string
		looks int // at the copy before Enter is pressed: the second one reads it
		ago   time.Duration
		lead  time.Duration
		keys  bool
	}{
		{"after the copy is read", 2, 0, 0, false},
		{"before it is read (Windows test, 30.12.)", 1, 0, 0, false},
		{"before it is seen", 0, 0, 200 * time.Millisecond, false},
		{"long before", 0, 5 * time.Second, 200 * time.Millisecond, true},
		{"Mac: the copying key itself", 0, time.Millisecond, 0, true},
	} {
		a.itemDone()
		w := copyWatch{at: copyCount()}
		var at time.Time
		lastEnter, enterLead = func() (time.Time, bool) { t := at; at = time.Time{}; return t, !t.IsZero() }, c.lead // tells of each press once
		st.enterAt.Store(0)
		fresh()
		for i := range 3 {
			if i == c.looks {
				at = time.Now().Add(-c.ago)
			}
			a.lookCopy(&w)
		}
		if got := nextCard(t, a); got["keys"] != c.keys || a.keysHeld() != c.keys {
			t.Errorf("Enter pressed %s: the card has the keys: %v", c.name, got["keys"])
		}
	}

	// It has just appeared: Enter is for the game's chat, and from then on it stays there.
	itemGrace = 300 * time.Millisecond
	press := time.Time{}
	lastEnter, enterLead = func() (time.Time, bool) { t := press; press = time.Time{}; return t, !t.IsZero() }, 0
	st.enterAt.Store(0)
	if c := card(); c["keys"] != true || !slices.Equal(a.heldKeys(), []string{"up", "down", "esc"}) {
		t.Errorf("the card that has just appeared has %v, not all but Enter", a.heldKeys())
	}
	if a.itemKeys(time.Now().Add(itemGrace + time.Millisecond)); !slices.Equal(a.heldKeys(), cardKeys) {
		t.Errorf("and later it has %v", a.heldKeys())
	}
	card()
	press = time.Now()
	a.lookEnter()
	if a.itemKeys(time.Now().Add(itemGrace + time.Millisecond)); a.keysHeld() || a.cardView(time.Now())["keys"] != false {
		t.Error("the chat is open, and the card takes its Enter")
	}
	lastEnter = func() (time.Time, bool) { return time.Time{}, false }
	itemGrace = 0

	// The game is left with the card there: the next look gives the keys back, and one pressed before that opens nothing.
	opened := opens(t)
	card()
	core.GameFocused = func() (bool, bool) { return false, true }
	w := copyWatch{at: copyCount()}
	if a.lookCopy(&w); a.keysHeld() {
		t.Error("another program lacks the keys until the slow look")
	}
	core.GameFocused = func() (bool, bool) { return true, true }
	a.tools.craft.front.Store(true)
	card()
	core.GameFocused = func() (bool, bool) { return false, true }
	a.menuKey("enter")
	select {
	case <-opened:
		t.Error("Enter in another program opens the trade site")
	case <-time.After(100 * time.Millisecond):
	}

	// It took too long to look up: the player is on to something else.
	core.GameFocused = func() (bool, bool) { return true, true }
	fresh()
	a.copied(copyCount(), time.Now().Add(-cardLate))
	if c := nextCard(t, a); c["keys"] != false || a.keysHeld() {
		t.Error("a late card takes the keys")
	}
}

// The chat is opened with Ctrl or Shift and Enter, to answer a whisper: Crew does not get that press, and the next Enter is to
// send the message. Card and plan give their keys back, and nothing brings them again but a new copy.
func TestChatTakesKeysBack(t *testing.T) {
	a, copies := cardTest(t)
	enter, mods := lastEnter, enterMods
	t.Cleanup(func() { lastEnter, enterMods = enter, mods })
	press, with := false, false
	lastEnter = func() (time.Time, bool) { p := press; press = false; return time.Now(), p }
	enterMods = func() bool { return with }
	copies(ringText)
	a.copyNow()
	nextCard(t, a)
	w := copyWatch{at: copyCount()}
	press = true // the card's own Enter: that one comes as a key (cardMenuKey)
	if a.lookCopy(&w); !a.keysHeld() {
		t.Error("its own Enter takes the keys off the card")
	}
	press, with = true, true
	if a.lookCopy(&w); a.keysHeld() || a.cardView(time.Now())["keys"] != false {
		t.Error("the chat is open, and the card has its Enter")
	}
	for i := range 40 {
		if a.itemKeys(time.Now().Add(time.Duration(i) * 250 * time.Millisecond)); a.keysHeld() {
			t.Fatal("the keys come back by themselves")
		}
	}
	a.pressed(t, bootsText(t))
	aWindow(t, a, planKind)
	a.planShow(false)
	if !a.keysHeld() {
		t.Fatal("the plan has no keys")
	}
	press = true
	if a.lookCopy(&w); !slices.Equal(a.heldKeys(), []string{"esc"}) || !a.tools.craft.plan {
		t.Error("the chat is open, and the plan has its Enter, or is gone")
	}
}

// A click with the card there goes into the game, and may have opened a field that wants Enter (a price, a number to split off):
// the card stays, its keys are the game's, and copying the same once more brings them back.
func TestClickGivesKeysBack(t *testing.T) {
	a, copies := cardTest(t)
	click := time.Time{}
	lastClick = func() time.Time { return click }
	copies(ringText)
	click = time.Now().Add(-time.Millisecond) // the last click of the crafting itself, right before the copy
	a.lookEnter()
	a.copyNow()
	nextCard(t, a)
	w := copyWatch{at: copyCount()}
	if a.lookCopy(&w); !slices.Equal(a.heldKeys(), cardKeys) {
		t.Fatalf("clicked before the copy: the card has %v", a.heldKeys())
	}
	click = time.Now()
	if a.lookCopy(&w); a.keysHeld() || a.cardView(time.Now())["keys"] != false || !a.itemShown(time.Now()) {
		t.Error("the game was clicked, and the card has its Enter, or is gone")
	}
	time.Sleep(time.Millisecond)
	copies(ringText)
	a.copyNow()
	if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), cardKeys) {
		t.Errorf("copied once more: the card has %v", a.heldKeys())
	}
}

// With Ctrl or Shift just let go, or still held for copying, a press may look like the reply to a whisper: the copying key itself
// on a Mac, where any key counts, and Crew's own Enter and arrows. None of them takes the keys away; a real reply does.
func TestNoReplyToWhisper(t *testing.T) {
	a, copies := cardTest(t)
	pressed, mods := time.Time{}, false
	lastEnter = func() (time.Time, bool) { p := pressed; pressed = time.Time{}; return p, !p.IsZero() }
	enterMods = func() bool { return mods }
	replyWait = 60 * time.Millisecond
	w := copyWatch{}
	looks := func(d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			a.lookCopy(&w)
		}
	}
	st := &a.tools.craft
	planOpen := func() bool { st.mu.Lock(); defer st.mu.Unlock(); return st.plan }
	aWindow(t, a, planKind)
	card := func() {
		a.itemDone()
		copies(ringText)
		w = copyWatch{at: copyCount()}
		a.copyNow()
		nextCard(t, a)
		looks(30 * time.Millisecond)
	}

	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	a.planShow(false)
	w = copyWatch{at: copyCount()}
	looks(30 * time.Millisecond)
	mods, pressed = true, time.Now()
	copies(bootsText(t, coldText))
	if looks(150 * time.Millisecond); !planOpen() {
		t.Error("copying the item closes the plan it is to go on with")
	}
	mods, pressed = true, time.Now()
	if looks(150 * time.Millisecond); !planOpen() || !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Error("the chat is open, and the plan has its Enter, or is gone")
	}

	for _, key := range []string{"down", "enter"} {
		mods = false
		if key == "enter" {
			a.planShut()
			a.itemDone()
			copies(bootsText(t))
			a.copyNow()
			nextCard(t, a)
			w = copyWatch{at: copyCount()}
			a.cardPick(pickCraft)
		} else {
			card()
		}
		if !a.tools.item.held.Load() {
			t.Fatalf("%s: the card has no keys", key)
		}
		mods = true
		a.lookCopy(&w)
		mods, pressed = false, time.Now()
		a.lookCopy(&w) // seen before the key arrives
		aWindow(t, a, planKind)
		a.menuKey(key)
		if looks(150 * time.Millisecond); !a.keysHeld() || key == "enter" && !planOpen() {
			t.Errorf("%s right after Ctrl was let go takes the keys away", key)
		}
	}
	a.planShut()

	card()
	mods, pressed = true, time.Now()
	if looks(150 * time.Millisecond); a.keysHeld() {
		t.Error("the chat is open, and the card has its Enter")
	}
}

// Crafting, and something else is copied meanwhile: once its card is gone nothing comes back by itself, and Enter is the
// chat's (Windows test, 30.12.).
func TestCardNeverComesBack(t *testing.T) {
	a, copies := cardTest(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	copies(bootsText(t, coldText))
	a.copyNow()
	if c := nextCard(t, a); c["pick"] != pickCraft {
		t.Fatal(c["pick"])
	}
	copies(ringText)
	a.copyNow()
	nextCard(t, a)
	for _, later := range []time.Duration{cardLook + time.Second, cardLook + 5*time.Second, time.Hour} {
		if a.itemKeys(time.Now().Add(later)); a.keysHeld() || a.cardView(time.Now()) != nil {
			t.Fatalf("after %v a card is there again", later)
		}
	}
}

// Copied right after coming back to the game, before the slow look knows of it.
func TestCopyRightAfterComingBack(t *testing.T) {
	a, copies := cardTest(t)
	a.tools.craft.front.Store(false)
	core.GameFocused = func() (bool, bool) { return true, true }
	copies(ringText)
	a.copyNow()
	if c := nextCard(t, a); c["keys"] != true {
		t.Error("without its keys")
	}
}

// All goals are on: now it is about what the item brings.
func TestCardWhenDone(t *testing.T) {
	a, copies := cardTest(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	copies(bootsText(t, coldText))
	a.copyNow()
	c := nextCard(t, a)
	if v := c["craft"].(map[string]any); v["done"] != true || c["pick"] != pickTrade {
		t.Errorf("done %v, chosen %v", v["done"], c["pick"])
	}
}

// A window that ends right after its start is not started over and over.
func TestCardWindowRests(t *testing.T) {
	a, _ := cardTest(t)
	a.tools.winMu.Lock()
	delete(a.tools.wins, cardKind)
	a.tools.cardFell = time.Now()
	a.tools.winMu.Unlock()
	a.tools.item.pages.Store(0)
	t0 := time.Now()
	if a.awaitCard(); a.windowRuns(cardKind) || time.Since(t0) > 5*time.Second {
		t.Error("started again at once")
	}
}

// The privacy policy: what is no item is forgotten at once, also where a key has read it.
func TestCopyForgetsWhatIsNoItem(t *testing.T) {
	a, copies := cardTest(t)
	st := &a.tools.item
	for name, read := range map[string]func(){"copying": a.copyNow, "item key": func() { a.cardKey("") }, "crafting key": func() { a.cardKey(pickCraft) }} {
		for _, text := range []string{"a password", bootsText(t) + strings.Repeat("x", itemTextMax)} {
			a.itemDone()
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

// The page is answered at once when something is new, and otherwise when its question is over.
func TestCardPageWaits(t *testing.T) {
	a, copies := cardTest(t)
	ask := func(wait string) map[string]any {
		return a.handleItemCard(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/item/card"+wait, nil)).(map[string]any)
	}
	m := ask("")
	if c, _ := m["card"].(map[string]any); c != nil {
		t.Fatalf("a card out of nothing: %v", c)
	}
	seen := "?wait=" + fmt.Sprint(m["seen"])
	got := make(chan map[string]any, 1)
	go func() { got <- ask(seen) }()
	select {
	case <-got:
		t.Fatal("answered with nothing new")
	case <-time.After(150 * time.Millisecond):
	}
	copies(ringText)
	a.copyNow()
	for t0 := time.Now(); ; {
		if m = <-got; m["card"].(map[string]any) != nil {
			break
		}
		if time.Since(t0) > 20*time.Second {
			t.Fatal("no card")
		}
		go func() { got <- ask("?wait=" + fmt.Sprint(m["seen"])) }()
	}
	if pages := a.tools.item.pages.Load(); pages != 1 {
		t.Errorf("%d pages counted", pages)
	}
	if !a.set.CardUsed {
		t.Error("used, and the next game starts without its window")
	}
}

// A key a player has set: it shows the card for the item copied last, and the crafting key chooses Crafting on it at once.
// Pressed quickly after the copying there is one answer, not two.
func TestCardKeys(t *testing.T) {
	a, copies := cardTest(t)
	st, item := &a.tools.craft, &a.tools.item
	news := func() *craftNews { st.mu.Lock(); defer st.mu.Unlock(); return st.news }
	copies(bootsText(t))
	a.cardKey(pickCraft)
	seq := item.seq.Load()
	if a.copyNow(); item.seq.Load() != seq {
		t.Error("the same copy is answered twice")
	}
	if c := nextCard(t, a); c["pick"] != pickCraft || c["craft"] == nil {
		t.Fatalf("the crafting key: %v", c["pick"])
	}
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	copies(bootsText(t, coldText))
	a.cardKey(pickCraft)
	if n := news(); n == nil || len(n.Gained) == 0 {
		t.Fatalf("the key does not see the click: %+v", n)
	}
	if a.copyNow(); news().Same {
		t.Error("the same copy is answered twice: the click's news is lost")
	}
	nextCard(t, a)
	// Closed and looked at once more: that is no click that changed nothing.
	gained := len(news().Gained)
	a.itemDone()
	for _, pick := range []string{pickCraft, ""} {
		a.cardKey(pick)
		if c := nextCard(t, a); c["pick"] != pickCraft || news().Same || len(news().Gained) != gained {
			t.Errorf("looked at again with %q: %v, %+v", pick, c["pick"], news())
		}
		a.itemDone()
	}
	a.cardKey(pickCraft)
	nextCard(t, a)
	n := copyCount()
	copies(bootsText(t, coldText)) // a clipboard history writes the same text again: a new number, but nothing new
	if a.copyNow(); news().Same || item.copied.Load() == n {
		t.Error("the same text written again by another program loses the click's news")
	}
	if a.cardKey(pickCraft); a.cardView(time.Now()) != nil || a.keysHeld() {
		t.Error("the key pressed again does not close the card")
	}

	// The item key: worth first, and the crafting key goes on from there.
	copies(ringText)
	a.cardKey("")
	if c := nextCard(t, a); c["pick"] != pickTrade {
		t.Errorf("the item key: %v", c["pick"])
	}
	if a.cardKey(pickCraft); a.cardView(time.Now())["pick"] != pickCraft || st.item.Base.En != "Sapphire Ring" {
		t.Error("the crafting key on the card does not choose Crafting")
	}

	// The key while the card before is still there and the new one on its way: it does not close the old one and lose the new.
	copies(orbText)
	seq = item.seq.Add(1)
	item.copied.Store(copyCount())
	a.cardKey("")
	if c := nextCard(t, a); item.seq.Load() <= seq || c["price"].(*itemAnswer).How != "exchange" {
		t.Errorf("the key took the card before for the new one: %v", c)
	}
	a.itemDone()

	// Asked for twice before the first one is there: only the later one comes.
	copies(ringText + "\n")
	a.cardKey("")
	copies(orbText)
	a.cardKey("")
	if c := nextCard(t, a); c["price"].(*itemAnswer).How != "exchange" {
		t.Errorf("the overtaken card: %v", c)
	}
	// The first one was ready, but no page had taken it yet: it does not flash up before the later one.
	copies(ringText)
	a.cardKey("")
	dueCard(t, a)
	item.seq.Add(1)
	if a.cardView(time.Now()) != nil {
		t.Error("the overtaken card is shown first")
	}
}

// While something is being crafted, copying it again is enough for the next step.
func TestCopyGoesOnCrafting(t *testing.T) {
	a, copies := cardTest(t)
	st := &a.tools.craft
	goes := func(text string, now time.Time) bool {
		f, err := craft.Read(text)
		return err == nil && a.craftGoesOn(f, now)
	}
	a.pressed(t, bootsText(t))
	craftWaits(t, a)
	if goes(bootsText(t), time.Now()) {
		t.Error("nothing is wanted on it yet")
	}
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	if a.handleCraft(nil, nil).(map[string]any)["follow"] != true {
		t.Error("the window does not say that copying is enough")
	}
	if goes(ringText, time.Now()) {
		t.Error("another item goes on")
	}
	if goes(bootsText(t), time.Now().Add(craftWith+time.Minute)) {
		t.Error("long over, it still takes the item")
	}
	st.mu.Lock()
	name, ways := st.item.Name, st.res.Ways
	st.mu.Unlock()
	other := strings.Replace(bootsText(t), name, "Kraken Turn", 1)
	if goes(other, time.Now()) {
		t.Error("another rare one of the same kind, only looked at, goes on")
	}
	next := func(w []*craft.Way) { st.mu.Lock(); st.res.Ways = w; st.mu.Unlock() }
	next([]*craft.Way{{Next: &craft.Step{Do: "new"}}})
	if !goes(other, time.Now()) {
		t.Error("the plan wanted another one, and the one the player took does not count")
	}
	next(ways)
	copies(bootsText(t, coldText))
	a.copyNow()
	c := nextCard(t, a)
	if v, _ := c["craft"].(map[string]any); c["pick"] != pickCraft || v == nil || v["news"].(*craftNews) == nil || st.item == nil {
		t.Fatalf("copying does not bring the next step: %v", c)
	}
	if a.itemKeys(time.Now().Add(time.Hour)); !a.itemShown(time.Now().Add(time.Hour)) || !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("the card goes while the click is done, or keeps the game's keys: %v", a.heldKeys())
	}
}

// The example from the settings: there without the game, for a while, and asked for again it goes.
func TestCardTry(t *testing.T) {
	a, _ := cardTest(t)
	a.tools.craft.front.Store(false)
	a.cardTry()
	if c := nextCard(t, a); c["pick"] != pickCraft || c["keys"] != true {
		t.Fatalf("the example: %v", c)
	}
	if a.cardTry(); a.cardView(time.Now()) != nil || a.keysHeld() {
		t.Error("asked for again it stays")
	}
	a.cardTry()
	nextCard(t, a)
	if a.itemKeys(time.Now().Add(cardLook + time.Second)); a.keysHeld() {
		t.Error("the example keeps the keys for good")
	}
}

// The card's window has the overlay's place and the column beside it; in the middle it has to be as wide on both sides.
func TestCardColumns(t *testing.T) {
	for corner, want := range map[string]int{"tr": 2, "bl": 2, "tc": 3, "bc": 3, "": 2} {
		if got := cardColumns(corner); got != want {
			t.Errorf("%q: %d", corner, got)
		}
	}
}

// The windows that lie over the game count as the overlay.
func TestOverlayKinds(t *testing.T) {
	for kind, want := range map[string]bool{"overlay": true, planKind: true, cardKind: true, "craft": false, "app": false, "dash": false} {
		if overlayKind(kind) != want {
			t.Errorf("%s: %v", kind, !want)
		}
	}
}

// Where there is nothing to choose the card is only read, and goes sooner.
func TestCardWithoutChoice(t *testing.T) {
	now := time.Now()
	for _, x := range []struct {
		card itemCard
		want time.Duration
	}{
		{itemCard{}, cardNote},
		{itemCard{picks: []string{pickTrade}}, cardLook},
		{itemCard{picks: []string{pickTrade, pickCraft}, crafts: true, demo: true}, cardLook},
	} {
		if x.card.hold(now); !x.card.there(now.Add(x.want-time.Millisecond)) || x.card.there(now.Add(x.want)) {
			t.Errorf("%+v does not stay %v", x.card, x.want)
		}
	}
}

// The card's window ends while the card is there (a crash, another way of drawing): nobody sees it, so its keys go back.
func TestCardWindowEnds(t *testing.T) {
	a, copies := cardTest(t)
	copies(ringText)
	a.copyNow()
	nextCard(t, a)
	if !a.keysHeld() {
		t.Fatal("no keys")
	}
	a.tools.winMu.Lock()
	cmd := a.tools.wins[cardKind]
	a.tools.winMu.Unlock()
	a.cardEnded(&exec.Cmd{}, time.Now(), nil) // the one before: this card has a window
	if !a.keysHeld() {
		t.Error("the keys go with another window")
	}
	a.cardEnded(cmd, time.Now(), nil)
	if a.keysHeld() || a.windowRuns(cardKind) {
		t.Error("nothing is on the screen, and Crew has Enter")
	}
}

// The crafting key closes a card without Crafting as well, and the card's key brings the card in place of the plan.
func TestCardKeyAlwaysDoesSomething(t *testing.T) {
	a, copies := cardTest(t)
	copies(strings.TrimSpace(bootsText(t)) + "\n--------\nCorrupted\n")
	a.cardKey(pickCraft)
	nextCard(t, a)
	if a.cardKey(pickCraft); a.cardView(time.Now()) != nil {
		t.Error("the card stays")
	}
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	aWindow(t, a, planKind)
	copies(bootsText(t))
	a.planShow(false)
	a.cardKey("")
	if c := nextCard(t, a); c["craft"] == nil {
		t.Errorf("no card in place of the plan: %v", c)
	}
	if a.planShut() {
		t.Error("the plan is still there")
	}
}

// The same item copied again and again is answered after a second, not never.
func TestCopyEchoEnds(t *testing.T) {
	st, now := &itemState{}, time.Now()
	var got []bool
	for i := range 4 {
		_, again := st.took(int64(i+1), ringText, now.Add(time.Duration(i)*700*time.Millisecond))
		got = append(got, again)
	}
	if !slices.Equal(got, []bool{false, true, false, true}) {
		t.Error(got)
	}
}

// The card of the item that is crafted stays until Esc or until something else is copied (nixny, 30.12.). Away from the game it
// is hidden; it comes back without the game's keys, and copying again brings them.
func TestCraftCardStays(t *testing.T) {
	a, copies := cardTest(t)
	click := time.Time{}
	lastClick = func() time.Time { return click }
	craft := &a.tools.craft
	again := func(text string) {
		t.Helper()
		time.Sleep(time.Millisecond)
		copies(text)
		a.tools.item.mu.Lock()
		a.tools.item.lastAt = time.Time{} // not the echo of the one before
		a.tools.item.mu.Unlock()
		a.copyNow()
	}
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	again(bootsText(t, coldText))
	nextCard(t, a)
	news := craft.news
	esc := func(why string) {
		t.Helper()
		a.itemKeys(time.Now())
		if c := a.cardView(time.Now()); c == nil || c["keys"] != false || c["esc"] != true || !slices.Equal(a.heldKeys(), []string{"esc"}) {
			t.Fatalf("%s: %v, keys %v", why, c != nil, a.heldKeys())
		}
	}
	back := func(why string) {
		t.Helper()
		craft.mu.Lock()
		craft.ticks = []string{"exalt exalted"}
		craft.mu.Unlock()
		again(bootsText(t, coldText))
		craft.mu.Lock()
		if craft.ticks != nil {
			t.Errorf("%s, copied again: what was ticked off without copying is still ticked off", why)
		}
		craft.mu.Unlock()
		if c := a.cardView(time.Now()); c == nil || c["keys"] != true || !slices.Equal(a.heldKeys(), cardKeys) || craft.news != news {
			t.Fatalf("%s, copied again: %v, keys %v", why, c != nil, a.heldKeys())
		}
	}
	click = time.Now()
	a.lookEnter()
	esc("a click into the game")
	back("a click into the game")
	craft.front.Store(false)
	if a.itemKeys(time.Now()); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Fatal("card or keys stay over another program")
	}
	escSeen = func() bool { return true } // Esc there is not about the card
	w := copyWatch{at: copyCount()}
	core.GameFocused = func() (bool, bool) { return false, true }
	a.lookCopy(&w)
	escSeen = func() bool { return false }
	core.GameFocused = func() (bool, bool) { return craft.front.Load(), true }
	craft.front.Store(true)
	esc("back in the game")
	back("back in the game")
	a.set.OverlayHidden = true
	if a.itemKeys(time.Now()); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Fatal("the card stays in a hidden overlay")
	}
	a.set.OverlayHidden = false
	esc("the overlay is shown again")
	back("the overlay is shown again")
	a.menuKey("up")
	opened := opens(t)
	a.menuKey("enter")
	<-opened
	esc("the trade site was opened")
	if a.menuKey("esc") || a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("Esc does not close the card")
	}
	if a.itemKeys(time.Now()); a.cardView(time.Now()) != nil {
		t.Error("closed, and it comes back")
	}

	// The price of an orb is looked up meanwhile: the card is back after that. Another item takes its place for good.
	again(bootsText(t))
	n := nextCard(t, a)["n"]
	again(orbText)
	if c := nextCard(t, a); c["pick"] != "" {
		t.Errorf("an orb: %v", c)
	}
	later := time.Now().Add(cardNote + time.Second)
	if a.itemKeys(later); a.keysHeld() && !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("after the orb: %v", a.heldKeys())
	}
	if c := a.cardView(later); c == nil || c["n"] != n || c["keys"] != false {
		t.Fatalf("the price of an orb takes the card away: %v", c)
	}
	again(orbText)
	nextCard(t, a)
	if a.itemDone(); a.cardView(time.Now()) != nil {
		t.Error("closed, and one comes from below")
	}
	again(bootsText(t))
	nextCard(t, a)
	again(ringText)
	nextCard(t, a)
	if a.itemKeys(time.Now().Add(cardLook + time.Second)); a.cardView(time.Now()) != nil || a.keysHeld() {
		t.Error("a card from before comes back")
	}
}

// The plan stays as well, and is back with the game.
func TestPlanStays(t *testing.T) {
	a, copies := cardTest(t)
	st, opened := &a.tools.craft, opens(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	aWindow(t, a, planKind)
	a.planShow(false)
	a.handleCraftOver(nil, httptest.NewRequest("GET", "/api/craft/over?rows=3", nil))
	esc := func(why string) {
		t.Helper()
		if a.planKeys(time.Now()); !st.plan || !slices.Equal(a.heldKeys(), []string{"esc"}) {
			t.Fatalf("%s: open %v, keys %v", why, st.plan, a.heldKeys())
		}
	}
	back := func(why string) {
		t.Helper()
		time.Sleep(time.Millisecond)
		copies(bootsText(t))
		a.tools.item.mu.Lock()
		a.tools.item.lastAt = time.Time{}
		a.tools.item.mu.Unlock()
		if a.copyNow(); !st.plan || !slices.Equal(a.heldKeys(), menuKeyNames) {
			t.Fatalf("%s, copied again: open %v, keys %v", why, st.plan, a.heldKeys())
		}
	}
	a.menuKey("enter")
	<-opened
	esc("the trade site was opened")
	st.front.Store(false)
	if a.planKeys(time.Now()); !st.plan || a.keysHeld() || a.windowRuns(planKind) {
		t.Fatal("the plan is to be seen over another program, or is closed")
	}
	aWindow(t, a, planKind)
	st.front.Store(true)
	esc("back in the game")
	back("back in the game")
	a.tools.item.clickAt.Store(time.Now().UnixNano())
	esc("a click into the game")
	copies(orbText)
	a.copyNow()
	if nextCard(t, a); !st.plan {
		t.Error("the price of an orb closes the plan")
	}
	if a.menuKey("esc"); st.plan || a.keysHeld() {
		t.Error("Esc does not close the plan")
	}
}

// The overview of the build and the item's card can both be open (nixny, 30.12.): what was asked for last has the keys.
func TestCardBesideGlance(t *testing.T) {
	a, copies := cardTest(t)
	a.menu = overlayMenu{Open: true, Glance: true}
	copies(ringText)
	a.copyNow()
	if nextCard(t, a); !a.menu.Open || !a.menu.Rest || !slices.Equal(a.heldKeys(), cardKeys) {
		t.Fatalf("copied with the overview open: %+v, keys %v", a.menu, a.heldKeys())
	}
	if a.menuKey("esc"); !a.menu.Open || a.menu.Rest || a.itemShown(time.Now()) || !slices.Equal(a.heldKeys(), menuKeyNames) {
		t.Fatalf("Esc closes the card first, and the overview has the keys: %+v, %v", a.menu, a.heldKeys())
	}
	copies(ringText + "\n")
	a.copyNow()
	nextCard(t, a)
	a.menu.Rest = false // its key pressed again
	if a.cardsRest(); !a.itemShown(time.Now()) || !slices.Equal(a.heldKeys(), menuKeyNames) || a.cardView(time.Now())["keys"] != false {
		t.Error("the overview has its keys back, and the card stays beside it")
	}
	a.menuMakesRoom()
	a.itemKeys(time.Now())
	if got := a.heldKeys(); !slices.Equal(got, []string{"esc"}) {
		t.Errorf("both only stand there: %v", got)
	}
	a.itemDone()
	if a.menuKey("esc"); a.menu.Open || a.keysHeld() {
		t.Error("Esc does not close the overview that only stood there")
	}
	a.menu = overlayMenu{Open: true}
	copies(ringText)
	a.copyNow()
	if nextCard(t, a); a.menu.Open {
		t.Error("the settings stay open beside the card")
	}
}

// The crew's cards make room for the card, as long as it is there.
func TestCardHigh(t *testing.T) {
	a, copies := cardTest(t)
	ask := func(high string) {
		a.handleItemCard(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/item/card?high="+high, nil))
	}
	copies(ringText)
	a.copyNow()
	nextCard(t, a)
	before := a.changes.Load()
	if ask("320"); a.cardHigh() != 320 || a.changes.Load() == before {
		t.Errorf("%d", a.cardHigh())
	}
	if a.itemDone(); a.cardHigh() != 0 {
		t.Error("the card is gone, and its room is kept")
	}
}

// What happens around a card that stays (review, 30.12.): nobody gets keys that were not asked for, and it is not lost.
func TestCraftCardAround(t *testing.T) {
	a, copies := cardTest(t)
	st, craft := &a.tools.item, &a.tools.craft
	again := func(text string) {
		t.Helper()
		time.Sleep(time.Millisecond)
		copies(text)
		st.mu.Lock()
		st.lastAt = time.Time{}
		st.mu.Unlock()
		a.copyNow()
	}
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	fresh := func() map[string]any {
		t.Helper()
		a.itemDone()
		a.menuOver()
		again(bootsText(t))
		return nextCard(t, a)
	}
	only := func(why string, want ...string) {
		t.Helper()
		a.planKeys(time.Now())
		a.itemKeys(time.Now())
		if got := a.heldKeys(); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", why, got, want)
		}
	}
	glance := func() { a.menu = overlayMenu{Open: true, Glance: true} }
	late := time.Now().Add(cardNote + time.Second)

	// The trade site comes to the front, and the overview beside the card gets no keys there.
	a.itemDone()
	glance()
	again(ringText)
	nextCard(t, a)
	opened := opens(t)
	a.menuKey("enter")
	<-opened
	only("the browser is opened", "esc")
	keys := 0
	hotkeysChanged = func(*app) { keys++ }
	if a.craftFrontNow(false, true); keys != 1 || a.keysHeld() {
		t.Errorf("another program has not all its keys: %d, %v", keys, a.heldKeys())
	}
	a.craftFrontNow(true, true)

	// The price of an orb is read to its end, beside the plan or the card that had the keys before.
	fresh()
	glance()
	a.menuMakesRoom()
	st.clickAt.Store(time.Now().UnixNano())
	only("a click into the game", "esc")
	again(orbText)
	nextCard(t, a)
	if a.itemKeys(late); !a.menu.Rest {
		t.Error("the overview gets keys nobody gave it")
	}
	only("the price is read", "esc")
	if a.menuKey("esc"); !a.menu.Rest {
		t.Error("the game had the keys, maybe for the chat, and now the overview has them")
	}

	// Esc in the game: what is only hidden, or under a price, is not closed by it.
	fresh()
	escSeen = func() bool { return true }
	st.ownAt.Store(0)
	w := copyWatch{at: copyCount()}
	a.set.OverlayHidden = true
	a.itemKeys(time.Now())
	a.lookCopy(&w)
	a.set.OverlayHidden = false
	if a.itemKeys(time.Now()); !a.itemShown(time.Now()) {
		t.Error("hidden, and Esc in the game closes it")
	}
	again(orbText)
	nextCard(t, a)
	w = copyWatch{at: copyCount()}
	a.lookCopy(&w)
	escSeen = func() bool { return false }
	if c := a.cardView(time.Now()); c == nil || c["pick"] == "" || c["fresh"] != false {
		t.Error("Esc closes the price, and with it the card under it")
	}

	// Copied again while the price of an orb is there: the last click's news are kept.
	fresh()
	again(orbText)
	nextCard(t, a)
	news := craft.news
	again(bootsText(t))
	if c := a.cardView(time.Now()); c == nil || c["keys"] != true || c["fresh"] != true || craft.news != news {
		t.Errorf("copied again under a price: %v", c)
	}

	// One that came late gets its keys by copying again.
	fresh()
	st.card.quiet = true
	only("late", "esc")
	again(bootsText(t))
	only("late, copied again", cardKeys...)

	// Another program in front is seen at the next look, also with nothing but Esc held.
	st.clickAt.Store(time.Now().UnixNano())
	only("clicked", "esc")
	core.GameFocused = func() (bool, bool) { return false, true }
	w = copyWatch{at: copyCount()}
	if a.lookCopy(&w); a.keysHeld() {
		t.Error("Esc is missing in another program")
	}
	core.GameFocused = func() (bool, bool) { return craft.front.Load(), true }

	// Another item is taken in the window: the card of the old one does not come back with it. Goals are no other item.
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	if !a.itemHas() {
		t.Error("other goals take the card away")
	}
	setCraft(t, a, `{"base":"`+craft.item.Base.En+`","level":80}`)
	if a.itemHas() {
		t.Error("the card shows one item with the price of another")
	}
}

// In the middle the plan would lie over a menu that has the keys.
func TestPlanInTheMiddle(t *testing.T) {
	a, _ := cardTest(t)
	st := &a.tools.craft
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)
	for _, corner := range []string{"tr", "tc"} {
		a.set.OverlayCorner = corner
		a.menu = overlayMenu{}
		aWindow(t, a, planKind)
		a.planShow(false)
		a.menu = overlayMenu{Open: true}
		if a.planKeys(time.Now()); !st.plan || a.windowRuns(planKind) != (corner == "tr") {
			t.Errorf("%s: open %v, seen %v", corner, st.plan, a.windowRuns(planKind))
		}
	}
}

// The second review: a price beside the plan, the overview's keys over two copies, Crew's own key, and one sound for one copy.
func TestCardAndPlanAround(t *testing.T) {
	a, copies := cardTest(t)
	st, craft := &a.tools.item, &a.tools.craft
	again := func(text string) {
		t.Helper()
		time.Sleep(time.Millisecond)
		copies(text)
		st.mu.Lock()
		st.lastAt = time.Time{}
		st.mu.Unlock()
		a.copyNow()
	}
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`)

	// In the middle the price of an orb hides the plan; the item copied again brings it back with its keys.
	a.set.OverlayCorner = "tc"
	aWindow(t, a, planKind)
	a.planShow(false)
	again(orbText)
	nextCard(t, a)
	if a.planKeys(time.Now()); a.windowRuns(planKind) {
		t.Error("the plan lies over the price")
	}
	aWindow(t, a, planKind)
	if again(bootsText(t)); a.itemShown(time.Now()) || !craft.held.Load() {
		t.Errorf("the item copied again: price there %v, plan has its keys %v", a.itemShown(time.Now()), craft.held.Load())
	}
	// And it does not lie over an overview.
	a.menu = overlayMenu{Open: true, Glance: true}
	a.planKeys(time.Now())
	aWindow(t, a, planKind)
	if again(bootsText(t)); a.menu.Open || !craft.held.Load() {
		t.Errorf("plan and overview over each other: %+v", a.menu)
	}
	a.set.OverlayCorner = "tr"
	a.planShut()

	// Two items one after the other: the overview gets its keys back, for nobody left for the game.
	a.menu = overlayMenu{Open: true, Glance: true}
	again(ringText)
	nextCard(t, a)
	again(ringText + "\n")
	nextCard(t, a)
	if a.menuKey("esc"); a.menu.Rest {
		t.Error("after two copies the overview has lost its keys")
	}
	a.menuOver()

	// The player's own key closes the price, not the crafting card under it.
	again(bootsText(t))
	nextCard(t, a)
	again(orbText)
	nextCard(t, a)
	a.cardShut()
	if c := a.cardView(time.Now()); c == nil || c["pick"] == "" {
		t.Error("with the price the card of the crafted item is closed as well")
	}

	// A price that ends because another program is in front leaves no key behind.
	again(orbText)
	nextCard(t, a)
	craft.front.Store(false)
	if a.itemKeys(time.Now()); a.keysHeld() || a.itemShown(time.Now()) {
		t.Errorf("in another program: %v", a.heldKeys())
	}
	craft.front.Store(true)
	a.itemKeys(time.Now())

	// The same text written twice is one copy.
	again(bootsText(t))
	if c := a.cardView(time.Now()); c == nil || c["fresh"] != true {
		t.Errorf("copied again: %v", c)
	}
	copies(bootsText(t))
	a.copyNow()
	if c := a.cardView(time.Now()); c == nil || c["fresh"] != false {
		t.Error("one copy is heard twice")
	}
}

// A menu that is open when the player leaves the game has no keys in the other program, and has them again in the game.
// Opened outside the game it works there.
func TestMenuLeavesOtherProgramsTheirKeys(t *testing.T) {
	a, _ := cardTest(t)
	told, front := 0, true
	hotkeysChanged = func(*app) { told++ }
	core.GameFocused = func() (bool, bool) { return front, true }
	w := copyWatch{at: copyCount()}
	for _, glance := range []bool{true, false} {
		a.menu = overlayMenu{Open: true, Glance: glance}
		told = 0
		if front = false; !slices.Equal(a.heldKeys(), menuKeyNames) {
			t.Fatal("no keys in the game")
		}
		if a.lookCopy(&w); a.keysHeld() || !a.menu.Open || told == 0 {
			t.Errorf("glance %v, another program: keys %v, open %v, told %d", glance, a.heldKeys(), a.menu.Open, told)
		}
		told, front = 0, true
		if a.lookCopy(&w); !slices.Equal(a.heldKeys(), menuKeyNames) || told == 0 {
			t.Errorf("glance %v, back in the game: %v, told %d", glance, a.heldKeys(), told)
		}
	}
	a.menuOver()
	front = false
	a.craftFrontNow(core.GameFocused())
	a.menu = overlayMenu{Open: true}
	if a.lookCopy(&w); !slices.Equal(a.heldKeys(), menuKeyNames) {
		t.Errorf("opened outside the game: %v", a.heldKeys())
	}
	a.craftFrontNow(false, false)
	if a.craftFrontNow(false, true); !slices.Equal(a.heldKeys(), menuKeyNames) {
		t.Errorf("the system did not say what is in front for a moment: %v", a.heldKeys())
	}
	a.menuOver()
	a.craftFrontNow(true, true)
	a.set.GlanceSeen = true
	a.hotkey(hotkeyMenuID) // the game was in front a moment ago
	if a.lookCopy(&w); a.menu.Open && !slices.Equal(a.heldKeys(), menuKeyNames) {
		t.Errorf("opened just after leaving the game: %v", a.heldKeys())
	}
	a.menu = overlayMenu{Open: true}
	a.craftFrontNow(true, true)
	a.menu.try = true
	if a.craftFrontNow(false, true); !slices.Equal(a.heldKeys(), menuKeyNames) {
		t.Errorf("tried out in the assistant: %v", a.heldKeys())
	}
}
