package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poecrew/app/core"
)

type hostRewrite struct {
	rt   http.RoundTripper
	host string
}

func (h hostRewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host = h.host
	return h.rt.RoundTrip(r)
}

// "Report a problem" goes to the developer's Discord from the dashboard on this PC, in every kind of crew; without a
// webhook in the build, the prepared GitHub issue is the way.
func TestDashReport(t *testing.T) {
	var posted []string
	dc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		posted = append(posted, string(b))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer dc.Close()
	u, _ := url.Parse(dc.URL)
	oldHook, oldClient := reportWebhook, reportClient
	t.Cleanup(func() { reportWebhook, reportClient = oldHook, oldClient })
	reportClient = &http.Client{Transport: hostRewrite{dc.Client().Transport, u.Host}}

	a := testApp(t)
	os.WriteFile(filepath.Join(filepath.Dir(a.settingsPath), "app.log"), []byte("overlay started\njoined with tskey-auth-secret\nnixny signed in\n"), 0o600)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	text := `{"text":"Das Overlay zeigt nach dem Tod keine Karte mehr an.","contact":"kai"}`

	reportWebhook = ""
	var out struct {
		OK       bool
		Sent     bool
		IssueURL string `json:"issue_url"`
		Error    string
	}
	w := do("POST", "/api/v2/bug", text)
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out.Sent || !strings.HasPrefix(out.IssueURL, issuesRepo+"/issues/new?") || len(posted) != 0 {
		t.Fatalf("without a webhook: %d %s", w.Code, w.Body)
	}
	var info map[string]any
	json.Unmarshal(do("GET", "/local/report", "").Body.Bytes(), &info)
	if info["discord"] != false {
		t.Fatalf("info: %v", info)
	}
	// The report names nobody, not even with an old page that still sends a contact.
	a.mu.Lock()
	a.set.DiscordName, a.set.DiscordID = "nixny", "123456789012345678"
	a.mu.Unlock()

	reportWebhook = "https://discord.com/api/webhooks/1/test"
	for i := range reportsPerDay {
		out = struct {
			OK       bool
			Sent     bool
			IssueURL string `json:"issue_url"`
			Error    string
		}{}
		w = do("POST", "/api/v2/bug", text)
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 || !out.Sent {
			t.Fatalf("report %d: %d %s", i, w.Code, w.Body)
		}
	}
	if len(posted) != reportsPerDay || strings.Contains(posted[0], "kai") || strings.Contains(posted[0], "nixny") || strings.Contains(posted[0], "123456789012345678") || !strings.Contains(posted[0], "server") {
		t.Fatalf("posted: %v", posted)
	}
	// The app's own log goes along unless switched off, cleaned of keys.
	if !strings.Contains(posted[0], "diagnose.txt") || !strings.Contains(posted[0], "overlay started") ||
		strings.Contains(posted[0], "tskey-auth-secret") {
		t.Fatalf("log: %s", posted[0])
	}
	if w := do("POST", "/api/v2/bug", text); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "issue_url") {
		t.Fatalf("limit: %d %s", w.Code, w.Body)
	}
	// The public issue stays a choice with Discord too: nothing is sent, also past the daily limit.
	w = do("POST", "/api/v2/bug", `{"text":"Das Overlay zeigt nach dem Tod keine Karte mehr an.","github":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"sent":false`) || !strings.Contains(w.Body.String(), "issues/new?") ||
		len(posted) != reportsPerDay {
		t.Fatalf("github: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/v2/bug", `{"text":"kurz"}`); w.Code != 400 {
		t.Fatalf("too short: %d", w.Code)
	}
}

