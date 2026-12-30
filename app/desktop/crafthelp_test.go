package main

import (
	"encoding/json"
	"net/http/httptest"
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
	def := defaultHotkeys()["craft"]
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
	if a.tools.craft.front.Store(false); a.hotkeysHeld()["item"] == "" || a.hotkeysNow()["craft"] != def {
		t.Error("the other keys, or what the page shows, went with it")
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

// One press reads the clipboard once and shows what the player copied there.
func TestCraftKeyReads(t *testing.T) {
	a := craftTest(t)
	f := filepath.Join(t.TempDir(), "clip.txt")
	os.WriteFile(f, []byte(bootsText(t)), 0o600)
	t.Setenv("POECREW_DEV_CLIP", f)
	a.craftKey()
	craftWaits(t, a)
	if c := a.craftCard(time.Now()); c == nil || c["item"] == nil {
		t.Fatalf("not shown: %v", c)
	}
}

func TestCraftCard(t *testing.T) {
	a := craftTest(t)
	card := func() map[string]any { return a.craftCard(time.Now()) }
	if card() != nil {
		t.Fatal("a card before anything was pressed")
	}
	a.craftPressed("", true)
	if c := card(); c == nil || c["note"] != "noitem" {
		t.Fatalf("without an item: %v", c)
	}
	if c := a.craftCard(time.Now().Add(craftNoted + time.Second)); c != nil {
		t.Fatalf("the notice stays: %v", c)
	}

	// Nothing is wanted yet: the item, and what to do.
	boots := bootsText(t)
	a.craftPressed(boots, true)
	if r := craftWaits(t, a); r.Err != "goals" || card()["item"] == nil {
		t.Fatalf("without goals: %+v %v", r, card())
	}
	set := func(body string) map[string]any {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/craft", strings.NewReader(body))
		v, ok := a.handleCraftSet(nil, r).(map[string]any)
		if !ok {
			t.Fatalf("%s refused", body)
		}
		return v
	}
	set(`{"goals":["MovementVelocity5","IncreasedLife6","FireResist5","ColdResist5"],"limit":50}`)
	r := craftWaits(t, a)
	if r.Err != "" || len(r.Ways) == 0 {
		t.Fatalf("no ways: %+v", r)
	}
	c := card()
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
	a.craftPressed(after, true)
	if got := a.set.Craft[0].Spent; got != price {
		t.Fatalf("spent %v, want %v", got, price)
	}
	craftWaits(t, a)
	a.craftPressed(after, true) // copied again, but nothing has changed: it stays
	if card() == nil {
		t.Fatal("a click that changed nothing closes the card")
	}
	a.craftPressed(after, false) // nothing copied since: closed
	if card() != nil {
		t.Fatal("the same item once more does not close the card")
	}
	a.craftPressed(after, true)
	if c := card(); c == nil || c["wait"] == true || a.set.Craft[0].Spent != price {
		t.Fatalf("opened again: %v, spent %v", c, a.set.Craft[0].Spent)
	}
	a.craftPressed("", true) // nothing copied: closed
	if card() != nil {
		t.Fatal("without an item the card stays")
	}

	// All there.
	a.craftPressed(bootsText(t, "{ Suffix Modifier \"of the Walrus\" (Tier: 4) — Elemental, Cold, Resistance }\n+28(26-30)% to Cold Resistance\n"), true)
	craftWaits(t, a)
	if c := card(); c["done"] != true {
		t.Fatalf("all goals reached: %v", c)
	}
	a.craftPressed(boots, true) // the next pair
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
	a.craftPressed(boots, true)
	set(`{"goals":["LightningResist5"],"limit":50,"spent":48}`)
	set(`{"again":true}`)
	if f := a.tools.craft.item; f.Rarity != craft.Rare || len(f.Lines) != 3 {
		t.Fatalf("asking again leaves %+v", f)
	}

	// The example has a plan of its own; the player's boots have theirs.
	set(`{"demo":true}`)
	own := bootsText(t, "{ Suffix Modifier \"of the Thunderstorm\" (Tier: 4) — Elemental, Lightning, Resistance }\n+28(26-30)% to Lightning Resistance\n")
	a.craftPressed(own, true)
	if a.tools.craft.demo != nil {
		t.Fatal("the player's own boots get the example's goals")
	}

	// Finished. Something else in between, and Crew started again: the next pair starts at nothing.
	if !plan().Done || plan().Spent != 48 {
		t.Fatalf("finished: %+v", plan())
	}
	a.craftPressed("Item Class: Rings\nRarity: Normal\nRuby Ring\n--------\nItem Level: 80\n", true)
	a.tools.craft.mu.Lock()
	a.tools.craft.item, a.tools.craft.text = nil, ""
	a.tools.craft.mu.Unlock()
	a.craftPressed(boots, true)
	for _, p := range a.set.Craft {
		if p.Base == "Sekhema Sandals" && (p.Spent != 0 || p.Done || p.Limit != 50) {
			t.Errorf("the next pair: %+v", p)
		}
	}

	// Bases the player picks up cost nothing, and that is not the same as not said.
	set(`{"new":0}`)
	if got := craftNew(a.craftPlan(craft.FindBase("Sekhema Sandals"))); got != 0 {
		t.Errorf("a new one for nothing costs %v", got)
	}
	if got := craftNew(core.CraftPlan{}); got != 1 {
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
		{"new", rare, normal, true},
		{"new", rare, magic, false}, // any other one: craftPaid tells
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
			if code != "goals" {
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
		a.craftPressed(text, true)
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
	if got := craftNew(a.craftPlan(craft.FindBase("Sekhema Sandals"))); got != 1 {
		t.Errorf("another one again: %v", got)
	}
	if l := a.handleCraft(nil, nil).(map[string]any)["recent"].([]craftRecent); len(l) != 1 || l[0].Goals != 2 {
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
	a.craftPressed(bootsText(t), true)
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

// Clicked again before the next way is there: it counts all the same.
func TestCraftClickedEarly(t *testing.T) {
	a := craftTest(t)
	st := &a.tools.craft
	a.craftPressed(bootsText(t), true)
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"goals":["ColdResist5"],"alone":true}`)))
	craftWaits(t, a)
	base := craft.FindBase("Sekhema Sandals")
	exalt := &craft.Step{Do: "exalt", Uses: []string{"exalted"}, Price: 2}
	way := &craft.Way{Kind: "best", Next: exalt, Path: []craft.Stage{{Step: exalt, Gets: []int{0}}}}
	const mana = "{ Prefix Modifier \"Beryl\" (Tier: 10) — Mana }\n+30(25-34) to maximum Mana\n"
	st.mu.Lock()
	st.res, st.kept = craftResult{Wait: true}, []*craft.Way{way}
	st.mu.Unlock()
	a.craftPressed(bootsText(t, mana), true)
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
		if cost, ok := craftPaid(rare, c.now, w); cost != c.cost || ok != c.ok {
			t.Errorf("%d lines: %v, %v", len(c.now.Lines), cost, ok)
		}
	}
	// Two magic ones with nothing in common are two items; one that lost its only line is the same.
	if n := craftChange(item(craft.Magic, "speed"), item(craft.Magic, "mana"), nil); n != nil {
		t.Errorf("another magic one: %+v", n)
	}
	if n := craftChange(item(craft.Magic, "speed"), item(craft.Magic), nil); n == nil || len(n.Lost) != 1 {
		t.Errorf("its only line gone: %+v", n)
	}
}
