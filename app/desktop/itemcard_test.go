package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// cardKeys are what a card holds with one way on, wayKeys one with two to choose from.
var cardKeys, wayKeys = []string{"enter", "esc"}, []string{"enter", "up", "down", "esc"}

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

// Copying an item in the game brings one card with what it is, what it is worth and the way to the trade site. What is no item stays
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
	if c["pick"] != pickCraft || !slices.Equal(c["picks"].([]string), []string{pickCraft, pickTrade}) || c["keys"] != true || c["craft"] != nil {
		t.Fatalf("the card: %v", c)
	}
	item := c["item"].(map[string]any)
	if item["free"] != [2]int{1, 2} || len(item["lines"].([]craftLine)) != 3 || c["price"].(*itemAnswer).How != "rare" {
		t.Errorf("what is on it: %v", c)
	}
	if got := a.heldKeys(); !slices.Equal(got, wayKeys) {
		t.Fatalf("the card holds %v", got)
	}
	for i, want := range []string{pickTrade, pickTrade, pickCraft, pickCraft, pickTrade} { // it stops at the ends
		if !a.menuKey([]string{"down", "down", "up", "up", "down"}[i]) {
			t.Fatal("an arrow takes the card its keys")
		}
		if got := a.cardView(time.Now())["pick"]; got != want {
			t.Errorf("arrow %d: %v, want %v", i, got, want)
		}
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
	if c := nextCard(t, a); len(c["picks"].([]string)) != 1 || c["pick"] != pickTrade || c["item"].(map[string]any)["stuck"] == "" || !slices.Equal(a.heldKeys(), cardKeys) {
		t.Errorf("corrupted: %v", c)
	}
	// The prices of unique items are out of reach: the trade site is the way to one.
	if x := (&itemAnswer{How: "offline", unique: true}); !x.tradeable() || (&itemAnswer{How: "offline"}).tradeable() {
		t.Error("offline")
	}
	// Copied without its tiers the helper cannot use it, and the card says so.
	copies("Item Class: Rings\nRarity: Rare\nDoom Loop\nSapphire Ring\n--------\nItem Level: 82\n--------\n+30 to maximum Mana\n")
	a.copyNow()
	if c := nextCard(t, a); c["why"] != "short" || c["pick"] != pickTrade {
		t.Errorf("without tiers: %v", c)
	}
}

