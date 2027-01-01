package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

// craftTest is an app with the exchange's prices of a small league.
func craftTest(t *testing.T) *app {
	t.Helper()
	a := testApp(t)
	hour := time.Now().Unix()/3600*3600 - 3600
	l := &leaguePrices{Name: "Test", Div: 300, Items: map[string]itemPrice{}}
	for id, n := range gameNames().id {
		if n.Cat == "currency" || n.Cat == "essence" || n.Cat == "omen" || n.Cat == "abyss" {
			l.Items[id] = itemPrice{Ex: 2, Units: 1000}
		}
	}
	l.Items[idDivine], l.Items[idExalted] = itemPrice{Ex: 300, Units: 1000}, itemPrice{Ex: 1, Units: 1000}
	d := &digest{Hour: hour, Leagues: []*leaguePrices{l}}
	a.tools.prices.now = d
	a.tools.prices.have.Store(&[2]*digest{d, nil})
	return a
}

func craftWaits(t *testing.T, a *app) craftResult {
	t.Helper()
	for t0 := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		a.tools.craft.mu.Lock()
		r := a.tools.craft.res
		a.tools.craft.mu.Unlock()
		if !r.Wait {
			return r
		}
		if time.Since(t0) > time.Minute {
			t.Fatal("no answer")
		}
	}
}

const ringText0 = "Item Class: Rings\nRarity: Rare\nDoom Loop\nSapphire Ring\n--------\nItem Level: 82\n--------\n"

func bootsText(t *testing.T, more ...string) string {
	_, text, _ := craftSample("en")
	if text == "" {
		t.Fatal("the example cannot be read")
	}
	return text + strings.Join(more, "")
}

// The simple key is Crew's only while the game is in front; elsewhere F3 stays the other program's.
func TestCraftKeyInFront(t *testing.T) {
	a, was, again := testApp(t), hotkeysChanged, 0
	hotkeysChanged = func(*app) { again++ }
	t.Cleanup(func() { hotkeysChanged = was })
	held := func() string {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.hotkeysHeld()["craft"]
	}
	def := "F9"
	if err := a.setHotkeys(map[string]string{"craft": def, "item": "F10"}); err != nil {
		t.Fatal(err)
	}
	again = 0
	for i, c := range []struct {
		front, known bool
		want         string
		again        int
	}{{false, true, "", 0}, {true, true, def, 1}, {true, true, def, 1}, {false, true, "", 2}, {false, false, def, 3}} {
		if a.craftFrontNow(c.front, c.known); held() != c.want || again != c.again {
			t.Errorf("%d: key %q, asked %d times", i, held(), again)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tools.craft.front.Store(false); a.hotkeysHeld()["item"] != "" || a.hotkeysHeld()["menu"] == "" || a.hotkeysNow()["craft"] != def {
		t.Error("the item key stays, or the other keys or what the page shows went with it")
	}
}

// Ctrl may still be down from copying: the key works with it too, but takes nothing another function has.
func TestCraftKeyWithCtrl(t *testing.T) {
	names := func(keys map[string]string) (out []string) {
		for _, k := range craftToo(keys) {
			out = append(out, k.String())
		}
		return out
	}
	want := []string{"Ctrl+F3"} // ⌘ and one key alone belong to the Mac's menus
	if runtime.GOOS == "darwin" {
		if got := names(map[string]string{"craft": "Alt+C"}); !slices.Equal(got, []string{"Ctrl+Alt+C", "Alt+Cmd+C"}) {
			t.Errorf("on a Mac: %v", got)
		}
	}
	if got := names(map[string]string{"craft": "C"}); len(got) != 0 { // the game's own copying
		t.Errorf("C alone: %v", got)
	}
	if got := names(map[string]string{"craft": "Alt+Q"}); runtime.GOOS != "darwin" && len(got) != 0 { // AltGr+Q is @
		t.Errorf("Alt+Q: %v", got)
	}
	if got := names(map[string]string{"craft": "F3"}); !slices.Equal(got, want) {
		t.Errorf("F3: %v", got)
	}
	for _, keys := range []map[string]string{{"craft": ""}, {}, {"craft": "F3", "item": "Ctrl+F3"}, {"craft": "Ctrl+F3"}} {
		if got := names(keys); len(got) != 0 {
			t.Errorf("%v: %v", keys, got)
		}
	}
}

// What the crafting helper says of the item on the card, from click to click.
func TestCraftItem(t *testing.T) {
	a := craftTest(t)
	boots := bootsText(t)
	a.pressed(t, boots)
	view := func() map[string]any { return a.craftView(false) }
	if r := craftWaits(t, a); r.Err != "goals" || view()["item"] == nil {
		t.Fatalf("without goals: %+v %v", r, view())
	}
	setCraft(t, a, `{"goals":["MovementVelocity5","IncreasedLife6","FireResist5","ColdResist5"],"limit":50}`)
	r := craftWaits(t, a)
	if r.Err != "" || len(r.Ways) == 0 {
		t.Fatalf("no ways: %+v", r)
	}
	c := view()
	goals, ways := c["goals"].([]craftGoal), c["ways"].([]craftWay)
	if len(goals) != 4 || goals[0].Have == nil || goals[3].Have != nil || goals[3].Tier == 0 || ways[0].Next == nil || ways[0].Next.Names[0] == "" || ways[0].Within == nil {
		b, _ := json.Marshal(c)
		t.Fatalf("card: %s", b)
	}
	if ways[0].Costs != nil || ways[0].Buy != nil {
		t.Error("the overlay gets what only the window needs")
	}
	if a.set.Craft[0].Base != "Sekhema Sandals" || len(a.set.Craft[0].Goals) != 4 {
		t.Fatalf("not kept: %+v", a.set.Craft)
	}

	// A click later: what it cost is counted, once.
	after := bootsText(t, "{ Prefix Modifier \"Cobalt\" (Tier: 9) — Mana }\n+30(25-34) to maximum Mana\n")
	price := r.Ways[0].Next.Price
	if r.Ways[0].Next.Do == "new" {
		t.Fatalf("the example starts anew: %+v", r.Ways[0].Next)
	}
	for range 2 {
		a.pressed(t, after)
		craftWaits(t, a)
		if got := a.set.Craft[0].Spent; got != price {
			t.Fatalf("spent %v, want %v", got, price)
		}
	}

	// All there.
	a.pressed(t, bootsText(t, coldText))
	craftWaits(t, a)
	if c := view(); c["done"] != true {
		t.Fatalf("all goals reached: %v", c)
	}
	a.pressed(t, boots) // the next pair
	if a.set.Craft[0].Spent != 0 {
		t.Errorf("the next one starts at %v", a.set.Craft[0].Spent)
	}
	craftWaits(t, a)
}

// What the window and the example leave behind must not get in the way of the player's own item.
func TestCraftOwnItem(t *testing.T) {
	a := craftTest(t)
	set := func(body string) {
		t.Helper()
		if v, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(body))).(map[string]any); !ok {
			t.Fatalf("%s refused: %v", body, v)
		}
	}
	plan := func() core.CraftPlan { return a.set.Craft[0] }

	// The prices could not be reached: asking again keeps the item.
	boots := bootsText(t)
	a.pressed(t, boots)
	set(`{"goals":["LightningResist5"],"limit":50,"spent":48}`)
	set(`{"again":true}`)
	if f := a.tools.craft.item; f.Rarity != craft.Rare || len(f.Lines) != 3 {
		t.Fatalf("asking again leaves %+v", f)
	}

	// The example has a plan of its own; the player's boots have theirs.
	set(`{"demo":true}`)
	own := bootsText(t, "{ Suffix Modifier \"of the Thunderstorm\" (Tier: 4) — Elemental, Lightning, Resistance }\n+28(26-30)% to Lightning Resistance\n")
	a.pressed(t, own)
	if a.tools.craft.demo != nil {
		t.Fatal("the player's own boots get the example's goals")
	}

	// Finished. Something else in between, and Crew started again: the next pair starts at nothing.
	if !plan().Done || plan().Spent != 48 {
		t.Fatalf("finished: %+v", plan())
	}
	a.pressed(t, "Item Class: Rings\nRarity: Normal\nRuby Ring\n--------\nItem Level: 80\n")
	a.tools.craft.mu.Lock()
	a.tools.craft.item, a.tools.craft.text = nil, ""
	a.tools.craft.mu.Unlock()
	a.pressed(t, boots)
	for _, p := range a.set.Craft {
		if p.Base == "Sekhema Sandals" && (p.Spent != 0 || p.Done || p.Limit != 50) {
			t.Errorf("the next pair: %+v", p)
		}
	}

	// Bases the player picks up cost nothing, and that is not the same as not said.
	set(`{"new":0}`)
	if got := craftNew(a.craftPlan(craft.FindBase("Sekhema Sandals")), &craft.Item{}); got != 0 {
		t.Errorf("a new one for nothing costs %v", got)
	}
	if got := craftNew(core.CraftPlan{}, &craft.Item{}); got != 1 {
		t.Errorf("not said: %v", got)
	}
	craftWaits(t, a)
}

