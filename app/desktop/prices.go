package main

// Prices of the game's currency exchange. Grinding Gear Games publishes for every hour what was traded
// (https://www.pathofexile.com/developer/docs/reference, "Currency Exchange"): a public file without a sign-in, the
// same for everybody. The app fetches the newest one when a window asks or an item is checked, at most once an hour,
// and the one from a day before for the change. Nothing about the player goes out.
//
// A price is the average over that hour: how much was paid for how many. An item is traded against several currencies;
// all of it counts, in exalted orbs, so a single odd trade does not set the price.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// exchangeURL is the exchange's file of one hour (a variable for the tests).
var exchangeURL = "https://web.poecdn.com/api/currency-exchange/poe2/"

const (
	idExalted = "Metadata/Items/Currency/CurrencyAddModToRare"
	idChaos   = "Metadata/Items/Currency/CurrencyRerollRare"
	idDivine  = "Metadata/Items/Currency/CurrencyModValues"

	digestMax = 64 << 20 // unpacked; about 2 MB today
	thinUnits = 10       // fewer traded in the hour: the price says little
)

// itemPrice is what one piece was worth in an hour, in exalted orbs, and how many changed hands.
type itemPrice struct {
	Ex    float64
	Units float64
}

type leaguePrices struct {
	Name       string
	Markets    int
	Div, Chaos float64 // one divine and one chaos orb in exalted orbs; 0: not known
	Items      map[string]itemPrice
}

// digest is one hour of the exchange.
type digest struct {
	Hour    int64 // its start, unix
	Leagues []*leaguePrices
}

func (d *digest) league(name string) *leaguePrices {
	for _, l := range d.Leagues {
		if l.Name == name {
			return l
		}
	}
	return nil
}

type priceCache struct {
	mu      sync.Mutex // one fetching at a time
	now     *digest
	before  *digest // a day earlier
	tried   time.Time
	err     error
	offline bool                       // the last question got no answer at all
	have    atomic.Pointer[[2]*digest] // now and before, to be read while a fetching is under way
}

// priceWait is how long the key "check the copied item" waits for newer prices while there are older ones: the player
// stands in the game and wants an answer. A variable for the tests.
var priceWait = 3 * time.Second

// soon is what fetch brings, or old (if there is any) when that takes too long; what comes later is for the next time.
func soon[T any](old *T, fetch func() *T) *T {
	if old == nil {
		return fetch()
	}
	got := make(chan *T, 1)
	go func() { got <- fetch() }()
	select {
	case x := <-got:
		return x
	case <-time.After(priceWait):
		return old
	}
}

// pricesSoon is pricesNow for who does not want to wait; the digest may be an old one.
func (a *app) pricesSoon(now time.Time) (d, before *digest) {
	x := soon(a.tools.prices.have.Load(), func() *[2]*digest {
		d, before, _ := a.pricesNow(now)
		return &[2]*digest{d, before}
	})
	return x[0], x[1]
}

type market struct {
	League string             `json:"league"`
	ID     string             `json:"market_id"`
	Volume map[string]float64 `json:"volume_traded"`
}

// parseDigest adds up an hour's markets per league.
func parseDigest(r io.Reader, hour int64) (*digest, error) {
	var in struct {
		Markets []market `json:"markets"`
	}
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return nil, err
	}
	by := map[string][]market{}
	for _, m := range in.Markets {
		if strings.Contains(m.League, "(PL") { // private leagues: a handful of trades among friends
			continue
		}
		by[m.League] = append(by[m.League], m)
	}
	d := &digest{Hour: hour}
	for name, ms := range by {
		d.Leagues = append(d.Leagues, leagueOf(name, ms))
	}
	slices.SortFunc(d.Leagues, func(x, y *leaguePrices) int { // the busiest first: that is the one most play in
		if x.Markets != y.Markets {
			return y.Markets - x.Markets
		}
		return strings.Compare(x.Name, y.Name)
	})
	return d, nil
}