// Crafting comes into the overlay only once it is pinned in the window (nixny, 30.12.). Then copying the item goes on with it, Enter
// opens the plan, Esc closes the card until the item is copied again, and another item's card only lies over it for a while.
func TestCardPinned(t *testing.T) {
	a, copies := cardTest(t)
	st, item := &a.tools.craft, &a.tools.item
	again := func(text string) map[string]any {
		t.Helper()
		copies(text)
		item.mu.Lock()
		item.lastAt = time.Time{} // not the echo of the one before
		item.mu.Unlock()
		a.copyNow()
		return nextCard(t, a)
	}
	pinned := func(c map[string]any) bool { return c != nil && c["craft"] != nil }
	window := func() map[string]any {
		return a.handleCraft(nil, httptest.NewRequest("GET", "/api/craft", nil)).(map[string]any)
	}

	// The window takes the item copied last with one click.
	again(bootsText(t))
	if last, _ := window()["last"].(map[string]string); last["name"] != "Sol Trail" || last["base"] != "Sekhema Sandals" || st.item != nil {
		t.Fatalf("copied last: %v", window()["last"])
	}
	setCraft(t, a, `{"last":true}`)
	if st.item == nil || st.item.Base.En != "Sekhema Sandals" || window()["last"] != nil {
		t.Fatal("the window does not take the item copied last")
	}
	// Pinned before anything is wanted on it: what is on it, and Enter goes to the window.
	fronts, front := make(chan string, 9), toolFront
	toolFront = func(kind string) { fronts <- kind }
	defer func() { toolFront = front }()
	aWindow(t, a, "craft")
	setCraft(t, a, `{"pin":true}`)
	copies(bootsText(t)) // the very same: its card is there already and gets its keys
	item.mu.Lock()
	item.lastAt = time.Time{}
	item.mu.Unlock()
	a.copyNow()
	if c := a.cardView(time.Now()); !pinned(c) || c["pick"] != pickCraft || !slices.Equal(a.heldKeys(), wayKeys) || c["craft"].(map[string]any)["err"] != "goals" {
		t.Fatalf("pinned without a goal: %v, keys %v", c, a.heldKeys())
	}
	if c := again(bootsText(t, coldText)); !pinned(c) || st.news == nil || len(st.news.Gained) != 1 {
		t.Errorf("without a goal it does not follow the clicks: %v", c)
	}
	went := st.goOn
	if a.menuKey("enter"); <-fronts != toolKind+"craft" || st.goOn == went || window()["plan"] != false || st.plan || !st.pin {
		t.Error("without a goal Enter does not go to the window")
	}
	setCraft(t, a, `{"pin":false}`)
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"]}`)
	if c := again(bootsText(t)); pinned(c) || c["pick"] != pickCraft || len(c["picks"].([]string)) != 2 {
		t.Fatalf("not pinned, and it is in the overlay: %v", c)
	}
	was := st.item
	if c := again(bootsText(t, coldText)); pinned(c) || st.item == was {
		t.Error("not pinned: the window goes on with it, the overlay does not show it")
	}

	a.itemDone()
	setCraft(t, a, `{"pin":true}`)
	if c := a.cardView(time.Now()); !pinned(c) || c["fresh"] != false || c["keys"] != false || !slices.Equal(a.heldKeys(), []string{"esc"}) || window()["pin"] != true {
		t.Fatalf("pinned: %v, keys %v", c, a.heldKeys())
	}
	if c := again(bootsText(t)); !pinned(c) || c["pick"] != pickCraft || !slices.Equal(a.heldKeys(), wayKeys) {
		t.Fatalf("copied: %v, keys %v", c["pick"], a.heldKeys())
	}
	// Down and Enter take it out of the overlay (nixny, 30.12.: "das man das nicht immer über die app machen muss").
	a.menuKey("down")
	if c := a.cardView(time.Now()); c["pick"] != pickLoose {
		t.Errorf("down: %v of %v", c["pick"], c["picks"])
	}
	same := func() map[string]any { // the very same: its card is there already
		copies(bootsText(t))
		item.mu.Lock()
		item.lastAt = time.Time{}
		item.mu.Unlock()
		a.copyNow()
		return a.cardView(time.Now())
	}
	if c := same(); !pinned(c) || c["pick"] != pickCraft {
		t.Errorf("copied again Enter would do %v", c["pick"])
	}
	a.menuKey("down")
	if a.menuKey("enter") || a.keysHeld() || a.cardView(time.Now()) != nil || st.pin || window()["pin"] == true {
		t.Errorf("unpinned by key: pin %v, keys %v", st.pin, a.heldKeys())
	}
	if c := again(bootsText(t)); pinned(c) {
		t.Error("unpinned, and copying shows it again")
	}
	a.itemDone()
	setCraft(t, a, `{"pin":true}`)
	if c := same(); !pinned(c) || !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("pinned again: keys %v", a.heldKeys())
	}
	if a.menuKey("esc") || a.keysHeld() || a.cardView(time.Now()) != nil || !st.pin {
		t.Error("Esc does not close the card, or unpins it")
	}
	if a.itemKeys(time.Now()); a.cardView(time.Now()) != nil {
		t.Error("closed, and it comes back")
	}
	if !pinned(again(bootsText(t, coldText))) {
		t.Error("closed, and copying does not bring it back")
	}

	// Another item: its own card, and then the pinned one is there again.
	if c := again(ringText); pinned(c) || c["pick"] != pickCraft || !slices.Equal(a.heldKeys(), wayKeys) {
		t.Fatalf("another item: %v", c)
	}
	if a.menuKey("esc"); !pinned(a.cardView(time.Now())) {
		t.Error("another item was looked at, and the pinned card is gone")
	}
	again(ringText)
	opened := opens(t)
	a.menuKey("down")
	a.menuKey("enter")
	<-opened
	if !pinned(a.cardView(time.Now())) {
		t.Error("the trade site of another item takes the pinned card away")
	}
	again(ringText)
	if later := time.Now().Add(cardLook + time.Second); !pinned(a.cardView(later)) {
		t.Error("after its time the other item's card does not make way for the pinned one")
	}

	// Enter goes to the plan in the window, and the card stays pinned.
	again(bootsText(t))
	at := st.goOn
	if a.menuKey("enter"); <-fronts != toolKind+"craft" || st.goOn == at || window()["plan"] != true || st.plan || !st.pin || slices.Contains(a.heldKeys(), "enter") {
		t.Fatalf("Enter does not open the window at the plan: %v, keys %v", window()["plan"], a.heldKeys())
	}

	// The plan over the game takes the card's place and gives it back.
	aWindow(t, a, planKind)
	a.itemDone()
	if a.planShow(); !st.plan || !slices.Equal(a.heldKeys(), menuKeyNames) || a.cardView(time.Now()) != nil {
		t.Fatal("the plan does not open in the card's place")
	}
	with := st.with
	copies(bootsText(t, coldText))
	if a.copyNow(); !st.plan || st.with.Equal(with) || a.cardView(time.Now()) != nil {
		t.Error("the plan does not go on with the item")
	}
	if a.menuKey("esc"); st.plan || !pinned(a.cardView(time.Now())) {
		t.Error("the plan is closed, and the card is not there again")
	}
	a.planShow()
	if c := again(ringText); st.plan || pinned(c) {
		t.Error("another item beside the plan")
	}
	if a.menuKey("esc"); !pinned(a.cardView(time.Now())) {
		t.Error("looked at from the plan, and the pinned card is gone")
	}

	// Unpinned or with another item in the window it is gone, also from under another card.
	for why, gone := range map[string]string{"unpinned": `{"pin":false}`, "another item": `{"base":"Sapphire Ring","level":80}`, "the example": `{"demo":true}`} {
		setCraft(t, a, `{"base":"Sekhema Sandals","level":82}`)
		setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)
		if a.itemDone(); !st.pin {
			t.Fatal("not pinned")
		}
		a.pinBack()
		if !pinned(a.cardView(time.Now())) {
			t.Fatalf("%s: chosen in the window and pinned, it has no card", why)
		}
		again(ringText)
		setCraft(t, a, gone)
		if a.menuKey("esc"); st.pin || a.cardView(time.Now()) != nil || a.keysHeld() {
			t.Errorf("%s, and the card stays", why)
		}
	}
}

