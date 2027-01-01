package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"poecrew/app/core"
	"poecrew/app/craft"
)

// The goals of a plan can be a choice: what is one stays one, a new goal that fits in no other way becomes one, and the number keeps
// within what there is.
func TestCraftChoice(t *testing.T) {
	b := craft.FindBase("Topaz Ring")
	p := core.CraftPlan{Base: b.En}
	say := func(p core.CraftPlan) string { return fmt.Sprint(p.Goals, " ", p.Any, " ", p.Need) }
	for i, c := range []struct {
		ids  []string
		any  []string // set before
		need int
		want string
	}{
		{ids: []string{"IncreasedLife6", "FireResist5", "ColdResist5"}, want: "[IncreasedLife6 FireResist5 ColdResist5] [] 0"},
		{ids: []string{"IncreasedLife6", "FireResist4", "ColdResist5"}, any: []string{"FireResist5", "ColdResist5"}, need: 1, want: "[IncreasedLife6 FireResist4 ColdResist5] [FireResist4 ColdResist5] 1"},
		{ids: []string{"IncreasedLife6", "FireResist4", "ColdResist5", "LightningResist5"}, want: "[IncreasedLife6 FireResist4 ColdResist5 LightningResist5] [FireResist4 ColdResist5] 1"},
		{ids: []string{"IncreasedLife6", "FireResist4", "ColdResist5", "LightningResist5", "ChaosResist4", "Strength4"}, need: 2, want: "[IncreasedLife6 FireResist4 ColdResist5 LightningResist5 ChaosResist4 Strength4] [FireResist4 ColdResist5 ChaosResist4 Strength4] 2"},
		{ids: []string{"IncreasedLife6", "FireResist4"}, want: "[IncreasedLife6 FireResist4] [FireResist4] 1"},
		{ids: []string{"IncreasedLife6", "NoSuchThing"}, want: "[IncreasedLife6] [] 0"},
	} {
		if c.any != nil {
			p.Any = c.any
		}
		if c.need > 0 {
			p.Need = c.need
		}
		if p = craftPick(p, c.ids, b); say(p) != c.want {
			t.Errorf("%d: %s, want %s", i, say(p), c.want)
		}
	}
}

// The window sets a choice, the answer knows it, and the trade site is asked for "two of these".
func TestCraftChoiceAsked(t *testing.T) {
	a := craftTest(t)
	set := func(body string) map[string]any {
		out, ok := a.handleCraftSet(nil, httptest.NewRequest("POST", "/api/craft", strings.NewReader(body))).(map[string]any)
		if !ok {
			t.Fatal("refused: " + body)
		}
		return out
	}
	set(`{"base":"Topaz Ring","level":82}`)
	set(`{"goals":["IncreasedLife6","FireResist5","ColdResist5","LightningResist5"]}`)
	mean := func() float64 {
		craftWaits(t, a)
		return a.craftView(true)["ways"].([]craftWay)[0].Mean[1]
	}
	all := mean()
	set(`{"pick":"FireResist5"}`)
	set(`{"pick":"ColdResist5"}`)
	out := set(`{"pick":"LightningResist5"}`)
	if out["need"] != 1 {
		t.Fatalf("need is %v", out["need"])
	}
	set(`{"need":2}`)
	if two := mean(); two >= all/2 {
		t.Errorf("two of three cost %.0f, all of them %.0f", two, all)
	}
	sold := a.craftSold()
	if len(sold.all) != 1 || len(sold.some) != 3 || sold.least != 2 {
		t.Errorf("looks for %+v", sold)
	}
	if g := a.craftView(true)["goals"].([]craftGoal); g[0].Any || !g[1].Any || !g[3].Any {
		t.Errorf("the goals are %+v", g)
	}
	// Two of them are there: done, whatever the third is.
	it := &craft.Found{Item: craft.Item{Base: craft.FindBase("Topaz Ring"), Level: 82, Rarity: craft.Rare}}
	for _, id := range []string{"IncreasedLife6", "FireResist5", "LightningResist6"} {
		it.Mods = append(it.Mods, craft.Have{Mod: craft.ByID(id)})
	}
	if goals := craftGoals(a.craftPlan(it.Base), it.Base); !craftDone(it, goals) {
		t.Error("two of three are not enough")
	} else if it.Mods = it.Mods[:2]; craftDone(it, goals) {
		t.Error("one of them is enough")
	}
	// A goal taken back has to be there again.
	set(`{"need":9}`)
	if out = set(`{"pick":"FireResist5"}`); out["need"] != 2 {
		t.Errorf("need is %v", out["need"])
	}
}

