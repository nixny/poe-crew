package core

import (
	"testing"
	"time"
)

// AFK by mouse and keyboard alone: only while the game runs, only after AFKAfter, never where the system cannot say.
func TestAway(t *testing.T) {
	old := IdleSeconds
	defer func() { IdleSeconds = old }()
	for _, c := range []struct {
		playing bool
		secs    float64
		ok      bool
		away    bool
	}{
		{true, 91, true, true},
		{true, 89, true, false},
		{false, 3600, true, false},
		{true, 3600, false, false},
	} {
		IdleSeconds = func() (float64, bool) { return c.secs, c.ok }
		if got := Away(c.playing); got != c.away {
			t.Errorf("playing %v, idle %v (%v): away %v", c.playing, c.secs, c.ok, got)
		}
	}
}

// Version 1's rules: input counts only with the game in front, a controller counts, going away counts the whole
// pause, each step after it, the first input is back, a closed game starts as active.
func TestAFKFollowsVersion1(t *testing.T) {
	const step = 15 * time.Second
	t0 := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	var a AFK
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

	if away, _ := a.step(at(0), 0, false, true, step); away {
		t.Fatal("away at the start")
	}
	// Typing in the game keeps one active.
	if away, _ := a.step(at(60), 5*time.Second, false, true, step); away {
		t.Fatal("away while typing in the game")
	}
	// Tabbed out: typing elsewhere does not count; 90 s after the last input in the game it is away, and the whole
	// pause counts.
	if away, add := a.step(at(150), time.Second, false, false, step); !away || add != 95*time.Second {
		t.Fatalf("tabbed out: away %v add %v", away, add)
	}
	if away, add := a.step(at(165), time.Second, false, false, step); !away || add != step {
		t.Fatalf("still away: away %v add %v", away, add)
	}
	if a.Total != 110*time.Second || a.Max != 110*time.Second {
		t.Fatalf("total %v max %v", a.Total, a.Max)
	}
	// Back in the game with the controller: back at once.
	if away, add := a.step(at(180), 10*time.Minute, true, true, step); away || add != 0 {
		t.Fatalf("controller: away %v add %v", away, add)
	}
	// A closed game starts afresh as active, whatever the idle time says.
	a.Closed()
	if away, _ := a.step(at(4000), time.Hour, false, true, step); away {
		t.Fatal("away right after the game started again")
	}

	// Without the idle time nothing is known: not away.
	old := IdleSeconds
	defer func() { IdleSeconds = old }()
	IdleSeconds = func() (float64, bool) { return 0, false }
	var b AFK
	if away, _ := b.Step(at(0), step); away {
		t.Fatal("away without knowing")
	}
}

// Input time by kind counts only while the game is in front (version 1's input_kbm_s, input_pad_s).
func TestAFKInput(t *testing.T) {
	var a AFK
	now, s := time.Now(), 15*time.Second
	a.step(now, 2*time.Second, false, true, s)         // mouse and keyboard
	a.step(now.Add(s), 40*time.Second, true, true, s)  // a controller
	a.step(now.Add(2*s), time.Second, false, false, s) // tabbed out: nothing counts
	if a.KBM != s || a.Pad != s {
		t.Fatalf("kbm %v, pad %v", a.KBM, a.Pad)
	}
}
