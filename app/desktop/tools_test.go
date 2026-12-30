package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"poecrew/app/core"
)

const (
	testAlch     = "Metadata/Items/Currency/CurrencyUpgradeToRare"
	testJeweller = "Metadata/Items/Currency/CurrencyAddSkillGemSocket5"
	testAnnul    = "Metadata/Items/Currency/CurrencyRemoveMod"
	testDay      = 1_766_966_400 // a full hour
)

func hourFile(rate float64) string {
	m := func(league, a, b string, x, y float64) string {
		return fmt.Sprintf(`{"league":%q,"market_id":"%s|%s","volume_traded":{%q:%f,%q:%f}}`, league, a, b, a, x, b, y)
	}
	return `{"next_change_id":1,"markets":[` + strings.Join([]string{
		m("Main", idChaos, idDivine, 1600, 100),
		m("Main", idExalted, idDivine, 40000, 100),
		m("Main", idExalted, idChaos, 25000, 1000),
		m("Main", testAlch, idExalted, 100, 100*rate),
		m("Main", testAlch, idDivine, 400, 1), // 1 Ex each
		m("Small", idExalted, idDivine, 100, 1),
		m("Mine (PL123)", idExalted, idDivine, 1, 1),
	}, ",") + `]}`
}

func toolServer(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	x, s := exchangeURL, scoutURL
	exchangeURL, scoutURL = srv.URL+"/ex/", srv.URL+"/scout/"
	t.Cleanup(func() { exchangeURL, scoutURL = x, s })
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6*math.Max(1, math.Abs(b)) }

func TestPricesAverageOverAllMarkets(t *testing.T) {
	d, err := parseDigest(strings.NewReader(hourFile(2)), testDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Leagues) != 2 || d.Leagues[0].Name != "Main" || d.league("Mine (PL123)") != nil {
		t.Fatalf("leagues %+v", d.Leagues)
	}
	l := d.league("Main")
	if !near(l.Div, 400) || !near(l.Chaos, 25) {
		t.Errorf("rates %v %v", l.Div, l.Chaos)
	}
	if p := l.Items[testAlch]; !near(p.Ex, (200.0+400)/500) || p.Units != 500 {
		t.Errorf("alchemy %+v", p)
	}
	if p := l.Items[idDivine]; !near(p.Ex, 400) {
		t.Errorf("divine %+v", p)
	}
	// No direct trade of divine for exalted in the hour: over the chaos orb.
	d, _ = parseDigest(strings.NewReader(`{"markets":[{"league":"A","market_id":"`+idChaos+"|"+idDivine+`","volume_traded":{"`+idChaos+`":160,"`+idDivine+`":10}},
		{"league":"A","market_id":"`+idExalted+"|"+idChaos+`","volume_traded":{"`+idExalted+`":50,"`+idChaos+`":2}}]}`), testDay)
	if l := d.Leagues[0]; !near(l.Div, 400) || !near(l.Chaos, 25) {
		t.Errorf("over chaos: %v %v", l.Div, l.Chaos)
	}
}

func TestPricesNewestHourChangeAndOutage(t *testing.T) {
	asked, down := []string{}, false
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, strings.TrimPrefix(r.URL.Path, "/ex/"))
		switch {
		case down:
			w.WriteHeader(500)
		case r.URL.Path == fmt.Sprintf("/ex/%d", testDay-3600): // not there yet
			w.WriteHeader(404)
			io.WriteString(w, `{"markets":[]}`)
		case r.URL.Path == fmt.Sprintf("/ex/%d", testDay-7200-86400):
			io.WriteString(w, hourFile(1))
		default:
			io.WriteString(w, hourFile(2))
		}
	})
	a := testApp(t)
	now := time.Unix(testDay+60, 0)
	d, before, err := a.pricesNow(now)
	if err != nil || d == nil || before == nil || d.Hour != testDay-7200 || len(asked) != 3 {
		t.Fatalf("%+v %v %v, asked %v", d, before, err, asked)
	}
	if a.pricesNow(now.Add(20 * time.Second)); len(asked) != 3 {
		t.Errorf("asked again at once: %v", asked)
	}
	// Nothing newer yet: one question, the old hour stays and is no error.
	if d, _, err := a.pricesNow(now.Add(5 * time.Minute)); err != nil || d.Hour != testDay-7200 || len(asked) != 4 {
		t.Errorf("%v %v", err, asked)
	}
	down = true
	if d, _, err := a.pricesNow(now.Add(2 * time.Hour)); d == nil || err == nil {
		t.Errorf("an outage threw the old prices away: %v %v", d, err)
	}

	a.tools.prices.tried = time.Now() // the page: no question to the outside, and says that they are old
	r := httptest.NewRequest("GET", "/api/prices?league=Small", nil)
	out := a.handlePrices(nil, r).(map[string]any)
	if out["league"] != "Small" || out["old"] != true || a.set.PriceLeague != "Small" {
		t.Errorf("%v", out)
	}
	out = a.handlePrices(nil, httptest.NewRequest("GET", "/api/prices?league=Main", nil)).(map[string]any)
	for _, x := range out["items"].([]priceRow) {
		if x.ID == testAlch && (x.Name != "Orb of Alchemy" || x.Change == nil || !near(*x.Change, 0.2)) {
			t.Errorf("%+v %v", x, *x.Change)
		}
	}
	if _, err := json.Marshal(out); err != nil {
		t.Error(err)
	}
}

const (
	itemEN = "Item Class: Stackable Currency\r\nRarity: Currency\r\nOrb of Alchemy\r\n--------\r\nStack Size: 12/20\r\n--------\r\nUpgrades a normal item to a rare item\r\n"
	itemUQ = "Item Class: Belts\r\nRarity: Unique\r\nHeadhunter\r\nHeavy Belt\r\n--------\r\nItem Level: 80\r\n"
)

func TestParseItem(t *testing.T) {
	for _, c := range []struct {
		text string
		want *gameItem
	}{
		{itemEN, &gameItem{"Stackable Currency", "currency", "Orb of Alchemy", "", 12}},
		{"Gegenstandsklasse: Stapelbare Währung\nSeltenheit: Währung\nSphäre der Alchemie\n--------\nStapelgröße: 1.234/5.000\n", &gameItem{"Stapelbare Währung", "currency", "Sphäre der Alchemie", "", 1234}},
		{itemUQ, &gameItem{"Belts", "unique", "Headhunter", "Heavy Belt", 1}},
		{"Item Class: Rings\nRarity: Rare\nYou cannot use this item. Its stats will be ignored\n--------\nDoom Loop\nRuby Ring\n--------\nItem Level: 5", &gameItem{"Rings", "rare", "Doom Loop", "Ruby Ring", 1}},
		{"Gegenstandsklasse: Ringe\nSeltenheit: Selten\nDu kannst diesen Gegenstand nicht benutzen. Seine Eigenschaften werden ignoriert.\n--------\nUnheil Schlinge\nRubinring\n--------\n", &gameItem{"Ringe", "rare", "Unheil Schlinge", "Rubinring", 1}},
		{"Item Class: Vault Keys\nRarity: Currency\nZarokh's Reliquary Key: Temporalis\n--------\nStack Size: 1/10", &gameItem{"Vault Keys", "currency", "Zarokh's Reliquary Key: Temporalis", "", 1}},
		{"Seltenheit: Währung\nVermächtnis: Mjölner\n--------\nStapelgröße: 1/10", &gameItem{"", "currency", "Vermächtnis: Mjölner", "", 1}},
		{"", nil}, {"hello\nworld", nil}, {"Item Class: Rings", nil}, {"Rarity: Rare\n--------\n", nil}, {"--------\n--------", nil},
		{"Rarity: Rare\n" + strings.Repeat("x", 200), nil},
	} {
		it, ok := parseItem(c.text)
		if ok != (c.want != nil) || ok && *it != *c.want {
			t.Errorf("%q\n got %+v %v\nwant %+v", c.text, it, ok, c.want)
		}
	}
}

