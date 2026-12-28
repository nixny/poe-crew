package report

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSend(t *testing.T) {
	var got struct {
		ctype, payload, file string
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.ctype = r.Header.Get("Content-Type")
		mt, params, _ := mime.ParseMediaType(got.ctype)
		if mt == "application/json" {
			b, _ := io.ReadAll(r.Body)
			got.payload = string(b)
		} else {
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(p)
				if p.FormName() == "payload_json" {
					got.payload = string(b)
				} else {
					got.file = string(b)
				}
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	// The client goes to the test server whatever the address says (Send only takes Discord's addresses).
	client := srv.Client()
	tr := client.Transport.(*http.Transport)
	tr.DialContext = nil
	u, _ := url.Parse(srv.URL)
	client.Transport = rewrite{tr, u.Host}

	r, err := Report{Text: "  Overlay bleibt schwarz @everyone ```x```  ", Version: "2.0.1", Mode: "p2p", OS: "windows", Contact: "kai#1"}.Clean()
	if err != nil {
		t.Fatal(err)
	}
	if err := Send(context.Background(), client, "https://discord.com/api/webhooks/1/abc", r); err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Content         string
		AllowedMentions struct{ Parse []string } `json:"allowed_mentions"`
	}
	json.Unmarshal([]byte(got.payload), &msg)
	if !strings.HasPrefix(msg.Content, "Crew 2.0.1 · p2p · windows · Kontakt: kai#1\n```\nOverlay bleibt schwarz @everyone '''x'''\n```") ||
		msg.AllowedMentions.Parse == nil || len(msg.AllowedMentions.Parse) != 0 {
		t.Fatalf("message: %q %+v", msg.Content, msg.AllowedMentions)
	}
	r.Log = "diagnose line"
	if err := Send(context.Background(), client, "https://discord.com/api/webhooks/1/abc", r); err != nil || got.file != "diagnose line" ||
		!strings.HasPrefix(got.ctype, "multipart/form-data") {
		t.Fatalf("with log: %v %q %q", err, got.ctype, got.file)
	}
	if Send(context.Background(), client, "https://example.org/hook", r) == nil {
		t.Fatal("sent to something that is not a Discord webhook")
	}
}

// The contact stands outside the code block: nothing in it formats or hides a link. With the player's Discord ID it
// is a link to that profile; the public issue never carries the ID.
func TestContactInDiscord(t *testing.T) {
	text := "Das Overlay zeigt nach dem Tod keine Karte mehr an."
	r, _ := Report{Text: text, Contact: "[klick](https://example.org) **x** <@1> a_b@example.org"}.Clean()
	if h := r.discordHeader(); !strings.HasSuffix(h, `Kontakt: \[klick\]\(https://example.org\) \*\*x\*\* \<@1\> a\_b@example.org`) {
		t.Fatalf("typed contact: %s", h)
	}
	r, _ = Report{Text: text, Contact: "kai_x", DiscordID: "123456789012345678"}.Clean()
	if h := r.discordHeader(); !strings.HasSuffix(h, `Kontakt: [kai\_x](https://discord.com/users/123456789012345678)`) {
		t.Fatalf("with a profile: %s", h)
	}
	if u := IssueURL("https://github.com/nixny/poe-crew", r); strings.Contains(u, "123456789012345678") || !strings.Contains(u, "kai_x") {
		t.Fatalf("issue: %s", u)
	}
	for _, bad := range []string{"12345", "dev:kai", "123456789012345678) [x](https://example.org"} {
		if r, _ := (Report{Text: text, Contact: "kai", DiscordID: bad}).Clean(); r.DiscordID != "" {
			t.Fatalf("ID %q taken", bad)
		}
	}
	if r, _ := (Report{Text: text, DiscordID: "123456789012345678"}).Clean(); r.DiscordID != "" {
		t.Fatal("a profile without a contact")
	}
}

func TestCleanAndIssue(t *testing.T) {
	if _, err := (Report{Text: "kurz"}).Clean(); err == nil {
		t.Fatal("too short accepted")
	}
	if _, err := (Report{Text: strings.Repeat("x", MaxText+1)}).Clean(); err == nil {
		t.Fatal("too long accepted")
	}
	r, _ := Report{Text: "Das Overlay bleibt nach dem Update schwarz und zeigt keine Karten mehr an", Version: "2.0.1"}.Clean()
	u := IssueURL("https://github.com/nixny/poe-crew", r)
	p, _ := url.Parse(u)
	if !strings.HasPrefix(u, "https://github.com/nixny/poe-crew/issues/new?") || !strings.HasSuffix(p.Query().Get("title"), "…") ||
		!strings.Contains(p.Query().Get("body"), "Crew 2.0.1") {
		t.Fatalf("issue: %s", u)
	}
	if IssueURL("https://example.org/x", r) != "" {
		t.Fatal("issue on another site")
	}
}

type rewrite struct {
	tr   *http.Transport
	host string
}

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host = rw.host
	return rw.tr.RoundTrip(r)
}

