package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// pngPixel is a valid 1×1 PNG (Discord's pictures are PNGs).
var pngPixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

// fakeDiscord answers like Discord: the token only for the right PKCE verifier, then the user and the picture.
func fakeDiscord(t *testing.T) (srv *httptest.Server, challenge *string) {
	var ch string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != ch || r.Form.Get("client_secret") != "" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": "tok"})
	})
	mux.HandleFunc("GET /api/users/@me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"id":"123","username":"anna_x","global_name":"Anna","avatar":"abc"}`))
	})
	mux.HandleFunc("GET /avatars/123/abc.png", func(w http.ResponseWriter, r *http.Request) { w.Write(pngPixel) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oldA, oldC, oldP, oldB := discordAPI, discordCDN, discordPort, discordBrowse
	discordAPI, discordCDN, discordPort = srv.URL+"/api", srv.URL, "0"
	discordBrowse = func(string) error { return nil }
	t.Cleanup(func() { discordAPI, discordCDN, discordPort, discordBrowse = oldA, oldC, oldP, oldB })
	return srv, &ch
}

// startDiscord starts a login and returns where Discord would send the browser back, and the state.
func startDiscord(t *testing.T, a *app, challenge *string) (redirect, state string) {
	t.Helper()
	out, _ := a.handleDiscordLogin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/discord/login", nil)).(map[string]string)
	u, err := url.Parse(out["url"])
	if err != nil || out["url"] == "" {
		t.Fatalf("no login link: %v", out)
	}
	q := u.Query()
	if q.Get("scope") != "identify" || q.Get("code_challenge_method") != "S256" || q.Get("client_id") == "" {
		t.Fatalf("login link: %v", q)
	}
	*challenge = q.Get("code_challenge")
	return q.Get("redirect_uri"), q.Get("state")
}

func callback(t *testing.T, redirect string, q url.Values) int {
	t.Helper()
	resp, err := http.Get(redirect + "?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Signing in with Discord gives the crew name and picture: the picture is in the crew's file store, no token is kept.
func TestDiscordLogin(t *testing.T) {
	_, ch := fakeDiscord(t)
	a := testApp(t)
	a.set.P2PName = "Typed before" // the first Discord login replaces a name typed earlier
	redirect, state := startDiscord(t, a, ch)
	if !strings.HasPrefix(redirect, "http://127.0.0.1:") {
		t.Fatalf("redirect %q", redirect)
	}
	if code := callback(t, redirect, url.Values{"code": {"good"}, "state": {"forged"}}); code != http.StatusBadRequest {
		t.Fatalf("a wrong state was accepted: %d", code)
	}
	if code := callback(t, redirect, url.Values{"code": {"good"}, "state": {state}}); code != http.StatusOK {
		t.Fatalf("callback: %d", code)
	}
	a.mu.Lock()
	set, view := a.set, a.discordView()
	a.mu.Unlock()
	if set.DiscordID != "123" || set.DiscordName != "Anna" || set.P2PName != "Anna" || view["state"] != "done" {
		t.Fatalf("after login: %+v %v", set, view)
	}
	_, _, blobs := a.p2pPaths()
	if !blobs.Has(set.DiscordPic) {
		t.Fatalf("picture %q not stored", set.DiscordPic)
	}
	b, _ := json.Marshal(set)
	if strings.Contains(string(b), "tok") {
		t.Fatal("the Discord token was kept")
	}

	// A name typed by the player stays when they sign in again; signing out keeps the name, drops the picture.
	a.mu.Lock()
	a.set.P2PName = "Annie"
	a.mu.Unlock()
	redirect, state = startDiscord(t, a, ch)
	callback(t, redirect, url.Values{"code": {"good"}, "state": {state}})
	a.handleDiscordLogout(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/discord/logout", nil))
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.set.P2PName != "Annie" || a.set.DiscordID != "" || a.set.DiscordPic != "" {
		t.Fatalf("after sign-out: %+v", a.set)
	}
}

// Cancelling on Discord or a refused code changes nothing and says why.
func TestDiscordLoginFails(t *testing.T) {
	_, ch := fakeDiscord(t)
	a := testApp(t)
	for _, tc := range []struct {
		q    url.Values
		want string
	}{
		{url.Values{"error": {"access_denied"}}, "discord.cancelled"},
		{url.Values{"code": {"bad"}}, "discord.failed"},
	} {
		redirect, state := startDiscord(t, a, ch)
		tc.q.Set("state", state)
		callback(t, redirect, tc.q)
		deadline := time.Now().Add(2 * time.Second)
		for {
			a.mu.Lock()
			v := a.discordView()
			id := a.set.DiscordID
			a.mu.Unlock()
			if v["error"] == tc.want && id == "" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%v: %v", tc.q, v)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// The page the browser shows after the sign-in: the design's one closed page, filled in for both outcomes and both
// languages. A name is text and nothing else: neither markup nor one of the page's own placeholders.
func TestDiscordPage(t *testing.T) {
	for _, c := range []struct {
		lang, name string
		ok         bool
		want       []string
	}{
		{"de", "nixny", true, []string{`<html lang="de">`, `<body class="ok">`, "<h1>Angemeldet als nixny</h1>", "Zurück zur Crew-App!", "<title>Angemeldet · Crew</title>"}},
		{"en", "nixny", true, []string{`<html lang="en">`, `<body class="ok">`, "<h1>Signed in as nixny</h1>", "Back to the Crew app!", "<title>Signed in · Crew</title>"}},
		{"de", "", false, []string{`<body class="no">`, "<h1>Nicht angemeldet</h1>", "Es wurde nichts geändert.", "<title>Nicht angemeldet · Crew</title>"}},
		{"fr", "", false, []string{`<html lang="en">`, `<body class="no">`, "<h1>Not signed in</h1>", "Nothing was changed."}},
		{"en", `<b>x</b> & {{font}}`, true, []string{"<h1>Signed in as &lt;b&gt;x&lt;/b&gt; &amp; {{font}}</h1>"}},
	} {
		w := httptest.NewRecorder()
		discordPage(w, c.lang, c.ok, c.name)
		page := w.Body.String()
		for _, want := range c.want {
			if !strings.Contains(page, want) {
				t.Errorf("%s, signed in %v, %q: the page lacks %q", c.lang, c.ok, c.name, want)
			}
		}
		rest := strings.ReplaceAll(page, html.EscapeString(c.name), "")
		if strings.Contains(rest, "{{") || strings.Contains(page, "<!--") || strings.Contains(page, "<script") {
			t.Errorf("%s, signed in %v: a placeholder, the template's comment or a script is left", c.lang, c.ok)
		}
		if !strings.Contains(page, "<svg") || !strings.Contains(page, "base64,d09GMg") { // the logo and the font (woff2) are inside
			t.Errorf("%s: the logo or the font is not in the page", c.lang)
		}
		if csp := w.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; style-src 'unsafe-inline'; font-src data:" {
			t.Errorf("the page's rules: %q", csp)
		}
		if len(page) > 80<<10 {
			t.Errorf("the page has %d bytes", len(page))
		}
	}
}

// "Cancel" counts also while Discord is being asked: the sign-in came through all the same and wrote its name into the
// settings, after a reset even into the fresh ones.
func TestDiscordCancelWhileAsking(t *testing.T) {
	_, ch := fakeDiscord(t)
	asking := make(chan bool)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asking <- true
		<-r.Context().Done()
	}))
	defer cdn.Close()
	discordCDN = cdn.URL // the picture is the last thing asked for, and the one that may fail

	a := testApp(t)
	redirect, state := startDiscord(t, a, ch)
	back := make(chan bool)
	go func() {
		if resp, err := http.Get(redirect + "?" + url.Values{"code": {"good"}, "state": {state}}.Encode()); err == nil {
			resp.Body.Close()
		}
		close(back)
	}()
	<-asking
	a.handleDiscordCancel(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/discord/cancel", nil))
	<-back
	time.Sleep(500 * time.Millisecond) // what the browser started runs out in the app
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.set.DiscordID != "" || a.set.P2PName != "" || a.discord != nil {
		t.Fatalf("cancelled, yet signed in: %q %q %v", a.set.DiscordID, a.set.P2PName, a.discord)
	}
}

// A sign-in nobody confirms ends by itself, and the page is told at once. Leaving the assistant ends it too: minutes
// later the red "took too long" came up on whatever page was open.
func TestDiscordWaitEnds(t *testing.T) {
	_, ch := fakeDiscord(t)
	old := discordWait
	t.Cleanup(func() { discordWait = old })
	a := testApp(t)
	discordWait = 200 * time.Millisecond
	startDiscord(t, a, ch)
	n := a.changes.Load()
	for deadline := time.Now().Add(20 * time.Second); a.changes.Load() == n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the page is not told that the time is up")
		}
	}
	a.mu.Lock()
	v := a.discordView()
	a.mu.Unlock()
	if v["error"] != "discord.timeout" {
		t.Fatalf("after the time: %v", v)
	}

	discordWait = time.Minute
	a.handleWizardBegin(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/begin", nil))
	startDiscord(t, a, ch)
	a.handleWizardUndo(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/wizard/undo", strings.NewReader(`{}`)))
	a.mu.Lock()
	v = a.discordView()
	a.mu.Unlock()
	if v["state"] != nil {
		t.Fatalf("the assistant is left, the sign-in still waits: %v", v)
	}
}