// Only what the recommended click can have made of the item is counted as spent.
func TestCraftClicked(t *testing.T) {
	item := func(rarity craft.Rarity, lines ...string) *craft.Found {
		f := &craft.Found{Item: craft.Item{Base: craft.FindBase("Ruby Ring"), Level: 80, Rarity: rarity}, Name: "Sol Loop"}
		for _, l := range lines {
			f.Lines = append(f.Lines, craft.Line{Text: []string{l}})
		}
		return f
	}
	normal, magic, rare := item(craft.Normal), item(craft.Magic, "a"), item(craft.Rare, "a", "b", "c")
	other := item(craft.Rare, "a", "b", "c", "d")
	other.Name = "Doom Band"
	fixed := item(craft.Rare, "a", "b", "c")
	fixed.Lines[1].Fractured = true
	bought := item(craft.Rare, "a", "b")
	bought.Lines[0].Fractured = true
	for _, c := range []struct {
		do       string
		old, now *craft.Found
		want     bool
	}{
		{"magic", normal, magic, true},
		{"magic", normal, rare, false},
		{"augment", magic, item(craft.Magic, "a", "b"), true},
		{"augment", magic, item(craft.Magic, "b"), false}, // another item
		{"regal", magic, item(craft.Rare, "a", "b"), true},
		{"alchemy", normal, item(craft.Rare, "a", "b", "c", "d"), true},
		{"alchemy", magic, item(craft.Rare, "w", "x", "y", "z"), true},
		{"alchemy", rare, item(craft.Rare, "w", "x", "y", "z"), false},
		{"exalt", rare, item(craft.Rare, "a", "b", "c", "d"), true},
		{"exalt", rare, item(craft.Rare, "a", "b", "c", "d", "e"), true},
		{"exalt", rare, item(craft.Rare, "a", "b"), false},
		{"exalt", rare, other, false},
		{"annul", rare, item(craft.Rare, "a", "c"), true},
		{"chaos", rare, item(craft.Rare, "a", "c", "d"), true},
		{"chaos", rare, item(craft.Rare, "x", "y", "z"), false},
		{"essence", magic, item(craft.Rare, "a", "b"), true},
		{"bone", rare, item(craft.Rare, "a", "b", "c", "?"), true},
		{"fracture", rare, rare, false}, // only its quality changed
		{"fracture", rare, fixed, true},
		{"fracture", fixed, fixed, false},
		{"forge", rare, rare, false},
		{"regal", magic, bought, false}, // no click but these fractures anything
		{"magic", normal, bought, false},
		{"new", rare, normal, true},
		{"new", rare, magic, false}, // any other one: craftSteps tells
		{"new", rare, item(craft.Rare, "a"), false},
	} {
		if got := craftClicked(c.old, c.now, &craft.Step{Do: c.do, Uses: []string{"x"}}); got != c.want {
			t.Errorf("%s, %d lines to %d: %v", c.do, len(c.old.Lines), len(c.now.Lines), got)
		}
	}
}

