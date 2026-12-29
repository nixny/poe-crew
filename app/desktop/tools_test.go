package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
)

const (
	testAlch = "Metadata/Items/Currency/CurrencyUpgradeToRare"
	testDay  = 1_766_966_400 // a full hour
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
		lists++
		if r.URL.Path != "/scout/poe2/Leagues/Main/Items" {
			t.Errorf("asked %s", r.URL.Path)
		}
		io.WriteString(w, `[{"Name":"Headhunter","BaseItemTypeId":null,"CurrentPrice":12000},{"Name":"Astramentis","BaseItemTypeId":null,"CurrentPrice":0},{"Name":"Grand Spectrum","Type":"Ruby","CurrentPrice":2000},{"Name":"Atziri's Disdain","Type":"Gold Circlet","CurrentPrice":1},{"Name":"Atziri's Contempt","Type":"Coiled Spear","CurrentPrice":10},{"Name":null,"BaseItemTypeId":3,"CurrentPrice":5}]`)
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
	if u := tradeURL("A B/C"); u != "https://www.pathofexile.com/trade2/search/poe2/A%20B%2FC" {
		t.Error(u)
	}
}

func TestItemKeyReadsOnceAndAnswersAsACard(t *testing.T) {
	twice := make(chan struct{})
	toolServer(t, func(w http.ResponseWriter, r *http.Request) { <-twice; io.WriteString(w, hourFile(1)) })
	clip := filepath.Join(t.TempDir(), "clip.txt")
	t.Setenv("POECREW_DEV_CLIP", clip)
	os.WriteFile(clip, []byte(itemEN), 0o600)
	a := testApp(t)
	a.hotkey(hotkeyItemID)
	a.hotkey(hotkeyItemID) // pressed again while it looks: one answer
	close(twice)
	for end := time.Now().Add(20 * time.Second); a.tools.item.busy.Load(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no answer")
		}
	}
	if x := a.tools.item.last; x == nil || x.How != "exchange" || x.Stack != 12 {
		t.Errorf("%+v", x)
	}
	if e := a.cards.after(0); len(e) != 1 || e[0].Kind != "price" || e[0].Price == nil || e[0].Price.How != "exchange" {
		t.Errorf("cards %+v", e)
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
	one := a.handleBuild(nil, httptest.NewRequest("GET", "/?file=Bow+run+one.build", nil)).(map[string]any)
	if one["description"] != "Fast and loud" || one["link"] != "https://example.org/b" || one["passives"] != 2 {
		t.Errorf("%v", one)
	}
	view, _ := json.Marshal(one)
	for _, want := range []string{`"take first"`, `"levels":"5–20"`, `"levels":"50"`, `"Headhunter"`, `"Other"`, `"Nope"`} {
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

	if err := os.WriteFile(filepath.Join(dir, "from the web.build"), []byte(`{"name":"Other"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := add(`{ "name": "Other" }`); r["file"] != "from the web.build" || r["had"] != 1.0 {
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

// A package of builds, as mobalytics.gg gives one per act.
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
	acts := pack("Act 1.build", `{"name":"Act 1 - [1.0] X's"}`, "../../../Act 2.build", `{"name":"../../Act 2"}`, "read me.txt", "hello",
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