// What the review of the pinned card found (30.12.).
func TestPinnedCardIsThere(t *testing.T) {
	a, copies := cardTest(t)
	st, item := &a.tools.craft, &a.tools.item
	pinned := func() bool { c := a.cardView(time.Now()); return c != nil && c["craft"] != nil }
	again := func(text string) {
		t.Helper()
		copies(text)
		item.mu.Lock()
		item.lastAt = time.Time{}
		item.mu.Unlock()
		a.copyNow()
		nextCard(t, a)
	}
	other := strings.Replace(bootsText(t), "Sol Trail", "Doom Track", 1)
	goals := `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`

	// Pinned before the game is there: the overlay goes meanwhile, and with the game the card is back.
	setCraft(t, a, `{"base":"Sekhema Sandals","level":82}`)
	setCraft(t, a, goals)
	a.cardsClose()
	a.gate.show.Store(time.Now().UnixNano())
	if a.netStep(&netRun{}); !pinned() {
		t.Error("pinned before the game was started, it is not there")
	}
	a.gate.show.Store(0)

	// Without its window nobody sees it, so it holds no key.
	a.tools.winMu.Lock()
	window := a.tools.wins[cardKind]
	delete(a.tools.wins, cardKind)
	a.tools.winMu.Unlock()
	if a.itemKeys(time.Now()); a.keysHeld() {
		t.Error("Esc is held for a card nobody sees")
	}
	a.tools.winMu.Lock()
	a.tools.wins[cardKind] = window
	a.tools.winMu.Unlock()
	if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("with its window: %v", a.heldKeys())
	}

	// Closed and copied again it says what it said before: that was no click.
	setCraft(t, a, `{"last":true}`)
	again(bootsText(t))
	setCraft(t, a, goals)
	again(bootsText(t, coldText))
	was := st.news
	if a.menuKey("esc"); was == nil || was.Same || pinned() {
		t.Fatalf("a click, then Esc: %+v", was)
	}
	if again(bootsText(t, coldText)); st.news != was || !pinned() {
		t.Errorf("closed and copied again: %+v", st.news)
	}

	// Closed was the one before, not another item of its kind that is taken in the window.
	a.menuKey("esc")
	setCraft(t, a, `{"text":`+strconv.Quote(other)+`}`)
	if !st.pin || !pinned() {
		t.Error("another item of its kind is taken, and it stays hidden")
	}

	// Unpinned while a copy is still looked up: that one is an item as any other.
	seq := item.seq.Add(1)
	f, _ := craft.Read(other)
	x := a.checkText(other)
	setCraft(t, a, `{"pin":false}`)
	a.cardPut(itemCard{n: item.seq.Load(), asked: time.Now(), crafts: true, due: true, f: f, x: x}, item.seq.Load())
	if c := a.cardView(time.Now()); seq == 0 || c == nil || c["craft"] != nil || len(c["picks"].([]string)) != 2 {
		t.Errorf("unpinned meanwhile: %v", c)
	}
	setCraft(t, a, `{"pin":true}`)

	// The example from the settings lies over it, and is nothing the player copied.
	last := item.last
	st.front.Store(false) // the settings are in front, not the game
	a.cardTry()
	nextCard(t, a)
	a.cardTry()
	st.front.Store(true)
	if a.itemKeys(time.Now()); !pinned() || item.last != last {
		t.Error("the example takes the pinned card away, or counts as copied")
	}

	// The key for the card is about the item copied last, also when the pinned one is there again.
	again(ringText)
	a.itemKeys(time.Now().Add(cardLook + time.Second))
	if !pinned() {
		t.Fatal("the pinned card is not back")
	}
	item.mu.Lock()
	item.card.n = item.seq.Load()
	item.mu.Unlock()
	a.cardKey("")
	if c := nextCard(t, a); c["craft"] != nil {
		t.Error("the key shows the pinned one, not what was copied")
	}

	// The prices could not be reached: copying asks again.
	a.menuKey("esc")
	st.mu.Lock()
	st.res = craftResult{Err: "prices"}
	st.mu.Unlock()
	copies(other)
	if a.copyNow(); craftWaits(t, a).Err != "" {
		t.Error("copied again, and nobody asks for the prices")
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
	if a.itemKeys(time.Now().Add(itemGrace + time.Millisecond)); !slices.Equal(a.heldKeys(), wayKeys) {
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
	a.planShow()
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
	if a.lookCopy(&w); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Fatalf("clicked before the copy: the card has %v", a.heldKeys())
	}
	click = time.Now()
	if a.lookCopy(&w); a.keysHeld() || a.cardView(time.Now())["keys"] != false || !a.itemShown(time.Now()) {
		t.Error("the game was clicked, and the card has its Enter, or is gone")
	}
	time.Sleep(time.Millisecond)
	copies(ringText)
	a.copyNow()
	if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("copied once more: the card has %v", a.heldKeys())
	}
}

