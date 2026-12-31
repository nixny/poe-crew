package main

// The card of a copied item: what it is worth, what it rolled and what is free on it, and below that the two ways on, one under
// the other: Crafting, which is chosen, and the trade site (nixny, 30.12., 20:29). ↑ ↓ choose, Enter opens, Esc closes the card,
// and by itself it goes too. What takes no click, an orb, a unique or a corrupted item, has the trade site alone.
//
// Crafting opens its window. What is wanted is said there, and only when the player pins it the overlay has the
// crafting card as well (nixny, 30.12.: "auf anpinnen drücken, und dann kann man kontrollieren was fehlt, was man hat und was
// die chancen und stats sagen"): what the last click brought, what to do now, which goals are on, and the odds. Copying the
// item goes on with it, Enter opens the full plan over the game (craftmenu.go). It stays until it is unpinned; Esc closes it until
// the item is copied again. Over another program it is hidden, and it is back with the game, also after another item was looked at.
//
// ↑ ↓ and Enter are Crew's only for a moment after a copy or a key (cardLook), and a click into the game or the chat takes them
// back at once. Copying again brings them back, a key of the player's, or coming back to the game from another program, unless
// the chat may still be open there (cardTalk). Esc is the card's as long as the pinned one can be seen.
// Enter opens the game's chat as well: a card that found it pressed since the copy names no keys and has none, one that has
// just appeared leaves it to the game for a moment (itemGrace), and a chat opened while it is there takes it back (lookEnter).
//
// The card has a window of its own at the overlay's place (nixny, 30.12.: "nicht beim mauszeiger, sondern immer da hin wo auch
// das overlay ansonsten ist"). It is wide enough for the card beside the overlay's column too (web/card.js): there it stands while
// a menu is open. The crew's cards make room for it (cardHigh).

