package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"poecrew/app/core"
	"poecrew/triggers"
)

// What the player hears for themselves: the scope silences the cards outside it, a kind of sound switched off is
// taken from the card, and everything else stays as it was decided.
func TestSoundPrefsTune(t *testing.T) {
	song := triggers.Card{Kind: "death", Song: "35", File: "abc", Gif: "def"}
	fun := triggers.Card{Kind: "death", Fun: true, File: "abc"}
	list := triggers.Card{Kind: "streak", Playlist: true, File: "abc", Count: 4}
	plain := triggers.Card{Kind: "level"}

	all := soundPrefs{}
	for _, c := range []triggers.Card{song, fun, list, plain} {
		if got := all.tune(c, false); got != c {
			t.Errorf("no choice made: %+v became %+v", c, got)
		}
	}
	if !(soundPrefs{scope: "me"}).tune(plain, false).Silent || (soundPrefs{scope: "me"}).tune(plain, true).Silent {
		t.Error("only me: the others' card must be silent, the own one not")
	}
	if !(soundPrefs{scope: "others"}).tune(plain, true).Silent || (soundPrefs{scope: "others"}).tune(plain, false).Silent {
		t.Error("only the others: the own card must be silent, the others' not")
	}
	off := soundPrefs{off: map[string]bool{"music": true, "fun": true, "streak": true}}
	if got := off.tune(song, false); got.Song != "" || got.File != "" || got.Gif != "" || got.Silent {
		t.Errorf("music off: the card keeps a song, its file or its GIF, or went silent: %+v", got)
	}
	// A crew without songs: its card has the GIF alone. It goes too, but not from the media page's test of a GIF.
	if got := off.tune(triggers.Card{Kind: "death", Tone: "gong", Gif: "giphy:abc", GifAlt: "std:x"}, false); got.Gif != "" || got.GifAlt != "" || got.Tone != "gong" {
		t.Errorf("music off, a GIF without a song: %+v", got)
	}
	if got := off.tune(triggers.Card{Kind: "test", Gif: "abc"}, false); got.Gif != "abc" {
		t.Errorf("music off, a GIF is tried out: %+v", got)
	}
	if got := off.tune(fun, false); got.Fun || got.File != "" {
		t.Errorf("fun sounds off: %+v", got)
	}
	if got := off.tune(list, false); got.Playlist || got.File != "" || got.Count != 4 {
		t.Errorf("announcer playlists off: %+v", got)
	}
	// Only the kind switched off goes: with music off the fun sound stays.
	if got := (soundPrefs{off: map[string]bool{"music": true}}).tune(fun, false); got != fun {
		t.Errorf("music off touched a fun sound: %+v", got)
	}
}

// Playing alone every card is one's own: a scope chosen in a crew ("only others") must not silence them, the page
// does not even offer the choice there. A kind of sound switched off stays off.
func TestSoundScopeAlone(t *testing.T) {
	a := &app{set: &core.Settings{SoundScope: "others", SoundOff: map[string]bool{"music": true}}, cards: &overlayQueue{}}
	cards := []triggers.Card{{Kind: "death", Song: "35", File: "abc"}}
	hear := func() overlayEvent {
		t.Helper()
		got := a.cardEvents(true, "a", "Lena", "", "", 0, "", cards)
		if len(got) != 1 {
			t.Fatalf("%d cards, want 1", len(got))
		}
		return got[0]
	}
	if !hear().Silent {
		t.Error("in a crew \"only others\" silences the own card")
	}
	a.set.Solo = true
	if e := hear(); e.Silent || e.Song != "" {
		t.Errorf("alone: silent %v, song %q; want a card with its short tone", e.Silent, e.Song)
	}
}

// The app's click sounds and trackpad pulses are on unless switched off, and the dashboard on this PC is told.
func TestClickSoundSettings(t *testing.T) {
	a := &app{settingsPath: filepath.Join(t.TempDir(), "settings.json"), set: &core.Settings{}, wake: make(chan struct{}, 1), cards: &overlayQueue{}}
	post := func(body string) {
		t.Helper()
		a.handleSettings(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/settings", strings.NewReader(body)))
	}
	if a.set.UISoundOff || a.set.UIHapticOff {
		t.Fatal("both are on by default")
	}
	post(`{"ui_sound":false}`)
	if !a.set.UISoundOff || a.set.UIHapticOff {
		t.Fatalf("only the sounds were switched off: %+v %+v", a.set.UISoundOff, a.set.UIHapticOff)
	}
	post(`{"ui_haptic":false,"ui_sound":true}`)
	if a.set.UISoundOff || !a.set.UIHapticOff {
		t.Fatal("sounds on again, pulses off")
	}
	saved, err := core.LoadSettings(a.settingsPath)
	if err != nil || saved.UISoundOff || !saved.UIHapticOff {
		t.Fatalf("not kept on disk: %v", err)
	}
	// A choice of sound sets came and went on one day (23.12.): what an app of that day wrote down or sends is ignored.
	post(`{"ui_sound_set":"tropfen"}`)
	if a.set.UISoundOff || !a.set.UIHapticOff {
		t.Fatal("a setting that is no more changed something")
	}
}
