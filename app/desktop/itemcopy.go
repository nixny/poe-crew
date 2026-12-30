package main

// The card of a copied item comes by itself (nixny, 30.12.: "cmd c sollte direkt den wert öffnen nicht?"). While the game
// is in front the app asks the system several times a second whether something was copied; the system answers with a
// number that goes up, not with what it was. Only after a new copy the text is read, once, and what is no item is
// forgotten at once. The player's own Ctrl+C is the press everything here answers to: the app presses nothing in the game
// and does nothing without it.
//
// The card itself and its keys: itemcard.go.

import (
	"slices"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	copyLook = 50 * time.Millisecond
	copyEcho = time.Second // another program (a clipboard history) may write the same text again
)

// copyWatch finds a new copy. A held Ctrl+C and a program that writes in several steps count up more than once: it waits
// until the number stands still.
type copyWatch struct {
	at   int64     // the number at the last look
	when time.Time // it went up
	news bool      // with the game in front
}

func (w *copyWatch) look(n int64, front func() bool) bool {
	if n != w.at {
		w.at, w.when, w.news = n, time.Now(), front()
		return false
	}
	news := w.news
	w.news = false
	return news
}

// lookCopy is one look, many times a second while the game runs.
func (a *app) lookCopy(w *copyWatch) {
	st := &a.tools.item
	a.lookEnter()
	if escSeen() && a.escWasGames() {
		a.itemLate()
	}
	a.mu.Lock()
	menu := a.menu.Open
	a.mu.Unlock()
	if c := &a.tools.craft; menu || st.named.Load() || st.esc.Load() || c.held.Load() || c.esc.Load() { // what they hold is missed in another program at once
		a.craftFrontNow(core.GameFocused())
		a.planKeys(time.Now())
		a.itemKeys(time.Now())
	}
	if !w.look(copyCount(), gameFront) {
		return
	}
	if !st.reading.CompareAndSwap(false, true) {
		w.news = true // the one before is still being read: this one is next
		return
	}
	go func(n int64, when time.Time) { // reading may wait for the system's question whether Crew may
		defer st.reading.Store(false)
		a.copied(n, when)
	}(w.at, w.when)
}

