// Logging in: with Discord, or (testing only) by name. Discord is the only real way in (decision 18.12.):
// it keeps accounts simple and means the server stores no passwords and no e-mail addresses.
//
// Browser: a session cookie (HttpOnly, SameSite=Lax, Secure on HTTPS).
// App:     a bearer token. The app never sees the Discord client secret. The flow is:
//
//  1. The app starts a tiny local listener on 127.0.0.1:<port> and opens <server>/auth/discord?for=app&port=<port>
//     in the user's browser.
//  2. Discord sends the user back to <server>/auth/callback. The server exchanges the code (it holds the secret),
//     creates an app session and a one-time handoff code valid for two minutes.
//  3. The browser is redirected to http://127.0.0.1:<port>/callback?code=<handoff>. The app swaps the handoff
//     for its token with POST /api/v2/app/exchange. If the redirect fails (firewall), the dashboard shows the
//     handoff code so the user can paste it into the app.
//
// Discord therefore only needs one fixed redirect URL per server: <public url>/auth/callback.
package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const cookieName = "pc_session"

// Discord endpoints. Only the "identify" scope is requested: ID, name and avatar. No e-mail address.
const (
	discordAuthorize = "https://discord.com/oauth2/authorize"
	discordToken     = "https://discord.com/api/oauth2/token"
	discordMe        = "https://discord.com/api/users/@me"
)

// oauthStates remembers login attempts in progress (state parameter → where to return), for 10 minutes.
type oauthStates struct {
	mu sync.Mutex
	m  map[string]oauthState
}

type oauthState struct {
	forApp  bool
	browser string // whose login it is (loginCookie); "" from inside the tailnet
	appMark string // what the app wants back with its code, to know its own login by (?state=)
	port    int
	expires time.Time
}

func newOAuthStates() *oauthStates { return &oauthStates{m: map[string]oauthState{}} }

func (o *oauthStates) put(st oauthState) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	for k, v := range o.m {
		if v.expires.Before(now) {
			delete(o.m, k)
		}
	}
	key := randToken(18)
	st.expires = now.Add(10 * time.Minute)
	o.m[key] = st
	return key
}

func (o *oauthStates) take(key string) (oauthState, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	st, ok := o.m[key]
	delete(o.m, key)
	return st, ok && st.expires.After(time.Now())
}

// handoffs hold app tokens for a short moment until the app picks them up.
type handoffs struct {
	mu sync.Mutex
	m  map[string]handoff
}

type handoff struct {
	token   string
	expires time.Time
}

func newHandoffs() *handoffs { return &handoffs{m: map[string]handoff{}} }

func (h *handoffs) put(token string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for k, v := range h.m {
		if v.expires.Before(now) {
			delete(h.m, k)
		}
	}
	code := normCode(newCode(8))
	h.m[code] = handoff{token, now.Add(2 * time.Minute)}
	return code
}

func (h *handoffs) take(code string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, ok := h.m[code]
	delete(h.m, code)
	return v.token, ok && v.expires.After(time.Now())
}

func (s *Server) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/discord", s.handleDiscordStart)
	mux.HandleFunc("GET /auth/callback", s.handleDiscordCallback)
	mux.HandleFunc("POST /auth/dev", s.wrap(open, s.handleDevLogin))
	mux.HandleFunc("POST /auth/logout", s.wrap(auth, s.handleLogout))
	mux.HandleFunc("POST /api/v2/app/exchange", s.wrap(open, s.handleExchange))
}

// newSession creates a login and returns the token (only its hash is stored).
func (s *Server) newSession(accID, kind string) string {
	tok := randToken(32)
	now := s.now()
	s.st.Sessions[hashSecret(tok)] = &Session{
		AccountID: accID,
		Kind:      kind,
		Created:   now.Unix(),
		Expires:   now.Add(s.sessionTTL(kind)).Unix(),
	}
	return tok
}

// sessionTTL is how long a login lasts without being used.
func (s *Server) sessionTTL(kind string) time.Duration {
	if kind == "app" {
		return s.lim.AppSessionTTL
	}
	return s.lim.SessionTTL
}

func (s *Server) setCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.secureCookies(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(s.lim.SessionTTL / time.Second),
	})
}

