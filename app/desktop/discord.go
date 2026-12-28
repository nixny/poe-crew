package main

// Discord login for a crew without a server (decision 21.12.): name and picture come from Discord, so friends see
// each other as they know each other. There is no server to hold a client secret, so the app talks to Discord
// itself with PKCE:
//
//  1. it listens on 127.0.0.1:47824 for a few minutes and opens Discord's authorize page in the browser;
//  2. Discord sends the browser back to http://127.0.0.1:47824/callback with a code;
//  3. the app swaps the code and its PKCE verifier for an access token, asks Discord who the user is, loads the
//     picture once, and forgets the token.
//
// Only the "identify" scope (ID, name, picture; no e-mail). The Discord application needs "Public Client" switched on
// and this redirect registered. The picture is shared through the crew's own file exchange, so the other players'
// apps never contact Discord.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"poecrew/media"
)

// The Crew Discord application. Its client ID is public (it is in every login link); there is no secret.
var (
	discordClientID  = envOr("POECREW_DISCORD_CLIENT_ID", "1584303761482973348")
	discordPort      = envOr("POECREW_DISCORD_PORT", "47824")
	discordAuthorize = "https://discord.com/oauth2/authorize"
	discordAPI       = "https://discord.com/api"
	discordCDN       = "https://cdn.discordapp.com"
)

var discordWait = 5 * time.Minute // how long the app waits for the browser to come back; the tests make it short

var discordBrowse = openBrowser // tests replace it: no browser opens

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// discordLogin is one login in progress (or its result until the next one).
type discordLogin struct {
	state    string // waiting, done, error
	err      string // error code for the language files
	verifier string
	nonce    string // the OAuth "state": the callback must bring it back
	srv      *http.Server
}

// handleDiscordLogin starts a login: listener on the fixed port, then the browser to Discord.
func (a *app) handleDiscordLogin(w http.ResponseWriter, r *http.Request) any {
	ln, err := net.Listen("tcp", "127.0.0.1:"+discordPort)
	if err != nil {
		a.mu.Lock() // a login of this app still waiting? Then the port is ours: show its link again
		old := a.discord
		busy := old != nil && old.state == "waiting"
		a.mu.Unlock()
		if busy {
			return map[string]string{"error": "discord.waiting"}
		}
		// A login that just ended lets go of the port a moment later (its page closes the listener behind itself):
		// "cancel" on Discord and at once "sign in" again met the port still taken now and then (also the reason a
		// test failed once in a while). Wait for it shortly instead of blaming another program.
		if old != nil && old.srv != nil {
			old.srv.Close()
			for i := 0; i < 20 && err != nil; i++ {
				time.Sleep(25 * time.Millisecond)
				ln, err = net.Listen("tcp", "127.0.0.1:"+discordPort)
			}
		}
		if err != nil {
			return map[string]string{"error": "discord.port"}
		}
	}
	d := &discordLogin{state: "waiting", verifier: randomToken(32), nonce: randomToken(16)}
	redirect := "http://" + ln.Addr().String() + "/callback"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) { a.discordCallback(w, r, d, redirect) })
	d.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	a.mu.Lock()
	if old := a.discord; old != nil && old.srv != nil {
		go old.srv.Close()
	}
	a.discord = d
	a.mu.Unlock()
	go d.srv.Serve(ln)
	wait := discordWait
	go func() { // give up after a while; a finished login has closed the listener already
		time.Sleep(wait)
		a.discordDone(d, "discord.timeout")
		d.srv.Close()
	}()

	sum := sha256.Sum256([]byte(d.verifier))
	q := url.Values{
		"client_id":             {discordClientID},
		"response_type":         {"code"},
		"redirect_uri":          {redirect},
		"scope":                 {"identify"},
		"state":                 {d.nonce},
		"prompt":                {"none"}, // returning users are not asked again
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	link := discordAuthorize + "?" + q.Encode()
	if err := discordBrowse(link); err != nil {
		log.Printf("discord: open browser: %v", err)
	}
	return map[string]string{"url": link}
}