// Another kind of the same class takes the wishes over if it can have them; the example is never kept.
func TestCraftPlans(t *testing.T) {
	a := craftTest(t)
	a.keepPlan(core.CraftPlan{Base: "Sapphire Ring", Goals: []string{"ColdResist5"}, Limit: 9, Spent: 5})
	if p := a.craftPlan(craft.FindBase("Ruby Ring")); p.Base != "Ruby Ring" || len(p.Goals) != 1 || p.Limit != 9 || p.Spent != 0 {
		t.Errorf("another ring: %+v", p)
	}
	if p := a.craftPlan(craft.FindBase("Sekhema Sandals")); len(p.Goals) != 0 {
		t.Errorf("boots take a ring's wishes: %+v", p)
	}
	for _, b := range craft.Bases()[:craftKept+5] {
		a.keepPlan(core.CraftPlan{Base: b.En})
	}
	if len(a.set.Craft) != craftKept {
		t.Errorf("%d plans kept", len(a.set.Craft))
	}
	kept := slices.Clone(a.set.Craft)
	for _, lang := range []string{"en", "de"} {
		a.set.ItemLang = lang
		a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"demo":true}`)))
		if r := craftWaits(t, a); len(r.Ways) == 0 {
			t.Errorf("%s: the example has no way: %+v", lang, r)
		}
		v := a.craftView(true)
		if g := v["goals"].([]craftGoal); len(g) != 4 || g[0].Have == nil || g[1].Have == nil || g[2].Have == nil || g[3].Have != nil {
			t.Errorf("%s: goals of the example: %+v", lang, g)
		}
		w := v["ways"].([]craftWay)[0]
		if len(w.Costs) != 51 || !slices.IsSorted(w.Costs) || len(w.Buy) == 0 {
			t.Errorf("%s: the window's part: %+v", lang, w)
		}
	}
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"limit":77}`)))
	if len(a.set.Craft) != len(kept) || a.set.Craft[0].Base != kept[0].Base {
		t.Error("the example is kept")
	}
	craftWaits(t, a)
}

func TestCraftSearch(t *testing.T) {
	a := craftTest(t)
	find := func(q string) string {
		b, _ := json.Marshal(a.handleCraftBases(nil, httptest.NewRequest("GET", "/api/craft/bases?q="+q, nil)))
		return string(b)
	}
	for q, want := range map[string]string{"sapphire+ring": "Sapphire Ring", "saphirring": "Sapphire Ring", "sekhema": "Sekhema Sandals", "schwert": "One Hand Swords"} {
		if got := find(q); !strings.Contains(got, want) {
			t.Errorf("%s: %.200s", q, got)
		}
	}
	if got := find("xyzzy"); got != `{"bases":[]}` {
		t.Errorf("nothing: %s", got)
	}
	for body, want := range map[string]string{`{"base":"Nope","level":80}`: "input.invalid", `{"base":"Sapphire Ring","level":0}`: "input.invalid", `{"text":"hello"}`: "craft.noitem", `{"goals":[]}`: "input.invalid"} {
		if v, _ := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(body))).(map[string]string); v["error"] != want {
			t.Errorf("%s: %v", body, v)
		}
	}
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"base":"Shortsword","level":82}`)))
	b, _ := json.Marshal(a.handleCraftChoices(nil, httptest.NewRequest("GET", "/api/craft/choices", nil)))
	if !strings.Contains(string(b), "Physical Damage") || !strings.Contains(string(b), `"level":82`) {
		t.Errorf("a sword: %.300s", b)
	}
}

// Every reason has its words, on the card and in the window.
func TestCraftWords(t *testing.T) {
	raw, _ := webFS.ReadFile("web/lang/en.json")
	var en map[string]string
	json.Unmarshal(raw, &en)
	want := []string{"craft.e_prices"}
	for _, code := range craftErrors {
		switch code {
		case "goals", "noitem", "base", "unique", "unknown", "short":
			want = append(want, "err.craft."+code)
			if code == "short" || code == "unknown" { // on the card (itemcard.go)
				want = append(want, "craft.note_"+code, "craft.note_"+code+"_text")
			}
		default:
			want = append(want, "craft.e_"+code, "craft.e_"+code+"_text")
		}
	}
	for _, kind := range []string{"best", "on", "cheap", "fast", "safe"} {
		want = append(want, "craft.way_"+kind, "craft.hint_"+kind)
	}
	for _, b := range craft.Bases() {
		want = append(want, "craft.c."+b.Class)
	}
	slices.Sort(want)
	for _, k := range slices.Compact(want) {
		if en[k] == "" && k != "err.craft.goals" {
			t.Errorf("no words for %s", k)
		}
	}
}

// What the build's author wears is found by its exact words: the tier they have, or the best the item can have below it.
func TestCraftBuild(t *testing.T) {
	a := craftTest(t)
	a.set.BuildDir = t.TempDir()
	write := func(slots string) {
		os.WriteFile(filepath.Join(a.set.BuildDir, "Mine.build"), []byte(`{"name":"Mine","ascendancy":"Warrior2","inventory_slots":[`+slots+`]}`), 0o600)
		a.set.BuildOpen = "Mine.build"
	}
	wishes := func(base string, level int) string {
		a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"base":"`+base+`","level":`+strconv.Itoa(level)+`}`)))
		b, _ := json.Marshal(a.handleCraftChoices(nil, httptest.NewRequest("GET", "/api/craft/choices", nil)))
		var out struct{ Choices []struct{ Build string } }
		json.Unmarshal(b, &out)
		var ids []string
		for _, c := range out.Choices {
			if c.Build != "" {
				ids = append(ids, c.Build)
			}
		}
		slices.Sort(ids)
		return strings.Join(ids, " ")
	}
	if got := wishes("Sekhema Sandals", 82); got != "" {
		t.Errorf("without a build: %s", got)
	}
	write(`{"inventory_id":"Boots1","additional_text":"Flexile Sabatons\n1. +85 to maximum Life\n2. +31% to Cold Resistance\n3. 25% increased Movement Speed\n4. Something the author says"},
		{"inventory_id":"Ring1","additional_text":"Topaz Ring\n1. +31% to Fire Resistance"},{"inventory_id":"Ring2","additional_text":"Ruby Ring\n1. +16% to Cold Resistance"},
		{"inventory_id":"Gloves1","additional_text":"Life and attack speed"}`)
	for _, c := range []struct {
		base  string
		level int
		want  string
	}{
		{"Sekhema Sandals", 82, "ColdResist6 IncreasedLife6 MovementVelocity4"},
		{"Sekhema Sandals", 20, "ColdResist2 IncreasedLife3 MovementVelocity2"}, // no better than its level allows
		{"Ruby Ring", 82, "ColdResist3"},                                        // its own kind first
		{"Sapphire Ring", 82, "FireResist6"},
		{"Suede Bracers", 82, ""}, // nothing in the game's words
		{"Jade Amulet", 82, ""},
	} {
		if got := wishes(c.base, c.level); got != c.want {
			t.Errorf("%s, level %d: %s, want %s", c.base, c.level, got, c.want)
		}
	}

	// Rarity is a prefix and a suffix with the same words: two lines are two wishes.
	write(`{"inventory_id":"Ring1","additional_text":"Ruby Ring\n1. 12% increased Rarity of Items found\n2. 9% increased Rarity of Items found"}`)
	if got := strings.Fields(wishes("Ruby Ring", 82)); len(got) != 2 || strings.Contains(got[0], "Prefix") == strings.Contains(got[1], "Prefix") {
		t.Errorf("rarity twice: %v", got)
	}
}