func leagueOf(name string, ms []market) *leaguePrices {
	l := &leaguePrices{Name: name, Markets: len(ms), Items: map[string]itemPrice{}}
	// rate is how many of b were paid for one a.
	rate := func(a, b string) float64 {
		for _, m := range ms {
			if m.ID == a+"|"+b || m.ID == b+"|"+a {
				if m.Volume[a] > 0 && m.Volume[b] > 0 {
					return m.Volume[b] / m.Volume[a]
				}
			}
		}
		return 0
	}
	l.Div, l.Chaos = rate(idDivine, idExalted), rate(idChaos, idExalted)
	perDiv := rate(idDivine, idChaos)
	if l.Div == 0 && l.Chaos > 0 { // no direct trade in that hour: over the third
		l.Div = perDiv * l.Chaos
	}
	if l.Chaos == 0 && l.Div > 0 && perDiv > 0 {
		l.Chaos = l.Div / perDiv
	}
	worth := map[string]float64{idExalted: 1, idDivine: l.Div, idChaos: l.Chaos}
	paid, units := map[string]float64{}, map[string]float64{}
	for _, m := range ms {
		x, y, ok := strings.Cut(m.ID, "|")
		if !ok {
			continue
		}
		_, xRef := worth[x]
		_, yRef := worth[y]
		if xRef == yRef { // both a currency (their rates are above), or neither
			continue
		}
		if xRef {
			x, y = y, x
		}
		if worth[y] == 0 || m.Volume[x] <= 0 || m.Volume[y] <= 0 {
			continue
		}
		paid[x] += m.Volume[y] * worth[y]
		units[x] += m.Volume[x]
	}
	for id, n := range units {
		l.Items[id] = itemPrice{Ex: paid[id] / n, Units: n}
	}
	for _, id := range []string{idExalted, idDivine, idChaos} {
		if worth[id] == 0 {
			continue
		}
		n := 0.0
		for _, m := range ms {
			n += m.Volume[id]
		}
		l.Items[id] = itemPrice{Ex: worth[id], Units: n}
	}
	return l
}

var errNoHour = errors.New("no data for this hour")

func fetchDigest(c *http.Client, hour int64) (*digest, error) {
	r, err := toolGet(c, exchangeURL+strconv.FormatInt(hour, 10))
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNotFound {
		return nil, errNoHour
	}
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("exchange: %s", r.Status)
	}
	d, err := parseDigest(io.LimitReader(r.Body, digestMax), hour)
	if err == nil && len(d.Leagues) == 0 {
		err = errNoHour
	}
	return d, err
}

// pricesNow returns the newest hour and the one a day before it (nil if that could not be had). It fetches only when
// there is a newer hour than the one it has. With an error and a digest the digest is an old one.
func (a *app) pricesNow(now time.Time) (d, before *digest, err error) {
	p := &a.tools.prices
	p.mu.Lock()
	defer p.mu.Unlock()
	last := now.Unix()/3600*3600 - 3600 // the running hour has no file yet
	pause := time.Minute
	if p.now == nil && p.offline { // nothing to show yet: "try again" does try. Not where the server said no
		pause = 5 * time.Second
	}
	if p.now != nil && p.now.Hour >= last || now.Sub(p.tried) < pause {
		return p.now, p.before, p.err
	}
	p.tried = now
	began := time.Now()
	c := countedClient("other", 30*time.Second)
	defer c.CloseIdleConnections()
	for hour := last; hour > last-6*3600; hour -= 3600 { // the newest file comes a little after the hour
		if p.now != nil && p.now.Hour >= hour {
			p.err = nil
			return p.now, p.before, nil
		}
		d, err = fetchDigest(c, hour)
		if !errors.Is(err, errNoHour) {
			break
		}
	}
	var line *url.Error
	p.err, p.offline = err, errors.As(err, &line)
	if err != nil {
		p.tried = now.Add(time.Since(began)) // who waited for this one does not try again at once
		log.Printf("exchange prices: %v", err)
		return p.now, p.before, err
	}
	p.now, p.before = d, nil
	if b, err := fetchDigest(c, d.Hour-24*3600); err == nil {
		p.before = b
	}
	p.have.Store(&[2]*digest{p.now, p.before})
	return p.now, p.before, nil
}

