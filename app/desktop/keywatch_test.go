package main

import (
	"slices"
	"testing"
	"time"
)

// A letter alone: the overlay's menu came while the player wrote it in the chat, or in another program.
func TestLetterKeys(t *testing.T) {
	const b, mouse, enter, esc, alt, ctrl = 0x42, 0x05, 0x0D, 0x1B, 1, 2
	now, game, trying, away, menu, mods := time.Unix(1e9, 0), true, false, false, false, uintptr(0)
	down := map[uintptr]bool{b: true} // still held from choosing it
	var got []uintptr
	w := &keyWatch{keys: []watchedKey{{id: 1, code: b, plain: true}, {id: 2, code: mouse}}, enter: watchedKey{code: enter}, esc: watchedKey{code: esc}, alt: alt,
		pressed: func(c uintptr) bool { return down[c] }, held: func() uintptr { return mods },
		inGame: func() bool { return game }, trying: func(plain bool) bool { return trying && !(plain && away) }, menu: func() bool { return menu },
		press: func(id uintptr) { got = append(got, id) }}
	w.start(now)
	tap := func(codes ...uintptr) {
		for _, c := range codes {
			for _, on := range []bool{true, true, false} { // held for two looks
				down[c] = on
				now = now.Add(watchFast)
				w.look(now)
			}
		}
	}
	want := func(what string, ids ...uintptr) {
		t.Helper()
		if !slices.Equal(got, ids) {
			t.Errorf("%s: %v, want %v", what, got, ids)
		}
		got = nil
	}
	w.look(now)
	want("the press that chose it")
	down[b] = false
	w.look(now)
	tap(b, b, mouse)
	want("in the game", 1, 1, 2)
	tap(enter, b, b, mouse)
	want("in the chat", 2)
	tap(enter, b)
	want("message sent", 1)
	tap(enter, b, esc, b)
	want("chat left with Esc", 1)
	tap(esc, b)
	want("Esc without a chat", 1)
	mods = alt
	tap(enter)
	mods = 0
	tap(b)
	want("Alt+Enter is no chat", 1)
	mods = ctrl
	tap(b)
	want("Ctrl+B is another key")
	tap(enter)
	mods = 0
	tap(b)
	want("Ctrl+Enter answers a whisper")
	now = now.Add(chatMax)
	tap(b)
	want("Enter was no chat after all", 1)
	menu = true
	tap(enter)
	menu = false
	tap(b)
	want("Enter in the overlay's menu", 1)
	menu, mods = true, ctrl
	tap(enter)
	menu, mods = false, 0
	tap(b)
	want("Ctrl+Enter while a card has Enter: the chat")
	tap(enter)
	down[enter], mods = true, ctrl
	w.start(now) // the keys were taken anew for that very press
	down[enter], mods = false, 0
	tap(b)
	want("Ctrl+Enter seen by the card first")
	tap(esc)
	tap(enter)
	menu = true
	tap(esc)
	menu = false
	tap(b)
	want("Esc in the overlay's menu, the chat behind it is still open")
	game = false
	now = now.Add(watchFront)
	tap(b, mouse, enter, esc)
	want("another program")
	game = true
	now = now.Add(watchFront)
	tap(b, enter, b)
	want("back in the game, the message goes on", 1)
	game = false
	now = now.Add(watchFront)
	w.look(now)
	if d := w.look(now); d != watchSlow {
		t.Errorf("looks every %v without the game", d)
	}
	trying = true
	tap(b, mouse)
	want("the assistant's page", 1, 2)
	away = true
	tap(b, mouse)
	want("the player writes elsewhere beside it", 2)
	now = now.Add(watchFront)
	if trying, game = false, true; w.look(now) != watchFast {
		t.Error("looks too rarely in the game")
	}

	// Only mouse buttons chosen: nobody looks at Enter and Esc.
	w.keys, w.pressed = w.keys[1:], func(c uintptr) bool {
		if c != mouse {
			t.Errorf("looked at %#x", c)
		}
		return false
	}
	w.start(now)
	w.look(now)
}
