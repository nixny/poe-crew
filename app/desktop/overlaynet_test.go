package main

import (
	"testing"
	"time"
)

// What the overlay is told about the crew's way over Tailscale: only this app's own side, only while the app is
// awake, and nothing for an app whose way is Discord anyway.
func TestNetState(t *testing.T) {
	const addr = "http://100.64.0.1:47821"
	for _, c := range []struct {
		name                           string
		awake, crew, only, up          bool
		addr                           string
		builtin, system, offline, meet bool
		want                           string
	}{
		{"built-in Tailscale, way open", true, true, false, true, addr, true, false, false, false, ""},
		{"installed Tailscale, way open", true, true, false, true, addr, false, true, false, false, ""},
		{"the way does not open", true, true, false, false, addr, true, false, false, false, "gone"},
		{"open, but nobody can reach this app", true, true, false, true, "", false, false, false, false, "gone"},
		{"the installed Tailscale was switched off", true, true, false, true, addr, false, false, false, false, "gone"},
		{"the built-in Tailscale is offline and nobody was reached", true, true, false, true, addr, true, false, true, false, "gone"},
		{"gone, and the crew has its meeting point", true, true, false, false, "", true, false, false, true, "slow"},
		{"offline, and the crew has its meeting point", true, true, false, true, addr, true, false, true, true, "slow"},
		{"at rest the way is closed on purpose", false, true, false, false, addr, true, false, false, false, ""},
		{"Discord is this app's only way", true, true, true, true, "", false, false, false, true, ""},
		{"no crew without a server", true, false, false, false, "", false, false, false, false, ""},
	} {
		if got := netState(c.awake, c.crew, c.only, c.up, c.addr, c.builtin, c.system, c.offline, c.meet); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The notice comes only when the way has been missing for a while (after a rest it needs a moment to open), goes
// the moment it is back, and what was before a pause of the overlay does not count.
func TestNetWatch(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	var w netWatch
	// looks feeds one look every 5 s, as the overlay's questions do, and gives what the last one showed.
	looks := func(from, to int, state string) (shown string) {
		for s := from; s <= to; s += 5 {
			shown = w.note(t0.Add(time.Duration(s)*time.Second), state)
		}
		return shown
	}
	for _, c := range []struct {
		name        string
		from, to    int
		state, want string
	}{
		{"the game just started, the way is opening", 0, 10, "gone", ""},
		{"open", 15, 60, "", ""},
		{"lost, 40 s", 65, 105, "gone", ""},
		{"45 s", 110, 110, "gone", "gone"},
		{"the meeting point was added meanwhile: the same outage, other words", 115, 115, "slow", "slow"},
		{"back", 120, 120, "", ""},
		{"lost again: the time starts anew", 125, 165, "gone", ""},
		{"shown when the overlay closes", 170, 200, "gone", "gone"},
		{"the next game: it does not flash up", 1000, 1040, "gone", ""},
		{"still missing after its own 45 s", 1045, 1045, "gone", "gone"},
	} {
		if got := looks(c.from, c.to, c.state); got != c.want {
			t.Errorf("%s (%d to %d s, %q): %q, want %q", c.name, c.from, c.to, c.state, got, c.want)
		}
	}
}