// Each click that is copied is counted once, and the file brings it back after a start.
func TestCraftCounts(t *testing.T) {
	a := craftTest(t)
	defer craft.SetLesson(nil)
	a.craftLearn()
	base := craft.FindBase("Sekhema Sandals")
	item := func(r craft.Rarity, ids ...string) *craft.Found {
		f := &craft.Found{Item: craft.Item{Base: base, Level: 82, Rarity: r}, Name: "x"}
		for _, id := range ids {
			m := craft.ByID(id)
			f.Mods, f.Lines = append(f.Mods, craft.Have{Mod: m}), append(f.Lines, craft.Line{Mod: m, Text: []string{id}})
		}
		return f
	}
	exalt, chaos := &craft.Step{Do: "exalt", Uses: []string{"Currency/CurrencyAddModToRare"}}, &craft.Step{Do: "chaos", Uses: []string{"Currency/CurrencyRerollRare"}}
	goals := []craft.Goal{{Mod: craft.ByID("FireResist5")}}
	old := item(craft.Rare, "IncreasedLife6")
	for _, c := range []struct {
		now    *craft.Found
		step   *craft.Step
		picked bool
		n      int
	}{
		{item(craft.Rare, "IncreasedLife6", "FireResist4"), exalt, false, 1},
		{item(craft.Rare, "IncreasedLife6", "FireResist8"), exalt, false, 2},
		{item(craft.Rare, "IncreasedLife6", "FireResist8"), exalt, true, 2}, // only hits are copied: it says nothing
		{item(craft.Rare, "IncreasedLife6", "ColdResist8"), exalt, true, 3},
		{item(craft.Rare, "ColdResist3"), chaos, false, 4},
		{item(craft.Rare, "IncreasedLife6"), chaos, false, 4},
		{item(craft.Rare, "IncreasedLife6", "ColdResist8", "FireResist3"), exalt, false, 4},
	} {
		if a.craftCount(old, c.now, []*craft.Step{c.step}, goals, c.picked); len(a.tools.rolls.throws) != c.n {
			t.Fatalf("%v: %d counted, want %d", c.now.Mods, len(a.tools.rolls.throws), c.n)
		}
	}
	if craft.Learnt() != 0 {
		t.Error("the averages move in the middle of an item")
	}
	a.craftLearn()
	if c := a.craftCounted(base); craft.Learnt() != 4 || c["n"] != 4 || c["top"] != 2 {
		t.Errorf("says %v, uses %d", c, craft.Learnt())
	}
	raw, _ := os.ReadFile(a.rollsPath())
	os.WriteFile(a.rollsPath(), append(raw, "rubbish\n\nweapon\t1\t2\n"...), 0o600)
	b := &app{settingsPath: a.settingsPath}
	if b.craftLearn(); !slices.Equal(b.tools.rolls.throws, a.tools.rolls.throws) {
		t.Errorf("read back: %v", b.tools.rolls.throws)
	}
}

// A Bloodmark takes one suffix and is fractured; nothing else looks like that.
func TestCraftBloodClicked(t *testing.T) {
	line := func(text string, fixed bool) craft.Line {
		return craft.Line{Have: craft.Have{Mod: craft.ByID("FireResist5"), Fractured: fixed}, Text: []string{text}}
	}
	item := func(l ...craft.Line) *craft.Found {
		return &craft.Found{Item: craft.Item{Base: craft.FindBase("Topaz Ring"), Level: 82, Rarity: craft.Rare}, Name: "x", Lines: l}
	}
	old, blood := item(line("a", false), line("b", false)), &craft.Step{Do: "blood"}
	for want, now := range map[*craft.Found]bool{
		item(line("a", false), line("c", true)):                   true,
		item(line("a", false), line("c", false)):                  false,
		item(line("a", true), line("b", false)):                   false,
		item(line("a", false), line("b", false), line("c", true)): false,
	} {
		if craftClicked(old, want, blood) != now {
			t.Errorf("%v: %v", want.Lines, !now)
		}
	}
}
