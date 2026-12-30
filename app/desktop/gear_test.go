package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"poecrew/app/core"
	"poecrew/app/craft"
)

type gearSeen struct {
	Build   string
	Level   int
	Reading bool
	Error   string
	Pieces  []struct {
		Slot, Base, Unique string
		First              int
		Goals              []struct {
			ID   string
			Have *int
		}
		Cost *rung
		Worn *struct {
			Name string
			Have int
		}
	}
	Wait  bool
	Rungs []struct {
		ID   string
		Cost float64
		Err  string
		Wait bool
	}
}

func gearDo(t *testing.T, a *app, method, path, body string) (out gearSeen) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	var v any
	switch {
	case strings.HasPrefix(path, "/api/craft/ladder"):
		v = a.handleLadder(nil, r)
	case method == "POST":
		v = a.handleGearSet(nil, r)
	default:
		v = a.handleGear(nil, r)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func gearTest(t *testing.T, slots string) *app {
	t.Helper()
	a := craftTest(t)
	a.set.BuildDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(a.set.BuildDir, "Mine.build"), []byte(`{"name":"Mine","ascendancy":"Warrior2","inventory_slots":[`+slots+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a.set.BuildOpen = "Mine.build"
	return a
}

const gearBoots = `{"inventory_id":"Boots1","additional_text":"Flexile Sabatons\n1. +6% to Fire Resistance\n2. +140 to maximum Life\n3. +31% to Cold Resistance\n4. 25% increased Movement Speed\n5. Something the author says"}`

func gearItem(class, name, base string, lines ...string) string {
	return "Item Class: " + class + "\nRarity: Rare\n" + name + "\n" + base + "\n--------\nItem Level: 82\n--------\n" + strings.Join(lines, "\n") + "\n"
}

// The build's pieces come with what they are wanted for, the best tiers first; what cannot be crafted has no goals.
func TestGearPieces(t *testing.T) {
	if got := gearDo(t, craftTest(t), "GET", "/api/craft/gear", ""); len(got.Pieces) != 0 || got.Build != "" {
		t.Errorf("without a build: %+v", got)
	}
	a := gearTest(t, gearBoots+`,{"inventory_id":"Gloves1","additional_text":"Life and attack speed"},{"inventory_id":"Belt1","unique_name":"Headhunter","additional_text":"Heavy Belt"},
		{"inventory_id":"Helm1","level_interval":[1,20],"additional_text":"Rusted Greathelm\n1. +20 to maximum Life"}`)
	got := gearDo(t, a, "GET", "/api/craft/gear", "")
	if got.Build != "Mine" || got.Level != 82 || len(got.Pieces) != 2 {
		t.Fatalf("%+v", got)
	}
	var ids []string
	for _, g := range got.Pieces[0].Goals {
		ids = append(ids, g.ID)
	}
	if p := got.Pieces[0]; p.Slot != "Boots1" || len(ids) != 4 || !strings.HasPrefix(ids[0], "IncreasedLife") || !strings.HasPrefix(ids[3], "FireResist") || p.First != 3 || p.Worn != nil {
		t.Errorf("boots: %v %+v", ids, p)
	}
	if p := got.Pieces[1]; p.Unique != "Headhunter" || len(p.Goals) != 0 || p.Cost != nil {
		t.Errorf("a unique belt: %+v", p)
	}
	for t0 := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if c := gearDo(t, a, "GET", "/api/craft/gear", "").Pieces[0].Cost; c != nil {
			if c.Cost <= 0 || c.Steps <= 0 || c.Err != "" {
				t.Errorf("cost: %+v", c)
			}
			break
		}
		if time.Since(t0) > time.Minute {
			t.Fatal("no cost")
		}
	}
}

// Every rung is what the window says for these goals, and one more never costs less.
func TestGearLadder(t *testing.T) {
	a := gearTest(t, gearBoots)
	var ids []string
	for _, g := range gearDo(t, a, "GET", "/api/craft/gear", "").Pieces[0].Goals {
		ids = append(ids, g.ID)
	}
	path := "/api/craft/ladder?base=Flexile+Sabatons&level=82&goals=" + strings.Join(ids, ",")
	got := gearDo(t, a, "GET", path, "")
	if !got.Wait || len(got.Rungs) != 4 {
		t.Fatalf("%+v", got)
	}
	for t0 := time.Now(); got.Wait; got = gearDo(t, a, "GET", path, "") {
		if time.Sleep(10 * time.Millisecond); time.Since(t0) > 2*time.Minute {
			t.Fatal("no ladder")
		}
	}
	before := 0.0
	for i, r := range got.Rungs {
		if r.ID != ids[i] || r.Err != "" || r.Cost < before*0.99 {
			t.Errorf("rung %d: %+v after %f", i, r, before)
		}
		before = r.Cost
	}
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(`{"base":"Flexile Sabatons","level":82}`)))
	a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(fmt.Sprintf(`{"goals":["%s"]}`, strings.Join(ids[:3], `","`)))))
	if w := craftChosen(craftWaits(t, a).Ways, ""); w == nil || w.Mean[craft.Middle] != got.Rungs[2].Cost {
		t.Errorf("the window says %+v, the ladder %f", w, got.Rungs[2].Cost)
	}
	if here := gearDo(t, a, "GET", "/api/craft/ladder", ""); len(here.Rungs) != 3 || here.Wait || here.Rungs[2].Cost != got.Rungs[2].Cost {
		t.Errorf("of the item at hand: %+v", here)
	}
	for _, bad := range []string{"base=Nothing&level=82", "base=Flexile+Sabatons&level=0", "base=Flexile+Sabatons&level=x"} {
		if e := gearDo(t, a, "GET", "/api/craft/ladder?"+bad, "").Error; e != "input.invalid" {
			t.Errorf("%s: %q", bad, e)
		}
	}
	if x := gearDo(t, a, "GET", "/api/craft/ladder?base=Flexile+Sabatons&level=82&goals=nope,"+ids[0], ""); len(x.Rungs) != 1 {
		t.Errorf("an unknown goal: %+v", x)
	}
}

