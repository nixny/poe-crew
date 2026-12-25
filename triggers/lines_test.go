package triggers

import (
	"slices"
	"testing"
)

// The crew's choice of lines: switched-off lines never come, own lines join their group and carry their text,
// limits and placeholders are checked, and without a choice everything is as in version 1.
func TestLineSet(t *testing.T) {
	var ls LineSet
	if _, err := ls.AddOwn("fix", "Zweiundvierzig"); err != ErrLineGroup {
		t.Fatalf("own line for fixed numbers: %v", err)
	}
	if _, err := ls.AddOwn("roast", "{Name} hat {Grund}"); err != ErrLineText {
		t.Fatalf("unknown placeholder: %v", err)
	}
	id, err := ls.AddOwn("roast", "  {Name},   schon wieder  ")
	if err != nil || id != "own:1" || ls.Own[0].Text != "{Name}, schon wieder" {
		t.Fatalf("add: %v %v %+v", id, err, ls.Own)
	}
	if err := ls.DeleteOwn(id); err != nil || len(ls.Own) != 0 {
		t.Fatalf("delete: %v", err)
	}
	if id, _ := ls.AddOwn("level", "Level {Zahl}, {Name}!"); id != "own:2" {
		t.Fatalf("a deleted number came again: %s", id)
	}
	for i := 0; i < MaxOwnLines-1; i++ {
		ls.AddOwn("crew", "Crew-Spruch")
	}
	if _, err := ls.AddOwn("crew", "einer zu viel"); err != ErrLineTooMany {
		t.Fatalf("limit: %v", err)
	}
	if ls.SetOff("roast/999", true) == nil || ls.SetOff("death/100/7", true) == nil || ls.SetOff("fix/43", true) == nil {
		t.Fatal("unknown standard line accepted")
	}

	// Roast rotation: switch off all but two standard lines, add one own line: three per round, own text carried.
	var rs LineSet
	for i := 2; i < pots["roast"]; i++ {
		rs.SetOff(LineID("roast", "", i), true)
	}
	rs.AddOwn("roast", "{Name}, das war nix.")
	var used []int
	seen := map[int]bool{}
	for k := 0; k < 3; k++ {
		c := ForDeath(Death{Name: "A", Deaths: 35, CrewDeaths: 1, Streak: 1, RoastsUsed: used, Lines: &rs})[0]
		used = append(used, c.Line.Idx)
		seen[c.Line.Idx] = true
		if c.Line.Idx >= OwnBase && c.Line.Text != "{Name}, das war nix." {
			t.Fatalf("own line without text: %+v", c.Line)
		}
	}
	if len(seen) != 3 || !seen[0] || !seen[1] || !seen[OwnBase+1] {
		t.Fatalf("round: %v", used)
	}
	if left := RoastsLeftIn(RoastPool(&rs), used); len(left) != 3 {
		t.Fatalf("a new round: %v", left)
	}

	// Level song: all three variants off and no own line: the general line; with an own one, that one.
	var lv LineSet
	for i := 0; i < pots["level/60"]; i++ {
		lv.SetOff(LineID("level", "60", i), true)
	}
	if c, _ := ForLevelWith("A", 60, nil, &lv); c.Line.Idx != -1 {
		t.Fatalf("general line: %+v", c.Line)
	}
	lv.AddOwn("level", "Sechzig!")
	if c, _ := ForLevelWith("A", 60, nil, &lv); c.Line.Text != "Sechzig!" || c.Line.N != 60 {
		t.Fatalf("own level line: %+v", c.Line)
	}

	// Fixed 42 off: a plain death without a line. Streak 2 off with an own streak line: the own one.
	var fx LineSet
	fx.SetOff("fix/42", true)
	fx.SetOff(LineID("streak", "", 0), true)
	fx.AddOwn("streak", "{Zahl} am Stück!")
	if c := ForDeath(Death{Deaths: 42, CrewDeaths: 1, Streak: 1, Rand: fixed(0.9), Lines: &fx})[0]; c.Line != nil {
		t.Fatalf("switched-off fixed line came: %+v", c.Line)
	}
	if c := ForDeath(Death{Deaths: 13, CrewDeaths: 1, Streak: 2, StreakList: new(bool), Rand: fixed(0.9), Lines: &fx})[0]; c.Line == nil ||
		c.Line.Text != "{Zahl} am Stück!" || c.Line.N != 2 {
		t.Fatalf("own streak line: %+v", c.Line)
	}

	// Without a choice: version 1 (same draws as before).
	for _, n := range []int{35, 69, 100, 1100, 42} {
		a := ForDeath(Death{Deaths: n, CrewDeaths: 250, Streak: 1, Rand: fixed(0.3)})
		b := ForDeath(Death{Deaths: n, CrewDeaths: 250, Streak: 1, Rand: fixed(0.3), Lines: &LineSet{}})
		if !slices.EqualFunc(a, b, func(x, y Card) bool { return *x.Line == *y.Line }) {
			t.Fatalf("%d: %+v / %+v", n, a, b)
		}
	}
}