func TestItemWorth(t *testing.T) {
	lists := 0
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ex/") {
			io.WriteString(w, hourFile(1))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/ByCategory") { // no trend known: the price stands alone
			w.WriteHeader(500)
			return
		}
		lists++
		if r.URL.Path != "/scout/poe2/Leagues/Main/Items" {
			t.Errorf("asked %s", r.URL.Path)
		}
		io.WriteString(w, `[{"Name":"Headhunter","Type":"Heavy Belt","BaseItemTypeId":null,"CurrentPrice":12000},{"Name":"Astramentis","BaseItemTypeId":null,"CurrentPrice":0},{"Name":"Grand Spectrum","Type":"Ruby","CurrentPrice":2000},{"Name":"Atziri's Disdain","Type":"Gold Circlet","CurrentPrice":1},{"Name":"Atziri's Contempt","Type":"Coiled Spear","CurrentPrice":10},{"Name":null,"BaseItemTypeId":3,"CurrentPrice":5}]`)
	})
	a := testApp(t)
	names := gameNames().unique["headhunter"]
	if len(names) != 1 {
		t.Fatal("no unique item Headhunter in the names")
	}
	uq := names[0]
	for _, c := range []struct {
		text, how string
		ex        float64
		stack     int
	}{
		{itemEN, "exchange", 1, 12},
		{itemUQ, "unique", 12000, 1},
		{"Seltenheit: Einzigartig\n" + uq.De + "\nSchwerer Gürtel\n--------\n", "unique", 12000, 1},
		{"Rarity: Unique\nAstramentis\nStellar Amulet\n--------\n", "none", 0, 1},
		{"Rarity: Unique\nHeavy Belt\n--------\nUnidentified\n", "hidden", 0, 1},
		{"Rarity: Unique\nGrand Spectrum\nRuby\n--------\n", "unique", 2000, 1}, // three items of one name
		{"Rarity: Unique\nGrand Spectrum\nEmerald\n--------\n", "none", 0, 1},
		{"Seltenheit: Einzigartig\nAtziris Verachtung\nGewundener Speer\n--------\n", "none", 0, 1}, // two items in German
		{"Rarity: Unique\nAtziri's Contempt\nCoiled Spear\n--------\n", "unique", 10, 1},
		{"Seltenheit: Einzigartig\nGroßes Spektrum\nRubin\n--------\n", "unique", 2000, 1}, // the base in German
		{"Seltenheit: Einzigartig\nGroßes Spektrum\nSmaragd\n--------\n", "none", 0, 1},
		{"Rarity: Rare\nDoom Loop\nRuby Ring\n--------\n", "rare", 0, 1},
		{"Rarity: Currency\nOrb of Annulment\n--------\n", "none", 0, 1},
		{"my shopping list", "empty", 0, 0},
		{itemEN + strings.Repeat("x", itemTextMax), "empty", 0, 0},
	} {
		x := a.checkText(c.text)
		if x.How != c.how || !near(x.Ex, c.ex) || x.Stack != c.stack {
			t.Errorf("%.60q: %+v", c.text, x)
		}
	}
	if lists != 1 {
		t.Errorf("the list was fetched %d times", lists)
	}
	// An outage: the older list stays, also for the second look within the minute.
	scoutURL = "http://127.0.0.1:9/"
	a.tools.uniq.at = time.Now().Add(-2 * time.Hour)
	for range 2 {
		if x := a.checkText(itemUQ); x.How != "unique" {
			t.Errorf("during an outage: %+v", x)
		}
	}
	if u := tradeURL("A B/C", soldItem{}); u != "https://www.pathofexile.com/trade2/search/poe2/A%20B%2FC" {
		t.Error(u)
	}
	for want, s := range map[string]soldItem{
		`{"query":{"filters":{"type_filters":{"filters":{"rarity":{"option":"rare"}}}},"status":{"option":"securable"},"type":"Ruby Ring"},"sort":{"price":"asc"}}`:                    {base: "Ruby Ring", rarity: "rare"},
		`{"query":{"filters":{"type_filters":{"filters":{"ilvl":{"min":82},"rarity":{"option":"magic"}}}},"status":{"option":"securable"},"type":"Ruby Ring"},"sort":{"price":"asc"}}`: {base: "Ruby Ring", rarity: "magic", level: 82},
	} {
		if u, err := url.Parse(tradeURL("Test", s)); err != nil || u.Query().Get("q") != want {
			t.Errorf("%+v: %s", s, u.Query().Get("q"))
		}
	}
	// The trade site opens with the search for a unique item's offers, by its English names whatever the text's language.
	was, opened := openBrowser, ""
	openBrowser = func(u string) error { opened = u; return nil }
	defer func() { openBrowser = was }()
	for _, c := range []struct{ text, name, base string }{
		{"Seltenheit: Einzigartig\nKopfjäger\nSchwerer Gürtel\n--------\n", "Headhunter", "Heavy Belt"},
		{"Seltenheit: Einzigartig\nGroßes Spektrum\nRubin\n--------\n", "Grand Spectrum", "Ruby"},
		{"Rarity: Unique\nAstramentis\nStellar Amulet\n--------\n", "", ""},
		{"Rarity: Rare\nDoom Loop\nRuby Ring\n--------\n", "", ""},
	} {
		x := a.checkText(c.text)
		a.handleItemTrade(nil, nil)
		u, err := url.Parse(opened)
		if err != nil || strings.ContainsAny(opened, " +\"&") || !strings.HasPrefix(opened, tradeURL(x.League, soldItem{})) {
			t.Fatalf("%s: %v", opened, err)
		}
		var q struct {
			Query struct{ Name, Type string }
			Sort  struct{ Price string }
		}
		json.Unmarshal([]byte(u.Query().Get("q")), &q)
		if q.Query.Name != c.name || q.Query.Type != c.base || x.Offers != (c.name != "") || x.Offers != (q.Sort.Price == "asc") {
			t.Errorf("%.50q: %s", c.text, opened)
		}
	}
}

// A few odd trades: no "+4,522,397 %", and the price says that it is a rough one.
func TestPriceOutlier(t *testing.T) {
	old := &leaguePrices{Div: 400, Items: map[string]itemPrice{"a": {1, 500}, "b": {1, 500}, "c": {1, 500}, idDivine: {400, 9000}}}
	now := &leaguePrices{Div: 200, Items: map[string]itemPrice{"a": {46870, 14}, "b": {1, 500}, "c": {0.05, 5000}, "d": {1, 500}, idDivine: {200, 9000}}}
	for id, want := range map[string]struct{ change, wild bool }{"a": {false, true}, "b": {true, false}, "c": {false, false}, "d": {false, false}, idDivine: {false, false}} {
		if c, wild := now.sinceYesterday(old, id); (c != nil) != want.change || wild != want.wild {
			t.Errorf("%s: %v %v", id, c, wild)
		}
	}
	if c, _ := now.sinceYesterday(old, "b"); !near(*c, 1) {
		t.Errorf("%v", *c)
	}
	if c, wild := now.sinceYesterday(nil, "a"); c != nil || wild {
		t.Error("without yesterday")
	}
}

// A build at the side has a place, windows and settings of its own.
func TestSideBuild(t *testing.T) {
	if appName() != "PoE Crew" || windowClass("tray") != "PoECrew_tray" {
		t.Error("the app's own names changed")
	}
	dir := t.TempDir()
	for _, k := range []string{"HOME", "AppData", "XDG_CONFIG_HOME"} {
		t.Setenv(k, dir)
	}
	usual, err := usualSettings()
	if _, no := os.Stat(usual); err != nil || no == nil {
		t.Fatal("a normal start wrote settings")
	}
	sideName = "Crew Werkzeuge"
	t.Cleanup(func() { sideName = "" })
	p, err := usualSettings()
	if err != nil || filepath.Base(filepath.Dir(p)) != sideName || p == usual || windowClass("tray") == "PoECrew_tray" {
		t.Fatalf("%s %v", p, err)
	}
	set, err := core.LoadSettings(p)
	if err != nil || !set.OverlayMuted || !set.Onboarded || set.Server != "" || set.Solo || set.OverlayCorner != "tl" || defaultHotkeys()["show"] == "Shift+F8" || assetName() != "" || sidePort(47821) == 47821 {
		t.Errorf("%+v %v", set, err)
	}
	a := testApp(t) // the menu's "all to default" keeps it silent and in its corner
	a.menu = overlayMenu{Open: true, Row: slices.Index(menuRows, "defaults")}
	if a.menuKey("enter"); !a.set.OverlayMuted || a.set.OverlayCorner != "tl" {
		t.Errorf("%v %q", a.set.OverlayMuted, a.set.OverlayCorner)
	}
	set.Lang = "en"
	if err := set.Save(p); err != nil {
		t.Fatal(err)
	}
	usualSettings()
	if set, _ := core.LoadSettings(p); set.Lang != "en" {
		t.Error("the second start wrote the settings anew")
	}
}

// How a price moved: from the daily averages, measured in divine orbs.
func TestPriceTrend(t *testing.T) {
	now := time.Now()
	logs := func(units float64, price ...float64) string { // today first; 0: none that day
		out := []string{}
		for i, p := range price {
			if p == 0 {
				out = append(out, "null")
				continue
			}
			out = append(out, fmt.Sprintf(`{"Price":%g,"Time":%q,"Quantity":%g}`, p, now.UTC().AddDate(0, 0, -i).Format("2006-01-02")+"T00:00:00.0000000Z", units))
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	asked := []string{}
	slow := make(chan struct{})
	close(slow)
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ex/") {
			io.WriteString(w, hourFile(1))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/Items") {
			fmt.Fprintf(w, `[{"Name":"Headhunter","Type":"Heavy Belt","CategoryApiId":"accessory","BaseItemTypeId":null,"CurrentPrice":12000},
				{"Name":null,"BaseItemTypeId":%q,"CategoryApiId":"shiny"},{"Name":null,"BaseItemTypeId":%q,"CategoryApiId":"currency"}]`, testAlch, idDivine)
			return
		}
		<-slow
		asked = append(asked, r.URL.Path[strings.LastIndex(r.URL.Path, "Main/")+5:]+" "+r.URL.Query().Get("category")+" "+r.URL.Query().Get("page"))
		switch r.URL.Query().Get("category") + r.URL.Query().Get("page") {
		case "currency1":
			fmt.Fprintf(w, `{"Pages":1,"Items":[{"BaseItemTypeId":%q,"PriceLogs":%s}]}`, idDivine, logs(1e6, 400, 400, 200, 200, 200, 200, 200))
		case "shiny1":
			io.WriteString(w, `{"Pages":2,"Items":[]}`)
		case "shiny2":
			fmt.Fprintf(w, `{"Pages":2,"Items":[{"BaseItemTypeId":%q,"PriceLogs":%s}]}`, testAlch, logs(500, 3, 2, 0, 1, 1, 1, 1))
		case "accessory1":
			fmt.Fprintf(w, `{"Pages":1,"Items":[{"Name":"Headhunter","Type":"Heavy Belt","PriceLogs":%s}]}`, logs(3, 10000, 0, 0, 0, 10000, 10000, 0))
		}
	})
	a := testApp(t)
	x := a.checkText(itemEN)
	if x.Trend == nil || len(x.Trend.Points) != 7 || x.Trend.Points[4] != nil || !near(*x.Trend.Points[0], 1.0/200) || !near(x.Trend.Change, 0.5) || x.Trend.In != "div" {
		t.Fatalf("%+v", x.Trend) // in exalted orbs three times as much, but they are worth half
	}
	if day := time.Unix(x.Trend.From, 0).UTC().Format(time.DateOnly); day != now.UTC().AddDate(0, 0, -6).Format(time.DateOnly) {
		t.Errorf("from %s", day)
	}
	if x := a.checkText(itemUQ); x.Trend == nil || len(x.Trend.Points) != 6 || !near(x.Trend.Change, -0.5) {
		t.Errorf("unique: %+v", x.Trend)
	}
	if x := a.checkText("Rarity: Currency\nDivine Orb\n--------\n"); x.Trend == nil || x.Trend.In != "ex" || !near(x.Trend.Change, 1) {
		t.Errorf("divine orb: %+v", x.Trend)
	}
	if want := []string{"Currencies/ByCategory shiny 1", "Currencies/ByCategory shiny 2", "Currencies/ByCategory currency 1", "Uniques/ByCategory accessory 1"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q", asked)
	}
	if b, err := json.Marshal(x); err != nil || !strings.Contains(string(b), `"points":[0.005,`) || !strings.Contains(string(b), "null") {
		t.Errorf("%s %v", b, err)
	}

	// Slow: the answer does not wait, and the window gets the trend later.
	wait := trendWait
	trendWait = 50 * time.Millisecond
	t.Cleanup(func() { trendWait = wait })
	slow = make(chan struct{})
	a.tools.trend.kind = nil
	if x := a.checkText(itemEN); x.How != "exchange" || x.Trend != nil {
		t.Errorf("%+v", x)
	}
	close(slow)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		a.tools.item.mu.Lock()
		x := a.tools.item.last
		a.tools.item.mu.Unlock()
		if x.Trend != nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the trend never came")
		}
	}

	// Something else checked while a slow check still waits: the later answer stays.
	trendWait = 20 * time.Second
	slow = make(chan struct{})
	a.tools.trend.kind = nil
	st, older := &a.tools.item, make(chan *itemAnswer)
	begun := st.n
	go func() { older <- a.checkText(itemEN) }()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		st.mu.Lock()
		n := st.n
		st.mu.Unlock()
		if n > begun {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the check never began")
		}
	}
	a.checkText("Rarity: Rare\nDoom Loop\nRuby Ring\n--------\n")
	close(slow)
	if x := <-older; x.How != "exchange" || x.Trend == nil {
		t.Errorf("the older check: %+v", x)
	}
	if st.last.How != "rare" {
		t.Errorf("the window shows the older answer: %+v", st.last)
	}

	day := func(ago int, ex, units float64) dayPrice {
		return dayPrice{now.Unix()/daySeconds*daySeconds - int64(ago)*daySeconds, ex, units}
	}
	for name, days := range map[string][]dayPrice{
		"two days":  {day(0, 1, 99), day(1, 1, 99)},
		"thin days": {day(0, 1, 99), day(1, 1, 99), day(2, 1, 9)},
		"long ago":  {day(2, 1, 99), day(3, 1, 99), day(4, 1, 99)},
		"tomorrow":  {day(-1, 1, 99), day(0, 1, 99), day(1, 1, 99)},
	} {
		if x := makeTrend(days, nil, thinUnits, now); x != nil {
			t.Errorf("%s: %+v", name, x)
		}
	}
}

