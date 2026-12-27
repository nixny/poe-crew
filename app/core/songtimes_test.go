package core

import "testing"

func TestKnownSong(t *testing.T) {
	cases := []struct{ file, title, artist, want, note string }{
		{"AC DC Highway to Hell Official Video.mp3", "", "", "AC/DC – Highway to Hell", ""},
		{"Bonnie Tyler - Holding Out For A Hero (Official HD Video).mp3", "", "", "Bonnie Tyler – Holding Out for a Hero", ""},
		{"some site - [bWcASV2sey0].mp3", "", "", "Bonnie Tyler – Holding Out for a Hero", ""},
		{"download (3).mp3", "Lose Yourself", "Eminem", "Eminem – Lose Yourself", ""},
		{"track.mp3", "Queen - Another One Bites the Dust (Official Video)", "", "Queen – Another One Bites the Dust", ""},
		{"Heavy Is The Crown (Official Audio) - Linkin Park.mp3", "", "", "Linkin Park – Heavy Is the Crown", "live"},
		{"Lynyrd Skynyrd - Free Bird (Official Audio).mp3", "", "", "Lynyrd Skynyrd – Free Bird", "unsure"},
		{"SEAN PAUL  temperature.mp3", "", "", "Sean Paul – Temperature", ""},
		{"Darude - Sandstorm.mp3", "", "", "", ""},
		{"Official Video.mp3", "", "", "", ""},
		{"Hurt.mp3", "", "", "", ""}, // one word is no name
		{"Queen - Bohemian Rhapsody.mp3", "", "", "", ""},
	}
	for _, c := range cases {
		got := KnownSong(c.file, c.title, c.artist)
		switch {
		case c.want == "" && got != nil:
			t.Errorf("%q is taken for %q", c.file, got.Title)
		case c.want != "" && (got == nil || got.Title != c.want || got.Note != c.note):
			t.Errorf("%q: got %+v, want %q (%s)", c.file, got, c.want, c.note)
		}
	}
	// The three collections of one name are told apart by their own titles.
	one := KnownSong("Ranking The Worst Performances Ever 🎤🔥.mp3", "", "")
	two := KnownSong("Ranking The Worst Performances Ever! Pt.2🎤🔥.mp3", "", "")
	if one == nil || two == nil || len(one.Clips) != 4 || len(two.Clips) != 3 {
		t.Errorf("the two parts: %+v and %+v", one, two)
	}
}

// Every name in the list leads to its own entry, the times are in order and short enough to upload, and an order is
// given for every clip or for none.
func TestSongTimesList(t *testing.T) {
	if len(songCuts) < 40 {
		t.Fatalf("%d entries", len(songCuts))
	}
	for i := range songCuts {
		c := &songCuts[i]
		for _, k := range c.Keys {
			if got := KnownSong(k+".mp3", "", ""); got != c {
				t.Errorf("%q leads to %+v", k, got)
			}
		}
		if len(c.Clips) == 0 || len(c.Order) != 0 && len(c.Order) != len(c.Clips) {
			t.Errorf("%v: %d clips, %d places", c.Keys, len(c.Clips), len(c.Order))
		}
		for _, x := range c.Clips {
			if x[0] < 0 || x[1] <= x[0] || x[1]-x[0] > 45 {
				t.Errorf("%v: clip %v", c.Keys, x)
			}
		}
		if c.Note != "" && c.Note != "live" && c.Note != "unsure" {
			t.Errorf("%v: note %q", c.Keys, c.Note)
		}
	}
}