// discordCallback is where the browser comes back from Discord.
func (a *app) discordCallback(w http.ResponseWriter, r *http.Request, d *discordLogin, redirect string) {
	q := r.URL.Query()
	a.mu.Lock()
	lang := a.set.Lang
	a.mu.Unlock()
	if q.Get("state") != d.nonce {
		http.Error(w, "unknown login", http.StatusBadRequest) // not ours (or an old tab): change nothing
		return
	}
	// The listener is not needed after this answer. It is shut down, not closed: closing cut the connection before
	// the page was out, now and then, and the browser showed an error instead of "you can close this tab" (seen as
	// an EOF in the tests under the race detector).
	defer func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if d.srv.Shutdown(ctx) != nil {
				d.srv.Close()
			}
		}()
	}()
	code := q.Get("code")
	if code == "" { // "cancel" on Discord
		a.discordDone(d, "discord.cancelled")
		discordPage(w, lang, false, "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	u, pic, err := discordIdentify(ctx, code, d.verifier, redirect)
	if err != nil {
		log.Printf("discord: %v", err)
		a.discordDone(d, "discord.failed")
		discordPage(w, lang, false, "")
		return
	}
	sum := ""
	if len(pic) > 0 {
		if _, _, blobs := a.p2pPaths(); blobs != nil {
			if s, err := blobs.Put(pic); err == nil {
				sum = s
			}
		}
	}
	name := discordDisplayName(u)
	a.mu.Lock()
	if a.discord != d || d.state != "waiting" {
		// "Cancel", going back in the assistant or a reset came while Discord was asked: the player did not want it.
		a.mu.Unlock()
		discordPage(w, lang, false, "")
		return
	}
	// Signing in with Discord takes its name; after that it follows Discord unless the player typed their own one.
	if a.set.DiscordID == "" || a.set.P2PName == "" || a.set.P2PName == a.set.DiscordName {
		a.set.P2PName = name
	}
	a.set.DiscordID, a.set.DiscordName, a.set.DiscordPic, a.set.SoloDiscord = u.ID, name, sum, false
	a.save()
	d.state, d.err = "done", ""
	a.mu.Unlock()
	a.changes.Add(1)
	go a.p2pAnnounce()
	go a.soloDiscord()
	discordPage(w, lang, true, name)
}

// discordDone ends a login without a result and says why, unless it has ended already.
func (a *app) discordDone(d *discordLogin, code string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d.state == "waiting" {
		d.state, d.err = "error", code
		a.bump()
	}
}

// discordStop ends a login that still waits, and what it brings is not taken any more. a.mu is held.
func (a *app) discordStop() {
	if d := a.discord; d != nil && d.state == "waiting" {
		a.discord = nil
		go d.srv.Close()
	}
}

// handleDiscordCancel stops a Discord connection that is still waiting for the browser.
func (a *app) handleDiscordCancel(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	a.discordStop()
	a.mu.Unlock()
	return map[string]bool{"ok": true}
}

// handleDiscordLogout forgets the Discord name and picture (the name the player uses stays).
func (a *app) handleDiscordLogout(w http.ResponseWriter, r *http.Request) any {
	a.mu.Lock()
	a.set.DiscordID, a.set.DiscordName, a.set.DiscordPic = "", "", ""
	a.save()
	if a.discord != nil && a.discord.state != "waiting" {
		a.discord = nil
	}
	a.mu.Unlock()
	go a.p2pAnnounce()
	return map[string]bool{"ok": true}
}

// discordView is the Discord part of the app page's state. Call with a.mu held.
func (a *app) discordView() map[string]any {
	v := map[string]any{"id": a.set.DiscordID, "name": a.set.DiscordName, "pic": a.set.DiscordPic}
	if d := a.discord; d != nil {
		v["state"], v["error"] = d.state, d.err
	}
	return v
}

type discordMe struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
	Avatar     string `json:"avatar"`
}