// The window's words for a day's price, also in a league whose divine orb has no price this hour.
func TestTrendWords(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	js, err := os.ReadFile("web/worth.js")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "-e", string(js)+`
const div = { trend: { in: 'div' }, div: 400, chaos: 20 }, quiet = { trend: { in: 'div' } }, ex = { trend: { in: 'ex' }, div: 400 };
console.log([trendWorth(2, div, 'en'), trendWorth(0.5, div, 'en'), trendWorth(0.5, quiet, 'de'), trendWorth(380, ex, 'en'),
  signedPct(0.5108, 'de', true), signedPct(-0.0839, 'de', true), signedPct(0.1234, 'en'), signedPct(0.0001, 'en'),
  itemWorth({ ex: 20, div: 400, chaos: 20 }, 2, 'en'), itemWorth({ ex: 400, div: 400, chaos: 20 }, 1, 'en'), itemWorth({ ex: 40, div: 400, chaos: 20 }, 1, 'en')].join('|'));`).CombinedOutput()
	if want := "2 Div|10 Chaos|0,5 Div|380 Ex|+51 %|−8,4 %|+12.3 %|±0 %|40 Ex|400 Ex|2 Chaos"; err != nil || strings.TrimSpace(string(out)) != want {
		t.Errorf("%s %v\nwant %s", out, err, want)
	}
}

func TestItemKeyReadsOnceAndAnswersAsACard(t *testing.T) {
	twice := make(chan struct{})
	toolServer(t, func(w http.ResponseWriter, r *http.Request) { <-twice; io.WriteString(w, hourFile(1)) })
	clip := filepath.Join(t.TempDir(), "clip.txt")
	t.Setenv("POECREW_DEV_CLIP", clip)
	os.WriteFile(clip, []byte(itemEN), 0o600)
	a := testApp(t)
	a.set.Overlay = true
	aWindow(t, a, cardKind)
	a.tools.item.pages.Store(1)
	a.tools.craft.front.Store(true)
	a.hotkey(hotkeyItemID)
	a.hotkey(hotkeyItemID) // pressed again while it looks: one answer
	close(twice)
	c := nextCard(t, a)
	if x := a.tools.item.last; x == nil || x.How != "exchange" || x.Stack != 12 {
		t.Errorf("%+v", x)
	}
	if c["price"].(*itemAnswer).How != "exchange" {
		t.Errorf("card %+v", c)
	}
}

const testBuild = `{"name":"Bow <run>: one?","author":"nixny","link":"https://example.org/b","ascendancy":"Ranger1",
"description":"<b>{Fast <red>{and} loud}","passives":["a1",{"id":"a2","weapon_set":1,"additional_text":"<rgb(1, 2, 3)>{take} first"}],
"skills":[{"id":"Metadata/Items/Gems/SkillGemLightningArrow","level_interval":[1,100],"support_skills":["Metadata/Items/Gems/Nope",{"id":"x/Some","level_interval":[5,20]}]},"y/Other"],
"inventory_slots":[{"inventory_id":"Belt1","level_interval":50,"unique_name":"Headhunter"}]}`