// Without prices the window is told so once, and they are asked for again when there are some.
func TestGearNoPrices(t *testing.T) {
	a := gearTest(t, gearBoots)
	have := a.tools.prices.have.Load()
	a.tools.prices.have.Store(&[2]*digest{{Hour: 1}, nil}) // no league at all
	wait := func(want string) {
		t.Helper()
		for t0 := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			if c := gearDo(t, a, "GET", "/api/craft/gear", "").Pieces[0].Cost; c != nil {
				if c.Err != want {
					t.Errorf("%+v, want %q", c, want)
				}
				return
			}
			if time.Since(t0) > time.Minute {
				t.Fatal("no answer")
			}
		}
	}
	a.tools.prices.now = &digest{Hour: a.tools.prices.now.Hour}
	was := have[0]
	wait("prices")
	a.tools.prices.now = was
	a.tools.prices.have.Store(have)
	wait("")
}

// While the player reads theirs in, what is copied is worn. Nobody has three rings, and the same piece copied again after a
// click is not another one.
func TestGearWorn(t *testing.T) {
	a := gearTest(t, gearBoots+`,{"inventory_id":"Ring1","additional_text":"Topaz Ring\n1. +31% to Fire Resistance"},{"inventory_id":"Ring2","additional_text":"Ruby Ring\n1. +16% to Cold Resistance"}`)
	boots := gearItem("Boots", "Doom Trail", "Flexile Sabatons", `{ Prefix Modifier "Gazelle's" (Tier: 3) — Speed }`, "25% increased Movement Speed")
	ring := func(name, base, line string) string {
		return gearItem("Rings", name, base, `{ Suffix Modifier "of the Volcano" (Tier: 3) — Elemental, Fire, Resistance }`, line)
	}
	if a.gearTook(boots) != nil {
		t.Fatal("nobody asked for it")
	}
	if got := gearDo(t, a, "POST", "/api/craft/gear", `{"read":true}`); !got.Reading {
		t.Fatal("not reading")
	}
	if text, base, level, goals := a.gearText("Boots1", 0); text != "" || base != "Flexile Sabatons" || level != 82 || len(goals) != 4 {
		t.Errorf("nothing worn yet: %q %q %d %v", text, base, level, goals)
	}
	if n := a.gearTook(boots); n == nil || *n != (gearNote{Slot: "Boots1", Kind: "Flexile Sabatons", Have: 1, Of: 4}) {
		t.Errorf("noted: %+v", n)
	}
	if text, _, _, _ := a.gearText("Boots1", 0); text != boots {
		t.Errorf("worn: %q", text)
	}
	if _, base, _, _ := a.gearText("Helm1", 0); base != "" {
		t.Errorf("no such slot: %q", base)
	}
	if n := a.gearTook(gearItem("Amulets", "Dread Idol", "Jade Amulet")); n == nil || n.Slot != "" || n.Kind != "Jade Amulet" {
		t.Errorf("not in the build: %+v", n)
	}
	if a.gearTook("a password") != nil || a.gearTook("Rarity: Currency\nExalted Orb\n--------\n") != nil {
		t.Error("boots are worn, the others not")
	}
	worn := func() (out []string) {
		for _, p := range gearDo(t, a, "GET", "/api/craft/gear", "").Pieces {
			s := p.Slot
			if p.Worn != nil {
				s = fmt.Sprint(s, " ", p.Worn.Name, " ", p.Worn.Have)
			}
			out = append(out, s)
		}
		return out
	}
	same := func(want ...string) {
		t.Helper()
		if got := worn(); !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	same("Boots1 Doom Trail 1", "Ring1", "Ring2")
	a.gearTook(ring("Old Loop", "Iron Ring", "+31(31-35)% to Fire Resistance"))
	a.gearTook(ring("Plain Loop", "Iron Ring", "+31(31-35)% to Fire Resistance"))
	if n := a.gearTook(ring("New Loop", "Ruby Ring", "+31(31-35)% to Fire Resistance")); n == nil || n.Slot != "Ring1" || n.Have != 1 {
		t.Errorf("of two rings where it fits better: %+v", n)
	}
	if text, base, _, _ := a.gearText("Ring1", 0); text != "" || base != "Topaz Ring" { // another kind of ring cannot become this one
		t.Errorf("a Ruby Ring where the build has a Topaz Ring: %q %q", text, base)
	}
	same("Boots1 Doom Trail 1", "Ring1 New Loop 1", "Ring2 Plain Loop 0")
	a.gearTook(strings.Replace(boots, "25%", "30%", 1)) // the same, changed
	if n := len(a.set.Worn[""]); n != 4 {
		t.Errorf("%d pieces kept, want 4", n)
	}
	a.gearTook("Item Class: Rings\nRarity: Unique\nThief's Torment\nRuby Ring\n--------\n")
	if got := worn(); len(got) != 3 || !strings.Contains(strings.Join(got, ","), "Thief's Torment 0") {
		t.Errorf("a unique ring: %q", got)
	}
	gearDo(t, a, "POST", "/api/craft/gear", `{"forget":"Boots1"}`)
	if got := worn(); got[0] != "Boots1" {
		t.Errorf("taken off: %q", got)
	}
	gearDo(t, a, "POST", "/api/craft/gear", `{"read":false}`)
	if a.gearTook(boots) != nil {
		t.Error("the reading has ended")
	}
	if e := gearDo(t, a, "POST", "/api/craft/gear", `{"text":"hello"}`).Error; e != "gear.not_worn" {
		t.Errorf("no item: %q", e)
	}
	b, _ := json.Marshal(boots)
	if got := gearDo(t, a, "POST", "/api/craft/gear", `{"text":`+string(b)+`}`); got.Pieces[0].Worn == nil {
		t.Error("pasted boots are worn")
	}
	gearDo(t, a, "POST", "/api/craft/gear", `{"forget":"*"}`)
	same("Boots1", "Ring1", "Ring2")
	if len(a.set.Worn) != 0 {
		t.Errorf("left over: %v", a.set.Worn)
	}
}

// Every character has their own, also under a new name.
func TestGearChars(t *testing.T) {
	a := gearTest(t, gearBoots)
	a.set.CharIDs = map[string]string{"1": "ada", "2": "bert"}
	a.set.Worn = map[string][]core.WornItem{"ada": {{Text: "A"}}, "bert": {{Text: "B"}}, "other": {{Text: "C"}}}
	a.renamedChars(map[string]string{"1": "bert", "2": "ada"})
	if w := a.set.Worn; w["bert"][0].Text != "A" || w["ada"][0].Text != "B" || len(w) != 3 {
		t.Errorf("%v", w)
	}
	two := []core.CharSeen{{Name: "Ada"}, {Name: "Cara"}}
	a.set.Worn[""] = []core.WornItem{{Text: "D"}}
	if a.wornBy(two[1], two) != "cara" || a.wornBy(two[1], two[1:]) != "" || a.wornBy(two[0], two[:1]) != "ada" {
		t.Error("whose pieces these are")
	}
}