// The first thing after a click: did it work?
func TestCraftNews(t *testing.T) {
	a := craftTest(t)
	st := &a.tools.craft
	see := func(text string) map[string]any {
		t.Helper()
		a.pressed(t, text)
		craftWaits(t, a)
		return a.craftView(false)
	}
	set := func(body string) {
		t.Helper()
		if _, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(body))).(map[string]any); !ok {
			t.Fatalf("%s refused", body)
		}
		craftWaits(t, a)
	}
	const cold = "{ Suffix Modifier \"of the Walrus\" (Tier: 4) — Elemental, Cold, Resistance }\n+28(26-30)% to Cold Resistance\n"
	if v := see(bootsText(t)); v["news"] != nil {
		t.Fatalf("news of an item never seen: %+v", v["news"])
	}
	set(`{"goals":["FireResist5","ColdResist5"]}`)
	if n := see(bootsText(t))["news"].(*craftNews); !n.Same || n.Missed {
		t.Errorf("nothing changed: %+v", n)
	}
	craftWaits(t, a)
	base := craft.FindBase("Sekhema Sandals")
	better := strings.Replace(bootsText(t), "--------\nEvasion", "--------\nQuality: +20% (augmented)\nEvasion", 1)
	if better == bootsText(t) {
		better = strings.Replace(bootsText(t), "--------\n", "--------\nQuality: +20% (augmented)\n", 1)
	}
	see(better)
	if p := a.craftPlan(base); p.Spent != 0 || p.Unseen {
		t.Errorf("only better in quality: %+v", p)
	}
	see(bootsText(t))
	v := see(bootsText(t, cold))
	if n := v["news"].(*craftNews); n.Same || !slices.Equal(n.Gained, []int{3}) || len(n.Lost) != 0 || !v["item"].(map[string]any)["lines"].([]craftLine)[3].Goal {
		t.Errorf("cold resistance came: %+v", n)
	}
	if n := see(bootsText(t))["news"].(*craftNews); len(n.Lost) != 1 || !n.Lost[0].Goal || !strings.Contains(n.Lost[0].Text, "Cold") || n.Missed { // finished before: there was no click to miss
		t.Errorf("and went: %+v", n)
	}
	const mana = "{ Prefix Modifier \"Beryl\" (Tier: 10) — Mana }\n+30(25-34) to maximum Mana\n"
	if n := see(strings.Replace(bootsText(t, mana), "Movement Speed", "Movement Pace", 1))["news"].(*craftNews); !n.Missed {
		t.Errorf("more than one click: %+v", n)
	}
	see(bootsText(t))
	set(`{"way":"best"}`) // this one never comes to another pair, the cheap one does
	if n := see(strings.Replace(bootsText(t), "Sol Trail", "Doom Hoof", 1))["news"]; n != nil {
		t.Errorf("another pair is no news: %+v", n)
	}

	// Only this one: no way says to take another.
	set(`{"alone":true}`)
	if st.res.Err != "" || len(st.res.Ways) == 0 {
		t.Fatalf("with this one alone: %+v", st.res)
	}
	for _, w := range st.res.Ways {
		for _, s := range w.Path {
			if s.Do == "new" || s.Else != nil && s.Else.Do == "new" {
				t.Errorf("%s takes another", w.Kind)
			}
		}
	}
	set(`{"alone":false}`)
	if got := craftNew(a.craftPlan(craft.FindBase("Sekhema Sandals")), &craft.Item{}); got != 1 {
		t.Errorf("another one again: %v", got)
	}
	if l := a.handleCraft(nil, httptest.NewRequest("GET", "/api/craft", nil)).(map[string]any)["recent"].([]craftRecent); len(l) != 1 || l[0].Goals != 2 {
		t.Errorf("looked at last: %+v", l)
	}
}

// The money belongs to the item it was spent on, however the next one came in.
func TestCraftSpentAnew(t *testing.T) {
	a := craftTest(t)
	base := craft.FindBase("Sekhema Sandals")
	set := func(body string) {
		a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(body)))
		craftWaits(t, a)
	}
	a.pressed(t, bootsText(t))
	set(`{"goals":["FireResist5"],"spent":54}`)
	if p := a.craftPlan(base); !p.Done || p.Spent != 54 {
		t.Fatalf("finished: %+v", p)
	}
	text, _ := json.Marshal(bootsText(t))
	if set(`{"text":` + string(text) + `}`); a.craftPlan(base).Spent != 54 {
		t.Error("the same one put in again forgets the money")
	}
	if set(`{"base":"Sekhema Sandals","level":82}`); a.craftPlan(base).Spent != 0 || a.craftPlan(base).Done {
		t.Errorf("the next one: %+v", a.craftPlan(base))
	}
}