func TestBuilds(t *testing.T) {
	docs := gameDocs
	gameDocs = func() string { return "" }
	t.Cleanup(func() { gameDocs = docs })
	a := testApp(t)
	post := func(h func(http.ResponseWriter, *http.Request) any, body any) map[string]any {
		b, _ := json.Marshal(body)
		out, _ := json.Marshal(h(nil, httptest.NewRequest("POST", "/", strings.NewReader(string(b)))))
		m := map[string]any{}
		json.Unmarshal(out, &m)
		return m
	}
	add := func(text string) map[string]any { return post(a.handleBuildImport, map[string]string{"text": text}) }

	r := add(testBuild)
	if r["file"] != "Bow run one.build" {
		t.Fatalf("%v", r)
	}
	dir, game := a.buildDir()
	if game || dir != filepath.Join(filepath.Dir(a.settingsPath), "builds") {
		t.Errorf("folder %s %v", dir, game)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Bow run one.build")); string(b) != testBuild {
		t.Error("the file is not what was given")
	}
	stamp := func() string {
		return a.handleBuilds(nil, httptest.NewRequest("GET", "/", nil)).(map[string]any)["builds"].([]buildRow)[0].Stamp
	}
	was, path := stamp(), filepath.Join(dir, "Bow run one.build")
	os.WriteFile(path, []byte(strings.Replace(testBuild, "Headhunter", "Mageblood", 1)), 0o600)
	if stamp() == was || was == "" { // same counts, other content
		t.Error("a build written anew looks the same")
	}
	os.WriteFile(path, []byte(testBuild), 0o600)
	one := a.handleBuild(nil, httptest.NewRequest("GET", "/?file=Bow+run+one.build", nil)).(map[string]any)
	if lost, ok := one["lost"].(int); !ok || lost > len(one["points"].([]takenPoint)) {
		t.Errorf("lost points: %v", one["lost"])
	}
	var opened []string
	browser := openBrowser
	openBrowser = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openBrowser = browser })
	for _, s := range []string{"mobalytics", "maxroll", "ninja"} {
		post(a.handleBuildSite, map[string]string{"site": s})
	}
	if r := post(a.handleBuildSite, map[string]string{"site": "https://example.org"}); r["error"] == nil || len(opened) != 3 { // only the known ones
		t.Errorf("%v %v", r, opened)
	}
	if one["description"] != "Fast and loud" || one["link"] != "https://example.org/b" {
		t.Errorf("%v", one)
	}
	view, _ := json.Marshal(one)
	for _, want := range []string{`"take first"`, `"levels":"5–20"`, `"levels":"50"`, `"Headhunter"`, `"Other"`, `"Nope"`, `"span":[50,100]`, `"id":"a2","span":[1,100],"set":1`} {
		if !strings.Contains(string(view), want) {
			t.Errorf("%s is not in %s", want, view)
		}
	}
	code := one["code"].(string)
	if r := add(code[:20] + "\n " + code[20:]); r["had"] != 1.0 {
		t.Errorf("the same build again: %v", r)
	}
	if r := add(strings.Replace(testBuild, "a1", "a9", 1)); r["file"] != "Bow run one (2).build" {
		t.Errorf("another one of that name: %v", r)
	}
	os.WriteFile(filepath.Join(dir, "broken.build"), []byte("{"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600)
	rows := a.handleBuilds(nil, httptest.NewRequest("GET", "/", nil)).(map[string]any)["builds"].([]buildRow)
	if len(rows) != 3 || !slices.ContainsFunc(rows, func(b buildRow) bool { return b.Broken && b.Name == "broken" }) {
		t.Errorf("%+v", rows)
	}

	if err := os.WriteFile(filepath.Join(dir, "from the web.build"), []byte(`{"name":"Other","passives":["a1"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := add(`{ "name": "Other", "passives": ["a1"] }`); r["file"] != "from the web.build" || r["had"] != 1.0 {
		t.Errorf("there under another file name: %v", r)
	}
	deep, _ := encodeBuild([]byte(`{"name":"x","y":` + strings.Repeat("[", 5000) + "1" + strings.Repeat(",1", 40000) + strings.Repeat("]", 5000) + `}`))
	if tooDeep([]byte(testBuild)) || tooDeep([]byte(`{"name":"\\\"[[[[[[[[[[[[[[[[[[[["}`)) {
		t.Error("a real build is too deep")
	}
	big, _ := encodeBuild([]byte(`{"name":"` + strings.Repeat("a", 3*buildMax) + `"}`))
	for _, bad := range []string{"", "x", "{}", `{"name":" "}`, `{"name":5}`, `[1]`, buildCode, buildCode + "!!", buildCode + "AAAA", big, deep} {
		if r := add(bad); r["error"] != "build.invalid" {
			t.Errorf("%.40q taken: %v", bad, r)
		}
	}
	for _, bad := range []string{"../settings.json", "../x.build", `..\x.build`, "/etc/x.build", "", "settings.json", "C:x.build"} {
		if _, ok := a.buildPath(bad); ok {
			t.Errorf("%q taken as a file of the folder", bad)
		}
	}
	for in, want := range map[string]string{"con": "Build con", "COM1.x": "Build COM1.x", "...": "Build", " a. ": "a", "../../x": "x", "ü/ß": "üß"} {
		if got := buildFileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if r := post(a.handleBuildDir, map[string]string{"dir": "no/such"}); r["error"] != "build.no_dir" {
		t.Errorf("%v", r)
	}
	other := t.TempDir()
	if r := post(a.handleBuildDir, map[string]string{"dir": other}); r["ok"] != true || a.set.BuildDir != other {
		t.Errorf("%v %s", r, a.set.BuildDir)
	}
	post(a.handleBuildDir, map[string]string{"dir": ""})
	g := t.TempDir()
	gameDocs = func() string { return g }
	if dir, game := a.buildDir(); !game || dir != filepath.Join(g, "BuildPlanner") {
		t.Errorf("the game's folder: %s %v", dir, game)
	}
}

func TestDiscordStatus(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a socket stands in for Discord")
	}
	dir, err := os.MkdirTemp("/tmp", "dc") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if _, err := dialDiscord("1"); err == nil {
		t.Fatal("connected to nothing")
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "discord-ipc-1"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	type frame struct {
		op   uint32
		body map[string]any
	}
	got := make(chan frame, 8)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		say := func(op uint32, s string) {
			h := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, op), uint32(len(s)))
			c.Write(append(h, s...))
		}
		for {
			var h [8]byte
			if _, err := io.ReadFull(c, h[:]); err != nil {
				close(got)
				return
			}
			b := make([]byte, binary.LittleEndian.Uint32(h[4:]))
			io.ReadFull(c, b)
			f := frame{op: binary.LittleEndian.Uint32(h[:4])}
			json.Unmarshal(b, &f.body)
			got <- f
			switch f.op {
			case 0:
				say(1, `{"cmd":"DISPATCH","evt":"READY"}`)
			case 1:
				say(3, `{"p":1}`) // a ping in between
				say(1, `{"cmd":"SET_ACTIVITY","evt":null}`)
			}
		}
	}()
	p, err := dialDiscord("42")
	if err != nil {
		t.Fatal(err)
	}
	if f := <-got; f.op != 0 || f.body["client_id"] != "42" {
		t.Errorf("%+v", f)
	}
	if err := p.set(activity([2]string{"Titan, Level 87", "x"}, time.Unix(100, 0))); err != nil {
		t.Fatal(err)
	}
	f := <-got
	act := f.body["args"].(map[string]any)["activity"].(map[string]any)
	if act["details"] != "Titan, Level 87" || act["state"] != nil || act["timestamps"].(map[string]any)["start"] != 100.0 {
		t.Errorf("%v", act)
	}
	if f := <-got; f.op != 4 {
		t.Errorf("no answer to the ping: %+v", f)
	}
	p.Close()
	if _, open := <-got; open {
		t.Error("still connected")
	}
}

// A skill a build lists twice, for two stretches of levels: only the one that begins is new.
func TestNewOnce(t *testing.T) {
	f := &buildFile{Skills: []buildPart{{ID: "x", Levels: buildLevels{10, 19}}, {ID: "x", Levels: buildLevels{20, 100}}}}
	v := testApp(t).buildView(f)
	markNew(v, f, 10, func(int) *buildFile { return f })
	if s := v["skills"].([]builtPart); s[0].New != 10 || s[1].New != 0 {
		t.Errorf("%+v", s)
	}
}

// What a level brought stays new until something newer comes, skills and gear each on their own (nixny, 30.12.).
func TestNewStays(t *testing.T) {
	f := &buildFile{Skills: []buildPart{{ID: "a", Levels: buildLevels{1, 100}}, {ID: "b", Levels: buildLevels{41, 100}, Supports: []buildPart{{ID: "c", Levels: buildLevels{50, 100}}}}},
		Slots: []buildSlot{{Slot: "Helm1", Text: "x", Levels: buildLevels{1, 44}}, {Slot: "Helm1", Text: "y", Levels: buildLevels{45, 100}}}}
	for level, want := range map[int]string{1: "0 0 0 0 0", 40: "0 0 0 0 0", 41: "0 41 0 0 0", 42: "0 41 0 0 0", 47: "0 41 0 0 45", 50: "0 0 50 0 45", 90: "0 0 50 0 45"} {
		v := testApp(t).buildView(f)
		markNew(v, f, level, func(int) *buildFile { return f })
		s, g := v["skills"].([]builtPart), v["gear"].([]builtPiece)
		if got := fmt.Sprint(s[0].New, s[1].New, s[1].Supports[0].New, g[0].New, g[1].New); got != want {
			t.Errorf("level %d: %s, want %s", level, got, want)
		}
	}
}

// Whoever is in an act before its file expects it: what is new goes by the levels the file names, not by their own level,
// or all of the act would be new again with each one (found by the review, 30.12.).
func TestNewInAnEarlyAct(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.BuildDir, a.set.BuildOpen, a.set.LastAct = true, t.TempDir(), "Act 1 - B.build", 2
	for file, body := range map[string]string{
		"Act 1 - B.build": `{"name":"Act 1 - B","ascendancy":"Titan","skills":["y/One",{"id":"y/Late","level_interval":[30,100]}]}`,
		"Act 2 - B.build": `{"name":"Act 2 - B","ascendancy":"Titan","skills":["y/One","y/Any",{"id":"y/Two","level_interval":[16,100]},{"id":"y/Three","level_interval":[35,100]}]}`,
	} {
		os.WriteFile(filepath.Join(a.set.BuildDir, file), []byte(body), 0o600)
	}
	for _, level := range []int{18, 19, 20, 33} {
		a.set.LastChar = &core.CharSeen{Level: level}
		v := a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what=build", nil)).(map[string]any)
		s := v["skills"].([]builtPart)
		if got := fmt.Sprint(v["act"], s[0].New, s[1].New, s[2].New, s[3].New); got != "2 0 0 16 0" {
			t.Errorf("level %d: %s", level, got)
		}
	}
}

// What an act adds is new from the level the player came to it on, and what they had before is not (code review, 30.12.:
// at level 34 in act 3 the card opened on something from act 1). A way back into an act changes nothing.
func TestNewFromTheActsStart(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.BuildDir, a.set.BuildOpen = true, t.TempDir(), "Act 1 - B.build"
	for file, body := range map[string]string{
		"Act 1 - B.build": `{"name":"Act 1 - B","ascendancy":"Titan","skills":["y/One",{"id":"y/Ten","level_interval":[10,100]}]}`,
		"Act 2 - B.build": `{"name":"Act 2 - B","ascendancy":"Titan","skills":["y/One",{"id":"y/Ten","level_interval":[10,100]},"y/Any"]}`,
	} {
		os.WriteFile(filepath.Join(a.set.BuildDir, file), []byte(body), 0o600)
	}
	enter := func(level int, area string) {
		a.set.LastChar = &core.CharSeen{Level: level}
		a.actSeen(&core.LogEvent{Kind: "area_gen", AreaID: area})
	}
	is := func(level int, want string) {
		t.Helper()
		a.set.LastChar = &core.CharSeen{Level: level}
		v := a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what=build", nil)).(map[string]any)
		s, got := v["skills"].([]builtPart), []int{}
		for _, p := range s {
			got = append(got, p.New)
		}
		if fmt.Sprint(v["act"], got) != want {
			t.Errorf("level %d: act %v, new %v; want %s", level, v["act"], got, want)
		}
	}
	enter(2, "G1_4")
	is(12, "1 [0 10]")
	enter(16, "G2_1")
	is(16, "2 [0 0 16]")
	is(21, "2 [0 0 16]")
	enter(21, "G1_4")
	enter(22, "G2_1")
	is(22, "2 [0 0 16]")
	b, _ := json.Marshal(a.set)
	var kept core.Settings
	if json.Unmarshal(b, &kept); kept.ActFrom[2] != 16 {
		t.Errorf("kept: %v", kept.ActFrom)
	}
	// Where the app finds the player, nobody knows since when they have been there: only what the file dates counts.
	for level, area := range map[int]string{34: "G2_1", 90: "MapSteppe"} {
		a.set.ActFrom, a.set.LastAct = nil, 0
		enter(level, area)
		is(level, "2 [0 10 0]")
		is(level+1, "2 [0 10 0]")
	}
	a.set.ActFrom, a.set.LastAct = nil, 0
	enter(14, "G1_4")
	enter(17, "G2_1")
	is(19, "2 [0 0 17]")
	enter(17, "G1_4")
	enter(18, "G2_1")
	is(19, "2 [0 0 17]")
	a.switchChar(1)
	if a.set.LastAct == 0 && a.set.ActFrom != nil {
		t.Errorf("another character: %v", a.set.ActFrom)
	}
}

// Without a build the overview says so: its key and the app's button open a card with the way to add one, and what
// somebody takes for a build gets an answer that says why it is none (nixny, 29.12.).
func TestNoBuild(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.BuildDir, a.set.MenuFold = true, t.TempDir(), "tree"
	post := func(in map[string]any) map[string]any {
		b, _ := json.Marshal(in)
		out, _ := json.Marshal(a.handleBuildImport(nil, httptest.NewRequest("POST", "/", bytes.NewReader(b))))
		m := map[string]any{}
		json.Unmarshal(out, &m)
		return m
	}
	get := func() string {
		b, _ := json.Marshal(a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what=build", nil)))
		return string(b)
	}
	if a.hotkey(hotkeyGlanceID); !a.menu.Open || !a.menu.None || a.menu.Guide || a.menu.Row != 1 || a.menu.Fold != "" {
		t.Errorf("no build: %+v", a.menu)
	}
	a.menuKey("right") // nothing folds out there
	a.menuKey("up")
	if a.menuKey("enter"); a.menu.Row != 2 || a.menu.Fold != "item" || a.set.MenuFold != "tree" {
		t.Errorf("the item: %+v, kept %q", a.menu, a.set.MenuFold)
	}
	os.WriteFile(filepath.Join(a.set.BuildDir, "bad.build"), []byte("{"), 0o600)
	if got := get(); got != `{"broken":1,"name":"","other":false,"who":"","who_class":""}` || !a.menu.None {
		t.Error(got)
	}
	var pob bytes.Buffer
	z := zlib.NewWriter(&pob)
	io.WriteString(z, "<?xml version=\"1.0\"?>\n<PathOfBuilding2><Build level=\"90\"/></PathOfBuilding2>")
	z.Close()
	for text, want := range map[string]string{
		"https://mobalytics.gg/poe-2/builds/some-build": "build.link", "pobb.in/abcDEF123": "build.link", " https://pobb.in/x \n": "build.link",
		base64.URLEncoding.EncodeToString(pob.Bytes()): "build.pob", "<?xml version=\"1.0\"?><PathOfBuilding2>": "build.pob",
		`{"name":"package","version":"1"}`: "build.nothing", "hello": "build.invalid", `{"passives":["a1"]}`: "build.invalid", "<html>": "build.invalid",
	} {
		for _, look := range []bool{true, false} {
			if r := post(map[string]any{"text": text, "look": look}); r["error"] != want {
				t.Errorf("%.40q: %v, want %s", text, r, want)
			}
		}
	}
	good := `{"name":"Act 1 - Mine","passives":["a1"]}`
	if r := post(map[string]any{"text": good, "look": true}); r["error"] != nil || len(r["builds"].([]any)) != 1 {
		t.Errorf("looked at: %v", r)
	}
	if files, _ := os.ReadDir(a.set.BuildDir); len(files) != 1 || a.hasBuild() {
		t.Errorf("only looked at, but there: %v", files)
	}
	n := a.changes.Load()
	if r := post(map[string]any{"text": good}); r["added"] != 1.0 || a.changes.Load() == n {
		t.Errorf("added: %v", r)
	}
	if get(); a.menu.None || a.menu.Fold != "tree" { // the card is still open: now it shows the build
		t.Errorf("added while it is open: %+v", a.menu)
	}
}

// A package of builds, as mobalytics.gg gives one per act.
// What a stranger wrote into a build stands in the window and over the game: it must not hold either of them up.
func TestBuildFromStranger(t *testing.T) {
	f, err := parseBuild([]byte(`{"name":" Act 1\n - \u2028Mine\u0000 ","author":"` + strings.Repeat("ä", 5000) + `","skills":[{"id":"x","level_interval":[0,900]}]}`))
	if err != nil || f.Name != "Act 1  -  Mine" || len([]rune(f.Author)) != 200 {
		t.Fatalf("name %q, author %d, %v", f.Name, len([]rune(f.Author)), err)
	}
	if s := f.Skills[0].Levels.span(); s != [2]int{1, 100} {
		t.Errorf("levels %v", s)
	}
	if _, err := parseBuild([]byte(`{"name":"\n\u0000"}`)); err == nil {
		t.Error("a build without a name was taken")
	}
	if s := plainText(strings.Repeat("ä\n", 200000)); len(s) > 20000 || !utf8.ValidString(s) {
		t.Errorf("text of %d bytes", len(s))
	}
}

func TestBuildPackage(t *testing.T) {
	a := testApp(t)
	pack := func(files ...string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for i := 0; i < len(files); i += 2 {
			w, err := z.Create(files[i])
			if err != nil {
				t.Fatal(err)
			}
			io.WriteString(w, files[i+1])
		}
		z.Close()
		return b.Bytes()
	}
	add := func(b []byte) map[string]any {
		body, _ := json.Marshal(map[string]any{"zip": b})
		out, _ := json.Marshal(a.handleBuildImport(nil, httptest.NewRequest("POST", "/", bytes.NewReader(body))))
		m := map[string]any{}
		json.Unmarshal(out, &m)
		return m
	}
	a.set.BuildDir = filepath.Join(t.TempDir(), "in", "here")
	acts := pack("Act 1.build", `{"name":"Act 1 - [1.0] X's","passives":["a1"]}`, "../../../Act 2.build", `{"name":"../../Act 2","passives":["a1"]}`, "read me.txt", "hello",
		"__MACOSX/._Act 1.build", "x", "sub/", "", "broken.build", "{", "big.build", `{"name":"big","description":"`+strings.Repeat("a", buildMax)+`"}`)
	if r := add(acts); r["file"] != "Act 1 - [1.0] X's.build" || r["added"] != 2.0 || r["had"] != 0.0 || r["bad"] != 2.0 {
		t.Errorf("%v", r)
	}
	if r := add(acts); r["added"] != 0.0 || r["had"] != 2.0 {
		t.Errorf("again: %v", r)
	}
	var names []string
	filepath.WalkDir(filepath.Dir(filepath.Dir(a.set.BuildDir)), func(path string, d os.DirEntry, err error) error {
		if !d.IsDir() {
			names = append(names, path[len(a.set.BuildDir)+1:])
		}
		return nil
	})
	if !slices.Equal(names, []string{"Act 1 - [1.0] X's.build", "Act 2.build"}) {
		t.Errorf("on the disk: %q", names)
	}
	many := []string{}
	for i := range buildZipMax + 1 {
		many = append(many, fmt.Sprint(i, ".build"), `{"name":"x"}`)
	}
	for want, b := range map[string][]byte{"build.zip_empty": pack("a.txt", "x"), "build.zip_many": pack(many...), "build.invalid": []byte("PK no package")} {
		if r := add(b); r["error"] != want {
			t.Errorf("%s: %v", want, r)
		}
	}
	if s := (buildLevels{5, 100}).String(); s != "5+" {
		t.Error(s)
	}
}

func TestDiscordStatusLines(t *testing.T) {
	a := testApp(t)
	a.set.LastChar = &core.CharSeen{Name: "Old", Class: "Monk", Level: 30} // maybe not the one played now
	say := func(want [2]string, events ...core.LogEvent) {
		t.Helper()
		for _, e := range events {
			a.statusSeen(&e)
		}
		if l := a.statusLines(); l != want {
			t.Errorf("%q, want %q", l, want)
		}
	}
	say([2]string{})
	say([2]string{"", "Clearfell"}, core.LogEvent{Kind: "area_name", Area: "Clearfell"})
	say([2]string{"", "Clearfell"}, core.LogEvent{Kind: "area_name", Area: "(null)"}, core.LogEvent{Kind: "area_name", Area: "Act 3"}, core.LogEvent{Kind: "area_name", Area: "Atlas"})
	fellows.Store("somebodyelse", true)
	t.Cleanup(func() { fellows.Delete("somebodyelse") })
	say([2]string{"", "Clearfell"}, core.LogEvent{Kind: "level", Character: "SomebodyElse", Class: "Witch", Level: 5})
	say([2]string{"Titan, Level 87", "Clearfell"}, core.LogEvent{Kind: "level", Character: "Mine", Class: "Titan", Level: 87})
	say([2]string{}, core.LogEvent{Kind: "login"})
}

// The loop itself: it shows what is played, notices a Discord that went away, comes back, and ends when switched off.
func TestDiscordStatusLoop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a socket stands in for Discord")
	}
	a := testApp(t)
	a.statusConn("none")
	if out := a.handleStatus(nil, httptest.NewRequest("GET", "/", nil)).(map[string]any); out["conn"] != "none" {
		t.Errorf("%v", out)
	}
	a.statusShown([2]string{"a", "b"})
	if a.statusNew([2]string{"a", "b"}) || !a.statusNew([2]string{"a", "c"}) || a.tools.status.conn != "on" {
		t.Errorf("shown: %+v", &a.tools.status.shown)
	}
	a.statusConn("")
	if !a.statusNew([2]string{"a", "b"}) {
		t.Error("after the end of the connection nothing would be sent again")
	}
}

func TestToolWindows(t *testing.T) {
	for _, kind := range []string{"dash", "tool-item", "tool-builds", "tool-prices"} {
		if w, h := winSize(kind); w < 760 || h < 520 || w > 1440 || h > 960 {
			t.Errorf("window %s opens at %d × %d", kind, w, h)
		}
	}
	for _, lang := range []string{"de", "en"} { // the example is one the check understands
		if it, ok := parseItem(itemSample[lang]); !ok || it.Stack != 3 || it.Name == "" {
			t.Errorf("example in %s: %+v", lang, it)
		}
	}
	if toolTitle("tool-prices", "de") != "Börsenpreise" || toolTitle("tool-item", "") != "Check an item" || toolTitle("dash", "de") != "" || toolTitle("tool-", "de") != "" {
		t.Error("titles")
	}
	a := testApp(t)
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool":"nope"}`))
	if out, _ := a.handleToolOpen(nil, r).(map[string]string); out["error"] == "" {
		t.Error("an unknown tool opened")
	}
}

