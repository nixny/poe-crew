package server

import "testing"

func TestDiscordNameFollows(t *testing.T) {
	ts := newTestServer(t)
	ts.s.mu.Lock()
	defer ts.s.mu.Unlock()
	a := ts.s.accountForDiscord(&discordUser{ID: "42", Username: "lena", GlobalName: "Anna", Avatar: "abc"})
	if a.Name != "Anna" || a.DiscordPic != "abc" {
		t.Fatalf("first login: %+v", a)
	}
	ts.s.accountForDiscord(&discordUser{ID: "42", Username: "lena", GlobalName: "Anna die Große", Avatar: "def"})
	if a.Name != "Anna die Große" || a.DiscordPic != "def" {
		t.Fatalf("name/picture did not follow Discord: %+v", a)
	}
	a.NameCustom, a.Name = true, "Mein Name"
	ts.s.accountForDiscord(&discordUser{ID: "42", GlobalName: "Anders"})
	if a.Name != "Mein Name" {
		t.Fatal("own name overwritten")
	}
	if b := ts.s.accountForDiscord(&discordUser{ID: "43", Username: "x"}); b.Name != "Player" {
		t.Fatalf("short name fallback: %q", b.Name)
	}
}
