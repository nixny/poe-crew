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
	"strconv"
	"strings"
	"testing"
	"time"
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

	r, err := Report{Text: "  Overlay bleibt schwarz @everyone ```x```  ", Version: "2.0.1", Mode: "p2p", OS: "windows"}.Clean()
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
	if !strings.HasPrefix(msg.Content, "Crew 2.0.1 · p2p · windows\n```\nOverlay bleibt schwarz @everyone '''x'''\n```") ||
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
	in := strings.Join([]string{ // chat in every form there is, and in some the game may never write: nothing of it is recognised, so nothing gets through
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
		`2026/12/21 18:00:11 123 abc [INFO Client 42] Anna:dicht dran`,
		`2026/12/21 18:00:12 123 abc [INFO Client 42] [AFK] Ben: bin weg`,
		`2026/12/21 18:00:13 123 abc [INFO Client 42] #Ben：breiter Doppelpunkt`,
		`2026/12/21 18:00:14 123 abc [INFO Client 42] An Dave: ohne Zeichen`,
		`2026/12/21 18:00:15 123 abc [INFO Client 42] [SCENE] Dave: mit Marke`,
		`2026/12/21 18:00:16 123 abc [INFO Client 42] Connected: ein Name wie ein Anfang`,
		`2026/12/21 18:00:17 123 abc [DEBUG Client 42] Joined guild named Nachtgilde  with 7 members`,
		`2026/12/21 18:00:18 Dave: ohne Vorspann`,
		`2026/12/21 18:00:19 ***** LOG FILE OPENING *****`,
		`2026/12/21 18:00:20 123 abc [INFO Client 42] Abnormal disconnect: An unexpected disconnection occurred.`,
		`2026/12/21 18:00:21 123 abc [INFO Client 42] [WINDOW] Lost focus`,
		`2026/12/21 18:00:22 123 abc [INFO Client 42] Connected to fra.login.example.com in 31ms.`,
	}, "\n")
	out := FilterGameLog(in, "", "", NewNames(nil, nil))
	for _, chat := range []string{"hallo", "WTS", "gleich da", "geheim", "gilde", "trade", "GILDE",
		"dicht dran", "bin weg", "breiter", "ohne", "mit Marke", "ein Name", "Anna:", "Ben", "Cleo", "Dave", "Eva", "Finn"} {
		if strings.Contains(out, chat) {
			t.Fatalf("chat %q left in:\n%s", chat, out)
		}
	}
	for _, game := range []string{"You have entered Clearfell", "has been slain", "Generating level 12", "[SCENE] Set Source", "LOG FILE OPENING",
		"Abnormal disconnect", "[WINDOW] Lost focus", "Connected to fra.login"} {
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

// The game's log goes without a name: known messages carry a number, the same for the same name, unknown ones only their
// place, and lines that are not the game's own not at all.
func TestGameLogNames(t *testing.T) {
	const p = "2026/12/28 18:00:00 1 a [INFO Client 4] "
	in := strings.Join([]string{
		p + ": Mondklinge has been slain.", p + ": Mondklinge (Witch) is now level 42", p + ": Falkenauge_1987 has joined the area.",
		p + ": Falkenauge_1987 has been slain.", p + ": Ed has left the area.", p + ": You have entered Clearfell.", p + ": You have died 12 times.",
		p + ": 3 Items identified", p + ": You have played for 2 days, 3 hours, and 1 second.", p + ": Falkenauge_1987 invited you to the guild Nachtwache.",
		p + ": AFK mode is now ON. Autoreply \"bin bei Lena\"", p + "@From Lena: geheim", p + "Lena: hallo", p + "$<WACHE> Lena: wts",
		p + "Generating level 65 area \"MapX\" with seed 1", p + "Connecting to instance server at 93.184.216.34 [2001:db8::1] FALKENAUGE_1987", "a line without a date from Lena",
	}, "\r\n")
	out := FilterGameLog(in, "", "", NewNames([]string{"mondklinge", ""}, []string{"Nachtwache"}))
	low := strings.ToLower(out)
	for _, bad := range []string{"mondklinge", "falkenauge", "lena", "nachtwache", "geheim", "wache", ": ed ", "93.184", "2001:db8"} {
		if strings.Contains(low, bad) {
			t.Errorf("%q left in:\n%s", bad, out)
		}
	}
	for _, want := range []string{": <me1> has been slain.", ": <me1> (Witch) is now level 42", ": <player2> has joined the area.", ": <player2> has been slain.",
		": You have entered Clearfell.", ": You have died 12 times.", ": 3 Items identified", "2 days, 3 hours, and 1 second.", ": <left out>", "with seed 1", "instance server at <hidden> [<hidden>] <player2>", "2026/12/28 18:00:00"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing in:\n%s", want, out)
		}
	}
	names := NewNames([]string{"Kai Ito", "Al"}, []string{"Kai", "crew.example.org"})
	if got := names.Hide("Kai Ito, KAI,kai all kaiser https://crew.example.org/x"); got != "<me1>, <player1>,<player1> all kaiser https://<player2>/x" {
		t.Errorf("names: %s", got)
	}
}