// TestToolsRealData checks the parts against files of the real sources, if they are at hand (POECREW_TEST_DATA).
func TestToolsRealData(t *testing.T) {
	dir := os.Getenv("POECREW_TEST_DATA")
	if dir == "" {
		t.Skip("POECREW_TEST_DATA is not set")
	}
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		file := "ex.json"
		if strings.HasPrefix(r.URL.Path, "/scout/") {
			file = "items.json"
		}
		http.ServeFile(w, r, filepath.Join(dir, file))
	})
	a := testApp(t)
	a.set.Lang = "de"
	out := a.handlePrices(nil, httptest.NewRequest("GET", "/api/prices", nil)).(map[string]any)
	rows := out["items"].([]priceRow)
	t.Logf("%v div %v chaos %v, %d items", out["league"], out["div"], out["chaos"], len(rows))
	for i, x := range rows {
		if gameNames().id[x.ID] == nil {
			t.Errorf("no name for %s", x.ID)
		}
		if i < 12 || i%80 == 0 {
			t.Logf("%-45s %-10s %12.4f %8.0f", x.Name, x.Cat, x.Ex, x.Units)
		}
	}
	u, _, err := a.uniques(out["league"].(string), time.Now())
	t.Logf("%d unique items %v, Headhunter %v", len(u), err, u["headhunter"])
}