import (
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

const (
	cardKind  = "card"                 // the window's kind ("-webwin card")
	cardBack  = 5 * time.Second        // so soon after the window "Crafting" the way back to the game leads from there
	cardLook  = 12 * time.Second       // how long the card stays after the last key; the pinned one has its keys so long
	cardNote  = 6 * time.Second        // and where there is nothing to open: it is only read
	cardLate  = 5 * time.Second        // an answer that took longer names no keys: the player is on to something else, maybe the chat
	cardPoll  = 20 * time.Second       // how long the page's question waits for something new
	cardStep  = 25 * time.Millisecond  // and how often it looks
	cardIdle  = 100 * time.Millisecond // the same while the game is not in front
	cardTalk  = 30 * time.Second       // so long after Enter in the game its chat may still be open
	cardAgain = time.Minute            // a window that ended right after its start is not started again for so long
)

// itemGrace: nobody answers to a card that has just appeared, so a key that early is for the game, and an Enter takes the keys
// off the card (Windows test, 30.12.). A variable for the tests.
var itemGrace = 300 * time.Millisecond

const (
	pickTrade = "trade"
	pickCraft = "craft"
	pickLoose = "loose" // out of the overlay
)

// itemCard is the card on the screen; itemState.mu guards it.
type itemCard struct {
	n      int64 // which one
	x      *itemAnswer
	f      *craft.Found // nil: nothing the crafting helper knows
	why    string       // and that is worth a word: its tiers are missing ("short"), or it is not identified ("unknown")
	picks  []string     // the ways on, in their order (cardWays)
	pick   string       // the chosen one, which Enter opens: the trade site, crafting, or nothing
	crafts bool         // the pinned one: it says what to do now, and it stays
	worn   *gearNote    // it was noted as worn (gear.go): the card says so, and has no way on
	try    bool         // the example from the settings: there without the game
	quiet  bool         // it has no keys
	chat   bool         // Enter was pressed since asked: the chat is open, and it needs the next one; or the game was clicked
	asked  time.Time    // copied, or the key pressed; also the last press that was Crew's own (mine)
	due    bool         // on its way to its page
	from   time.Time    // since when it can have the keys
	until  time.Time    // how long it is there, or while it is due how long it is waited for; the pinned one has its keys so long
	told   bool         // its page has it: a window made again shows it without a sound
	over   bool         // one was there before it: until its page has it the crew's cards stay where they are
	off    bool         // the pinned one is hidden: the game is not in front, or the overlay is off
	talk   bool         // and right before that Enter had been pressed in the game: the chat may be open still
	ready  time.Time    // when the player was last at the window "Crafting": back in the game it has its keys, as after a copy (cardReady)
}

// stays: it does not go by itself.
func (c *itemCard) stays() bool { return c.crafts }

func (c *itemCard) there(now time.Time) bool {
	return !c.due && !c.off && !c.until.IsZero() && (c.stays() || now.Before(c.until))
}

func (c *itemCard) hold(now time.Time) {
	if c.until = now.Add(cardLook); c.pick == "" {
		c.until = now.Add(cardNote)
	}
}

// mine: this press was the player's copying once more, or an arrow the card has. On a Mac nobody can tell it from Enter
// (lastEnter), so what was pressed until now is no reason to leave the keys to the chat.
func (c *itemCard) mine(now time.Time) { c.asked, c.chat = now, false }

// itemAsk looks the item up and shows its card, unless something newer was asked for meanwhile (then seq is not n any
// more). pick: pickCraft is the player's key for the crafting helper. again: this copy had its answer already.
func (a *app) itemAsk(text string, n int64, asked time.Time, pick string, again bool) {
	c := &a.tools.craft
	f, err := craft.Read(text)
	follows := err == nil && a.craftGoesOn(f, asked)
	crafts := follows && a.craftPinned()
	if pick == pickCraft && !crafts && err == nil && f.Stuck == "" {
		a.craftGive(f, text, asked)
		return
	}
	if follows && !(again && a.craftKept(text, asked)) { // looked at once more it is no click that changed nothing
		a.craftPressed(f, text)
	}
	c.mu.Lock()
	plan := c.plan
	c.away = c.away && !crafts
	c.mu.Unlock()
	if plan && crafts { // the plan lies over the game and goes on with it
		a.planMine(asked)
		return
	}
	card := itemCard{n: n, asked: asked, crafts: crafts, due: true}
	if err == nil {
		card.f = f
	} else if why := craftError(err); why == "short" || why == "unknown" {
		card.why = why
	}
	go func() {
		card.x = a.checkText(text)
		a.awaitCard()
		a.cardPut(card, n)
	}()
}

// itemWorn shows the card of a piece that was noted as worn. It is no click on the item that is crafted.
func (a *app) itemWorn(text string, n int64, asked time.Time, worn *gearNote) {
	card := itemCard{n: n, asked: asked, due: true, worn: worn}
	if f, err := craft.Read(text); err == nil {
		card.f = f
	}
	go func() {
		card.x = a.checkText(text)
		a.awaitCard()
		a.cardPut(card, n)
	}()
}

// craftGive hands an item to the window "Crafting" and opens it: what is wanted on it is said there. The one that is crafted
// already goes on with its last click, any other one is new.
func (a *app) craftGive(f *craft.Found, text string, now time.Time) {
	switch {
	case a.craftKept(text, now):
	case a.craftGoesOn(f, now):
		a.craftPressed(f, text)
	default:
		a.craftTake(f, text, nil)
		a.craftKept(text, now)
		a.craftFresh(f)
		a.craftAsk()
	}
	a.itemDone()
	a.cardFollows()
	a.craftGoOn(false)
	go a.openTool("craft")
}

// cardWays are the ways on from the card, the chosen one first. The pinned one has its plan, or where nothing is left to click what
// the item brings, and below that the way out of the overlay: nobody has to go to the app for it (nixny, 30.12.).
func (a *app) cardWays(card itemCard) (picks []string) {
	if card.worn != nil {
		return nil
	}
	if card.crafts {
		if card.f.Stuck == "" && !craftDone(card.f, craftGoals(a.planNow(card.f.Base), card.f.Base)) {
			return []string{pickCraft, pickLoose}
		}
	} else if card.f != nil && card.x.Craft && card.f.Stuck == "" { // a corrupted one takes no click any more
		picks = append(picks, pickCraft)
	}
	if card.x.tradeable() {
		picks = append(picks, pickTrade)
	}
	if card.crafts {
		picks = append(picks, pickLoose)
	}
	return picks
}

// choose has the card take its ways. The first one is chosen, unless the player has gone to another one.
func (c *itemCard) choose(picks []string) {
	if c.picks = picks; slices.Contains(picks, c.pick) {
		return
	}
	if c.pick = ""; len(picks) > 0 {
		c.pick = picks[0]
	}
}

// cardPut puts a card on its way to its page, unless seq has gone on.
func (a *app) cardPut(card itemCard, n int64) {
	st, now := &a.tools.item, time.Now()
	if c := &a.tools.craft; card.crafts { // unpinned meanwhile, or another one is taken in the window: then it is an item as any other
		c.mu.Lock()
		card.crafts = c.pin && c.text == card.x.text
		c.mu.Unlock()
	}
	card.choose(a.cardWays(card))
	st.mu.Lock()
	if st.seq.Load() != n {
		st.mu.Unlock()
		return
	}
	card.quiet = card.quiet || card.pick == "" || now.Sub(card.asked) >= cardLate
	if st.twice.After(card.asked) {
		card.asked = st.twice
	}
	card.until = now.Add(cardLate) // nobody asked for it by then: there is no page
	if st.card.stays() && !st.card.due {
		st.under = st.card
	}
	card.over = st.card.there(now)
	if card.crafts {
		st.under = itemCard{}
	}
	st.card = card
	st.mu.Unlock()
	if card.pick != "" { // the price of an orb is only looked up: the plan stays
		a.planShut()
	}
	a.cardFollows()
	a.bump()
}

// pinBack has the pinned card there again: where the plan was closed, under the card of another item, or just pinned. It comes
// without the game's keys and without a sound.
func (a *app) pinBack() {
	c, st, now := &a.tools.craft, &a.tools.item, time.Now()
	c.mu.Lock()
	f, text, on := c.item, c.text, c.pin && !c.away && !c.plan && c.item != nil
	c.mu.Unlock()
	if !on {
		return
	}
	card := itemCard{f: f, crafts: true, asked: now, chat: true, told: true, until: now.Add(cardLook)}
	card.x = &itemAnswer{Craft: text != "", text: text, League: a.craftLeague(), sold: soldLike(f)}
	card.choose(a.cardWays(card))
	st.mu.Lock()
	if st.card.stays() || st.under.stays() {
		st.mu.Unlock()
		return
	}
	if card.n = st.seq.Load(); st.card.until.IsZero() {
		st.card = card
	} else {
		st.under = card
	}
	st.mu.Unlock()
	go a.cardWindow() // it may never have been needed yet
	a.itemKeys(now)
	a.bump()
}

// tradeable: worth a look at the trade site. What the exchange trades is bought there, in the game.
func (x *itemAnswer) tradeable() bool {
	return x.Craft || x.How == "unique" || x.How == "rare" || x.How == "none" || x.unique // its price may be out of reach
}

// trade is the trade site's page for it.
func (x *itemAnswer) trade() string {
	if x == nil {
		return tradeURL("", soldItem{})
	}
	return tradeURL(x.League, x.sold)
}

// ── The keys ──

// The card has ↑ ↓ (where there is something to choose), Enter and Esc of the menu keys (heldKeys); ← → stay the game's.
// Esc closes the card and nothing else (nixny, 30.12.).

// itemKeys takes the keys for the card or gives them back, as things are now, and takes the card away once its time is
// over or the game is no longer in front; one that stays is only hidden.
func (a *app) itemKeys(now time.Time) {
	st, c := &a.tools.item, &a.tools.craft
	if st.named.Load() && !st.held.Load() { // the last look for Enter comes right before the keys are taken
		a.lookEnter()
	}
	a.mu.Lock()
	free, menu := a.set.Overlay && !a.set.OverlayHidden, a.menu.Open && !a.menu.Rest // a menu has the keys, and the card stands beside it
	choosing := a.keysFree                                                           // a new key is being chosen in the app: it has to get them all
	a.mu.Unlock()
	seen := a.windowRuns(cardKind) // the pinned card waits for its window, and holds nothing until then
	st.mu.Lock()
	card, gone, wait, back := &st.card, false, false, false
	if c.front.Load() {
		card.try = false // from here on as in the game
	}
	free = free && (c.front.Load() || card.try)
	switch {
	case card.until.IsZero():
	case card.due || !card.stays():
		if !now.Before(card.until) || !card.due && !free {
			back = !card.chat // read to its end: a menu that rests beside it goes on
			*card, gone = st.under, true
			card.chat, card.off, st.under = true, !free && card.stays(), itemCard{}
		}
	case card.off == free: // hidden or shown again, and then with its keys: nobody has to copy the item once more (nixny, 31.12.)
		card.off, gone = !free, true
		if card.off { // on a Mac any key counts as Enter, also the one that led away: there nobody can tell
			at := st.enterAt.Load()
			card.chat, card.talk = true, enterVague == 0 && at >= card.asked.UnixNano() && now.UnixNano()-at < int64(cardTalk)
		}
		if free && (!card.talk || now.Sub(card.ready) < cardBack) {
			card.mine(now.Add(enterLead)) // the click or the keys that led back to the game are no reason to leave the keys to it
			card.hold(now)
			card.from = now.Add(itemGrace)
		}
		if free {
			card.ready = time.Time{}
		}
	}
	if menu && card.there(now) {
		card.chat = true
	}
	if card.there(now) && !st.held.Load() && !card.try && !card.chat && st.enterAt.Load() >= card.asked.Add(-enterLead).UnixNano() {
		if card.chat = now.UnixNano()-st.enterAt.Load() >= int64(enterVague); !card.chat {
			wait = true // it may be a key of Crew's own, which is on its way
		}
	}
	if card.there(now) && !card.try && st.clickAt.Load() > card.asked.UnixNano() {
		card.chat = true // the player is at the game again: copying once more brings the keys back
	}
	seen = seen || !card.stays()
	named := seen && card.there(now) && !card.quiet && !card.chat && !choosing && now.Before(card.until)
	esc := named || seen && card.there(now) && card.stays() && !menu && !choosing
	on := named && !wait && !now.Before(card.from)
	news, changed, two, was := st.named.Swap(named) != named, st.held.Swap(on) != on, len(card.picks) > 1, st.esc.Swap(esc)
	changed = st.choice.Swap(two) != two || changed
	changed = was != esc || changed
	st.mu.Unlock()
	if back {
		a.menuGoesOn()
	}
	if gone || news || was != esc {
		a.bump()
	}
	if changed || news {
		hotkeysChanged(a)
	}
}

// itemDone takes the card away, and one that is still on its way.
func (a *app) itemDone() {
	st := &a.tools.item
	st.mu.Lock()
	st.seq.Add(1)
	was := !st.card.until.IsZero()
	st.card, st.under = itemCard{}, itemCard{}
	st.mu.Unlock()
	a.itemKeys(time.Now())
	if was {
		a.bump()
	}
}

// itemLate: Esc went to the game, so what was copied is closed and its card would only come late, or another item has been
// looked at. The pinned card stays: it is hidden, or under that one.
func (a *app) itemLate() {
	st := &a.tools.item
	st.mu.Lock()
	st.seq.Add(1)
	if st.card.stays() && !st.card.due {
		st.card.n = st.seq.Load()
		st.mu.Unlock()
		return
	}
	was := !st.card.until.IsZero()
	st.card, st.under = st.under, itemCard{}
	st.card.chat = true
	st.mu.Unlock()
	a.itemKeys(time.Now())
	if was {
		a.bump()
	}
}

// cardShut is itemDone for a key of the player's: that is heard. A menu that rests beside it goes on, unless the game had the
// keys already: then the chat may be open.
func (a *app) cardShut() {
	st := &a.tools.item
	st.mu.Lock()
	chat, under, pinned := st.card.chat, st.under.stays(), st.card.stays()
	st.mu.Unlock()
	st.shut.Add(1)
	if under { // it was another item's: the pinned one comes back
		if a.itemLate(); !chat {
			a.menuGoesOn()
		}
		return
	}
	if pinned {
		a.tools.craft.mu.Lock()
		a.tools.craft.away = true
		a.tools.craft.mu.Unlock()
	}
	if a.itemDone(); !chat {
		a.menuGoesOn()
	}
}

// cardFollows has the pinned card show what the window has: another item, or nothing once it is unpinned.
func (a *app) cardFollows() {
	c, st := &a.tools.craft, &a.tools.item
	c.mu.Lock()
	text, pin := c.text, c.pin
	c.mu.Unlock()
	if !pin {
		a.planShut()
	}
	other := func(card itemCard) bool { return card.stays() && (!pin || card.x.text != text) }
	st.mu.Lock()
	if other(st.under) {
		st.under = itemCard{}
	}
	gone := other(st.card)
	st.mu.Unlock()
	if gone {
		a.itemDone()
	}
	a.pinBack()
}

// itemShown: the card is there.
func (a *app) itemShown(now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.card.there(now)
}

// itemHas: there is a card, also one that is hidden.
func (a *app) itemHas() bool {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.card.due && !st.card.until.IsZero()
}

// cardPick goes to the next way on. It stops at the ends: copy, down and Enter is the same way every time.
func (a *app) cardPick(key string) {
	st, now := &a.tools.item, time.Now()
	st.mu.Lock()
	if card := &st.card; card.there(now) && len(card.picks) > 0 {
		i := slices.Index(card.picks, card.pick) + 1
		if key == "up" {
			i -= 2
		}
		card.pick = card.picks[max(0, min(i, len(card.picks)-1))]
		card.mine(now)
		card.hold(now)
	}
	st.mu.Unlock()
	a.bump()
}

// cardMenuKey is a key while the card has them. It returns whether it keeps them.
func (a *app) cardMenuKey(key string) bool {
	st, now := &a.tools.item, time.Now()
	st.mu.Lock()
	card := st.card
	st.mu.Unlock()
	switch {
	case !card.there(now):
	case key == "up" || key == "down":
		a.cardPick(key)
	case key == "enter":
		a.cardOpen(card)
	default:
		a.cardShut()
	}
	a.itemKeys(time.Now())
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.keysHeld()
}

// cardOpen is Enter: the trade site, or the window "Crafting" at what is wanted, from the pinned card at its plan (nixny, 30.12.:
// the window of the app instead of one over the game, where nothing can be clicked).
func (a *app) cardOpen(card itemCard) {
	if front, known := core.GameFocused(); known && !front && !card.try { // the player has left the game a moment ago
		a.craftFrontNow(false, true)
		return
	}
	switch card.pick {
	case pickLoose:
		a.cardLoose()
	case pickTrade:
		if a.cardLeave(); !card.stays() { // without cardShut: the browser comes to the front, and a menu beside it gets no keys
			a.tools.item.shut.Add(1)
			a.itemLate()
		}
		go openBrowser(card.x.trade())
	case pickCraft:
		a.tools.item.shut.Add(1)
		switch {
		case card.try: // the example is not the player's item: the window stays at theirs
			a.itemDone()
			a.pinBack()
			go a.openTool("craft")
		case !card.crafts || len(craftGoals(a.planNow(card.f.Base), card.f.Base)) == 0:
			a.cardLeave()
			a.craftGive(card.f, card.x.text, time.Now())
		default:
			a.cardLeave() // the window comes to the front; cardReady has the keys back after it
			a.craftGoOn(true)
			go a.openTool("craft")
		}
	}
}

// cardLoose unpins the card. The game has its keys again at once.
func (a *app) cardLoose() {
	c, st := &a.tools.craft, &a.tools.item
	c.mu.Lock()
	c.pin, c.away = false, false
	c.mu.Unlock()
	st.shut.Add(1)
	a.cardFollows()
	a.menuGoesOn()
	a.bump()
}

// cardReady: the player is at the window "Crafting", to pin the item or to look at its plan. Back in the game the pinned card has
// its keys at once, for as long as after a copy, whatever was pressed before; nobody has to copy the item again first (nixny,
// 30.12.). The window says so every two seconds for as long as it is in front (tools.js).
func (a *app) cardReady() {
	front, known := core.GameFocused()                          // asked anew: the watch may still have the game in front when the window has just come
	if front && known || !known && a.tools.craft.front.Load() { // it was the plan over the game
		return
	}
	st := &a.tools.item
	st.mu.Lock()
	for _, card := range []*itemCard{&st.card, &st.under} {
		if card.stays() && !card.due {
			card.ready = time.Now()
		}
	}
	st.mu.Unlock()
}

// cardLeave: something else comes to the front, and with it the keys go.
func (a *app) cardLeave() {
	st := &a.tools.item
	st.mu.Lock()
	st.card.chat = true
	st.mu.Unlock()
}

// cardBack gives the pinned card its keys again; false: there is none of this text.
func (a *app) cardBack(text string, now time.Time) bool {
	st := &a.tools.item
	st.mu.Lock()
	card := &st.card
	if st.under.stays() && st.under.x.text == text { // from under another item's
		*card, st.under = st.under, itemCard{}
	}
	ok := card.there(now) && card.stays() && card.x.text == text
	if ok {
		card.told = card.told && !card.chat && !card.quiet && card.n == st.seq.Load() // the same copy seen twice is heard once
		card.quiet = false
		card.pick = "" // Enter does what it always does after a copy
		card.choose(card.picks)
		card.n = st.seq.Load() // it answers this copy
		card.mine(now)
		card.hold(now)
	}
	st.mu.Unlock()
	if ok {
		a.itemKeys(time.Now())
		a.bump()
	}
	return ok
}

// cardKey is one of the two keys a player may set for the card (hotkeys.go; they have none by default): it shows the card for
// what is in the clipboard, and pressed again closes it. The crafting key hands that item to the window "Crafting", unless it is
// the pinned one.
func (a *app) cardKey(pick string) {
	st := &a.tools.item
	if !st.busy.CompareAndSwap(false, true) {
		return
	}
	defer st.busy.Store(false)
	a.menuMakesRoom()
	now, n := time.Now(), copyCount()
	if pick == pickCraft && st.copied.Load() == n && a.tools.craft.esc.Load() && !a.tools.craft.held.Load() { // the plan has given its keys back
		a.planMine(now)
		return
	}
	if a.planShut() && pick == pickCraft { // asked for its card the plan makes way for it
		a.pinBack()
		return
	}
	st.mu.Lock()
	card, own := st.card, !st.card.stays() || st.card.x.text == st.lastText // the pinned one is there also after another item was copied
	st.mu.Unlock()
	again := st.copied.Load() == n
	if own && card.there(now) && again && card.n == st.seq.Load() && !card.try { // the one of this copy, not of the one before
		if pick == pickCraft && !card.crafts && card.f != nil && card.f.Stuck == "" {
			a.craftGive(card.f, card.x.text, now)
		} else if !st.named.Load() && a.cardBack(card.x.text, now) { // it has given its keys back
		} else {
			a.cardShut()
		}
		a.itemKeys(time.Now())
		return
	}
	st.copied.Store(n)
	seq, text := st.seq.Add(1), clipboard() // read right now: a moment later something else may have been copied
	st.took(n, text, now)
	if pick != pickCraft {
		if worn := a.gearTook(text); worn != nil {
			a.itemWorn(text, seq, now, worn)
			return
		}
	}
	a.itemAsk(text, seq, now, pick, again)
}

// cardTry shows an example from the settings, without the game; asked for again it goes.
func (a *app) cardTry() {
	st, now := &a.tools.item, time.Now()
	st.mu.Lock()
	open := st.card.try && st.card.there(now)
	st.mu.Unlock()
	a.planShut()
	a.itemDone()
	f, text, _ := craftSample(a.itemLang())
	if open || f == nil {
		a.pinBack()
		return
	}
	n, x := st.seq.Load(), a.priceText(text, now) // not what the player looked at last
	a.awaitCard()
	a.cardPut(itemCard{n: n, x: x, f: f, try: true, due: true, asked: time.Now()}, n)
}

// ── The page ──

// cardView is what the card's page shows; nil: nothing. It takes a card that is on its way.
func (a *app) cardView(now time.Time) map[string]any {
	st := &a.tools.item
	a.lookEnter()
	st.mu.Lock()
	if st.card.due && st.card.n == st.seq.Load() && now.Before(st.card.until) { // else the next one is on its way already
		st.card.due, st.card.from = false, now.Add(itemGrace)
		st.card.hold(now)
	}
	card := st.card
	st.mu.Unlock()
	if card.crafts { // goals may have come or gone since the last look
		ways := a.cardWays(card)
		st.mu.Lock()
		if st.card.crafts && st.card.f == card.f {
			st.card.choose(ways)
		}
		st.mu.Unlock()
	}
	a.itemKeys(now)
	st.mu.Lock()
	named, esc := st.named.Load(), st.esc.Load()
	card = st.card
	st.card.told = st.card.told || card.there(now)
	st.mu.Unlock()
	if !card.there(now) {
		return nil
	}
	out := map[string]any{"n": card.n, "price": card.x.in(a.itemLang()), "picks": card.picks, "pick": card.pick, "keys": named, "esc": esc, "why": card.why, "fresh": !card.told, "copies": a.copyCards(), "key": a.cardHasKey()}
	if card.crafts {
		out["craft"] = a.craftView(false)
	} else if card.f != nil {
		out["item"], _ = a.craftItem(card.f, nil)
	}
	if w := card.worn; w != nil {
		out["worn"] = map[string]any{"slot": w.Slot, "kind": w.Kind, "have": w.Have, "of": w.Of}
	}
	return out
}

// cardHasKey: the player has set a key for the card.
func (a *app) cardHasKey() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	keys := a.hotkeysNow()
	return keys["item"] != "" || keys["craft"] != ""
}

