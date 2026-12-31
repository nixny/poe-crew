package main

// What is the copied item worth? The player copies an item in the game (Ctrl+C over it, the game's own function), and the
// app answers with a card in the overlay and in the window "Check an item": by itself (itemcopy.go), or for its key. It
// reads the clipboard once for each, and it never presses a key in the game.
//
//   - What the currency exchange trades is priced from there (prices.go).
//   - Unique items: the average poe2scout.com works out from the offers on the trade site. The app fetches its whole
//     list for a league and looks the item up itself, so nobody is told what was copied.
//     (Its picture is another matter: the first time it comes from GitHub, buildart.go.)
//   - How a price moved in the last days: trend.go.
//   - Anything else depends on its modifiers: for that there is the official trade site, opened in the browser. The
//     link holds the search for its offers (tradeURL); the app itself asks the site nothing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"poecrew/app/craft"
)

const itemTextMax = 16 << 10 // an item's text has about 1 KB

// gameItem is what the text of a copied item says.
type gameItem struct {
	Class  string
	Rarity string // normal, magic, rare, unique, gem, currency; "" = not known
	Name   string // the line with the name
	Base   string // the line under it: rare and unique items
	Stack  int
}

var rarities = map[string]string{
	"normal": "normal", "magic": "magic", "rare": "rare", "unique": "unique", "gem": "gem", "currency": "currency",
	"magisch": "magic", "selten": "rare", "einzigartig": "unique", "gemme": "gem", "währung": "currency",
}

var stackWords = []string{"Stack Size: ", "Stapelgröße: "}

const itemRule = "--------"

// parseItem reads the text the game puts into the clipboard, from an English or a German client.
func parseItem(text string) (*gameItem, bool) {
	var lines []string
	for l := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	it := &gameItem{}
	i := 0
	for ; i < len(lines) && it.Rarity == ""; i++ { // the name comes right after it and may hold a ": " of its own
		k, v, _ := strings.Cut(lines[i], ": ")
		switch k {
		case "Item Class", "Gegenstandsklasse":
			it.Class = v
		case "Rarity", "Seltenheit":
			it.Rarity = rarities[strings.ToLower(v)]
			if it.Rarity == "" {
				it.Rarity = "other"
			}
		default:
			return nil, false
		}
	}
	if it.Rarity == "" {
		return nil, false
	}
	// "You cannot use this item. Its stats will be ignored" stands in a part of its own before the name.
	var name []string
	for ; i < len(lines) && lines[i] != itemRule; i++ {
		name = append(name, lines[i])
	}
	if len(name) > 0 && strings.HasSuffix(name[0], ".") || len(name) == 1 && strings.Contains(name[0], ". ") {
		name = nil
	}
	if len(name) == 0 {
		for i++; i < len(lines) && lines[i] != itemRule; i++ {
			name = append(name, lines[i])
		}
	}
	if len(name) == 0 || utf8.RuneCountInString(name[0]) > 120 {
		return nil, false
	}
	it.Name = name[0]
	if len(name) > 1 {
		it.Base = name[1]
	}
	it.Stack = 1
	for _, l := range lines[i:] {
		for _, w := range stackWords {
			if v, ok := strings.CutPrefix(l, w); ok {
				v, _, _ = strings.Cut(v, "/")
				if n, err := strconv.Atoi(digitsOf(v)); err == nil && n > 0 {
					it.Stack = n
				}
			}
		}
	}
	return it, true
}

// digitsOf drops what groups the thousands ("1,234", "1.234").
func digitsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// itemAnswer is what the app found out, for the card and the window.
type itemAnswer struct {
	// How: exchange, unique; none (nobody traded it, or no price is known), rare (its modifiers decide), hidden (not
	// identified), empty (no item in the clipboard), unnamed (no item has the
	// typed name), offline (the source did not answer).
	How    string  `json:"how"`
	Name   string  `json:"name,omitempty"`
	Base   string  `json:"base,omitempty"`
	Rarity string  `json:"rarity,omitempty"`
	Pic    string  `json:"pic,omitempty"`
	Stack  int     `json:"stack,omitempty"`
	Ex     float64 `json:"ex,omitempty"` // one piece, in exalted orbs
	Div    float64 `json:"div,omitempty"`
	Chaos  float64 `json:"chaos,omitempty"` // what one divine and one chaos orb are worth in exalted orbs
	Thin   bool    `json:"thin,omitempty"`
	League string  `json:"league,omitempty"`
	Hour   int64   `json:"hour,omitempty"` // the exchange: which hour; else when the price was fetched
	At     int64   `json:"at,omitempty"`   // when it was checked
	Old    bool    `json:"old,omitempty"`  // the newest prices could not be had: these are from hours or days ago

	Trend  *priceTrend `json:"trend,omitempty"`  // the last days (trend.go)
	Offers bool        `json:"offers,omitempty"` // the trade site can be opened with the search for it
	White  bool        `json:"white,omitempty"`  // how is rare, but it has no modifiers yet
	sold   soldItem    // that search
	unique bool        // identified
	Craft  bool        `json:"craft,omitempty"` // the crafting helper can take it on
	text   string      // as it was copied, for that
	of     trendOf
	n      *gameName // which one it is, if that is certain
}

