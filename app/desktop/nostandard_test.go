package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"poecrew/app/core"
	"poecrew/triggers"
)

// The crew's setting "only our own" (nixny, 27.12.): the cards still come, but nothing the app brings along goes with
// them. A card with a file of the crew's keeps it; one without is a plain, soundless card with no song and no GIF; a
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

	// As it was: the app fills in its own animation and song.
	on := show()
	if len(on) != 4 || on[1].Gif != "builtin" || on[2].Song != "level" || on[2].Gif != gif || on[1].Line == nil || on[0].NoStd {
		t.Fatalf("with the app's own: %+v", on)
	}

	a.setNoStandard(true)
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
	if e := off[2]; e.Song != "" || e.Gif != "" || e.Sound != "" {
		t.Errorf("no song of its own: a plain card, and no GIF without a song: %+v", e)
	}
	if e := off[3]; e.Kind != "death" || e.Tone != "death" || e.Silent {
		t.Errorf("a plain card stays a card (the overlay plays nothing for it): %+v", e)
	}

	a.setNoStandard(false)
	if again := show(); again[1].Gif != "builtin" || again[0].NoStd {
		t.Errorf("switched on again: %+v", again[1])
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
	if _, rev, off, err := c.FeedAll(); err != nil || rev != "r1" || !off {
		t.Errorf("a server with the setting on: %q %v %v", rev, off, err)
	}
	answer = `{"feed":[],"rev":"r2"}` // an older server
	if _, _, off, err := c.FeedAll(); err != nil || off {
		t.Errorf("a server that does not know the setting: %v %v", off, err)
	}
	if items, rev, err := c.Feed(); err != nil || rev != "r2" || items == nil && false {
		t.Errorf("Feed as before: %q %v", rev, err)
	}
	// The event the overlay gets names it as no_std.
	b, _ := json.Marshal(overlayEvent{Kind: "death", NoStd: true})
	var m map[string]any
	if json.Unmarshal(b, &m); m["no_std"] != true {
		t.Errorf("the overlay's event: %s", b)
	}
}
