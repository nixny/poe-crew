package main

// How did the price of a checked item move in the last days? poe2scout.com keeps the average of each day, for what the
// currency exchange trades and for unique items, seven days back. The app asks for the whole kind the item belongs to
// ("runes", "armour"), at most once an hour, and looks the item up itself. A single hour of the exchange would do for the
// price, not for this: with little trade two hours in a row easily differ as much as two days.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	trendDaysMax  = 14 // days shown at most, whatever the source sends
	trendDaysMin  = 3  // fewer days with a price are no trend
	trendPagesMax = 4
)

// trendWait is how long the answer waits for the trend; it comes without it then (a variable for the tests).
var trendWait = 3 * time.Second

// priceTrend is a price over the last days.
type priceTrend struct {
	Points []*float64 `json:"points"` // one per day, the oldest first; null: no price that day
	From   int64      `json:"from"`   // the day of the first point, unix
	Change float64    `json:"change"` // the last against the first: 0.1 = 10 % more
	// In is what it is measured in: divine orbs ("div"), as the exalted orb itself loses worth over a league and every
	// price would seem to rise; the divine orb itself in exalted orbs ("ex").
	In string `json:"in"`
}

// trendOf says where an answer's item is found: its kind at poe2scout and its key there.
type trendOf struct {
	unique bool
	kind   string // "" for the exchange: looked up by the id
	key    string
}

type dayPrice struct {
	Day   int64 // unix, midnight UTC
	Ex    float64
	Units float64
}

type trendCache struct {
	mu   sync.Mutex
	kind map[string]*trendKind // by league and kind
}

type trendKind struct {
	at     time.Time
	failed bool
	items  map[string][]dayPrice
}

func uniqueKey(name, base string) string { return strings.ToLower(name + "|" + base) }

// dayPrices returns the daily prices of all items of a kind; nil if they cannot be had.
func (a *app) dayPrices(league, kind string, unique bool, now time.Time) map[string][]dayPrice {
	path := "Currencies"
	if unique {
		path = "Uniques"
	}
	t := &a.tools.trend
	t.mu.Lock()
	defer t.mu.Unlock()
	id := league + "|" + path + "|" + kind
	old := t.kind[id]
	if old != nil && (now.Sub(old.at) < time.Minute || !old.failed && now.Sub(old.at) < time.Hour) {
		return old.items
	}
	items, err := fetchDayPrices(league, path, kind)
	if err != nil {
		log.Printf("price trend: %v", err)
		if old != nil {
			items = old.items
		}
	}
	if t.kind == nil || len(t.kind) > 40 { // another league, again and again: not kept for ever
		t.kind = map[string]*trendKind{}
	}
	t.kind[id] = &trendKind{at: now, failed: err != nil, items: items}
	return items
}

func fetchDayPrices(league, path, kind string) (map[string][]dayPrice, error) {
	c := countedClient("other", 10*time.Second)
	defer c.CloseIdleConnections()
	out := map[string][]dayPrice{}
	for page, pages := 1, 1; page <= min(pages, trendPagesMax); page++ {
		var in struct {
			Pages int
			Items []struct {
				BaseItemTypeId string
				Name, Type     string
				PriceLogs      []*struct {
					Price    float64
					Time     string
					Quantity float64
				}
			}
		}
		q := url.Values{"category": {kind}, "perPage": {"250"}, "page": {strconv.Itoa(page)}}
		r, err := c.Get(scoutURL + "poe2/Leagues/" + url.PathEscape(league) + "/" + path + "/ByCategory?" + q.Encode())
		if err != nil {
			return nil, err
		}
		if r.StatusCode != http.StatusOK {
			err = fmt.Errorf("poe2scout: %s", r.Status)
		} else {
			err = json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&in)
		}
		r.Body.Close()
		if err != nil {
			return nil, err
		}
		pages = in.Pages
		for _, x := range in.Items {
			key := x.BaseItemTypeId
			if path == "Uniques" {
				key = uniqueKey(x.Name, x.Type)
			}
			for _, p := range x.PriceLogs {
				if p == nil || !(p.Price > 0) || len(p.Time) < 10 {
					continue
				}
				if day, err := time.Parse(time.DateOnly, p.Time[:10]); err == nil {
					out[key] = append(out[key], dayPrice{day.Unix(), p.Price, p.Quantity})
				}
			}
		}
	}
	return out, nil
}

const daySeconds = 24 * 3600

// makeTrend puts an item's days in a row. div are the divine orb's days: the measure, nil for the divine orb itself.
// Days with fewer than units traded do not count. nil: too few days, or none of late.
func makeTrend(days, div []dayPrice, units float64, now time.Time) *priceTrend {
	today := now.Unix() / daySeconds
	var at [trendDaysMax]float64 // 0 is today
	rate := map[int64]float64{}
	for _, d := range div {
		rate[d.Day] = d.Ex
	}
	first, last, n := -1, -1, 0
	for _, d := range days {
		ago, v := today-d.Day/daySeconds, d.Ex
		if ago < 0 || ago >= trendDaysMax || d.Units < units {
			continue
		}
		if div != nil {
			if rate[d.Day] <= 0 {
				continue
			}
			v /= rate[d.Day]
		}
		if at[ago] == 0 {
			n++
		}
		at[ago] = v
		first = max(first, int(ago))
		if last < 0 || int(ago) < last {
			last = int(ago)
		}
	}
	if n < trendDaysMin || last > 1 {
		return nil
	}
	t := &priceTrend{In: "div", From: (today - int64(first)) * daySeconds, Change: at[last]/at[first] - 1}
	if div == nil {
		t.In = "ex"
	}
	if math.IsInf(t.Change, 0) || math.IsNaN(t.Change) {
		return nil
	}
	for ago := first; ago >= last; ago-- {
		var p *float64
		if at[ago] > 0 {
			p = &at[ago]
		}
		t.Points = append(t.Points, p)
	}
	return t
}

// trend looks up how the answer's price moved; nil if that is not known.
func (a *app) trend(league string, of trendOf, now time.Time) *priceTrend {
	if of.key == "" {
		return nil
	}
	kind := of.kind
	if !of.unique {
		if _, _, err := a.uniques(league, now); err != nil {
			return nil
		}
		a.tools.uniq.mu.Lock()
		kind = a.tools.uniq.kind[of.key]
		a.tools.uniq.mu.Unlock()
	}
	if kind == "" {
		return nil
	}
	days := a.dayPrices(league, kind, of.unique, now)[of.key]
	if len(days) < trendDaysMin {
		return nil
	}
	units := 0.0
	if !of.unique { // a unique item is rarely offered ten times a day
		units = thinUnits
	}
	if of.key == idDivine {
		return makeTrend(days, nil, units, now)
	}
	div := a.dayPrices(league, "currency", false, now)[idDivine]
	if len(div) == 0 {
		return nil
	}
	return makeTrend(days, div, units, now)
}

// withTrend adds the trend to an answer. If that takes too long, the answer goes without it, and late brings it.
func (a *app) withTrend(out *itemAnswer, now time.Time) (late <-chan *priceTrend) {
	if out.of.key == "" {
		return nil
	}
	done := make(chan *priceTrend, 1)
	league, of := out.League, out.of
	go func() { done <- a.trend(league, of, now) }()
	select {
	case out.Trend = <-done:
		return nil
	case <-time.After(trendWait):
		return done
	}
}