// handleItemCard is the question of the card's page. It is answered when there is something new, so a card is there at once
// and the page asks next to nothing while there is none.
func (a *app) handleItemCard(w http.ResponseWriter, r *http.Request) any {
	st := &a.tools.item
	st.pages.Add(1)
	defer st.pages.Add(-1)
	if high, _ := strconv.ParseInt(r.URL.Query().Get("high"), 10, 64); st.high.Swap(high) != high {
		a.bump() // the crew's cards move
	}
	if seen, err := strconv.ParseInt(r.URL.Query().Get("wait"), 10, 64); err == nil {
		for t0 := time.Now(); int64(a.changes.Load()) == seen && r.Context().Err() == nil && time.Since(t0) < cardPoll; {
			if a.tools.craft.front.Load() || a.itemShown(time.Now()) {
				time.Sleep(cardStep)
			} else {
				time.Sleep(cardIdle)
			}
			a.itemKeys(time.Now())
		}
	}
	if r.Context().Err() != nil { // the window has gone: a card on its way waits for the next one
		return nil
	}
	seen := a.changes.Load() // before looking: what changes from here on is new to the page
	card := a.cardView(time.Now())
	a.mu.Lock()
	defer a.mu.Unlock()
	corner, size, opacity, volume := a.set.OverlayLook()
	return map[string]any{"seen": seen, "card": card, "shut": st.shut.Load(), "lang": a.set.Lang, "corner": corner, "size": size, "opacity": opacity, "volume": volume, "menu": a.menu.Open,
		"ui_sound": !a.set.UISoundOff && !a.set.OverlayMuted, "ui_volume": a.set.ClickVolume()}
}

