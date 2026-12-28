package triggers

import "testing"

// The standard lines off as a whole: the crew's own come where they can, and a card without one has none, also not the
// general ones ("Level {Zahl}!"). What the crew chose line by line stays as it is.
func TestOwnLinesOnly(t *testing.T) {
	ls := &LineSet{Off: []string{"roast/1"}}
	for _, g := range []string{"roast", "death", "streak", "level", "crew"} {
		if _, err := ls.AddOwn(g, "own "+g); err != nil {
			t.Fatal(err)
		}
	}
	deaths := []Death{{Deaths: 35}, {Deaths: 69}, {Deaths: 100}, {Deaths: 1100}, {Deaths: 42}, {Deaths: 3, Streak: 3}, {Deaths: 4, Streak: 30}, {Deaths: 7, CrewDeaths: 250}}
	lines := func(ls *LineSet) (std, own int) {
		var cards []Card
		for _, d := range deaths {
			d.Name, d.Lines = "Anna", ls
			cards = append(cards, ForDeath(d)...)
		}
		for level := 15; level <= 100; level++ {
			if c, ok := ForLevelWith("Anna", level, nil, ls); ok {
				cards = append(cards, c)
			}
		}
		for _, c := range cards {
			switch {
			case c.Line == nil:
			case c.Line.Text == "":
				std++
			default:
				own++
			}
		}
		return std, own
	}
	if std, own := lines(ls.OwnOnly()); std != 0 || own < 20 {
		t.Errorf("only its own: %d standard lines, %d of the crew's", std, own)
	}
	if std, own := lines((*LineSet)(nil).OwnOnly()); std != 0 || own != 0 {
		t.Errorf("a crew without own lines: %d and %d", std, own)
	}
	if std, own := lines(ls.OwnOnly().Alone()); std != 0 || own == 0 {
		t.Errorf("solo: %d and %d", std, own)
	}
	if std, _ := lines(ls); std == 0 || len(ls.Off) != 1 {
		t.Errorf("back on: %d standard lines, off %v", std, ls.Off)
	}
}