func TestCleanLog(t *testing.T) {
	in := `2026/12/21 p2p: joined C:\Users\Alex\AppData\Roaming\PoE Crew with tskey-auth-abc123-XYZ
token=abcdef key: 12345 Bearer eyJhbGci mail alex@example.org peer 100.101.102.103:47821
hook https://discord.com/api/webhooks/1/secret code POECREW1.eyJpIjp7Im access POECREWSRV1.eyJzIjoiaHR invite /Users/alex/x`
	out := CleanLog(in, `C:\Users\Alex`, "Alex")
	for _, bad := range []string{"tskey-auth", "abcdef", "12345", "eyJhbGci", "example.org", "100.101", "webhooks/1", "POECREW1.", "POECREWSRV1.", `C:\Users`, "Alex", "alex"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q left in:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, `~\AppData`) || !strings.Contains(out, "p2p: joined") {
		t.Fatalf("too much cut:\n%s", out)
	}
	long := strings.Repeat("line\n", MaxLog/4)
	if got := CleanLog(long, "", ""); len(got) > MaxLog {
		t.Fatalf("not cut to size: %d", len(got))
	}
}

// The game's log goes without what players wrote: every kind of chat line is dropped, the game's own lines stay.
func TestFilterGameLog(t *testing.T) {
	in := strings.Join([]string{
		`2026/12/21 18:00:00 123 abc [INFO Client 42] : You have entered Clearfell.`,
		`2026/12/21 18:00:01 123 abc [INFO Client 42] Anna: hallo zusammen`,
		`2026/12/21 18:00:02 123 abc [INFO Client 42] #Ben: WTS chaos`,
		`2026/12/21 18:00:03 123 abc [INFO Client 42] %Cleo: gleich da`,
		`2026/12/21 18:00:04 123 abc [INFO Client 42] @From Dave: geheim`,
		`2026/12/21 18:00:05 123 abc [INFO Client 42] @To Dave: auch geheim`,
		`2026/12/21 18:00:06 123 abc [INFO Client 42] &<GILDE> Eva: gilde`,
		`2026/12/21 18:00:07 123 abc [INFO Client 42] $Finn: trade`,
		`2026/12/21 18:00:08 123 abc [INFO Client 42] : Anna has been slain.`,
		`2026/12/21 18:00:09 123 abc [DEBUG Client 42] Generating level 12 area "G1_2" with seed 1`,
		`2026/12/21 18:00:10 123 abc [INFO Client 42] [SCENE] Set Source [Clearfell]`,
	}, "\n")
	out := FilterGameLog(in, "", "")
	for _, chat := range []string{"hallo", "WTS", "gleich da", "geheim", "gilde", "trade"} {
		if strings.Contains(out, chat) {
			t.Fatalf("chat %q left in:\n%s", chat, out)
		}
	}
	for _, game := range []string{"You have entered Clearfell", "has been slain", "Generating level 12", "[SCENE] Set Source"} {
		if !strings.Contains(out, game) {
			t.Fatalf("game line %q dropped:\n%s", game, out)
		}
	}
}

// Keys in addresses and long random strings never go out (the app page's key after #, tokens).
func TestCleanLogKeys(t *testing.T) {
	in := "Crew 2.0 – app page: http://127.0.0.1:50449/#0123456789abcdef0123456789abcdef\n" +
		"open http://127.0.0.1:47822/open?key=QWxhZGRpbjpvcGVuIHNlc2FtZQ\n" +
		"sum 9f2c4e7a1b3d5f60718293a4b5c6d7e8f90123456789abcdef0123456789abcd\n" +
		"token abcdefghijklmnopqrstuvwxyzABCDEF0123456789_- here\n"
	out := CleanLog(in, "", "")
	for _, bad := range []string{"0123456789abcdef0123", "QWxhZGRpbjpvcGVu", "9f2c4e7a1b3d", "abcdefghijklmnop"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q left in:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "http://127.0.0.1:50449/") || !strings.Contains(out, "app page") {
		t.Fatalf("too much cut:\n%s", out)
	}
}