// The drawing data is whole: every line of the tree joins two points that are there, and names are found as authors
// write them.
func TestBuildArt(t *testing.T) {
	l := buildArt()
	if len(l.nodes) < 4000 || len(l.edges) < 4000 || len(l.gem) < 1000 {
		t.Fatalf("%d nodes, %d edges, %d gems", len(l.nodes), len(l.edges), len(l.gem))
	}
	for _, e := range l.edges { // an arc's ends are equally far from its centre
		if a, b := l.nodes[e.A], l.nodes[e.B]; e.Arc && math.Abs(math.Hypot(a.X-e.CX, a.Y-e.CY)-math.Hypot(b.X-e.CX, b.Y-e.CY)) > 12 {
			t.Errorf("the arc from %s to %s is off its circle", a.ID, b.ID)
		}
	}
	for text, want := range map[string]string{"Topaz Ring": "Topaz Ring", "any Topaz Ring with life": "Topaz Ring", "Headhunter": "Headhunter", "good boots": "", "": "", "Kopfjäger": "Headhunter",
		"Spaltzunge": "" /* two unique items */, "Verziertes Langschwert": "", "Ornate Longsword": "Ornate Longsword"} {
		got := ""
		if x := l.find(text); x != nil {
			got = x.En
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if l.gem["Metadata/items/Gems/SkillGemStaffUnleash"].Pic == "" || gameNames().id["Metadata/items/Gems/SkillGemStaffUnleash"] == nil {
		t.Error("an id in the other spelling is not found")
	}
	if _, err := parseBuild([]byte(`{"name":"x","inventory_slots":[{}` + strings.Repeat(",{}", 600) + `]}`)); err == nil {
		t.Error("a build with 600 slots was taken")
	}
	tree := l.treeView("Warrior1", "de")
	nodes := tree["nodes"].([][]any)
	own := 0
	for _, n := range nodes {
		if p := n[6].([]int); len(p) != 0 && (len(p) != 3 || p[0]+p[2] > 1127 || p[1]+p[2] > 1606) {
			t.Errorf("%v lies outside the sheet", n)
		}
		if name := n[4].(string); strings.ContainsAny(name, "[|") {
			t.Errorf("raw name in %v", n)
		}
		if does := n[7].(string); strings.Contains(does, "@") || strings.Contains(does, "{") || strings.Contains(does, "[") {
			t.Errorf("raw text in %v", n)
		}
		if n[0] == "oracle_self_sacrificing5_" && !strings.Contains(n[7].(string), "20% verringerte") {
			t.Errorf("%v", n)
		}
		if n[0] == "lightning14" && n[7] != "15% erhöhte Chance auf Schocken" {
			t.Errorf("%v", n)
		}
		if n[5] == true {
			own++
			if math.Hypot(float64(n[1].(int)), float64(n[2].(int))) > 1300 {
				t.Errorf("%v is not in the middle", n)
			}
		}
	}
	if own != 17 {
		t.Errorf("%d points of the ascendancy", own)
	}
	for _, e := range tree["edges"].([][]int) {
		if e[0] >= len(nodes) || e[1] >= len(nodes) {
			t.Fatal("a line leads nowhere")
		}
	}
}

// Only pictures of the list are fetched, each once, and only what is a picture is kept.
func TestBuildPictures(t *testing.T) {
	const ring = "2DItems/Rings/Basetypes/TopazRing"
	webp, asked := "RIFF\x00\x00\x00\x00WEBPVP8 ", 0
	body := "<html>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; io.WriteString(w, body) }))
	defer srv.Close()
	old := artURL
	artURL = srv.URL + "/"
	defer func() { artURL = old }()
	a := testApp(t)
	for _, bad := range []string{"", "../settings", "http://example.org/x", ring + "?x"} {
		if _, err := a.picture(bad); err == nil {
			t.Errorf("%q was fetched", bad)
		}
	}
	if asked != 0 {
		t.Error("asked for a picture that is not in the list")
	}
	if _, err := a.picture(ring); err == nil {
		t.Error("a page was taken for a picture")
	}
	body, a.tools.art.fail = webp, nil // a minute later
	for range 2 {
		if b, err := a.picture(ring); err != nil || string(b) != webp {
			t.Errorf("%v", err)
		}
	}
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
	// What failed is not asked for again at once; without a way there, nothing is.
	const other = "2DItems/Rings/Basetypes/RubyRing"
	body = "<html>"
	a.picture(other)
	a.picture(other)
	if asked != 3 {
		t.Errorf("a missing picture was asked for %d times", asked-2)
	}
	// The sheet has a host of its own: without a way there, the others go on.
	sheet := sheetURL
	sheetURL = "http://127.0.0.1:1/skills.webp"
	defer func() { sheetURL = sheet }()
	body = webp
	if _, err := a.picture(treeSheet); err == nil {
		t.Error("a sheet from nowhere")
	}
	if _, err := a.picture("2DItems/Rings/Basetypes/EmeraldRing"); err != nil {
		t.Errorf("the sheet's host stops the others: %v", err)
	}
	srv.Close()
	a.picture("2DItems/Rings/Basetypes/SapphireRing")
	if !a.tools.art.failed("") {
		t.Error("it goes on asking without a connection")
	}
}

// The menu's first rows fold out and in, one at a time, and the one open last is open the next time; what they show comes
// from what the app has already.
func TestGlance(t *testing.T) {
	a := testApp(t)
	a.set.Overlay = true
	a.set.BuildDir = t.TempDir()
	os.WriteFile(filepath.Join(a.set.BuildDir, "first.build"), []byte(`{"name":"first"}`), 0o600)
	a.hotkey(hotkeyGlanceID)
	keys := func(names string) string {
		for k := range strings.FieldsSeq(names) {
			a.menuKey(k)
		}
		return glanceFold[a.menu.Row] + " " + a.menu.Fold
	}
	for _, c := range [][2]string{
		{"", "gear gear"}, // the first time: the gear
		{"up up", "item gear"},
		{"enter", "item item"},
		{"down down", "gear item"},
		{"enter right right", "gear gear"},
		{"down left right right", "skills gear"}, // on another row the arrows turn what is open
		{"enter", "skills skills"},
		{"left left down down left right", "item skills"},
		{"enter left right", "item item"}, // it has nothing to turn
		{"enter right", "item "},
		{"down", "level "}, // folds nothing out
	} {
		if got := keys(c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
	reopen := func() { a.hotkey(hotkeyGlanceID); a.hotkey(hotkeyGlanceID) }
	if reopen(); !a.menu.Open || a.menu.Fold != "" || a.menu.Row != 2 {
		t.Errorf("all folded in: %+v", a.menu)
	}
	keys("enter")
	if reopen(); a.menu.Fold != "gear" || a.menu.Page != [6]int{0, 0, 3, -2} {
		t.Errorf("opened again: %+v", a.menu)
	}
	a.tryUntil = time.Now().Add(time.Minute) // the assistant's page: the menu's key counts, also with the glance open
	if a.hotkey(hotkeyMenuID); a.menuUsed.Menu != 1 || !a.menu.Open || a.menu.Glance || !a.menu.try {
		t.Errorf("tried out over the glance: %+v %+v", a.menuUsed, a.menu)
	}
	a.tryUntil = time.Time{}
	a.hotkey(hotkeyGlanceID)
	// One window, two cards: the other's key changes over, its own closes.
	if a.hotkey(hotkeyMenuID); !a.menu.Open || a.menu.Glance || a.menu.Fold != "" {
		t.Errorf("over to the settings: %+v", a.menu)
	}
	if a.hotkey(hotkeyGlanceID); !a.menu.Open || !a.menu.Glance || a.menu.Fold != "gear" {
		t.Errorf("back to the glance: %+v", a.menu)
	}
	if a.hotkey(hotkeyGlanceID); a.menu.Open {
		t.Errorf("its own key did not close it: %+v", a.menu)
	}
	get := func(what string) string {
		b, _ := json.Marshal(a.handleGlance(nil, httptest.NewRequest("GET", "/api/glance?what="+what, nil)))
		return string(b)
	}
	if got := get("item"); got != `{"item":null}` {
		t.Error(got)
	}
	a.set.BuildDir, a.set.BuildOpen = t.TempDir(), "x.build"
	os.WriteFile(filepath.Join(a.set.BuildDir, "x.build"), []byte(`{"name":"x","skills":[{"id":"y/One","level_interval":[1,100],"support_skills":[{"id":"y/Late","level_interval":[40,100]}]}],
		"inventory_slots":[{"inventory_id":"Helm1","level_interval":[30,100],"additional_text":"Rusted Greathelm"},{"inventory_id":"Belt1","level_interval":[1,20],"additional_text":"old"}]}`), 0o600)
	a.set.LastChar = &core.CharSeen{Name: "Mondklinge", Level: 25}
	if got := get("head"); !strings.Contains(got, `"char":"Mondklinge"`) || !strings.Contains(got, `"level":25`) {
		t.Error(got)
	}
	if err := json.Unmarshal([]byte(`{"crew":{"id":"c"},"characters":[{"name":"Sonnenklinge"}]}`), &a.me); err != nil {
		t.Fatal(err)
	}
	if got := get("head"); !strings.Contains(got, `"char":"Sonnenklinge"`) { // somebody nearby levelled up
		t.Error(got)
	}
	a.me = nil
	if got := get("build"); !strings.Contains(got, `"level":25`) || !strings.Contains(got, "Greathelm") || !strings.Contains(got, "Late") {
		t.Error(got)
	}
	one := func(q string) any {
		return a.handleBuild(nil, httptest.NewRequest("GET", "/api/builds/one?file=x.build"+q, nil))
	}
	if a.set.BuildOpen = "y.build"; one("&peek=1").(map[string]any)["file"] != "x.build" || a.set.BuildOpen != "y.build" {
		t.Error("a look at another part of a build opened it")
	}
	a.menu.Page = [6]int{0, 9}
	if one("&peek=1"); a.menu.Page[1] != 9 {
		t.Error("a look at another part turned the overview back")
	}
	if one(""); a.set.BuildOpen != "x.build" || a.menu.Page[1] != 0 {
		t.Error("the opened build is not kept")
	}
	if a.set.BuildOpen = "gone.build"; !strings.Contains(get("build"), "Greathelm") { // none looked at yet: the first of the folder
		t.Error(get("build"))
	}
	if got := get("head"); got != `{"char":"Mondklinge","item":null,"level":25}` {
		t.Error(got)
	}
}

// The overview's level, weapon set and act: at first the character's own, and Enter goes on.
func TestGlanceSteps(t *testing.T) {
	a := testApp(t)
	a.set.Overlay, a.set.BuildDir = true, t.TempDir()
	write := func(file, body string) {
		os.WriteFile(filepath.Join(a.set.BuildDir, file), []byte(body), 0o600)
	}
	weapon := `{"inventory_id":"Weapon1","level_interval":[%[1]d,100],"additional_text":"Sword %[1]d"}`
	write("Act 1 - B.build", `{"name":"Act 1 - B","passives":["p1"],"skills":["y/One"],"inventory_slots":[`+fmt.Sprintf(weapon, 5)+`]}`)
	write("Act 2 - B.build", `{"name":"Act 2 - B","ascendancy":"Titan","passives":["p1","p2"],"skills":["y/One",{"id":"y/Two","level_interval":[16,100]}],"inventory_slots":[`+fmt.Sprintf(weapon, 16)+`,{"inventory_id":"Weapon2","additional_text":"Mace"}]}`)
	write("Act 3 - B.build", `{"name":"Act 3 - B","ascendancy":"Titan","passives":["p1","p2","p3"],"skills":["y/One",{"id":"y/Two","level_interval":[16,100]},{"id":"y/Three","level_interval":[30,100]}],"inventory_slots":[`+fmt.Sprintf(weapon, 33)+`]}`)
	write("Act 9 - Other.build", `{"name":"Act 9 - Other"}`)
	a.set.BuildOpen = "Act 1 - B.build"
	a.set.LastChar = &core.CharSeen{Level: 12}
	a.hotkey(hotkeyGlanceID)
	ask := func() map[string]any {
		return a.handleGlance(nil, httptest.NewRequest("GET", fmt.Sprintf("/api/glance?what=build&level=%d&act=%d", a.menu.Level, a.menu.Act), nil)).(map[string]any)
	}
	is := func(when string, act, level int) {
		t.Helper()
		if v := ask(); v["act"] != act || v["level"] != level || v["acts"] != 3 || v["asc"] == "" {
			t.Errorf("%s: act %v, level %v, %v acts, %q; want act %d, level %d", when, v["act"], v["level"], v["acts"], v["asc"], act, level)
		}
	}
	keys := func(names string) {
		for k := range strings.FieldsSeq(names) {
			a.menuKey(k)
			ask()
		}
	}
	is("the act that fits the level", 2, 12)
	a.actSeen(&core.LogEvent{Kind: "area_gen", AreaID: "G1_4"})
	is("the act the player is in", 1, 12)
	a.actSeen(&core.LogEvent{Kind: "area_gen", AreaID: "HideoutFelled"})
	is("in the hideout", 1, 12)
	keys("down down enter enter") // the tree opened, then the next act
	is("next act", 2, 12)
	if got := fmt.Sprint(ask()["fresh"]); got != "[p2]" {
		t.Errorf("new in the act: %s", got)
	}
	if b, _ := json.Marshal(ask()["gear"]); strings.Count(string(b), `"slot":"Weapon1"`) != 2 || !strings.Contains(string(b), "[5,15]") {
		t.Errorf("before level 16 the weapon of act 1 is still worn: %s", b)
	}
	a.menuKey("enter")
	a.menuKey("enter") // twice before the page has asked: past the last, back to the player's own
	if is("round", 1, 12); a.menu.Act != 0 {
		t.Errorf("the player's own act is chosen: %+v", a.menu)
	}
	keys("up up up right") // the level's row
	is("one level up", 2, 13)
	keys("left")
	if is("back", 1, 12); a.menu.Level != 0 {
		t.Errorf("the player's own level is chosen: %+v", a.menu)
	}
	for _, want := range []int{13, 16, 17, 30, 33, 12} { // 13: past the own level act 2 fits, 17: act 3
		if keys("enter"); ask()["level"] != want {
			t.Errorf("the next change: level %v, want %d", ask()["level"], want)
		}
	}
	keys("down down enter enter") // the skills
	is("the next skill", 2, 16)
	keys("up enter enter") // the gear: act 2 has a second set
	if a.menu.Set != 1 || a.menu.Fold != "gear" {
		t.Errorf("the other weapons: %+v", a.menu)
	}
	a.hotkey(hotkeyGlanceID)
	if a.hotkey(hotkeyGlanceID); a.menu.Level != 0 || a.menu.Act != 0 || a.menu.Set != 0 {
		t.Errorf("opened again, not at the character's: %+v", a.menu)
	}
	// Over the settings and back: the page still has the build it asked for, so nothing notes the steps anew.
	a.hotkey(hotkeyMenuID)
	a.hotkey(hotkeyGlanceID)
	if len(a.glanceKeys.all) < 2 || a.glanceKeys.acts == 0 {
		t.Errorf("after the settings Enter goes nowhere: %+v", a.glanceKeys)
	}
	keys("up")
	if a.menu.Level = 100; a.menu.Row == 1 {
		keys("right")
	}
	if a.menu.Level != 100 {
		t.Errorf("past the last level: %+v", a.menu)
	}
	a.menu.Level, a.menu.Act = 16, 0
	if b, _ := json.Marshal(ask()); strings.Count(string(b), `"new":16`) != 2 { // the skill and the sword of level 16
		t.Errorf("what level 16 brings: %s", b)
	}
	a.menu.Level = 0
	if b, _ := json.Marshal(ask()); strings.Count(string(b), `"new":5`) != 1 || strings.Contains(string(b), `"new":1,`) {
		t.Errorf("new on the player's own level, 12: %s", b)
	}
	a.menu.Fold, a.menu.Row = "tree", 4
	a.menu.Act = 3
	ask()
	a.menuKey("enter") // back to the own act
	if a.menuKey("enter"); a.menu.Act != 2 {
		t.Errorf("a second press before the page asked: act %d", a.menu.Act)
	}
	a.menu.Act = 0
	a.actSeen(&core.LogEvent{Kind: "area_gen", AreaID: "MapSteppe"})
	is("in the maps", 3, 12)
	a.menu.Level = 13
	is("a higher level never leads back to an act that is over", 3, 13)
	a.menu.Level = 0
	a.set.BuildOpen = "Act 9 - Other.build"
	if v := ask(); v["acts"] != 1 || v["act"] != 9 {
		t.Errorf("another build's acts: %v", v)
	}
	a.menuKey("esc")

	// One file: levels stand on points too, and past the last level it names nothing changes any more.
	steps := func(body string) string {
		write("One.build", body)
		a.set.BuildOpen = "One.build"
		ask()
		return fmt.Sprint(a.glanceKeys.all, a.glanceKeys.skills)
	}
	if got := steps(`{"name":"One","passives":["a",{"id":"b","level_interval":[20,100]}],"skills":[{"id":"y/One","level_interval":[1,70]}]}`); got != "[1 20] [1]" {
		t.Errorf("steps %s", got)
	}
	// Enter before the page has asked: the open row stays open.
	a.glanceKeys, a.set.MenuFold = glanceSteps{}, "gear"
	a.hotkey(hotkeyGlanceID)
	if a.menuKey("enter"); a.menu.Fold != "gear" {
		t.Errorf("folded in before anything was known: %+v", a.menu)
	}
}

// The points of a build come in the order they are taken, act by act; a list in no such order is walked through the tree.
func TestPointOrder(t *testing.T) {
	art := buildArt()
	near := map[string][]string{}
	for _, e := range art.edges {
		x, y := art.nodes[e.A], art.nodes[e.B]
		if x.Kind != "a" && y.Kind != "a" && x.Asc == "" && y.Asc == "" {
			near[x.ID], near[y.ID] = append(near[x.ID], y.ID), append(near[y.ID], x.ID)
		}
	}
	ids := func(list []buildPart) (out []string) {
		for _, p := range list {
			out = append(out, p.ID)
		}
		return
	}
	loose := func(list []string) (n int) { // points that touch none taken before
		had := map[string]bool{}
		for i, id := range list {
			if i > 0 && !slices.ContainsFunc(near[id], func(o string) bool { return had[o] }) {
				n++
			}
			had[id] = true
		}
		return n
	}
	way := []string{"melee17"}
	for i := 0; len(way) < 40; i++ {
		for _, id := range near[way[i]] {
			if !slices.Contains(way, id) && len(way) < 40 {
				way = append(way, id)
			}
		}
	}
	part := func(list []string) (out []buildPart) {
		for _, id := range list {
			out = append(out, buildPart{ID: id})
		}
		return
	}
	if got := ids(walked(part(way))); !slices.Equal(got, way) || loose(way) != 0 {
		t.Errorf("an order that works was changed: %v", got)
	}
	if got := ids(walked(part([]string{"intelligence11", "spells18"}))); got[0] != "spells18" { // the only way there, beside a class's start
		t.Errorf("a short list in the wrong order: %v", got)
	}
	mixed := slices.Sorted(slices.Values(way))
	if loose(mixed) == 0 {
		t.Fatal("the mixed list is an order already")
	}
	got := ids(walked(part(append(mixed, "nobody knows it"))))
	if loose(got[:40]) != 0 || len(got) != 41 || got[40] != "nobody knows it" {
		t.Errorf("walked: %d loose, %d points", loose(got), len(got))
	}
	act1, act2 := part(way[:3]), part([]string{way[1], way[0], way[4], way[2], way[3]})
	act2[1].Text = "of act 2"
	out := inOrder(&buildFile{Passives: act2}, []actPart{{1, "", &buildFile{Passives: append(act1, buildPart{ID: "gone"})}}}).Passives
	if got := ids(out); len(got) != 5 || !slices.Equal(got[:3], way[:3]) || out[0].Text != "of act 2" {
		t.Errorf("act by act: %v", out)
	}
}

// Held, → runs through the levels until it is let go, another key comes or the menu closes. The first time each of the
// two menus says how its keys work.
func TestMenuHeld(t *testing.T) {
	down, wait, step, fast := menuKeyDown, holdWait, holdStep, holdFast
	defer func() { menuKeyDown, holdWait, holdStep, holdFast = down, wait, step, fast }()
	holdWait, holdStep, holdFast = 5*time.Millisecond, time.Millisecond, time.Millisecond
	var held atomic.Bool
	menuKeyDown = func(string) bool { return held.Load() }
	a := testApp(t)
	a.set.Overlay = true
	a.set.BuildDir = t.TempDir()
	os.WriteFile(filepath.Join(a.set.BuildDir, "x.build"), []byte(`{"name":"x"}`), 0o600)
	level := func() int { a.mu.Lock(); defer a.mu.Unlock(); return a.menu.Level }
	a.hotkey(hotkeyGlanceID)
	if !a.menu.Guide {
		t.Error("the first time without the guide")
	}
	a.menuKey("esc")
	if a.hotkey(hotkeyGlanceID); !a.menu.Guide {
		t.Error("closed unused, the guide is gone")
	}
	a.menuKey("up") // the level's row
	press := func(key string) {
		a.menuKey(key)
		a.mu.Lock()
		n := a.menuPress
		a.mu.Unlock()
		step := map[string]int{"right": 1, "left": -1}[key]
		a.holdLevel(key, step, n) // as the one that runs beside it, waited for
	}
	press("right")
	if level() != 1 {
		t.Errorf("a short press: level %d", level())
	}
	held.Store(true)
	press("right")
	if level() != 100 {
		t.Errorf("held to the end: level %d", level())
	}
	done := make(chan bool)
	go func() { press("left"); done <- true }()
	for level() > 80 {
		time.Sleep(time.Millisecond)
	}
	a.menuKey("down")
	if <-done; level() < 2 {
		t.Errorf("another key did not end it: level %d", level())
	}
	a.menuKey("esc")
	if a.hotkey(hotkeyGlanceID); a.menu.Guide {
		t.Error("the guide comes again")
	}
	if a.hotkey(hotkeyMenuID); !a.menu.Guide {
		t.Error("the settings have a guide of their own")
	}
}

// A typed name: both languages at once, other endings, small mistakes; what has a price stands first.
func TestFindItems(t *testing.T) {
	l := &leaguePrices{Div: 400, Chaos: 25, Items: map[string]itemPrice{idDivine: {400, 9000}, idExalted: {1, 90000}, idChaos: {25, 5000}, testAlch: {1, 500}, testJeweller: {114, 300}, "Metadata/Items/Currency/Conquerors/EzomyteKey": {459, 40}}}
	uniq := map[string]uniquePrice{"headhunter": {12000, "Heavy Belt", "accessory"}, "grand spectrum": {2000, "Ruby", "jewel"}}
	for typed, want := range map[string]string{
		"göttlicher orb": "Divine Orb", "Göttliche Sph": "Divine Orb", "goettliche sphaere": "Divine Orb", "div": "Divine Orb", "devine orb": "Divine Orb", "divnie": "Divine Orb",
		"ex": "Exalted Orb", "erhabene": "Exalted Orb", "chaos": "Chaos Orb", "alchemie": "Orb of Alchemy",
		"jeweler": "Perfect Jeweller's Orb", "perfect jeweler": "Perfect Jeweller's Orb", "götlich": "Divine Orb", "spiegel": "Mirror of Kalandra",
		"kopfjäger": "Headhunter", "kopfjager": "Headhunter", "headhunt": "Headhunter", "großes spektrum": "Grand Spectrum",
	} {
		for _, lang := range []string{"de", "en"} {
			got := findItems(typed, lang, l, uniq)
			if len(got) == 0 || got[0].En != want || got[0].Ex == 0 && want != "Mirror of Kalandra" {
				t.Errorf("%q in %s: %+v", typed, lang, got)
				continue
			}
			if len(got) > findMax {
				t.Errorf("%q: %d suggestions", typed, len(got))
			}
			if lang == "de" && (got[0].Name != got[0].n.De || got[0].Also != got[0].n.En) {
				t.Errorf("%q: %+v", typed, got[0])
			}
		}
	}
	had := map[string]bool{}
	for _, f := range findItems("grand spectrum", "en", l, uniq) { // three items of one name are one line
		if had[f.Name] {
			t.Errorf("twice: %s", f.Name)
		}
		had[f.Name] = true
	}
	for _, typed := range []string{"", "  ", "?!", "xqzwv", "divine headhunter", strings.Repeat("a", 500)} {
		if got := findItems(typed, "de", l, uniq); len(got) != 0 {
			t.Errorf("%q: %+v", typed, got)
		}
	}
	for typed, not := range map[string]string{"annul": "Annulment Shard", "chaos": "Chaos Shard"} { // no price, and no better a match
		l.Items[testAnnul] = itemPrice{174, 100}
		for _, f := range findItems(typed, "en", l, uniq) {
			if f.En == not {
				t.Errorf("%q suggests %s", typed, not)
			}
		}
	}
	if got := findItems("essenz des kampfes", "de", l, map[string]uniquePrice{}); len(got) == 0 || got[0].score != 0 { // written out: first, with or without a price
		t.Errorf("%+v", got)
	}
	if got := findItems("göttliche sphäre", "de", nil, nil); len(got) == 0 || got[0].En != "Divine Orb" {
		t.Errorf("without prices: %+v", got)
	}
}

// What the window sends: a name typed or taken from the suggestions is priced like the copied item; a copied text still is.
func TestTypedNameIsPriced(t *testing.T) {
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/ex/"):
			io.WriteString(w, hourFile(1))
		case strings.HasSuffix(r.URL.Path, "/ByCategory"):
			w.WriteHeader(500)
		default:
			io.WriteString(w, `[{"Name":"Headhunter","Type":"Heavy Belt","CurrentPrice":12000},{"Name":"Grand Spectrum","Type":"Ruby","CurrentPrice":2000}]`)
		}
	})
	a := testApp(t)
	a.mu.Lock()
	a.set.ItemLang = "de"
	a.mu.Unlock()
	for _, c := range []struct {
		text, en, how, name string
		ex                  float64
	}{
		{"Göttlicher Orb", "", "exchange", "Göttliche Sphäre", 400},
		{"  göttliche sphäre\n", "Divine Orb", "exchange", "Göttliche Sphäre", 400},
		{"kopfjäger", "", "unique", "Kopfjäger", 12000},
		{"Großes Spektrum", "Grand Spectrum", "unique", "Großes Spektrum", 2000},
		{"xqzwv", "", "unnamed", "", 0},
		{"my shopping list\nmilk", "", "empty", "", 0},
		{itemEN, "", "exchange", "Sphäre der Alchemie", 1}, // copied in English, shown in the language of the names
	} {
		in, _ := json.Marshal(map[string]string{"text": c.text, "en": c.en})
		x := a.handleItemCheck(nil, httptest.NewRequest("POST", "/api/item", strings.NewReader(string(in)))).(map[string]any)["last"].(*itemAnswer)
		if x.How != c.how || x.Name != c.name || !near(x.Ex, c.ex) {
			t.Errorf("%q: %+v", c.text, x)
		}
	}
	got := a.handleItemNames(nil, httptest.NewRequest("GET", "/api/item/names?q=div", nil)).(map[string]any)
	if n := got["names"].([]foundName); len(n) == 0 || n[0].En != "Divine Orb" || got["late"] != false || !near(got["div"].(float64), 400) {
		t.Errorf("%+v", got)
	}
}

// Slow unique prices: the suggestions come with the exchange's prices, and the check waits for all of them. However much
// is typed meanwhile, each list is fetched once.
func TestTypedNameWithASlowSource(t *testing.T) {
	var lists atomic.Int32
	open := make(chan struct{})
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/ex/"):
			io.WriteString(w, hourFile(1))
		case strings.HasSuffix(r.URL.Path, "/ByCategory"):
			w.WriteHeader(500)
		default:
			lists.Add(1)
			<-open
			io.WriteString(w, `[{"Name":"Grand Spectrum","Type":"Ruby","CurrentPrice":2000}]`)
		}
	})
	wait := findWait
	findWait = 20 * time.Millisecond
	defer func() { findWait = wait }()
	a := testApp(t)
	ask := func(q string) map[string]any {
		return a.handleItemNames(nil, httptest.NewRequest("GET", "/api/item/names?q="+q, nil)).(map[string]any)
	}
	for end := time.Now().Add(20 * time.Second); lists.Load() == 0 && time.Now().Before(end); { // the exchange's are here
		ask("")
	}
	for range 5 {
		got := ask("div")
		if n := got["names"].([]foundName); got["late"] != true || len(n) == 0 || n[0].En != "Divine Orb" || n[0].Ex == 0 {
			t.Fatalf("%+v", got)
		}
	}
	done := make(chan *itemAnswer)
	go func() { done <- a.checkTyped("Grand Spectrum", "", time.Now()) }()
	select {
	case x := <-done:
		t.Fatalf("did not wait: %+v", x)
	case <-time.After(100 * time.Millisecond):
	}
	close(open)
	if x := <-done; x.How != "unique" || x.Ex != 2000 {
		t.Errorf("%+v", x)
	}
	if n := lists.Load(); n != 1 {
		t.Errorf("fetched %d times", n)
	}
}

