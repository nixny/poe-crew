package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"poecrew/app/core"
	"poecrew/media"
	"poecrew/triggers"
)

var allOff = media.StdOff{media.StdGifs, media.StdLines, media.StdSounds}

// The crew's setting "only our own" (nixny, 27.12.): the cards still come, but nothing the app brings along goes with
// them. A card with a file of the crew's keeps it; one without is soundless, with the crew's GIF if there is one; a
// standard line is neither shown nor read, a line of the crew's own stays.
func TestCardsWithoutTheAppsOwn(t *testing.T) {
	a := testApp(t)
	song, _ := a.mediaCache().blobs.Put([]byte("the crew's own song"))
	gif, _ := a.mediaCache().blobs.Put([]byte("the crew's own GIF"))
	cards := []triggers.Card{
		{Kind: "death", Song: "death", File: song, Gif: gif, Line: &triggers.Line{Pot: "death", Text: "{Name}, our own words"}}, // all the crew's own
		{Kind: "death", Song: "death", File: song, Line: &triggers.Line{Pot: "death", Idx: 3}},                                  // own song, no GIF, a standard line
		{Kind: "level", Song: "level", Gif: gif}, // no song of its own, but a GIF
		{Kind: "death", Tone: "death"},           // a plain card
	}
	show := func() []overlayEvent { return a.cardEvents(true, "a", "Lena", "", "", 0, "", cards) }

	// As it was: the app fills in its own song, and its animation where no song file was named (card 3 has none);
	// a song with its file and no GIF named is a stage the crew emptied, it stays without a picture.
	on := show()
	if len(on) != 4 || on[1].Gif != "" || on[2].Song != "level" || on[2].Gif != gif || on[1].Line == nil || on[0].NoStd {
		t.Fatalf("with the app's own: %+v", on)
	}

	a.setStdOff(allOff)
	off := show()
	if len(off) != 4 {
		t.Fatalf("%d cards, want 4: the cards themselves stay", len(off))
	}
	for i, e := range off {
		if !e.NoStd {
			t.Errorf("card %d does not say that only the crew's own plays", i)
		}
	}
	if e := off[0]; e.Sound != song || e.Gif != gif || e.Song != "death" || e.Line == nil || e.Line.Text == "" {
		t.Errorf("all the crew's own must stay: %+v", e)
	}
	if e := off[1]; e.Sound != song || e.Song != "death" || e.Gif != "" || e.Line != nil {
		t.Errorf("own song without a GIF: no animation of the app's, no standard line: %+v", e)
	}
	if e := off[2]; e.Song != "" || e.Gif != gif || e.Sound != "" {
		t.Errorf("no song of its own: no song, and the GIF comes all the same: %+v", e)
	}
	if e := off[3]; e.Kind != "death" || e.Tone != "death" || e.Silent {
		t.Errorf("a plain card stays a card (the overlay plays nothing for it): %+v", e)
	}

	// One switch each (nixny, 28.12.).
	standard := triggers.Card{Kind: "death", Song: "death", File: "std:song-trauer", Gif: "std:gif-the-devil-dances", Line: &triggers.Line{Pot: "death", Idx: 3}}
	cards = append(cards, standard, triggers.Card{Kind: "level", Song: "level"}, triggers.Card{Kind: "test", Gif: gif})
	a.setStdOff(media.StdOff{media.StdSounds})
	if e := show(); !e[0].NoStd || e[0].NoStdGif || e[1].Line == nil || e[2].Song != "" || e[2].Gif != gif || e[5].Song != "" || e[5].Gif != "builtin" || e[6].Gif != gif {
		t.Errorf("no sounds of the app's: %+v", e)
	}
	a.setStdOff(media.StdOff{media.StdGifs})
	if e := show(); e[0].NoStd || !e[0].NoStdGif || e[0].Gif != gif || e[1].Line == nil || e[2].Song != "level" || e[4].Sound != standard.File || e[5].Song != "level" || e[5].Gif != "" {
		t.Errorf("no GIFs of the app's: %+v", e)
	}
	a.setStdOff(media.StdOff{media.StdLines})
	if e := show(); e[0].NoStd || e[0].NoStdGif || e[0].Line == nil || e[1].Line != nil || e[4].Line != nil || e[4].Gif != standard.Gif || e[5].Gif != "builtin" {
		t.Errorf("no lines of the app's: %+v", e)
	}

	a.setStdOff(nil)
	if again := show(); again[2].Song != "level" || again[1].Line == nil || again[0].NoStd {
		t.Errorf("switched on again: %+v", again[2])
	}
}