// in is the answer with the item's name in a language: another one may be chosen than the game's
// (itemlang.go), also since the check. The base type is only known as it was copied, so it does not go along.
func (x *itemAnswer) in(lang string) *itemAnswer {
	if x == nil || x.n == nil || x.n.in(lang) == x.Name {
		return x
	}
	c := *x
	c.Name, c.Base = x.n.in(lang), ""
	return &c
}

type itemState struct {
	// The card of a copied item (itemcopy.go, itemcard.go).
	reading atomic.Bool  // the clipboard is being read
	enterAt atomic.Int64 // when Enter was pressed last (UnixNano)
	busy    atomic.Bool  // a key is being answered
	named   atomic.Bool  // it names its keys
	held    atomic.Bool  // and has them
	choice  atomic.Bool  // there is more than one way on: ↑ ↓ are among them
	modsAt  atomic.Int64 // when Ctrl or Shift was seen last
	clickAt atomic.Int64 // when a mouse button was pressed last
	ownAt   atomic.Int64 // when Crew got one of the menu keys last
	esc     atomic.Bool  // Esc is the card's: as long as it names its keys, and one that stays as long as it can be seen
	high    atomic.Int64 // how much of the overlay's column it takes (cardHigh)
	pages   atomic.Int64 // questions of the card's page that wait for an answer: its window runs
	shut    atomic.Int64 // goes up when a key of the player's took a card away
	seq     atomic.Int64 // goes up with every item a card was asked for, and when a card is taken away
	copied  atomic.Int64 // the clipboard's count (copyCount) of the item it was asked for last

	reply      time.Time // a press with Ctrl or Shift that may have opened the chat, and copyCount before it; mu guards them
	replyCount int64
	count      int64 // copyCount at the last look (lookEnter)

	twice    time.Time // the last time the same text was copied again right away; mu guards it
	lastN    int64     // the copy answered last, its text and when; mu guards them
	lastText string
	lastAt   time.Time
	card     itemCard
	under    itemCard // the pinned one, while another item is looked at

	mu   sync.Mutex
	last *itemAnswer
	n    int // checks begun
	of   int // the check last belongs to
}

// ── Unique items ──

// scoutURL is poe2scout's address (a variable for the tests).
var scoutURL = "https://api.poe2scout.com/"

type uniqueCache struct {
	mu     sync.Mutex
	league string
	at     time.Time
	price  map[string]uniquePrice // by the English name in lower case
	kind   map[string]string      // what the exchange trades: id → its kind at poe2scout (trend.go)
	tried  time.Time              // the last question that failed, and for which league
	failed string
	have   atomic.Pointer[uniquesHad]
}

// uniquesHad is one list of the unique items' prices, to be read while a newer one is fetched.
type uniquesHad struct {
	league string
	price  map[string]uniquePrice
	at     time.Time
	err    error
}

type uniquePrice struct {
	Ex   float64
	Base string // the item's base type, in English
	Kind string // "armour", "weapon", …
}

var errScout = errors.New("poe2scout does not answer")

// uniquesSoon is uniques for who does not want to wait; the list may be an old one.
func (a *app) uniquesSoon(league string, now time.Time) (map[string]uniquePrice, time.Time, error) {
	old := a.tools.uniq.have.Load()
	if old != nil && old.league != league {
		old = nil
	}
	x := soon(old, func() *uniquesHad {
		price, at, err := a.uniques(league, now)
		return &uniquesHad{league, price, at, err}
	})
	return x.price, x.at, x.err
}