// cardHigh is how much of the overlay's column the card takes, in the page's pixels: the crew's cards stand beside that.
func (a *app) cardHigh() int64 {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.card.there(time.Now()) && !(st.card.due && st.card.over) {
		return 0
	}
	return st.high.Load()
}

// ── The window ──

// cardLeast: below this size (percent) the card's column is no narrower, for the card has to be read.
const cardLeast = 72

// cardColumns is how many of the overlay's columns the card's window is wide, from that corner: its own place and the one beside
// it, where it stands while a menu is open. In the middle that is on the right, and the window has to stay in the middle.
func cardColumns(corner string) int {
	if strings.HasSuffix(corner, "c") {
		return 3
	}
	return 2
}

// cardWindow starts the card's window if there is none. It stays while the overlay's does: starting one takes a second.
func (a *app) cardWindow() {
	if !a.overlayWanted() || webView2Version() == "" {
		return
	}
	a.mu.Lock()
	on := a.set.Overlay
	a.mu.Unlock()
	t := &a.tools
	t.winMu.Lock()
	defer t.winMu.Unlock()
	if !on || t.wins[cardKind] != nil || time.Since(t.cardFell) < cardAgain {
		return
	}
	began := time.Now()
	cmd, err := a.startChild(cardKind, "http://"+a.host+"/card.html#"+a.secret)
	if err != nil {
		log.Printf("item card: %v", err)
		return
	}
	if t.wins == nil {
		t.wins = map[string]*exec.Cmd{}
	}
	t.wins[cardKind] = cmd
	go func() {
		err := cmd.Wait()
		perfNote(cmd.Process.Pid, "")
		a.cardEnded(cmd, began, err)
	}()
}