// With Ctrl or Shift just let go, or still held for copying, a press may look like the reply to a whisper: the copying key itself
// on a Mac, where any key counts, and Crew's own Enter. None of them takes the keys away; a real reply does.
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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)
	a.planShow()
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

	mods = false
	a.planShut()
	a.itemDone()
	copies(bootsText(t))
	a.copyNow()
	nextCard(t, a)
	w = copyWatch{at: copyCount()}
	if !a.tools.item.held.Load() {
		t.Fatal("the card has no keys")
	}
	mods = true
	a.lookCopy(&w)
	mods, pressed = false, time.Now()
	a.lookCopy(&w) // seen before the key arrives
	front := toolFront
	toolFront = func(string) {}
	defer func() { toolFront = front }()
	aWindow(t, a, "craft")
	went := st.goOn
	if a.menuKey("enter"); st.goOn == went {
		t.Error("Enter right after Ctrl was let go is not the card's")
	}
	looks(150 * time.Millisecond)

	card()
	mods, pressed = true, time.Now()
	if looks(150 * time.Millisecond); a.keysHeld() {
		t.Errorf("the chat is open, and the card has its Enter: %v", a.heldKeys())
	}
}

// Crafting, and something else is copied meanwhile: once its card is gone the pinned one is there again, but Enter is the chat's
// (Windows test, 30.12.).
func TestCardComesBackWithoutEnter(t *testing.T) {
	a, copies := cardTest(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
	copies(bootsText(t, coldText))
	a.copyNow()
	if c := nextCard(t, a); c["pick"] != pickCraft {
		t.Fatal(c["pick"])
	}
	copies(ringText)
	a.copyNow()
	nextCard(t, a)
	for _, later := range []time.Duration{cardLook + time.Second, cardLook + 5*time.Second, time.Hour} {
		if a.itemKeys(time.Now().Add(later)); !slices.Equal(a.heldKeys(), []string{"esc"}) || a.cardView(time.Now())["craft"] == nil {
			t.Fatalf("after %v: keys %v", later, a.heldKeys())
		}
	}
}

// Pinned in the window, then back to the game: the card has its keys without another copy (nixny, 30.12.: "obwohl es noch angezeigt
// wird"). The click that led back does not take them, the next one does, and from another program it comes without them.
func TestPinnedCardHasKeysInGame(t *testing.T) {
	a, _ := cardTest(t)
	click := time.Time{}
	lastClick = func() time.Time { return click }
	front := func(on bool) {
		t.Helper()
		a.tools.craft.front.Store(on)
		a.lookEnter()
		a.itemKeys(time.Now())
		if !on && a.keysHeld() {
			t.Fatal("it has keys outside the game")
		}
	}
	a.pressed(t, bootsText(t))
	front(false)
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
	click = time.Now()
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) || a.cardView(time.Now())["keys"] != true {
		t.Fatalf("pinned and back in the game: keys %v", a.heldKeys())
	}
	a.menuKey("down")
	if c := a.cardView(time.Now()); c["pick"] != pickLoose || !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("↓ goes to %v, keys %v", c["pick"], a.heldKeys())
	}
	time.Sleep(time.Millisecond)
	click = time.Now()
	a.lookEnter()
	if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("clicked in the game: keys %v", a.heldKeys())
	}

	front(false) // another program: nobody has to copy the item again (nixny, 31.12.)
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("back from another program: keys %v", a.heldKeys())
	}
	enter := func(ago time.Duration) {
		t.Helper()
		time.Sleep(time.Millisecond)
		click = time.Now() // else Enter would be the card's
		a.lookEnter()
		a.itemKeys(time.Now())
		a.tools.item.enterAt.Store(time.Now().UnixNano())
		if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), []string{"esc"}) {
			t.Fatalf("Enter in the game: keys %v", a.heldKeys())
		}
		a.tools.item.mu.Lock()
		a.tools.item.card.asked = a.tools.item.card.asked.Add(-ago)
		a.tools.item.mu.Unlock()
		a.tools.item.enterAt.Add(-int64(ago))
		front(false)
	}
	enter(0)                                          // the chat was opened and is open still
	a.tools.item.enterAt.Store(time.Now().UnixNano()) // and so was one in the other program
	if front(true); !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("back with the chat open: keys %v", a.heldKeys())
	}
	enterVague = time.Millisecond // a Mac cannot tell Enter from the keys that led away
	front(false)
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("back on a Mac: keys %v", a.heldKeys())
	}
	enterVague = 0
	enter(2 * cardTalk)
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("the chat was long ago: keys %v", a.heldKeys())
	}
	front(false) // the window again, only to look
	a.handleCraft(nil, httptest.NewRequest("GET", "/api/craft?here=1", nil))
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("back from the window: keys %v", a.heldKeys())
	}
	time.Sleep(time.Millisecond)
	click = time.Now()
	a.lookEnter()
	a.itemKeys(time.Now())
	known := core.GameFocused // the window came to the front a moment ago, and the watch has not looked since
	core.GameFocused = func() (bool, bool) { return false, true }
	a.handleCraft(nil, httptest.NewRequest("GET", "/api/craft?here=1", nil))
	core.GameFocused = known
	front(false)
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("at the window only for a moment: keys %v", a.heldKeys())
	}
	time.Sleep(time.Millisecond)
	click = time.Now()
	a.lookEnter()
	a.itemKeys(time.Now())
	front(false) // the window, then a long time in the browser
	a.handleChanges(nil, httptest.NewRequest("GET", "/api/changes?here=1", nil))
	a.tools.item.card.ready = a.tools.item.card.ready.Add(-cardBack)
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("long after the window: keys %v", a.heldKeys())
	}
	front(false)
	a.handleChanges(nil, httptest.NewRequest("GET", "/api/changes?here=1", nil))
	if front(true); !slices.Equal(a.heldKeys(), wayKeys) {
		t.Errorf("the window was in front until now: keys %v", a.heldKeys())
	}
	if a.itemKeys(time.Now().Add(cardLook + time.Second)); !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("the game never gets its keys back: %v", a.heldKeys())
	}
	time.Sleep(time.Millisecond)
	click = time.Now()
	a.lookEnter()
	a.handleCraft(nil, httptest.NewRequest("GET", "/api/craft?here=1", nil)) // the window lies beside the game, which is in front
	if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("the window's question alone brings keys: %v", a.heldKeys())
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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)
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

