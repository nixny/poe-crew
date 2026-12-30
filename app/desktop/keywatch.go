package main

import "time"

// Keys the app only looks at instead of taking them from the system: the mouse's buttons and, on Windows, letters and
// digits alone (wished for often, nixny, 30.12.). Taken, such a key would be missing in every program.
// Looked at, the game gets it as well, and it counts only while the game is in front.
//
// Nobody wants the menu to open in the middle of a chat message. The game says nowhere that its chat is open, but Enter
// opens it and Enter or Esc closes it: in between letters and digits do nothing. Enter means something else in places, so
// that ends by itself.

const (
	watchFast  = 20 * time.Millisecond  // the game is in front
	watchSlow  = 200 * time.Millisecond // it is not
	watchFront = 100 * time.Millisecond // how often to ask which window is in front
	chatMax    = 30 * time.Second
)

// watchedKey is one of the overlay's keys; code and mods are the system's own.
type watchedKey struct {
	id, mods, code uintptr
	plain          bool // a letter or digit: does nothing in the chat
	down           bool
}

type keyWatch struct {
	keys       []watchedKey
	enter, esc watchedKey // code only
	alt        uintptr    // Alt in mods: Alt+Enter is the full screen, not the chat
	chat       time.Time  // when the chat was opened; zero: closed

	pressed func(code uintptr) bool // is down, or was since the last look
	held    func() uintptr          // the modifiers held now
	inGame  func() bool
	game    bool                  // its last answer
	asked   time.Time             // and when
	trying  func(plain bool) bool // the assistant's page that tries the keys out is open; for plain also in front
	menu    func() bool           // the overlay's menu has Enter and Esc now, or had them a moment ago
	press   func(id uintptr)
}

// start takes what is down now as seen: the press that chose a key does not count.
func (w *keyWatch) start(now time.Time) {
	for i := range w.keys {
		w.keys[i].down = w.pressed(w.keys[i].code)
	}
	if w.plain() {
		w.enter.down, w.esc.down = w.pressed(w.enter.code), w.pressed(w.esc.code)
		// It opened the chat a moment ago, and the card gave its keys back for it (lookEnter): the watch before did not see it.
		if w.enter.down && w.chat.IsZero() && w.whisper() && w.inGame() {
			w.chat = now
		}
	}
}

// whisper: with Ctrl or Shift Enter is never the menu's or the card's, it always opens the chat.
func (w *keyWatch) whisper() bool { m := w.held(); return m != 0 && m&w.alt == 0 }

// hit tells whether a key went down since the last look.
func (w *keyWatch) hit(k *watchedKey) bool {
	was := k.down
	k.down = w.pressed(k.code)
	return k.down && !was
}

func (w *keyWatch) plain() bool {
	for _, k := range w.keys {
		if k.plain {
			return true
		}
	}
	return false
}

// look is one look at the keys; it returns how long to wait for the next one.
func (w *keyWatch) look(now time.Time) time.Duration {
	if now.Sub(w.asked) >= watchFront {
		w.asked, w.game = now, w.inGame()
	}
	game := w.game
	if w.plain() { // else Enter and Esc are nobody's business here
		enter, esc := w.hit(&w.enter), w.hit(&w.esc)
		if esc && game && !w.menu() || now.Sub(w.chat) > chatMax { // in another program both mean nothing here
			w.chat = time.Time{}
		}
		if enter && game && (w.whisper() || !w.menu() && w.held()&w.alt == 0) {
			if w.chat.IsZero() {
				w.chat = now
			} else {
				w.chat = time.Time{}
			}
		}
	}
	for i := range w.keys {
		k := &w.keys[i]
		if !w.hit(k) || w.held() != k.mods || k.plain && !w.chat.IsZero() {
			continue
		}
		if w.inGame() || w.trying(k.plain) {
			w.press(k.id)
		}
	}
	if game || w.trying(false) {
		return watchFast
	}
	return watchSlow
}