// cardEnded: the card's window is gone, by itself or stopped. Without one there is no card to see, so its keys go back.
func (a *app) cardEnded(cmd *exec.Cmd, began time.Time, err error) {
	t := &a.tools
	t.winMu.Lock()
	if t.wins[cardKind] == cmd { // by itself: the next card starts another one
		log.Printf("item card ended: %v", err)
		delete(t.wins, cardKind)
		if time.Since(began) < 5*time.Second {
			t.cardFell = time.Now()
		}
	}
	none := t.wins[cardKind] == nil && !t.cardAnew
	t.winMu.Unlock()
	if none {
		a.tools.item.high.Store(0) // the crew's cards need not stand aside
	}
	if none && a.itemHas() { // one that is still on its way waits for the next window; the pinned one is back with it (netStep)
		a.itemDone()
	}
}

// overlayAnew makes the overlay's window again for another side, size or way of drawing, and the card's as well. A card that
// is there comes back in the new one.
func (a *app) overlayAnew() {
	a.stopOverlay()
	t := &a.tools
	t.winMu.Lock()
	runs := t.wins[cardKind] != nil
	t.cardAnew = runs
	t.winMu.Unlock()
	if !runs {
		return
	}
	a.windowStop(cardKind)
	a.cardWindow()
	t.winMu.Lock()
	t.cardAnew = false
	none := t.wins[cardKind] == nil
	t.winMu.Unlock()
	if none && a.itemHas() { // it did not start: nobody sees the card
		a.itemDone()
	}
}