// A key a player has set: it shows the card for the item copied last, and the crafting key hands it to the window, where it is not
// the pinned one.
// Pressed quickly after the copying there is one answer, not two.
func TestCardKeys(t *testing.T) {
	a, copies := cardTest(t)
	st, item := &a.tools.craft, &a.tools.item
	news := func() *craftNews { st.mu.Lock(); defer st.mu.Unlock(); return st.news }
	aWindow(t, a, "craft") // it is open already
	fronts, front := make(chan string, 9), toolFront
	toolFront = func(kind string) { fronts <- kind }
	defer func() { toolFront = front }()
	window := func() {
		t.Helper()
		select {
		case kind := <-fronts:
			if kind != toolKind+"craft" {
				t.Errorf("%s is opened", kind)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the crafting key does not open the window")
		}
	}
	copies(bootsText(t))
	a.cardKey(pickCraft)
	seq := item.seq.Load()
	if a.copyNow(); item.seq.Load() != seq {
		t.Error("the same copy is answered twice")
	}
	if window(); st.item == nil || st.item.Base.En != "Sekhema Sandals" || a.itemHas() {
		t.Fatal("the crafting key does not hand the item to the window")
	}
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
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
	if c := nextCard(t, a); c["pick"] != pickCraft || st.item.Base.En == "Sapphire Ring" {
		t.Errorf("the item key: %v", c["pick"])
	}
	went := st.goOn
	if a.menuKey("enter"); st.item.Base.En != "Sapphire Ring" || st.news != nil || st.goOn == went || a.itemHas() {
		t.Error("Enter on Crafting does not hand the item to the window")
	}
	window()
	copies(ringText + "\n")
	a.cardKey("")
	nextCard(t, a)
	a.cardKey(pickCraft)
	if window(); st.item.Base.En != "Sapphire Ring" || st.pin || a.itemHas() {
		t.Error("the crafting key on the card does not hand its item to the window")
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
	if a.handleCraft(nil, httptest.NewRequest("GET", "/api/craft", nil)).(map[string]any)["follow"] != true {
		t.Error("the window does not say that copying is enough")
	}
	if goes(ringText, time.Now()) {
		t.Error("another item goes on")
	}
	if goes(bootsText(t), time.Now().Add(craftWith+time.Minute)) {
		t.Error("long over, it still takes the item")
	}
	if setCraft(t, a, `{"pin":true}`); !goes(bootsText(t), time.Now().Add(craftWith+time.Minute)) {
		t.Error("pinned, and after a break copying does not go on with it")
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

// While what is worn is read in, the card says where the piece belongs, and it is not crafted.
func TestCardWorn(t *testing.T) {
	a, copies := cardTest(t)
	b := gearTest(t, gearBoots)
	a.set.BuildDir, a.set.BuildOpen = b.set.BuildDir, b.set.BuildOpen
	gearDo(t, a, "POST", "/api/craft/gear", `{"read":true}`)
	copies(gearItem("Boots", "Doom Trail", "Flexile Sabatons", `{ Prefix Modifier "Gazelle's" (Tier: 3) — Speed }`, "25% increased Movement Speed"))
	a.copyNow()
	c := nextCard(t, a)
	if w, _ := c["worn"].(map[string]any); w == nil || w["slot"] != "Boots1" || w["have"] != 1 || w["of"] != 4 {
		t.Errorf("the card does not say where it belongs: %v", c["worn"])
	}
	if p, _ := c["picks"].([]string); len(p) != 0 || slices.Contains(a.heldKeys(), "enter") {
		t.Errorf("ways on from a piece that is worn: %v, keys %v", p, a.heldKeys())
	}
	if a.tools.craft.item != nil {
		t.Error("a piece that is worn is crafted")
	}
	a.cardShut()
	copies(gearItem("Rings", "Doom Loop", "Iron Ring"))
	a.cardKey("") // the player's own key does the same as copying
	if c = nextCard(t, a); c["worn"] == nil || len(a.set.Worn[""]) != 2 {
		t.Errorf("with the key it is not noted: %v, %d pieces", c["worn"], len(a.set.Worn[""]))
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
	// Enter on its Crafting shows the window, but the example does not become the player's item.
	aWindow(t, a, "craft")
	fronts, front := make(chan string, 9), toolFront
	toolFront = func(kind string) { fronts <- kind }
	defer func() { toolFront = front }()
	a.cardTry()
	nextCard(t, a)
	if a.menuKey("enter"); <-fronts != toolKind+"craft" || a.tools.craft.item != nil || a.itemHas() {
		t.Error("the example is taken for an item of the player's")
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
		{itemCard{pick: pickTrade}, cardLook},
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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
	aWindow(t, a, planKind)
	copies(bootsText(t))
	a.planShow()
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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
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
		if c := a.cardView(time.Now()); c == nil || c["keys"] != true || !slices.Equal(a.heldKeys(), wayKeys) || craft.news != news {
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
	mine := func(why string) {
		t.Helper()
		if a.itemKeys(time.Now()); !slices.Equal(a.heldKeys(), wayKeys) || a.cardView(time.Now())["keys"] != true {
			t.Fatalf("%s: keys %v", why, a.heldKeys())
		}
	}
	craft.front.Store(true)
	mine("back in the game")
	back("back in the game")
	a.set.OverlayHidden = true
	if a.itemKeys(time.Now()); a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Fatal("the card stays in a hidden overlay")
	}
	a.set.OverlayHidden = false
	mine("the overlay is shown again")
	back("the overlay is shown again")
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`) // all on it: now it is about what it brings
	if c := a.cardView(time.Now()); c["craft"] == nil || c["pick"] != pickTrade {
		t.Fatalf("done: %v", c["pick"])
	}
	opened := opens(t)
	a.menuKey("enter")
	<-opened
	esc("the trade site was opened")
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
	if c := a.cardView(time.Now()); c["pick"] != pickCraft {
		t.Errorf("one more goal: %v", c["pick"])
	}
	if a.menuKey("esc") || a.keysHeld() || a.cardView(time.Now()) != nil {
		t.Error("Esc does not close the card")
	}
	if a.itemKeys(time.Now()); a.cardView(time.Now()) != nil {
		t.Error("closed, and it comes back")
	}

	// The price of an orb is looked up meanwhile, or another item: the card is back after that, and Enter is the game's.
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
	a.itemKeys(time.Now().Add(cardLook + time.Second))
	if c := a.cardView(time.Now()); c == nil || c["craft"] == nil || !slices.Equal(a.heldKeys(), []string{"esc"}) {
		t.Errorf("after another item: keys %v, %v", a.heldKeys(), c)
	}
}

// The plan stays as well, and is back with the game.
func TestPlanStays(t *testing.T) {
	a, copies := cardTest(t)
	st, opened := &a.tools.craft, opens(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)
	a.itemDone() // as Enter on the card does
	aWindow(t, a, planKind)
	a.planShow()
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
	if nextCard(t, a); !a.menu.Open || !a.menu.Rest || !slices.Equal(a.heldKeys(), wayKeys) {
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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","LightningResist5"],"pin":true}`)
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
	a.menuKey("down")
	a.menuKey("enter")
	<-opened
	only("the browser is opened", "esc")
	keys := 0
	hotkeysChanged = func(*app) { keys++ }
	a.craftFrontNow(false, true)
	if changed := keys; changed != 1 {
		t.Errorf("the menu's keys are given back %d times", changed)
	}
	if a.itemKeys(time.Now()); a.keysHeld() { // the pinned card's Esc, in the same look
		t.Errorf("another program has not all its keys: %v", a.heldKeys())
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
	only("late, copied again", wayKeys...)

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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)
	if !a.itemHas() {
		t.Error("other goals take the card away")
	}
	setCraft(t, a, `{"base":"`+craft.item.Base.En+`","level":80}`)
	if x := st.card.x; x == nil || x.text != "" {
		t.Error("the card shows one item with the price of another")
	}
}

// In the middle the plan would lie over a menu that has the keys.
func TestPlanInTheMiddle(t *testing.T) {
	a, _ := cardTest(t)
	st := &a.tools.craft
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)
	for _, corner := range []string{"tr", "tc"} {
		a.set.OverlayCorner = corner
		a.menu = overlayMenu{}
		aWindow(t, a, planKind)
		a.planShow()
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
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5"],"pin":true}`)

	// In the middle the price of an orb hides the plan; the item copied again brings it back with its keys.
	a.set.OverlayCorner = "tc"
	aWindow(t, a, planKind)
	a.planShow()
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
	again(bootsText(t)) // its card is there already, and has its keys again
	if c := a.cardView(time.Now()); c == nil || c["keys"] != true {
		t.Fatalf("the pinned card copied again: %v", c)
	}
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

// The card's page is its own and has only the signs it needs: every one its code names has to be there.
func TestCardSigns(t *testing.T) {
	page, err := os.ReadFile("web/card.html")
	code, err2 := os.ReadFile("web/card.js")
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	names := regexp.MustCompile(`icon\('(\w+)'\)`).FindAllStringSubmatch(string(code), -1)
	list := regexp.MustCompile(`CARD_SIGNS = \{(.*?)\}`).FindString(string(code))
	names = append(names, regexp.MustCompile(`: '(\w+)'`).FindAllStringSubmatch(list, -1)...)
	if len(names) < 5 {
		t.Fatalf("signs not found: %v", names)
	}
	for _, n := range names {
		if !strings.Contains(string(page), `id="i-`+n[1]+`"`) {
			t.Errorf("no sign %q on the card's page", n[1])
		}
	}
}