func TestCleanLogAddresses(t *testing.T) {
	in := "2026/12/28 10:00:00 listening on 127.0.0.1:47822, peer 192.168.178.20:1, fe80::1, 2003:ea:1:2:3:4:5:6, WebView2 143.0.3650.96, version 2.0.0, user 221589951123456789"
	if got := CleanLog(in, "", ""); got != "2026/12/28 10:00:00 listening on 127.0.0.1:47822, peer <hidden>:1, <hidden>, <hidden>, WebView2 143.0.3650.96, version 2.0.0, user <hidden>" {
		t.Fatal(got)
	}
}

// A join code is a way into somebody's crew: it goes neither into the logs nor into the player's words, which a public
// issue shows.
func TestCleanLogJoinCode(t *testing.T) {
	for in, want := range map[string]string{
		"Einladung ABCD-EFGH-JKMN-PQRS geht nicht": "Einladung <hidden> geht nicht",
		"mit abcd-efgh-jkmn-pqrs komme ich":        "mit <hidden> komme ich",
		"2026-12-28 20:00, Version 2.0.0-test.13":  "2026-12-28 20:00, Version 2.0.0-test.13",
	} {
		if got := CleanLog(in, "", ""); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A known name that is also a part of the home folder, the user name or an e-mail address: the whole of it goes, not only
// the known part (the surname stayed in the report).
func TestCleanNameInsideOthers(t *testing.T) {
	for _, c := range []struct{ in, home, user, want string }{
		{`open C:\Users\Kai Muster\AppData\x: denied`, `C:\Users\Kai Muster`, "Kai Muster", `open ~\AppData\x: denied`},
		{`open c:/users/kai muster/AppData/x`, `C:\Users\Kai Muster`, "kaimu", `open ~/AppData/x`},
		{`{"p":"C:\\Users\\kai.muster\\x"}`, `C:\Users\kai.muster`, "kai.muster", `{"p":"~\\x"}`},
		{`C:\Users\KAIMUS~1\AppData\Local\Temp\x`, `C:\Users\Kai Muster`, "Kai Muster", `C:\Users\<user>\AppData\Local\Temp\x`},
		{`open /Users/kai-muster/Library/x`, "/Users/kai-muster", "kai-muster", `open ~/Library/x`},
		{`open /Users/kaiser/x`, "/Users/kai", "kai", `open /Users/<user>/x`},
		{"mail muster.kai@firma.example or kai@firma.example", "", "", "mail <hidden> or <hidden>"},
		{"Kai Muster and kai.muster, Kai, KaiSturm", "/home/x", "kai.muster", "<me1> Muster and <user>, <me1>, <me2>"},
		{"KaiSturm died", "/home/x", "kai", "<me2> died"},
		{"token Lord Kai Ito of", "", "", "token <hidden> of"},
		{`Passwort: geheim, {"token":"abc"}`, "", "", `Passwort: <hidden> {"token":"<hidden>"}`},
		{"<Kai> says", "", "", "<<me1>> says"},
	} {
		n := NewNames([]string{"Kai", "KaiSturm", "Lord Kai Ito"}, nil)
		if got := n.Clean(c.in, c.home, c.user); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

// Hundreds of names in the game's log must not hold the report up.
func TestHideManyNames(t *testing.T) {
	n := NewNames(nil, nil)
	for i := range 2000 {
		n.of("Spieler_"+strconv.Itoa(i), "player")
	}
	t0 := time.Now()
	out := n.Hide(strings.Repeat("2026/12/28 18:00:00 1 a [INFO Client 4] : Spieler_77 has joined the area.\n", 14000))
	if d := time.Since(t0); d > 10*time.Second || strings.Contains(out, "Spieler") {
		t.Fatalf("took %v", d)
	}
}