// awaitCard gives the card's window the moment it needs to come.
func (a *app) awaitCard() {
	a.cardWindow()
	for t0 := time.Now(); a.tools.item.pages.Load() == 0 && time.Since(t0) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
		if !a.windowRuns(cardKind) {
			return // there is none to wait for
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.set.CardUsed { // from now on the window comes with the game (cardSoon)
		a.set.CardUsed = true
		a.save()
	}
}

// cardSoon has the window ready before the first copy, for a player who has used the card before.
func (a *app) cardSoon() {
	a.mu.Lock()
	used := a.set.CardUsed
	a.mu.Unlock()
	if used && a.copyCards() {
		a.cardWindow()
	}
}

func (a *app) windowRuns(kind string) bool {
	a.tools.winMu.Lock()
	defer a.tools.winMu.Unlock()
	return a.tools.wins[kind] != nil
}

// windowStop ends a window that lies over the game.
func (a *app) windowStop(kind string) {
	t := &a.tools
	t.winMu.Lock()
	cmd := t.wins[kind]
	delete(t.wins, kind)
	t.winMu.Unlock()
	if cmd != nil {
		cmd.Process.Kill()
	}
}

// cardsClose takes card and plan away: the overlay goes.
func (a *app) cardsClose() {
	a.itemDone()
	a.planShut()
}

// hasWebView: without one there is no card to see.
func hasWebView() bool { return runtime.GOOS != "windows" || webView2Version() != "" }