// finishLogin hands the new session to the browser (cookie) or the app (handoff code or token).
// Returns what the JSON endpoints answer.
func (s *Server) finishLogin(w http.ResponseWriter, a *Account, forApp bool) map[string]any {
	if forApp {
		return map[string]any{"ok": true, "token": s.newSession(a.ID, "app")}
	}
	s.setCookie(w, s.newSession(a.ID, "web"))
	return map[string]any{"ok": true}
}

// ── Discord ──────────────────────────────────────────────────────────────────

// loginCookie marks the browser a login began in. Only that one may finish it: with somebody else's way back from
// Discord a browser would be logged in to their account without noticing.
const loginCookie = "pc_login"

type tailnetKey struct{}

// viaTailnet marks what came in through the server's own address in the tailnet. There the app passes a login on, from
// this address or from the server's public one, and it can end on the other one: no cookie holds the two together, and
// nobody but the crew gets that far.
func viaTailnet(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tailnetKey{}, true)))
	})
}

func loginBrowser(r *http.Request) string {
	if ck, err := r.Cookie(loginCookie); err == nil && len(ck.Value) >= 20 && len(ck.Value) <= 100 {
		return ck.Value
	}
	return ""
}

// appReturn is where the browser takes the code for the app: to the app on the same PC, with the mark it sent along. A web
// page that guesses the port could otherwise hand the app a code of another account.
func (st oauthState) appReturn(code string) string {
	to := "http://127.0.0.1:" + strconv.Itoa(st.port) + "/callback?code=" + code
	if st.appMark != "" {
		to += "&state=" + url.QueryEscape(st.appMark)
	}
	return to
}

func (s *Server) handleDiscordStart(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.discordEnabled() {
		http.Error(w, "Discord login is not configured on this server.", http.StatusNotFound)
		return
	}
	if !s.rl.allow("discord|"+s.clientIP(r), 300, 15*time.Minute) { // high: a crew may share one IP
		http.Error(w, "Too many attempts, please wait a moment.", http.StatusTooManyRequests)
		return
	}
	st := oauthState{forApp: r.URL.Query().Get("for") == "app"}
	if st.forApp {
		if p, err := strconv.Atoi(r.URL.Query().Get("port")); err == nil && p >= 1024 && p <= 65535 {
			st.port = p
		}
		if m := r.URL.Query().Get("state"); len(m) <= 100 {
			st.appMark = m
		}
	}
	if r.Context().Value(tailnetKey{}) == nil {
		// Discord sends the browser to the public address: the login has to begin there too, or its cookie is missing.
		if pub, err := url.Parse(s.cfg.PublicURL); err == nil && !strings.EqualFold(pub.Host, r.Host) && !r.URL.Query().Has("moved") {
			q := r.URL.Query()
			q.Set("moved", "1") // once: behind a proxy that says another host this would go on for ever
			http.Redirect(w, r, s.cfg.PublicURL+"/auth/discord?"+q.Encode(), http.StatusFound)
			return
		}
		if st.browser = loginBrowser(r); st.browser == "" { // one per browser, for several tabs at once
			st.browser = randToken(18)
		}
		http.SetCookie(w, &http.Cookie{Name: loginCookie, Value: st.browser, Path: "/auth/", HttpOnly: true,
			Secure: s.cfg.secureCookies(), SameSite: http.SameSiteLaxMode, MaxAge: 600})
	}
	q := url.Values{
		"client_id":     {s.cfg.DiscordID},
		"redirect_uri":  {s.cfg.PublicURL + "/auth/callback"},
		"response_type": {"code"},
		"scope":         {"identify"},
		"state":         {s.oauth.put(st)},
		"prompt":        {"none"},
	}
	http.Redirect(w, r, discordAuthorize+"?"+q.Encode(), http.StatusFound)
}