// escWasGames tells whether an Esc just pressed went to the game: Crew has none of its own, and had none a moment ago.
func (a *app) escWasGames() bool {
	st := &a.tools.item
	if !a.tools.craft.front.Load() || time.Now().UnixNano()-st.ownAt.Load() < int64(300*time.Millisecond) {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return !slices.Contains(a.heldKeys(), "esc")
}

// lastEnter is when Enter was pressed last, if that was since it was asked last (tray_windows.go; on a Mac any key,
// macapp_darwin.go). enterLead: a press that long before the copy was seen may have come after it, for the game takes a
// moment to copy and the app one to see it.
var (
	lastEnter = func() (time.Time, bool) { return time.Time{}, false }
	enterLead time.Duration
	// enterVague: where any key counts, a press may be a key of Crew's own. So long that takes to reach the app.
	enterVague time.Duration
	enterMods  = func() bool { return false } // Ctrl or Shift is held, or was since the last question: with them Enter answers a whisper, and no card gets that press
	// replyWait: so long after a press with Ctrl or Shift it is decided whether it was Enter for the chat (lookEnter).
	replyWait = copyLook
	escSeen   = func() bool { return false } // Esc was pressed since the last question (Windows)
	// lastClick is when a mouse button was pressed last. A click goes through the card into the game and may have opened a field
	// that wants Enter: a price, a number to split off.
	lastClick = func() time.Time { return time.Time{} }
)

// lookEnter notes a press of Enter. One that opened the chat although a card or the plan has the plain key takes the keys off it:
// the next Enter sends the message.
func (a *app) lookEnter() {
	st, now := &a.tools.item, time.Now()
	if enterMods() { // asked at every look: a short press is over by the next one
		st.modsAt.Store(now.UnixNano())
	}
	if t := lastClick(); !t.IsZero() {
		st.clickAt.Store(t.UnixNano())
	}
	t, pressed := lastEnter()
	count := copyCount()
	st.mu.Lock()
	before := st.count
	st.count = count
	if pressed {
		st.enterAt.Store(t.UnixNano())
		if (st.held.Load() || a.tools.craft.held.Load()) && st.reply.IsZero() && now.UnixNano()-st.modsAt.Load() <= int64(2*copyLook) {
			st.reply, st.replyCount = t, before
		}
	}
	chat := false
	if !st.reply.IsZero() && time.Since(st.reply) >= replyWait {
		// It was no reply if something was copied (on a Mac the copying key looks the same), or if Crew got that press itself:
		// Ctrl or Shift was let go right before.
		chat = count == st.replyCount && st.ownAt.Load() < st.reply.Add(-2*copyLook).UnixNano()
		st.reply = time.Time{}
	}
	if chat {
		st.card.chat = true
	}
	st.mu.Unlock()
	if chat {
		a.planLeave()
	}
}

func gameFront() bool {
	front, _ := core.GameFocused()
	return front
}

// copyCards tells whether copying an item shows its card.
func (a *app) copyCards() bool {
	a.mu.Lock()
	on := a.set.Overlay && !a.set.OverlayHidden && !a.set.CopyCardOff
	a.mu.Unlock()
	return on && hasWebView()
}

// copied answers to the copy with the number n in the game, seen at now.
func (a *app) copied(n int64, now time.Time) {
	st := &a.tools.item
	if st.copied.Load() == n || !gameFront() || !a.copyCards() { // or a key was quicker and has answered it
		return
	}
	seq := st.seq.Load()
	text := clipboard()
	if copyCount() != n || !gameFront() { // something newer comes next, or the player has left
		return
	}
	if st.seq.Load() != seq || st.copied.Load() == n { // a key has answered it meanwhile
		return
	}
	was, again := st.took(n, text, now)
	if again { // the keys know it by the new number as well
		st.copied.CompareAndSwap(was, n)
		st.mu.Lock()
		if st.twice = now; st.card.n == seq {
			st.card.mine(now)
		}
		st.mu.Unlock()
		a.craftSame(text, now)
		return
	}
	if !isItem(text) || !st.seq.CompareAndSwap(seq, seq+1) {
		return
	}
	st.copied.Store(n)
	a.menuMakesRoom()
	a.craftFrontNow(true, true) // seen a moment ago; the slow look may not know yet, and would take the card away again
	if worn := a.gearTook(text); worn != nil {
		a.itemWorn(text, seq+1, now, worn)
		return
	}
	if a.craftSame(text, now) {
		return
	}
	a.itemAsk(text, seq+1, now, "", false)
}

// took notes the copy that is answered now, by a key or by itself. was is the one before, again: it had the same text a
// moment ago. What is no item is not kept: it may be anything, a password too.
func (st *itemState) took(n int64, text string, now time.Time) (was int64, again bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	was, again = st.lastN, st.lastText == text && now.Sub(st.lastAt) < copyEcho
	if !isItem(text) {
		text = ""
	}
	if st.lastN, st.lastText = n, text; !again { // copied by hand again and again it is answered after all
		st.lastAt = now
	}
	return was, again
}

func isItem(text string) bool {
	if len(text) > itemTextMax {
		return false
	}
	_, ok := parseItem(text)
	return ok
}

// ── Going on with crafting ──

// craftWith is how long the item last crafted counts as the one that is worked on, where its window is closed.
const craftWith = 15 * time.Minute

// craftFollows tells whether the player is at the item of the crafting helper: then the card of the same one goes on with it.
func (a *app) craftFollows(now time.Time) bool {
	window := a.windowRuns("craft") || a.craftStays() || a.craftPinned()
	st := &a.tools.craft
	st.mu.Lock()
	base, on := (*craft.Base)(nil), !st.with.IsZero() && (window || now.Sub(st.with) < craftWith) && st.demo == nil
	if on && st.item != nil {
		base = st.item.Base
	}
	st.mu.Unlock()
	return base != nil && (a.craftPinned() || len(craftGoals(a.planNow(base), base)) > 0)
}

// craftSame: the item that is crafted was copied once more, with its card or the plan still there. That is no click that changed
// nothing: the player wants the keys back.
func (a *app) craftSame(text string, now time.Time) bool {
	st := &a.tools.craft
	st.mu.Lock()
	same, plan := st.item != nil && st.text == text, st.plan
	st.mu.Unlock()
	if !same || !plan && !a.cardBack(text, now) {
		return false
	}
	a.craftKept(text, now)
	st.mu.Lock()
	ticked, again := len(st.ticks) > 0, st.res.Err == "prices"
	st.ticks = nil // but what was ticked off is not on it
	st.mu.Unlock()
	if ticked {
		a.bump()
	}
	if again { // they could not be reached
		a.craftAsk()
	}
	if plan {
		a.planMine(now)
	}
	return true
}

// craftStays: its card is there or hidden, or the plan is open. However long that is, the player is still at the item.
func (a *app) craftStays() bool {
	it, st := &a.tools.item, &a.tools.craft
	it.mu.Lock()
	card := it.under.stays() || !it.card.until.IsZero() && it.card.stays()
	it.mu.Unlock()
	st.mu.Lock()
	defer st.mu.Unlock()
	return card || st.plan
}

// craftKept tells whether the crafting helper is at this very copy already, and notes that the player still is.
func (a *app) craftKept(text string, now time.Time) bool {
	st := &a.tools.craft
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.item == nil || st.text != text {
		return false
	}
	st.with = now
	return true
}

// craftGoesOn: this is the item the player is at.
func (a *app) craftGoesOn(f *craft.Found, now time.Time) bool {
	if !a.craftFollows(now) {
		return false
	}
	st, plan := &a.tools.craft, a.planNow(f.Base)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.item == nil || st.item.Base != f.Base {
		return false
	}
	if st.item.Rarity != craft.Rare || f.Rarity != craft.Rare || st.item.Name == f.Name {
		return true
	}
	// A rare one of another name is only looked at, unless the plan said to take another one: then it is that one, after its first clicks.
	ways := st.res.Ways
	if st.res.Wait {
		ways = st.kept
	}
	w := craftChosen(ways, plan.Way)
	if w == nil || w.Next == nil {
		return false
	}
	at := min(craftTicked(w, st.ticks)+1, len(w.Path)) // or it was among the steps that are ticked off
	return craftAnew(w, true) || slices.ContainsFunc(w.Path[:at], func(s craft.Stage) bool { return s.Do == "new" })
}