// A piece of the build is taken with its first goals: as a new one, or as the one that is worn.
func TestCraftFromBuild(t *testing.T) {
	a := gearTest(t, gearBoots)
	want := func(why string, rarity craft.Rarity, goals ...string) {
		t.Helper()
		it := a.tools.craft.item
		if it == nil || it.Base.En != "Flexile Sabatons" || it.Level != 82 || it.Rarity != rarity {
			t.Fatalf("%s: %+v", why, it)
		}
		if got := a.craftPlan(it.Base).Goals; !slices.Equal(got, goals) {
			t.Errorf("%s: goals %v, want %v", why, got, goals)
		}
	}
	setCraft(t, a, `{"slot":"Boots1","x":0,"first":["IncreasedLife9","ColdResist6"]}`)
	want("nothing worn", craft.Normal, "IncreasedLife9", "ColdResist6")
	setCraft(t, a, `{"slot":"Boots1","x":0,"first":["IncreasedLife9"]}`)
	want("what the player chose stays", craft.Normal, "IncreasedLife9", "ColdResist6")

	gearDo(t, a, "POST", "/api/craft/gear", `{"read":true}`)
	boots := gearItem("Boots", "Doom Trail", "Flexile Sabatons", `{ Prefix Modifier "Gazelle's" (Tier: 3) — Speed }`, "25% increased Movement Speed")
	if a.gearTook(boots) == nil {
		t.Fatal("not noted")
	}
	setCraft(t, a, `{"slot":"Boots1","x":0}`)
	want("the worn one", craft.Rare, "IncreasedLife9", "ColdResist6")
	if a.gearTook(boots) != nil {
		t.Error("crafting has begun, and a copy is still taken for a piece that is worn")
	}
	gearDo(t, a, "POST", "/api/craft/gear", `{"read":true}`)
	if setCraft(t, a, `{"pin":true}`); a.gearTook(boots) != nil {
		t.Error("pinned, and a copy is still taken for a piece that is worn")
	}
	if out, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"slot":"Helm1"}`))).(map[string]string); !ok || out["error"] != "input.invalid" {
		t.Error("a piece the build does not have")
	}
}

// What the clicks nobody copies can lead to: another item, and one that is rare already has another name.
func TestCraftAnew(t *testing.T) {
	step := func(do string) *craft.Step { return &craft.Step{Do: do} }
	way := func(back int, do string, miss ...string) *craft.Way {
		s := craft.Stage{Step: step(do), Back: back}
		for _, m := range miss {
			s.Miss = append(s.Miss, step(m))
		}
		return &craft.Way{Next: s.Step, Path: []craft.Stage{s}}
	}
	for _, c := range []struct {
		w         *craft.Way
		any, rare bool
	}{
		{nil, false, false},
		{way(-1, "exalt"), false, false},
		{way(-1, "exalt", "exalt"), false, false},
		{way(0, "new", "magic"), true, true},
		{way(0, "magic", "augment", "new"), true, false},
		{way(0, "alchemy", "new"), true, true},
		{way(-1, "exalt", "new", "magic", "regal"), true, true},
		{way(-1, "regal", "new", "magic"), true, false}, // the regal orb was for the one before
	} {
		if craftAnew(c.w, false) != c.any || craftAnew(c.w, true) != c.rare {
			t.Errorf("%+v: %v %v", c.w, craftAnew(c.w, false), craftAnew(c.w, true))
		}
	}
}

// Clicked again before the next way is there: it counts all the same.
func TestCraftClickedEarly(t *testing.T) {
	a := craftTest(t)
	st := &a.tools.craft
	a.pressed(t, bootsText(t))
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"goals":["ColdResist5"],"alone":true}`)))
	craftWaits(t, a)
	base := craft.FindBase("Sekhema Sandals")
	exalt := &craft.Step{Do: "exalt", Uses: []string{"exalted"}, Price: 2}
	way := &craft.Way{Kind: "best", Next: exalt, Path: []craft.Stage{{Step: exalt, Gets: []int{0}}}}
	const mana = "{ Prefix Modifier \"Beryl\" (Tier: 10) — Mana }\n+30(25-34) to maximum Mana\n"
	st.mu.Lock()
	st.res, st.kept = craftResult{Wait: true}, []*craft.Way{way}
	st.mu.Unlock()
	a.pressed(t, bootsText(t, mana))
	if p := a.craftPlan(base); p.Spent != 2 || st.tries != 1 || st.news.Missed {
		t.Errorf("spent %v, tries %d, news %+v", p.Spent, st.tries, st.news)
	}
	craftWaits(t, a)
}

func TestCraftPaid(t *testing.T) {
	item := func(r craft.Rarity, lines ...string) *craft.Found {
		f := &craft.Found{Item: craft.Item{Base: craft.FindBase("Ruby Ring"), Level: 80, Rarity: r}}
		for _, l := range lines {
			f.Lines = append(f.Lines, craft.Line{Text: []string{l}})
		}
		return f
	}
	anew, magic := &craft.Step{Do: "new", Price: 5}, &craft.Step{Do: "magic", Price: 1}
	w := &craft.Way{Next: anew, Path: []craft.Stage{{Step: anew}, {Step: magic}}}
	rare := item(craft.Rare, "a", "b", "c")
	for _, c := range []struct {
		now  *craft.Found
		cost float64
		ok   bool
	}{{item(craft.Normal), 5, true}, {item(craft.Magic, "x"), 6, true}, {item(craft.Magic, "x", "y"), 0, false}, {item(craft.Rare, "x"), 0, false}} {
		if cost, ok := paid(rare, c.now, w); cost != c.cost || ok != c.ok {
			t.Errorf("%d lines: %v, %v", len(c.now.Lines), cost, ok)
		}
	}
	// The way was about the one before, and the player took a new one (nixny, 30.12.): that and its first click count as well.
	exalt, chaos := &craft.Step{Do: "exalt", Price: 2}, &craft.Step{Do: "chaos", Price: 3}
	for why, w := range map[string]*craft.Way{
		"below the step":      {Next: exalt, Path: []craft.Stage{{Step: exalt, Miss: []*craft.Step{chaos, anew, magic}, Back: -1}}},
		"back to the start":   {Next: magic, Path: []craft.Stage{{Step: magic, Miss: []*craft.Step{anew}, Back: 0}}},
		"later on the way":    {Next: exalt, Path: []craft.Stage{{Step: exalt, Back: -1}, {Step: anew, Miss: []*craft.Step{magic}, Back: 0}}},
		"only with a new one": {Next: exalt, Path: []craft.Stage{{Step: exalt, Back: -1}}, Fresh: []craft.Stage{{Step: anew, Back: -1}, {Step: magic, Back: -1}}},
	} {
		if cost, ok := paid(rare, item(craft.Magic, "x"), w); cost != 6 || !ok {
			t.Errorf("%s: %v, %v", why, cost, ok)
		}
	}
	if cost, ok := paid(rare, item(craft.Magic, "x"), &craft.Way{Next: exalt, Path: []craft.Stage{{Step: exalt, Back: -1}}}); ok {
		t.Errorf("a way without a new one: %v", cost)
	}
	// Two magic ones with nothing in common are two items; one that lost its only line is the same.
	if n := craftChange(item(craft.Magic, "speed"), item(craft.Magic, "mana"), nil); n != nil {
		t.Errorf("another magic one: %+v", n)
	}
	// A Divine Orb: the same modifiers with other values are neither lost nor won.
	was, _ := craft.Read(ringText0 + coldText + manaText)
	now, _ := craft.Read(ringText0 + strings.Replace(coldText, "28(", "30(", 1) + manaText)
	if was == nil || now == nil {
		t.Fatal("the rings cannot be read")
	}
	if n := craftChange(was, now, nil); n == nil || len(n.Rolled) != 1 || len(n.Lost)+len(n.Gained) != 0 || n.Same {
		t.Errorf("other values: %+v", n)
	}
	if n := craftChange(item(craft.Magic, "speed"), item(craft.Magic), nil); n == nil || len(n.Lost) != 1 {
		t.Errorf("its only line gone: %+v", n)
	}
}