// discordIdentify swaps the code for a token, asks who the user is and loads their picture (128 px). The token is
// used for this one question and not kept.
func discordIdentify(ctx context.Context, code, verifier, redirect string) (*discordMe, []byte, error) {
	hc := countedClient("discord", 15*time.Second)
	form := url.Values{
		"client_id":     {discordClientID},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"code_verifier": {verifier},
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", discordAPI+"/oauth2/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&tok)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || err != nil || tok.AccessToken == "" {
		return nil, nil, fmt.Errorf("token exchange: %d %s", resp.StatusCode, tok.Error)
	}
	req, _ = http.NewRequestWithContext(ctx, "GET", discordAPI+"/users/@me", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err = hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	var u discordMe
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&u)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || err != nil || u.ID == "" {
		return nil, nil, fmt.Errorf("who am I: %d", resp.StatusCode)
	}
	if u.Avatar == "" || strings.ContainsAny(u.ID+u.Avatar, "/?#.") {
		return &u, nil, nil // no picture: the crew shows the initials
	}
	req, _ = http.NewRequestWithContext(ctx, "GET", discordCDN+"/avatars/"+u.ID+"/"+u.Avatar+".png?size=128", nil)
	resp, err = hc.Do(req)
	if err != nil {
		return &u, nil, nil // the name alone is fine
	}
	defer resp.Body.Close()
	pic, err := io.ReadAll(io.LimitReader(resp.Body, media.PictureMax+1))
	if resp.StatusCode != http.StatusOK || err != nil {
		return &u, nil, nil
	}
	if _, code := media.CheckPicture(pic); code != "" {
		return &u, nil, nil
	}
	return &u, pic, nil
}

// discordDisplayName is the name shown in the crew: the display name, else the user name.
func discordDisplayName(u *discordMe) string {
	name := strings.TrimSpace(u.GlobalName)
	if name == "" {
		name = strings.TrimSpace(u.Username)
	}
	if n, ok := cleanP2PName(name, 32); ok {
		return n
	}
	return "Discord"
}

// discordHTML is the design's page for the browser after the sign-in (hand-over 97): one closed page with its style,
// the logo and the font inside, because the listener on 127.0.0.1 serves nothing else. Its leading comment names the
// placeholders and would be filled in as well; it stays out of what is sent.
//
//go:embed discord-fertig.html
var discordHTML string

var discordTemplate = sync.OnceValue(func() string {
	page := discordHTML
	if i := strings.Index(page, "<!--"); i >= 0 {
		if j := strings.Index(page[i:], "-->"); j >= 0 {
			page = page[:i] + strings.TrimLeft(page[i+j+3:], "\n")
		}
	}
	return page
})

// discordPage is what the browser shows after coming back: signed in, big and with the player's name (without one
// where the app does not know it yet, the login at a crew's server), or not signed in, and in both cases to go back
// to the app. It looked like nothing else of the app (nixny, 24.12.: "Dc
// erfolgreiche Anmeldung hat noch das veraltete Design").
func discordPage(w http.ResponseWriter, lang string, ok bool, name string) {
	de := lang == "de"
	lang, state := "en", "no"
	title, text, tab := "Not signed in", "Nothing was changed. Close this tab and try again in the Crew app.", "Not signed in · Crew"
	if de {
		lang = "de"
		title, text, tab = "Nicht angemeldet", "Es wurde nichts geändert. Schließ diesen Tab und versuch es in der Crew-App noch einmal.", "Nicht angemeldet · Crew"
	}
	if ok {
		state = "ok"
		title, text, tab = "Signed in as "+name, "Back to the Crew app! You can close this tab.", "Signed in · Crew"
		if de {
			title, text, tab = "Angemeldet als "+name, "Zurück zur Crew-App! Diesen Tab kannst du schließen.", "Angemeldet · Crew"
		}
		if name == "" {
			if title = "Signed in"; de {
				title = "Angemeldet"
			}
		}
	}
	logo, _ := webFS.ReadFile("web/logo.svg")
	font, _ := webFS.ReadFile("web/fonts/ChakraPetch-600-latin.woff2")
	// One pass: what a name brings is never read as a placeholder again.
	page := strings.NewReplacer("{{lang}}", lang, "{{state}}", state, "{{tab}}", html.EscapeString(tab),
		"{{title}}", html.EscapeString(title), "{{text}}", html.EscapeString(text),
		"{{logo}}", string(logo), "{{font}}", base64.StdEncoding.EncodeToString(font)).Replace(discordTemplate())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; font-src data:")
	io.WriteString(w, page)
}

// randomToken returns n random bytes, URL-safe (PKCE verifier and OAuth state).
func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