// The app learns the setting with the feed, from a server that knows it; one that does not never switches it on.
func TestFeedTellsTheCrewsSetting(t *testing.T) {
	answer := `{"feed":[],"rev":"r1","no_standard":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := core.NewClient(srv.URL, "token", "test")
	if _, rev, off, err := c.FeedAll(); err != nil || rev != "r1" || !off.All() {
		t.Errorf("a server with the setting on: %q %v %v", rev, off, err)
	}
	answer = `{"feed":[],"rev":"r1","no_standard":false,"std_off":["gifs"]}`
	if _, _, off, err := c.FeedAll(); err != nil || len(off) != 1 || !off.Has(media.StdGifs) {
		t.Errorf("one of the three: %v %v", off, err)
	}
	answer = `{"feed":[],"rev":"r2"}` // an older server
	if _, _, off, err := c.FeedAll(); err != nil || len(off) != 0 {
		t.Errorf("a server that does not know the setting: %v %v", off, err)
	}
	if items, rev, err := c.Feed(); err != nil || rev != "r2" || items == nil && false {
		t.Errorf("Feed as before: %q %v", rev, err)
	}
	// The event the overlay gets names them as no_std and no_std_gif.
	b, _ := json.Marshal(overlayEvent{Kind: "death", NoStd: true, NoStdGif: true})
	var m map[string]any
	if json.Unmarshal(b, &m); m["no_std"] != true || m["no_std_gif"] != true {
		t.Errorf("the overlay's event: %s", b)
	}
}

// A GIF the crew keeps on Giphy reaches the card as it was decided: the overlay fetches it there. It is no file, so
// it must not be looked up as one. With the crew's switch it stays, with a
// song of the crew's own or without one (nixny, 28.12.).
func TestGiphyGifReachesTheCard(t *testing.T) {
	a := testApp(t)
	song, _ := a.mediaCache().blobs.Put([]byte("the crew's own song"))
	const gif = "giphy:o14YPU6vooy0o"
	show := func(c triggers.Card) overlayEvent {
		t.Helper()
		got := a.cardEvents(true, "a", "Lena", "", "", 0, "", []triggers.Card{c})
		if len(got) != 1 {
			t.Fatalf("%d cards, want 1", len(got))
		}
		return got[0]
	}
	if e := show(triggers.Card{Kind: "test", Gif: gif}); e.Gif != gif {
		t.Errorf("the test card: gif %q, want %q", e.Gif, gif)
	}
	if e := show(triggers.Card{Kind: "death", Song: "death", File: song, Gif: gif}); e.Gif != gif || e.Sound != song {
		t.Errorf("a song card: gif %q sound %q", e.Gif, e.Sound)
	}
	// What only looks like one is no GIF on Giphy: it is looked up as a file, and there is none.
	for _, bad := range []string{"giphy:", "giphy:a b", "giphy:../x", "giphy:" + strings.Repeat("a", 41), "Giphy:o14YPU6vooy0o"} {
		if e := show(triggers.Card{Kind: "test", Gif: bad}); e.Gif != "" {
			t.Errorf("%q reached the card as %q", bad, e.Gif)
		}
	}
	a.setStdOff(allOff)
	if e := show(triggers.Card{Kind: "death", Song: "death", File: song, Gif: gif}); e.Gif != gif {
		t.Errorf("only the crew's own, with its own song: gif %q", e.Gif)
	}
	if e := show(triggers.Card{Kind: "death", Song: "death", Gif: gif}); e.Gif != gif || e.Song != "" {
		t.Errorf("only the crew's own, without a song of its own: gif %q song %q", e.Gif, e.Song)
	}
}