// uniques returns the unique items' prices of a league, fetched at most once an hour.
func (a *app) uniques(league string, now time.Time) (map[string]uniquePrice, time.Time, error) {
	u := &a.tools.uniq
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.league == league && u.price != nil && now.Sub(u.at) < time.Hour {
		return u.price, u.at, nil
	}
	var price map[string]uniquePrice
	var kind map[string]string
	err := errScout
	if u.failed != league || now.Sub(u.tried) >= time.Minute {
		if price, kind, err = fetchUniques(league); err != nil {
			log.Printf("unique prices: %v", err)
			u.failed, u.tried = league, now
		}
	}
	if err != nil {
		if u.league == league && u.price != nil { // an older list says more than none
			return u.price, u.at, nil
		}
		return nil, time.Time{}, errScout
	}
	u.league, u.at, u.price, u.kind, u.failed = league, now, price, kind, ""
	u.have.Store(&uniquesHad{league: league, price: price, at: now})
	return price, now, nil
}

func fetchUniques(league string) (map[string]uniquePrice, map[string]string, error) {
	c := countedClient("other", 30*time.Second)
	defer c.CloseIdleConnections()
	r, err := toolGet(c, scoutURL+"poe2/Leagues/"+url.PathEscape(league)+"/Items")
	if err != nil {
		return nil, nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("poe2scout: %s", r.Status)
	}
	var in []struct {
		Name  *string
		Type  string
		Base  any     `json:"BaseItemTypeId"`
		Price float64 `json:"CurrentPrice"`
		Kind  string  `json:"CategoryApiId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&in); err != nil {
		return nil, nil, err
	}
	out, kind := map[string]uniquePrice{}, map[string]string{}
	for _, x := range in {
		if id, ok := x.Base.(string); ok && id != "" {
			kind[id] = x.Kind
		}
		if x.Name != nil && x.Base == nil && x.Price > 0 {
			out[strings.ToLower(*x.Name)] = uniquePrice{x.Price, x.Type, x.Kind}
		}
	}
	return out, kind, nil
}

// ── The check ──

// priceItem works out what an item is worth.
func (a *app) priceItem(it *gameItem, now time.Time) *itemAnswer {
	out := &itemAnswer{Name: it.Name, Base: it.Base, Rarity: it.Rarity, Stack: it.Stack, At: now.Unix(), unique: it.Rarity == "unique" && it.Base != ""}
	d, before := a.pricesSoon(now)
	if d == nil {
		out.How = "offline"
		return out
	}
	l := a.priceLeague(d)
	var old *leaguePrices
	if before != nil {
		old = before.league(l.Name)
	}
	out.League, out.Div, out.Chaos, out.Hour = l.Name, l.Div, l.Chaos, d.Hour
	out.Old = now.Sub(time.Unix(d.Hour, 0)) > 3*time.Hour // the newest file is for the hour before this one
	if it.Rarity == "unique" {
		if it.Base == "" { // only its base type stands there until it is identified
			out.How = "hidden"
			return out
		}
		prices, at, err := a.uniquesSoon(l.Name, now)
		if err != nil {
			out.How = "offline"
			return out
		}
		out.How, out.Hour, out.Old = "none", at.Unix(), out.Old || now.Sub(at) > 2*time.Hour
		name := strings.ToLower(it.Name)
		names := gameNames().unique[name]
		if len(names) == 0 { // newer than this app's list: only its English name says something
			names = []*gameName{{En: it.Name}}
		}
		if len(names) == 1 && names[0].De != "" {
			out.Pic, out.n = names[0].Pic, names[0]
		}
		for _, n := range names {
			p, ok := prices[strings.ToLower(n.En)]
			// Some share a name, on another base or only in German: then the base has to be the right one, and no
			// price is better than that of another item.
			if ok && (len(names) == 1 || gameNames().sameBase(it.Base, p.Base)) {
				out.How, out.Ex, out.Pic = "unique", p.Ex, n.Pic
				if n.De != "" {
					out.n = n
				}
				out.of = trendOf{unique: true, kind: p.Kind, key: uniqueKey(n.En, p.Base)}
				out.sold, out.Offers = soldItem{name: n.En, base: p.Base}, p.Base != ""
				break
			}
		}
		return out
	}
	// The exchange trades by the item's type, whatever the text calls its rarity.
	known := gameNames().name[strings.ToLower(it.Name)]
	if len(known) > 0 {
		out.Pic = known[0].Pic
	}
	if len(known) == 1 {
		out.n = known[0]
	}
	for _, n := range known {
		if p, ok := l.Items[n.ID]; ok {
			_, wild := l.sinceYesterday(old, n.ID)
			out.How, out.Ex, out.Thin = "exchange", p.Ex, p.Units < thinUnits || wild
			out.of, out.Pic, out.n = trendOf{key: n.ID}, n.Pic, n
			return out
		}
	}
	out.How = "none"
	if len(known) == 0 && (it.Rarity == "normal" || it.Rarity == "magic" || it.Rarity == "rare") {
		out.How, out.White = "rare", it.Rarity == "normal"
	}
	return out
}

// checkText answers for a copied item's text and keeps the answer for the window.
func (a *app) checkText(text string) *itemAnswer {
	return a.check(func(now time.Time) *itemAnswer { return a.priceText(text, now) })
}

// priceText is what a copied item is worth; nil: that is none.
func (a *app) priceText(text string, now time.Time) *itemAnswer {
	it, ok := parseItem(text)
	if !ok || len(text) > itemTextMax {
		return nil
	}
	x := a.priceItem(it, now)
	if f, err := craft.Read(text); err == nil {
		x.Craft, x.text = true, text
		if x.sold.name == "" && x.sold.base == "" { // no price of its own: what the site has of its kind
			x.sold = soldLike(f)
		}
	}
	return x
}

// soldLike is the search for items like this one: what is fractured on it, and two thirds of its other modifiers. With all of
// them there would hardly ever be an offer.
func soldLike(f *craft.Found) soldItem {
	s := soldItem{base: f.Base.En, rarity: soldRarity[f.Rarity]}
	s.all, s.some = f.Sought()
	s.least = len(s.some) - len(s.some)/3
	if len(s.all)+len(s.some) == 0 && f.Rarity != craft.Rare { // to craft on, its level decides
		s.level = f.Level
	}
	return s
}

// check keeps what price finds out; nil is no item.
func (a *app) check(price func(now time.Time) *itemAnswer) *itemAnswer {
	now, st := time.Now(), &a.tools.item
	st.mu.Lock()
	st.n++
	n := st.n
	st.mu.Unlock()
	out := &itemAnswer{How: "empty", At: now.Unix()}
	var late <-chan *priceTrend
	if x := price(now); x != nil {
		out = x
		late = a.withTrend(out, now)
	}
	st.mu.Lock()
	news := n > st.of // a slow check does not replace the answer to a later one
	if news {
		st.last, st.of = out, n
	}
	st.mu.Unlock()
	if !news {
		return out
	}
	a.bump()
	if late != nil {
		go a.lateTrend(out, late)
	}
	return out
}

// lateTrend puts a trend that took its time into the window's answer, unless something else was checked meanwhile.
func (a *app) lateTrend(out *itemAnswer, late <-chan *priceTrend) {
	t := <-late
	if t == nil {
		return
	}
	c := *out // the card has the old one
	c.Trend = t
	a.tools.item.mu.Lock()
	news := a.tools.item.last == out
	if news {
		a.tools.item.last = &c
	}
	a.tools.item.mu.Unlock()
	if news {
		a.bump()
	}
}

// clipboard is the clipboard's text, read once; a file stands in for it in a test copy.
func clipboard() string {
	if f := os.Getenv("POECREW_DEV_CLIP"); f != "" {
		b, _ := os.ReadFile(f)
		return string(b)
	}
	return clipboardText(itemTextMax)
}

// handleItem is the last answer, for the window.
func (a *app) handleItem(w http.ResponseWriter, r *http.Request) any {
	lang := a.itemLang()
	a.mu.Lock()
	keys, overlay := a.hotkeysNow(), a.set.Overlay && !a.set.OverlayHidden
	a.mu.Unlock()
	auto := a.copyCards()
	a.tools.item.mu.Lock()
	defer a.tools.item.mu.Unlock()
	return map[string]any{"last": a.tools.item.last.in(lang), "key": keys["item"], "overlay": overlay, "auto": auto}
}

// handleItemCheck checks what the player pasted or typed into the window: a copied item's text, or just a name
// (itemfind.go).
func (a *app) handleItemCheck(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		Text string `json:"text"`
		En   string `json:"en"` // the suggestion taken
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4*itemTextMax)).Decode(&in); err != nil {
		return map[string]string{"error": "input.invalid"}
	}
	if _, ok := parseItem(in.Text); ok || strings.Contains(strings.TrimSpace(in.Text), "\n") {
		return map[string]any{"last": a.checkText(in.Text).in(a.itemLang())}
	}
	return map[string]any{"last": a.check(func(now time.Time) *itemAnswer {
		return a.checkTyped(in.Text, in.En, now)
	})}
}

// handleItemTrade opens the official trade site, for the league of the answer on the page and with the search for its
// offers. It fetches nothing for that.
func (a *app) handleItemTrade(w http.ResponseWriter, r *http.Request) any {
	a.tools.item.mu.Lock()
	x := a.tools.item.last
	a.tools.item.mu.Unlock()
	openBrowser(x.trade())
	return map[string]bool{"ok": true}
}

// handleItemCraft gives the item checked last to the crafting helper and shows its window (nixny, 30.12.).
func (a *app) handleItemCraft(w http.ResponseWriter, r *http.Request) any {
	text := ""
	a.tools.item.mu.Lock()
	if x := a.tools.item.last; x != nil {
		text = x.text
	}
	a.tools.item.mu.Unlock()
	f, err := craft.Read(text)
	if err != nil {
		return map[string]string{"error": "craft." + craftError(err)}
	}
	a.craftTake(f, text, nil)
	a.cardFollows()
	a.craftFresh(f)
	a.tools.craft.mu.Lock()
	a.tools.craft.with = time.Now()
	a.tools.craft.mu.Unlock()
	a.craftGoOn(false)
	a.craftAsk()
	a.bump()
	a.openTool("craft")
	return map[string]bool{"ok": true}
}

// soldItem is what the trade site is asked for, in English: a unique item's name and its base type, or what is no unique one,
// by its base type, rarity, the least level and its modifiers.
type soldItem struct {
	name, base, rarity string
	level              int
	all                []craft.Sought // it has to have every one of these
	some               []craft.Sought // and as many of these as least says
	least              int
}

// stats are the modifiers as the site takes them, in groups.
func (s soldItem) stats() (groups []map[string]any) {
	filters := func(in ...craft.Sought) (out []map[string]any) {
		for _, x := range in {
			for _, id := range x.Stats {
				f := map[string]any{"id": id}
				if x.Least > 0 {
					f["value"] = map[string]float64{"min": x.Least}
				}
				out = append(out, f)
			}
		}
		return out
	}
	count := func(n int, in ...craft.Sought) {
		groups = append(groups, map[string]any{"type": "count", "value": map[string]int{"min": n}, "filters": filters(in...)})
	}
	var plain []craft.Sought
	for _, x := range s.all {
		if len(x.Stats) == 1 {
			plain = append(plain, x)
		} else {
			count(1, x)
		}
	}
	if len(plain) > 0 {
		groups = append(groups, map[string]any{"type": "and", "filters": filters(plain...)})
	}
	if s.least > 0 {
		count(s.least, s.some...)
	}
	return groups
}

var soldRarity = map[craft.Rarity]string{craft.Normal: "normal", craft.Magic: "magic", craft.Rare: "rare"}

// tradeURL is the trade site's page of a league. With an item it opens with what can be bought of it at once, the cheapest
// first. Path of Building links to the site in the same way.
func tradeURL(league string, sold soldItem) string {
	u := "https://www.pathofexile.com/trade2/search/poe2"
	if league == "" {
		return u
	}
	u += "/" + url.PathEscape(league)
	if sold.base == "" {
		return u
	}
	query := map[string]any{"status": map[string]string{"option": "securable"}, "type": sold.base}
	if sold.name != "" {
		query["name"] = sold.name
	}
	if sold.rarity != "" {
		only := map[string]any{"rarity": map[string]string{"option": sold.rarity}}
		if sold.level > 0 {
			only["ilvl"] = map[string]int{"min": sold.level}
		}
		query["filters"] = map[string]any{"type_filters": map[string]any{"filters": only}}
	}
	if stats := sold.stats(); stats != nil {
		query["stats"] = stats
	}
	q, _ := json.Marshal(map[string]any{"query": query, "sort": map[string]string{"price": "asc"}})
	return u + "?q=" + strings.ReplaceAll(url.QueryEscape(string(q)), "+", "%20")
}
