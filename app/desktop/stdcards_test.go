package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"poecrew/media"
	"poecrew/triggers"
)

// A file of the starter pack reaches the card as decided ("std:<id>"), the app hands it to its pages, and a GIF from
// Giphy carries a standard GIF of its occasion to fall back on, unless the crew plays only its own.
func TestStarterPackOnTheCard(t *testing.T) {
	a := testApp(t)
	a.secret = "s3"
	show := func(c triggers.Card) overlayEvent {
		t.Helper()
		got := a.cardEvents(true, "a", "Lena", "", "", 0, "", []triggers.Card{c})
		if len(got) != 1 {
			t.Fatalf("%d cards, want 1", len(got))
		}
		return got[0]
	}
	e := show(triggers.Card{Kind: "death", Song: "death", File: "std:song-trauer", Gif: "std:gif-the-devil-dances"})
	if e.Sound != "std:song-trauer" || e.Gif != "std:gif-the-devil-dances" || e.Song != "death" {
		t.Errorf("a card of the starter pack: sound %q gif %q song %q", e.Sound, e.Gif, e.Song)
	}
	// What this version does not have is no file: the card plays the built-in.
	if e := show(triggers.Card{Kind: "death", Song: "death", File: "std:song-of-a-later-version"}); e.Sound != "" {
		t.Errorf("an unknown standard file: sound %q", e.Sound)
	}
	// The app serves the files to its pages, with their type.
	for ref, typ := range map[string]string{"std:song-trauer": "audio/mpeg", "std:gif-the-devil-dances": "image/webp"} {
		r := httptest.NewRequest("GET", "/api/p2p-blob/x", nil)
		r.SetPathValue("sum", ref)
		r.Header.Set("X-PoeCrew-UI", "s3")
		w := httptest.NewRecorder()
		a.handleP2PBlob(w, r)
		want, _ := webFS.ReadFile("web/std/" + media.StdOf(ref).File())
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != typ || !bytes.Equal(w.Body.Bytes(), want) || len(want) == 0 {
			t.Errorf("%s: %d %s, %d of %d bytes", ref, w.Code, w.Header().Get("Content-Type"), w.Body.Len(), len(want))
		}
	}
	// A GIF from Giphy: with a standard GIF of the same occasion behind it.
	for song, stage := range map[string]string{"death": "gif:tod100", "nice": "gif:tod69", "crew": "gif:crew250", "level": "gif:level15", "act": "gif:akt", "map": "gif:serie"} {
		e := show(triggers.Card{Kind: "death", Song: song, File: "std:song-trauer", Gif: "giphy:o14YPU6vooy0o"})
		it := media.StdOf(e.GifAlt)
		if e.Gif != "giphy:o14YPU6vooy0o" || it == nil || it.List != stage || it.Kind != "gif" {
			t.Errorf("%s: gif %q, behind it %q (want one of %s)", song, e.Gif, e.GifAlt, stage)
		}
	}
	if e := show(triggers.Card{Kind: "test", Gif: "giphy:o14YPU6vooy0o"}); e.GifAlt != "" {
		t.Errorf("a card without a song's occasion has %q behind its GIF", e.GifAlt)
	}
	a.setNoStandard(true)
	if e := show(triggers.Card{Kind: "death", Song: "death", File: "0", Gif: "giphy:o14YPU6vooy0o"}); e.GifAlt != "" {
		t.Errorf("only the crew's own: %q behind the GIF", e.GifAlt)
	}
}

// The page gets the starter pack's list from the app.
func TestStdListForThePage(t *testing.T) {
	a := testApp(t)
	a.secret = "s3"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/std", a.raw(func(w http.ResponseWriter, r *http.Request) { w.Write(media.StdJSON) }))
	r := httptest.NewRequest("GET", "/api/std", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("without the window's secret: %d", w.Code)
	}
}

// A test card for a file of the starter pack names it in the app's language, and a stage the crew emptied stays
// without a picture: the built-in animation only stands in where a GIF was named and is missing, or no song was named.
func TestStarterPackTestCardAndEmptyStage(t *testing.T) {
	a := testApp(t)
	show := func(c triggers.Card) overlayEvent {
		t.Helper()
		got := a.cardEvents(true, "a", "Lena", "", "", 0, "", []triggers.Card{c})
		if len(got) != 1 {
			t.Fatalf("%d cards, want 1", len(got))
		}
		return got[0]
	}
	it := media.StdOf("std:song-trauer")
	if e := show(triggers.Card{Kind: "test", File: "std:song-trauer", Area: it.Title["en"]}); e.Area != it.Title["en"] {
		t.Errorf("no language chosen: %q", e.Area)
	}
	a.set.Lang = "de"
	if e := show(triggers.Card{Kind: "test", File: "std:song-trauer", Area: it.Title["en"]}); e.Area != it.Title["de"] || it.Title["de"] == it.Title["en"] {
		t.Errorf("German: %q", e.Area)
	}
	gif := media.StdOf("std:gif-the-devil-dances")
	if e := show(triggers.Card{Kind: "test", Gif: "std:gif-the-devil-dances", Area: gif.Title["en"]}); e.Area != gif.Title["de"] {
		t.Errorf("a GIF's test card: %q", e.Area)
	}
	if e := show(triggers.Card{Kind: "test", File: "0", Area: "the crew's own"}); e.Area != "the crew's own" {
		t.Errorf("an own file's test card: %q", e.Area)
	}
	// Song with its file, no GIF named: the stage is empty, no animation. A GIF named but not there: the animation.
	// No song file at all (an older decision): the animation, as before.
	if e := show(triggers.Card{Kind: "death", Song: "death", File: "std:song-trauer"}); e.Gif != "" {
		t.Errorf("an emptied stage: gif %q", e.Gif)
	}
	if e := show(triggers.Card{Kind: "death", Song: "death", File: "std:song-trauer", Gif: "std:gif-of-a-later-version"}); e.Gif != "builtin" {
		t.Errorf("a GIF named and missing: gif %q", e.Gif)
	}
	if e := show(triggers.Card{Kind: "death", Song: "death"}); e.Gif != "builtin" {
		t.Errorf("no file named: gif %q", e.Gif)
	}
}