// The buttons "try it out" open what the keys open, in the same way: pressed again it closes, and the system's part is told,
// so the arrow keys work in it.
func TestOverlayTriedOutByButton(t *testing.T) {
	toolServer(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, hourFile(1)) })
	a, was, told := testApp(t), hotkeysChanged, 0
	hotkeysChanged = func(*app) { told++ }
	t.Cleanup(func() { hotkeysChanged = was })
	try := func(body string) {
		a.handleOverlayTest(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/overlay/test", strings.NewReader(body)))
	}
	a.set.Overlay = false // no window here to wait for
	a.menu = overlayMenu{Open: true}
	if try(`{"kind":"menu"}`); a.menu.Open || told != 1 {
		t.Errorf("settings: %+v, told %d times", a.menu, told)
	}
	a.menu = overlayMenu{Open: true, Glance: true}
	if try(`{"kind":"glance"}`); a.menu.Open || told != 2 {
		t.Errorf("glance: %+v, told %d times", a.menu, told)
	}
	a.menu = overlayMenu{Open: true}
	if try(`{"kind":"item"}`); a.menu.Open || told != 3 {
		t.Errorf("the menu lies over the card: %+v, told %d times", a.menu, told)
	}
	if c := &a.tools.item.card; !c.due || !c.try || c.pick != pickCraft {
		t.Errorf("the example: %+v", c)
	}
}