// priceLeague is the league whose prices count: the player's choice while the exchange has it, else the busiest.
func (a *app) priceLeague(d *digest) *leaguePrices {
	a.mu.Lock()
	want := a.set.PriceLeague
	a.mu.Unlock()
	if l := d.league(want); l != nil {
		return l
	}
	if len(d.Leagues) == 0 {
		return nil
	}
	return d.Leagues[0]
}

// toolLang is the language of the tools' own texts, the app's. What comes from the game has its own (itemLang).
func (a *app) toolLang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.set.Lang == "de" {
		return "de"
	}
	return "en"
}

// wildFactor: a price that far from yesterday's comes from a few odd trades (somebody paid 125 divine orbs for a common
// essence, 29.12.), not from the item.
const wildFactor = 5

// sinceYesterday is how much an item's price changed, measured in divine orbs: the exalted orb itself loses worth over a
// league, and every price would seem to rise. nil: not known, or no change to be told. wild: the price now is not to be
// trusted either.
func (l *leaguePrices) sinceYesterday(old *leaguePrices, id string) (change *float64, wild bool) {
	if old == nil || old.Div <= 0 || l.Div <= 0 || old.Items[id].Ex <= 0 || l.Items[id].Ex <= 0 || id == idDivine {
		return nil, false
	}
	x := (l.Items[id].Ex / l.Div) / (old.Items[id].Ex / old.Div)
	if x > wildFactor || x < 1/float64(wildFactor) {
		return nil, l.Items[id].Units < 100*thinUnits
	}
	x--
	return &x, false
}

type priceRow struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Pic    string   `json:"pic,omitempty"`
	Cat    string   `json:"cat"`
	Ex     float64  `json:"ex"`
	Units  float64  `json:"units"`
	Thin   bool     `json:"thin,omitempty"`
	Change *float64 `json:"change,omitempty"` // against the same hour a day before, in divine orbs: 0.1 = 10 % more
}

// handlePrices is what the price window shows; ?league= also keeps the choice.
func (a *app) handlePrices(w http.ResponseWriter, r *http.Request) any {
	d, before, err := a.pricesNow(time.Now())
	if d == nil {
		return map[string]string{"error": "prices.unreachable"}
	}
	if want := r.URL.Query().Get("league"); want != "" && d.league(want) != nil {
		a.mu.Lock()
		if a.set.PriceLeague != want {
			a.set.PriceLeague = want
			a.save()
		}
		a.mu.Unlock()
	}
	l, lang := a.priceLeague(d), a.itemLang()
	var old *leaguePrices
	if before != nil {
		old = before.league(l.Name)
	}
	rows := []priceRow{}
	for id, p := range l.Items {
		n := gameNames().id[id]
		if n == nil { // newer than this app's list: the id says more than nothing
			n = &gameName{Cat: "currency", ID: id, En: id[strings.LastIndex(id, "/")+1:]}
			n.De = n.En
		}
		row := priceRow{ID: id, Name: n.in(lang), Pic: n.Pic, Cat: n.Cat, Ex: p.Ex, Units: p.Units, Thin: p.Units < thinUnits}
		var wild bool
		row.Change, wild = l.sinceYesterday(old, id)
		row.Thin = row.Thin || wild
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(x, y priceRow) int {
		if x.Ex != y.Ex {
			if x.Ex > y.Ex {
				return -1
			}
			return 1
		}
		return strings.Compare(x.ID, y.ID)
	})
	names := []string{}
	for _, l := range d.Leagues {
		names = append(names, l.Name)
	}
	return map[string]any{"hour": d.Hour, "leagues": names, "league": l.Name, "div": l.Div, "chaos": l.Chaos, "items": rows,
		"old": err != nil}
}
