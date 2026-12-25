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
	os.WriteFile(filepath.Join(filepath.Dir(a.settingsPath), "app.log"), []byte("overlay started\njoined with tskey-auth-secret\n"), 0o600)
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
	if info["discord"] != false || info["contact"] != "" {
		t.Fatalf("info: %v", info)
	}
	// The name from the app's own Discord sign-in is offered for the contact field; without one there is none.
	a.mu.Lock()
	a.set.DiscordName = "nixny"
	a.mu.Unlock()
	json.Unmarshal(do("GET", "/local/report", "").Body.Bytes(), &info)
	if info["contact"] != "nixny" {
		t.Fatalf("contact: %v", info)
	}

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
	if len(posted) != reportsPerDay || !strings.Contains(posted[0], "Kontakt: kai") || !strings.Contains(posted[0], "server") {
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
	// Left as the name of the Discord sign-in, the contact links that profile; another contact does not.
	a.mu.Lock()
	a.set.ReportTimes, a.set.DiscordID = nil, "123456789012345678"
	a.mu.Unlock()
	do("POST", "/api/v2/bug", `{"text":"Das Overlay zeigt nach dem Tod keine Karte mehr an.","contact":" Nixny "}`)
	do("POST", "/api/v2/bug", text)
	n := len(posted)
	if n != reportsPerDay+2 || !strings.Contains(posted[n-2], `Kontakt: [Nixny](https://discord.com/users/123456789012345678)`) ||
		strings.Contains(posted[n-1], "discord.com/users") {
		t.Fatalf("profile link: %d %.300s | %.300s", n, posted[n-2], posted[n-1])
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
		strings.Contains(posted, "geheime Nachricht") {
		t.Fatalf("game log: %d %s", w.Code, posted)
	}
	if w := do(`{"text":"Die Karte kam beim Tod nicht.","with_log":false,"with_game_log":false}`); w.Code != 200 ||
		strings.Contains(posted, "spiel-log.txt") {
		t.Fatalf("switched off: %s", posted)
	}
}