// A step of the way can be ticked off without copying the item, and the tick taken back (nixny, 30.12.). A copy, other goals or
// another item take the ticks away: then what is really on it counts.
func TestCraftTicks(t *testing.T) {
	a := craftTest(t)
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["FireResist5","ColdResist5","ChaosResist3"]}`)
	type view struct{ n, steps int }
	see := func() (v view) {
		x := a.craftView(true)
		v.n, _ = x["ticks"].(int)
		v.steps = len(x["ways"].([]craftWay)[0].Path)
		return
	}
	tick := func(n int) {
		t.Helper()
		setCraft(t, a, fmt.Sprintf(`{"ticks":%d,"at":%q}`, n, a.craftView(true)["at"]))
	}
	path := a.craftView(true)["ways"].([]craftWay)[0].Path
	if v := see(); v.n != 0 || v.steps < 2 {
		t.Fatalf("%+v", v)
	}
	tick(1)
	if v := see(); v.n != 1 || v.steps != len(path) {
		t.Errorf("one ticked off: %+v", v)
	}
	card := a.craftView(false)["ways"].([]craftWay)[0]
	if card.Next.Do != path[1].Do || !slices.Equal(card.Next.Names, path[1].Names) || len(card.Path) != len(path)-1 {
		t.Errorf("the card is at %v, want %v", card.Next, path[1])
	}
	tick(99)
	if v := see(); v.n != len(path) {
		t.Errorf("all ticked off: %+v", v)
	}
	if x := a.craftView(false); x["ticked"] != true {
		t.Error("the card still names a step")
	}
	tick(-1)
	if v := see(); v.n != 0 {
		t.Errorf("taken back: %+v", v)
	}
	setCraft(t, a, `{"ticks":1,"at":"0 best 0"}`)
	if v := see(); v.n != 0 {
		t.Errorf("a tick for a plan from before: %+v", v)
	}
	for why, change := range map[string]func(){
		"copied":      func() { a.pressed(t, bootsText(t)) },
		"other goals": func() { setCraft(t, a, `{"goals":["FireResist5","ColdResist5"]}`) },
		"another one": func() { setCraft(t, a, `{"base":"Sekhema Sandals","level":82}`) },
	} {
		setCraft(t, a, `{"goals":["FireResist5","ColdResist5","ChaosResist3"]}`)
		tick(1)
		if v := see(); v.n != 1 {
			t.Errorf("%s, before: %+v", why, v)
		}
		if change(); craftWaits(t, a).Wait {
			t.Fatal("no answer")
		}
		if v := see(); v.n != 0 {
			t.Errorf("%s: still ticked off, %+v", why, v)
		}
	}
}

// What was ticked off is paid, once the copy shows another item; several clicks at once are no click beside the plan.
func TestCraftTicksPaid(t *testing.T) {
	a := craftTest(t)
	st, base := &a.tools.craft, craft.FindBase("Sekhema Sandals")
	a.pressed(t, bootsText(t))
	setCraft(t, a, `{"goals":["ColdResist5"],"alone":true}`)
	exalt := &craft.Step{Do: "exalt", Uses: []string{"exalted"}, Price: 2}
	annul := &craft.Step{Do: "annul", Uses: []string{"annul"}, Price: 7}
	way := &craft.Way{Kind: "best", Next: exalt, Path: []craft.Stage{{Step: exalt, Gets: []int{0}}, {Step: annul}, {Step: exalt, Gets: []int{0}}}}
	const mana = "{ Prefix Modifier \"Beryl\" (Tier: 10) — Mana }\n+30(25-34) to maximum Mana\n"
	for _, x := range []struct {
		ticks int
		text  string
		spent float64
	}{{2, bootsText(t, mana), 9}, {2, bootsText(t, mana), 0}, {1, bootsText(t), 2}} { // the second: nothing has changed
		before := a.craftPlan(base).Spent
		st.mu.Lock()
		st.res = craftResult{Ways: []*craft.Way{way}, prices: st.res.prices}
		st.ticks = nil
		for _, s := range way.Path[:x.ticks] {
			st.ticks = append(st.ticks, stepKey(s))
		}
		st.mu.Unlock()
		a.pressed(t, x.text)
		if p := a.craftPlan(base); p.Spent-before != x.spent || st.news != nil && st.news.Missed || st.ticks != nil {
			t.Errorf("%d ticked off: spent %v, want %v, news %+v", x.ticks, p.Spent-before, x.spent, st.news)
		}
		craftWaits(t, a)
	}
}

// paid is what the clicks cost that craftSteps finds, and whether there are any.
func paid(old, now *craft.Found, w *craft.Way) (sum float64, ok bool) {
	steps := craftSteps(old, now, w)
	for _, s := range steps {
		sum += s.Price
	}
	return sum, len(steps) > 0
}

// What is spent stands against the average (nixny, 31.12.): a click without luck puts the player over it, a hit under it, and what
// is no luck at all, other goals, another way or new prices, does neither.
func TestCraftMean(t *testing.T) {
	way := func(left, works float64) *craft.Way { return &craft.Way{Mean: [3]float64{0, left, 0}, Works: works} }
	p := core.CraftPlan{}
	luck := func() float64 { return p.Spent + p.Left - p.Mean }
	for _, x := range []struct {
		why               string
		cost, left, works float64
		moved             bool
		luck, mean        float64
	}{
		{"the start", 0, 150, 1, false, 0, 150},
		{"a miss", 6, 150, 1, true, 6, 150},
		{"a hit", 6, 90, 1, true, -48, 150},
		{"other goals", 0, 200, 1, false, -48, 260},
		{"a loss", 10, 230, 1, true, -8, 260},
		{"a way that may fail", 0, 50, 0.9, false, 22, 0},
		{"and back", 0, 50, 1, false, 0, 72},
	} {
		p.Spent += x.cost
		if craftMean(&p, way(x.left, x.works), x.moved); x.works == 1 && math.Abs(luck()-x.luck) > 1e-9 || math.Abs(p.Mean-x.mean) > 1e-9 {
			t.Errorf("%s: luck %v, mean %v", x.why, luck(), p.Mean)
		}
	}
	was := []core.CraftUse{{ID: "a", N: 1}}
	p = core.CraftPlan{Used: was}
	craftUse(&p, []*craft.Step{{Do: "new", Price: 5}, {Do: "exalt", Uses: []string{"a", "omen"}, Price: 2}})
	if p.Spent != 7 || !slices.Equal(p.Used, []core.CraftUse{{ID: "a", N: 2}, {ID: "new", N: 1}, {ID: "omen", N: 1}}) || was[0].N != 1 {
		t.Errorf("used: %+v, before %+v", p, was)
	}
}

// Clicks nobody copied are counted as often as they are needed on average, less those that are known.
func TestCraftGuess(t *testing.T) {
	magic, anew, regal := &craft.Step{Do: "magic", Uses: []string{"m"}, Price: 1}, &craft.Step{Do: "new", Price: 5}, &craft.Step{Do: "regal", Uses: []string{"r"}, Price: 3}
	g := &craftGuess{uses: []craft.Use{{Step: magic, Times: 12.4}, {Step: anew, Times: 11.4}, {Step: regal, Times: 2}}, seen: []*craft.Step{magic, anew, magic}}
	count := func(after *craft.Way) map[string]int {
		n := map[string]int{}
		for _, s := range g.steps(after) {
			n[s.Do]++
		}
		return n
	}
	if n := count(&craft.Way{Uses: []craft.Use{{Step: magic, Times: 4}, {Step: anew, Times: 4}, {Step: regal, Times: 3}}}); n["magic"] != 6 || n["new"] != 6 || n["regal"] != 0 {
		t.Errorf("up to a hit: %v", n)
	}
	if n := count(nil); n["magic"] != 10 || n["new"] != 10 || n["regal"] != 2 {
		t.Errorf("up to the end: %v", n)
	}
}

// The card asks for a copy only after a hit. One that comes after a while had tries before it that nobody copied, and they are counted
// as a guess; one that comes at once had none, and is exact.
func TestCraftUnseen(t *testing.T) {
	for wait, unseen := range map[time.Duration]bool{0: false, time.Minute: true} {
		a := craftTest(t)
		st := &a.tools.craft
		base := craft.FindBase("Sekhema Sandals")
		item := func(r craft.Rarity, ids ...string) *craft.Found {
			f := &craft.Found{Item: craft.Item{Base: base, Level: 82, Rarity: r}}
			for _, id := range ids {
				m := craft.ByID(id)
				f.Mods = append(f.Mods, craft.Have{Mod: m})
				f.Lines = append(f.Lines, craft.Line{Mod: m, Text: []string{id}})
			}
			return f
		}
		a.craftPressed(item(craft.Normal), "white")
		if _, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"goals":["MovementVelocity5","FireResist5"],"way":"cheap"}`))).(map[string]any); !ok {
			t.Fatal("refused")
		}
		craftWaits(t, a)
		st.mu.Lock()
		magic, anew := &craft.Step{Do: "magic", Uses: []string{"m"}, Price: 1}, &craft.Step{Do: "new", Price: 5}
		st.res.Ways = []*craft.Way{{Kind: "cheap", Next: magic, Works: 1, Path: []craft.Stage{{Step: magic, Gets: []int{0}, Miss: []*craft.Step{anew}}}, Uses: []craft.Use{{Step: magic, Times: 12}, {Step: anew, Times: 11}}}}
		st.with = st.with.Add(-wait)
		st.mu.Unlock()
		a.craftPressed(item(craft.Magic, "MovementVelocity5"), "hit")
		craftWaits(t, a)
		p := a.craftPlan(base)
		n := 0
		for _, u := range p.Used {
			n += u.N
		}
		if p.Unseen != unseen || n != map[bool]int{false: 1, true: 23}[unseen] || p.Mean <= 0 {
			t.Errorf("after %v: %+v", wait, p)
		}
	}
}

