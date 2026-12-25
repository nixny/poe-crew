//go:build darwin && cgo

package core

import "testing"

// The Mac answers how long input has been idle: a real value, at least 0. (Whether it grows depends on nobody
// touching the computer during the test, so that is not checked.)
func TestIdleSecondsMac(t *testing.T) {
	s, ok := IdleSeconds()
	if !ok {
		t.Fatal("IdleSeconds: the Mac gave no value")
	}
	if s < 0 {
		t.Fatalf("IdleSeconds = %v, want >= 0", s)
	}
}

// The app in front is known on the Mac; during a test it is not the game.
func TestGameFocusedMac(t *testing.T) {
	focused, ok := GameFocused()
	if !ok {
		t.Skip("no app in front (no window session)")
	}
	if focused {
		t.Fatal("GameFocused = true while tests run, want false")
	}
}

// The controller check answers, and its first call only remembers (it reports use between two calls).
func TestPadActiveMac(t *testing.T) {
	used, ok := PadActive()
	if !ok {
		t.Fatal("PadActive: no answer")
	}
	if used {
		t.Fatal("PadActive on the first call = true, want false")
	}
	if _, ok := PadActive(); !ok {
		t.Fatal("PadActive: no answer on the second call")
	}
}

// Away needs the game running: with the game closed nobody is AFK, however long the Mac is idle.
func TestAwayNeedsGame(t *testing.T) {
	old := IdleSeconds
	defer func() { IdleSeconds = old }()
	IdleSeconds = func() (float64, bool) { return AFKAfter.Seconds() + 1, true }
	if Away(false) {
		t.Fatal("Away(false) = true, want false")
	}
	if !Away(true) {
		t.Fatal("Away(true) after AFKAfter idle = false, want true")
	}
}