func (s *Server) handleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	st, ok := s.oauth.take(r.URL.Query().Get("state"))
	if !ok || st.browser != "" && st.browser != loginBrowser(r) {
		http.Redirect(w, r, "/#/login?error=auth.expired", http.StatusFound)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" { // the user clicked "cancel" on Discord
		http.Redirect(w, r, "/#/login?error=auth.cancelled", http.StatusFound)
		return
	}
	user, err := s.discordUser(code)
	if err != nil {
		http.Redirect(w, r, "/#/login?error=auth.discord", http.StatusFound)
		return
	}

	s.mu.Lock()
	a := s.accountForDiscord(user)
	var dest string
	if st.forApp {
		hc := s.handoff.put(s.newSession(a.ID, "app"))
		if st.port != 0 {
			dest = st.appReturn(hc)
		} else {
			dest = "/#/app-code/" + hc
		}
		// Also log the browser in, so the dashboard is ready when the app opens it.
		s.setCookie(w, s.newSession(a.ID, "web"))
	} else {
		s.setCookie(w, s.newSession(a.ID, "web"))
		dest = "/#/"
	}
	s.dirty = true
	s.mu.Unlock()
	http.Redirect(w, r, dest, http.StatusFound)
}

type discordUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
	Avatar     string `json:"avatar"`
}

// discordUser swaps the authorization code for an access token and asks Discord who the user is.
// The access token is used once and not stored.
func (s *Server) discordUser(code string) (*discordUser, error) {
	cl := &http.Client{Timeout: 10 * time.Second}
	form := url.Values{
		"client_id":     {s.cfg.DiscordID},
		"client_secret": {s.cfg.DiscordSecret},
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {s.cfg.PublicURL + "/auth/callback"},
	}
	resp, err := cl.PostForm(discordToken, form)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&tok) != nil || tok.AccessToken == "" {
		return nil, errBadInput
	}
	req, _ := http.NewRequest("GET", discordMe, nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp2, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp2.Body.Close()
	var u discordUser
	if resp2.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp2.Body, 64<<10)).Decode(&u) != nil || u.ID == "" {
		return nil, errBadInput
	}
	return &u, nil
}

// accountForDiscord finds or creates the account of a Discord user. Must hold s.mu.
func (s *Server) accountForDiscord(u *discordUser) *Account {
	name := discordName(u)
	for _, a := range s.st.Accounts {
		if a.DiscordID == u.ID {
			// Name and picture follow Discord automatically, unless the player set their own in the profile.
			a.DiscordPic = clip(u.Avatar, 64)
			if !a.NameCustom {
				a.Name = name
			}
			return a
		}
	}
	now := s.now().Unix()
	a := &Account{ID: newID(), DiscordID: u.ID, Name: name, DiscordPic: clip(u.Avatar, 64), Created: now, LastSeen: now}
	s.st.Accounts[a.ID] = a
	return a
}

// ── Testing login ────────────────────────────────────────────────────────────

// handleDevLogin logs in by name without any check. Only when POECREW_DEV_LOGIN=1.
// The same name always gives the same account, so testers can switch between people.
func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	if !s.cfg.DevLogin {
		return errNotFound
	}
	var in struct {
		Name string `json:"name"`
		For  string `json:"for"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name, ok := cleanName(in.Name, 32)
	if !ok {
		return fail(http.StatusBadRequest, "name.invalid")
	}
	devID := "dev:" + strings.ToLower(name)
	var a *Account
	for _, x := range s.st.Accounts {
		if x.DiscordID == devID {
			a = x
		}
	}
	if a == nil {
		now := s.now().Unix()
		a = &Account{ID: newID(), DiscordID: devID, Name: name, Created: now, LastSeen: now}
		s.st.Accounts[a.ID] = a
	}
	writeJSON(w, http.StatusOK, s.finishLogin(w, a, in.For == "app"))
	return nil
}

// ── App token handoff and logout ─────────────────────────────────────────────

func (s *Server) handleExchange(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.strict(r, nil, "exchange"); err != nil {
		return err
	}
	tok, ok := s.handoff.take(normCode(in.Code))
	if !ok {
		return fail(http.StatusNotFound, "code.invalid")
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "token": tok})
	return nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	delete(s.st.Sessions, c.token)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cfg.secureCookies(), SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

// discordName is the name shown for a Discord user: the display name, else the user name.
func discordName(u *discordUser) string {
	if n, ok := cleanName(u.GlobalName, 32); ok {
		return n
	}
	if n, ok := cleanName(u.Username, 32); ok {
		return n
	}
	return "Player"
}