// A sword with a fractured modifier, bought like this (nixny, 31.12.): Crew goes on with it and never advises a white one, which
// would not have it. What was tried on others before counts for nothing, and it is no hit.
func TestCraftFractured(t *testing.T) {
	a := craftTest(t)
	const head = "Item Class: Two Hand Swords\nRarity: "
	const level = "Greatsword\n--------\nItem Level: 81\n--------\n"
	melee := "{ Fractured Suffix Modifier \"of Battle\" (Tier: 2) — Attack }\n+4 to Level of all Melee Skills\n"
	stun := "{ Suffix Modifier \"of the Champion\" (Tier: 1) }\nCauses 80(71-80)% increased Stun Buildup\n"
	a.pressed(t, head+"Magic\nGreatsword of the Champion\n--------\nItem Level: 81\n--------\n"+stun)
	setCraft(t, a, `{"goals":["GlobalMeleeSkillGemLevelTwoHandWeapon4","LocalIncreasedPhysicalDamagePercent7","LocalIncreasedAttackSpeed7"]}`)
	setCraft(t, a, `{"spent":12}`)
	if v := a.craftView(true); v["new"] != 1.0 {
		t.Fatalf("a plain one: a new one costs %v", v["new"])
	}
	sword := head + "Rare\nApocalypse Needle\n" + level + melee + stun
	a.pressed(t, sword)
	anew := func(r craftResult) bool {
		return slices.ContainsFunc(r.Ways, func(w *craft.Way) bool {
			return slices.ContainsFunc(w.Uses, func(u craft.Use) bool { return u.Do == "new" })
		})
	}
	r := craftWaits(t, a)
	v := a.craftView(true)
	if goals := v["goals"].([]craftGoal); len(goals) != 3 || goals[0].Have == nil {
		t.Fatalf("the fractured goal is not seen: %+v", goals)
	}
	if len(r.Ways) == 0 || anew(r) || v["new"] != -1.0 {
		t.Errorf("fractured: %d ways, with a white one %v, new %v", len(r.Ways), anew(r), v["new"])
	}
	if v["news"] != nil || v["spent"] != 0.0 {
		t.Errorf("bought like this: news %+v, spent %v", v["news"], v["spent"])
	}
	// A tier lower costs less, two tiers still less; what is there stays as it is.
	type less struct {
		Wait bool
		Less []struct {
			Lower       int
			Cost, Works float64
			Goals       []struct{ ID string }
		}
	}
	var low less
	for t0 := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		low = less{}
		b, _ := json.Marshal(a.handleLess(nil, httptest.NewRequest("GET", "/api/craft/less", nil)))
		if json.Unmarshal(b, &low); !low.Wait {
			break
		}
		if time.Since(t0) > time.Minute {
			t.Fatal("no cost of lower goals")
		}
	}
	if now := craftChosen(r.Ways, "").Mean[craft.Middle]; len(low.Less) != 2 || low.Less[0].Cost <= 0 || low.Less[0].Cost > 0.6*now || low.Less[1].Cost >= low.Less[0].Cost {
		t.Errorf("lower goals than for %.0f: %+v", now, low.Less)
	} else if g := low.Less[1].Goals; g[0].ID != "GlobalMeleeSkillGemLevelTwoHandWeapon4" || g[1].ID != "LocalIncreasedPhysicalDamagePercent5" || g[2].ID != "LocalIncreasedAttackSpeed5" {
		t.Errorf("two tiers lower: %+v", g)
	}
	setCraft(t, a, `{"alone":false}`)
	if r = craftWaits(t, a); !anew(r) {
		t.Error("asked for, new ones are still not counted")
	}
	setCraft(t, a, `{"alone":true}`)
	if r = craftWaits(t, a); anew(r) {
		t.Error("taken back, and new ones are still counted")
	}
	// A Bloodmark brought something else: that stays for good, so only another one can have the goals. Whoever has no other is told so.
	chain := head + "Rare\nApocalypse Needle\nVeridical Chain\n--------\nItem Level: 82\n--------\n{ Suffix Modifier \"of the Infinite\" (Tier: 1) — Attribute }\n+24(23-24) to all Attributes\n{ Fractured Suffix Modifier \"of Blood\" }\nGrants Skill: Unleash\n"
	a.pressed(t, strings.Replace(chain, "Two Hand Swords", "Amulets", 1))
	setCraft(t, a, `{"goals":["AllAttributes7","ConquerorsAmuletBloodGroundBoost1"]}`)
	if r = craftWaits(t, a); r.Err != "" || len(r.Ways) == 0 || !r.Ways[0].Dead || r.Ways[0].Next.Do != "new" {
		t.Errorf("another one is fractured: %+v", r)
	}
	setCraft(t, a, `{"alone":true}`)
	if r = craftWaits(t, a); r.Err != "together" {
		t.Errorf("another one is fractured, and there is no new one: %q", r.Err)
	}
	a.pressed(t, sword)
	setCraft(t, a, `{"goals":["GlobalMeleeSkillGemLevelTwoHandWeapon4","LocalIncreasedPhysicalDamagePercent7","LocalIncreasedAttackSpeed7"]}`)
	craftWaits(t, a)
	// The trade site looks for a finished one: every goal, whether it was put on or is fractured.
	search := func(s soldItem) string {
		u, err := url.Parse(tradeURL("Test", s))
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("q")
	}
	one := func(stat, least, more string) string {
		return `{"filters":[{"id":"explicit.` + stat + `","value":{"min":` + least + `}},{"id":"fractured.` + stat + `","value":{"min":` + least + `}}` + more + `],"type":"count","value":{"min":1}}`
	}
	want := `{"query":{"filters":{"type_filters":{"filters":{"rarity":{"option":"rare"}}}},"stats":[` + one("stat_9187492", "4", "") + `,` + one("stat_1509134228", "155", "") + `,` + one("stat_210067635", "23", `,{"id":"crafted.stat_210067635","value":{"min":23}}`) +
		`],"status":{"option":"securable"},"type":"Greatsword"},"sort":{"price":"asc"}}`
	if got := search(a.craftSold()); got != want {
		t.Errorf("finished ones:\n%s\nwant\n%s", got, want)
	}
	// And from the item card for one like it, with what is fractured on it.
	f, err := craft.Read(sword)
	if err != nil {
		t.Fatal(err)
	}
	want = `{"query":{"filters":{"type_filters":{"filters":{"rarity":{"option":"rare"}}}},"stats":[{"filters":[{"id":"fractured.stat_9187492","value":{"min":4}}],"type":"and"},` +
		`{"filters":[{"id":"explicit.stat_791928121","value":{"min":71}}],"type":"count","value":{"min":1}}],"status":{"option":"securable"},"type":"Greatsword"},"sort":{"price":"asc"}}`
	if got := search(soldLike(f)); got != want {
		t.Errorf("one like it:\n%s\nwant\n%s", got, want)
	}
	b, _ := json.Marshal(a.handleCraftChoices(nil, httptest.NewRequest("GET", "/api/craft/choices", nil)))
	if !strings.Contains(string(b), `"from":"essence","by":"Perfect Essence of Abrasion","rare":true`) {
		t.Errorf("which essence is not said: %.600s", b)
	}
}