// Switched off, no log goes along; /local/report/log shows what would.
func TestDashReportWithoutLog(t *testing.T) {
	var posted string
	dc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		posted = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer dc.Close()
	u, _ := url.Parse(dc.URL)
	oldHook, oldClient := reportWebhook, reportClient
	t.Cleanup(func() { reportWebhook, reportClient = oldHook, oldClient })
	reportWebhook, reportClient = "https://discord.com/api/webhooks/1/test", &http.Client{Transport: hostRewrite{dc.Client().Transport, u.Host}}
	a := testApp(t)
	os.WriteFile(filepath.Join(filepath.Dir(a.settingsPath), "app.log"), []byte("overlay started key=abc\n"), 0o600)
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	var lg struct{ Log string }
	json.Unmarshal(do("GET", "/local/report/log", "").Body.Bytes(), &lg)
	if !strings.Contains(lg.Log, "overlay started") || strings.Contains(lg.Log, "abc") {
		t.Fatalf("preview: %q", lg.Log)
	}
	// What the player writes goes the same way: without the names, addresses and keys the app can tell. A pasted log (an old
	// page) does not go at all.
	a.mu.Lock()
	a.set.LastChar = &core.CharSeen{Name: "Mondklinge"}
	a.mu.Unlock()
	if w := do("POST", "/api/v2/bug", `{"text":"Bei Mondklinge fehlt die Karte, Server 93.184.216.34.","log":"Lena: eingefügt"}`); w.Code != 200 ||
		!strings.Contains(posted, "fehlt die Karte") || strings.Contains(strings.ToLower(posted), "mondklinge") || strings.Contains(posted, "93.184") || strings.Contains(posted, "Lena") {
		t.Fatalf("the player's own words: %d %s", w.Code, posted)
	}
	if w := do("POST", "/api/v2/bug", `{"text":"Das Overlay zeigt keine Karte mehr an.","with_log":false}`); w.Code != 200 ||
		strings.Contains(posted, "diagnose.txt") || strings.Contains(posted, "overlay started") {
		t.Fatalf("without log: %d %s", w.Code, posted)
	}
}

// The game's log goes along without chat, unless switched off.
func TestDashReportGameLog(t *testing.T) {
	var posted string
	dc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		posted = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer dc.Close()
	u, _ := url.Parse(dc.URL)
	oldHook, oldClient := reportWebhook, reportClient
	t.Cleanup(func() { reportWebhook, reportClient = oldHook, oldClient })
	reportWebhook, reportClient = "https://discord.com/api/webhooks/1/test", &http.Client{Transport: hostRewrite{dc.Client().Transport, u.Host}}
	a := testApp(t)
	game := filepath.Join(t.TempDir(), "Client.txt")
	os.WriteFile(game, []byte("2026/12/21 18:00:00 1 a [INFO Client 4] : You have entered Clearfell.\n"+
		"2026/12/21 18:00:01 1 a [INFO Client 4] : Mondklinge has been slain.\n"+
		"2026/12/21 18:00:01 1 a [INFO Client 4] @From Ben: geheime Nachricht\n"), 0o600)
	a.set.LogPath = game
	key := a.dashKey()
	h := a.dashHandler(key, &dashRun{})
	do := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/v2/bug", strings.NewReader(body))
		r.Header.Set("X-PoeCrew", "1") // as the dashboard's own page does
		r.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do(`{"text":"Die Karte kam beim Tod nicht.","with_log":false}`); w.Code != 200 ||
		!strings.Contains(posted, "spiel-log.txt") || !strings.Contains(posted, "You have entered Clearfell") ||
		strings.Contains(posted, "geheime Nachricht") || strings.Contains(posted, "Mondklinge") || !strings.Contains(posted, "> has been slain") {
		t.Fatalf("game log: %d %s", w.Code, posted)
	}
	if w := do(`{"text":"Die Karte kam beim Tod nicht.","with_log":false,"with_game_log":false}`); w.Code != 200 ||
		strings.Contains(posted, "spiel-log.txt") {
		t.Fatalf("switched off: %s", posted)
	}
}

// A known name that is a part of the home folder or of an e-mail address takes the whole of it along (the surname went
// out), and the public issue hides the names of the game's log as well as the report to Discord does.
func TestReportNamesInsideOthers(t *testing.T) {
	a := testApp(t)
	home := filepath.Join(t.TempDir(), "Kai Muster")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	a.set.DiscordName = "Kai"
	a.set.LogPath = filepath.Join(filepath.Dir(a.settingsPath), "Client.txt")
	os.WriteFile(a.set.LogPath, []byte("2026/12/28 18:00:00 1 a [INFO Client 4] : Falkenauge_1987 has joined the area.\n"), 0o600)
	os.WriteFile(filepath.Join(filepath.Dir(a.settingsPath), "app.log"), []byte("p2p: save: open "+filepath.Join(home, "x")+": denied\n"), 0o600)
	if got := a.appLog(a.reportNames()); !strings.Contains(got, "open ~") || strings.Contains(got, "Muster") {
		t.Errorf("log: %s", got)
	}
	w := httptest.NewRecorder()
	a.dashReport(w, httptest.NewRequest("POST", "/api/report", strings.NewReader(`{"text":"Falkenauge_1987 joined, write to muster.kai@firma.example","github":true}`)))
	if b, _ := url.QueryUnescape(w.Body.String()); w.Code != 200 || strings.Contains(b, "Falkenauge") || strings.Contains(b, "muster") || !strings.Contains(b, "joined, write to <hidden>") {
		t.Errorf("issue: %d %s", w.Code, b)
	}
}