// The exchange accepts the question and does not answer: the key says what is known after a moment, not after 30 seconds,
// and says so once that is old.
func TestOldPricesSayTheyAreOld(t *testing.T) {
	wait := priceWait
	priceWait = 50 * time.Millisecond
	var silent atomic.Bool
	free := make(chan struct{})
	toolServer(t, func(w http.ResponseWriter, r *http.Request) {
		if silent.Load() {
			<-free
			return
		}
		if strings.HasPrefix(r.URL.Path, "/ex/") {
			io.WriteString(w, hourFile(2))
			return
		}
		io.WriteString(w, `[{"Name":"Headhunter","Type":"Heavy Belt","CurrentPrice":900,"CategoryApiId":"accessory"}]`)
	})
	t.Cleanup(func() { priceWait = wait })
	a := testApp(t)
	alch, _ := parseItem(itemEN)
	belt, _ := parseItem(itemUQ)
	now := time.Unix(testDay+60, 0)
	for _, it := range []*gameItem{alch, belt} {
		if x := a.priceItem(it, now); x.Ex == 0 || x.Old {
			t.Fatalf("%s: %+v", it.Name, x)
		}
	}
	silent.Store(true)
	began := time.Now()
	for _, c := range []struct {
		it    *gameItem
		later time.Duration
		old   bool
	}{{alch, time.Hour, false}, {alch, 5 * 24 * time.Hour, true}, {belt, 5 * 24 * time.Hour, true}} {
		if x := a.priceItem(c.it, now.Add(c.later)); x.Ex == 0 || x.Old != c.old {
			t.Errorf("%s after %v: %+v", c.it.Name, c.later, x)
		}
	}
	if d := time.Since(began); d > 5*time.Second {
		t.Errorf("waited %v for an exchange that does not answer", d)
	}
	close(free)
	a.tools.prices.mu.Lock() // the questions under way end before the server does
	a.tools.prices.mu.Unlock()
	a.tools.uniq.mu.Lock()
	a.tools.uniq.mu.Unlock()
}

// More builds than the list holds: the one just added is in it, and is known the next time.
func TestManyBuilds(t *testing.T) {
	a := testApp(t)
	a.set.BuildDir = t.TempDir()
	long := time.Now().Add(-time.Hour)
	for i := range buildFilesMax + 20 {
		p := filepath.Join(a.set.BuildDir, fmt.Sprintf("B%03d.build", i))
		os.WriteFile(p, []byte(fmt.Sprintf(`{"name":"B%03d","passives":["p1"]}`, i)), 0o600)
		os.Chtimes(p, long, long)
	}
	add := func() map[string]any {
		b, _ := json.Marshal(map[string]string{"text": `{"name":"Zebra","passives":["p1"]}`})
		return a.handleBuildImport(nil, httptest.NewRequest("POST", "/api/builds/import", strings.NewReader(string(b)))).(map[string]any)
	}
	if x := add(); x["added"] != 1 || x["file"] != "Zebra.build" {
		t.Fatalf("%v", x)
	}
	rows, more := a.buildRows()
	if !more || len(rows) != buildFilesMax || !slices.ContainsFunc(rows, func(r buildRow) bool { return r.File == "Zebra.build" }) {
		t.Errorf("%d rows, more %v, the new one is missing", len(rows), more)
	}
	if x := add(); x["had"] != 1 || x["added"] != 0 {
		t.Errorf("added twice: %v", x)
	}
}
