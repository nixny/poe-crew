package main

// The crew's dashboard on this PC (decision 21.12.: "keine Auswahl und lokaler Host"). For a crew with a server the
// browser never talks to the server: it opens http://127.0.0.1:47822, the app serves the dashboard's pages from the
// copy built into it (so pages and app always have the same version), and only the app talks to the server, with
// its own login. Reads come live through the app and are kept in its copy (mirror.go); when the server cannot be
// reached the dashboard shows the kept copy. Changes go through to the server at once.
//
// A key keeps other websites and programs on the PC out: the app opens /open?key=…, which leaves the key in a
// cookie only this address gets (SameSite=Strict), and every other request needs it. The address answers only to
// 127.0.0.1/localhost (no DNS rebinding). It runs while the app runs with a crew (with or without a server, see
// dashp2p.go): OBS on this PC may ask for its page at any time, and an idle port costs nothing worth saving.
//
// For a server that is only in the tailnet the app's own Discord login also comes back through this address
// (/auth/discord, /auth/callback); those two pass through unchanged, without the app's login.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"poecrew/app/core"
	"poecrew/p2p"
	"poecrew/server"
)

// dashFresh: a kept read this young is shown without asking the server again (a variable for the tests).
var dashFresh = 15 * time.Second

const (
	dashTimeout = 8 * time.Second // how long a live read may take before the kept copy is shown
	dashMaxBody = 64 << 20        // largest upload passed on (the server's own limits apply on top)
)

// dashRun is the running local dashboard.
type dashRun struct {
	srv *http.Server
}

// dashKey returns the key that opens the local dashboard, made once and kept in the settings, so a bookmark keeps
// working across restarts while the app runs. Must hold a.mu.
func (a *app) dashKey() string {
	if a.set.DashKey == "" {
		b := make([]byte, 24)
		rand.Read(b)
		a.set.DashKey = hex.EncodeToString(b)
		a.save()
	}
	return a.set.DashKey
}

// dashPages are the dashboard pages the app window may open on (the own profile; everything that changes something
// is in the app).
var dashPages = map[string]bool{"profile": true}

// dashOpenURL is the address the app opens in the browser: it hands over the key, then shows the dashboard, on one
// of dashPages if page names one.
func (a *app) dashOpenURL(page ...string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := dashURL() + "/open?key=" + a.dashKey()
	if len(page) > 0 && dashPages[page[0]] {
		u += "&to=" + page[0]
	}
	return u
}

// ensureDash starts the local dashboard if it is not running. Safe to call again.
func (a *app) ensureDash() error {
	// One at a time: two starts at once both found no dashboard and fought for the port ("address already in use"),
	// and the loser told its caller the dashboard could not start.
	a.dashMu.Lock()
	defer a.dashMu.Unlock()
	a.mu.Lock()
	if a.dash != nil {
		a.mu.Unlock()
		return nil
	}
	key := a.dashKey()
	a.mu.Unlock()
	ln, err := net.Listen("tcp", "127.0.0.1:"+itoa(dashPort))
	if err != nil {
		return err
	}
	d := &dashRun{}
	d.srv = &http.Server{Handler: localOnly(a.dashHandler(key, d)), ReadHeaderTimeout: 10 * time.Second}
	a.mu.Lock()
	a.dash = d
	a.mu.Unlock()
	go d.srv.Serve(ln)
	log.Printf("dashboard: at %s", dashURL())
	return nil
}

func (a *app) stopDash() {
	a.mu.Lock()
	d := a.dash
	a.dash = nil
	a.mu.Unlock()
	if d != nil {
		d.srv.Close()
	}
}

// dashHandler is everything the local address answers.
func (a *app) dashHandler(key string, d *dashRun) http.Handler {
	static := server.StaticHandler()
	obsPage := server.ObsPage()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		// Whatever is not one of the app's own pages (data, files, what a server answers) must never run as a page
		// at this address, whatever it says it is: a script here could act as the player. The app's own pages set
		// their own rule over this one (server.StaticHandler, server.ObsPage).
		w.Header().Set("Content-Security-Policy", dashDataCSP)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Passed on unchanged and without the app's login: the app's own Discord login for a tailnet-only server
		// comes back here, and OBS and viewer links carry their own token (a tailnet-only server hands out links
		// to this address).
		if r.Method == http.MethodGet && (p == "/auth/discord" || p == "/auth/callback") {
			a.dashPass(w, r, true)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(p, "/api/v2/obs/") {
			if run := a.p2pNow(); run != nil { // a crew without a server: from the app's own copy (dashobs.go)
				a.dashP2PObs(w, r, run)
				return
			}
			a.dashPass(w, r, false)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(p, "/view/") {
			// The viewer page comes from the app's own copy like the OBS page, never from the server: what a server
			// sends must not become a page at this address. Its data comes through /api/v2/obs/<token> above.
			if a.p2pNow() != nil || a.dashClient() == nil {
				http.NotFound(w, r)
				return
			}
			viewPage(w, r, static)
			return
		}
		// The OBS page (OBS runs on this PC): the page, its files, fonts and texts come from the app without the key
		// (all public, the same in every copy); its data comes through /api/v2/obs/<token> above, guarded by the
		// link's own token.
		if r.Method == http.MethodGet && (strings.HasPrefix(p, "/obs/") || p == "/obs.js" || p == "/obs-ansicht.js" || p == "/obs.css" ||
			p == "/view.js" || p == "/view-ansicht.js" || p == "/view.css" ||
			strings.HasPrefix(p, "/fonts/") || strings.HasPrefix(p, "/lang/")) {
			if strings.HasPrefix(p, "/obs/") {
				obsPage(w, r) // no referrer, so the token does not leak
				return
			}
			static.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && p == "/open" {
			if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("key")), []byte(key)) != 1 {
				dashRefuse(w)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: dashCookie, Value: key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 400 * 86400})
			to := r.URL.Query().Get("to")
			if !dashPages[to] {
				to = "profile" // the own profile first (wish 22.12.)
			}
			http.Redirect(w, r, "/#/"+to, http.StatusSeeOther)
			return
		}
		if ck, err := r.Cookie(dashCookie); err != nil || subtle.ConstantTimeCompare([]byte(ck.Value), []byte(key)) != 1 {
			dashRefuse(w)
			return
		}
		// What changes something needs the mark only the dashboard's own page sets (api() in app.js; crewbridge.go
		// for the app window). The cookie alone is not enough: browsers send it from any page on 127.0.0.1,
		// whatever its port, and a plain form can post without asking. A crew's server checks the same mark; a
		// crew without one, /local/… and the report had no check.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-PoeCrew") != "1" {
			writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "csrf"})
			return
		}
		a.gate.seen(&a.gate.asked) // the dashboard, or a page of the app window through crewbridge.go: awake for it (live.go)
		switch {
		case p == "/local/sound" && r.Method == http.MethodGet:
			// The welcome animation's tune follows the app's sound switch and volume, as in the app window; so do the
			// click sounds and trackpad pulses (klick.js), which have switches of their own besides.
			a.mu.Lock()
			_, _, _, vol := a.set.OverlayLook()
			on := !a.set.OverlayMuted
			ui, clicks, haptic := !a.set.UISoundOff, a.set.ClickVolume(), !a.set.UIHapticOff
			a.mu.Unlock()
			writeJSONStatus(w, http.StatusOK, map[string]any{"on": on, "volume": vol, "ui": ui, "ui_volume": clicks, "haptic": haptic})
		case p == "/local/lang" && r.Method == http.MethodGet:
			// The dashboard on this PC speaks the app's language and follows it (wish 22.12.); it has no choice of its own.
			a.mu.Lock()
			lang := a.set.Lang
			a.mu.Unlock()
			if lang == "" {
				lang = "en" // the app page's own default
			}
			writeJSONStatus(w, http.StatusOK, map[string]string{"lang": lang})
		case p == "/local/sync" && r.Method == http.MethodPost:
			// "Try again" in the offline line: refresh the copy now (with a server) or ask the crew (without one).
			if run := a.p2pNow(); run != nil {
				a.p2pAction("sync", p2pIn{})
			} else {
				a.mirror().soon()
			}
			w.WriteHeader(http.StatusNoContent)
		case p == "/local/open" && r.Method == http.MethodPost:
			// The dashboard window (WebView2) hands links that open a new tab to the default browser.
			var in struct {
				URL string `json:"url"`
			}
			json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
			u, err := url.Parse(in.URL)
			if err != nil || u.Scheme != "https" || u.Host == "" {
				writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "input.invalid"})
				return
			}
			openBrowser(u.String())
			w.WriteHeader(http.StatusNoContent)
		case p == "/local/report" && r.Method == http.MethodGet:
			a.dashReportInfo(w)
		case p == "/local/report/log" && r.Method == http.MethodGet:
			a.dashReportLog(w)
		case p == "/api/v2/bug" && r.Method == http.MethodPost: // to the developer, from every kind of crew (report.go)
			a.dashReport(w, r)
		case strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/avatars/"):
			if run := a.p2pNow(); run != nil { // a crew without a server: from the app's own copy
				a.dashP2P(w, r, run)
				return
			}
			a.dashData(w, r)
		case strings.HasPrefix(p, "/media/"):
			a.dashMedia(w, r)
		case strings.HasPrefix(p, "/auth/"):
			// Logging in and out belongs to the app; the dashboard here has no login of its own.
			writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "local.login"})
		default:
			static.ServeHTTP(w, r)
		}
	})
}

// dashDataCSP goes with every answer that is not one of the app's own pages: shown as a page it loads nothing, runs
// nothing and has no access to this address (sandbox).
const dashDataCSP = "default-src 'none'; sandbox"

// viewPage serves the viewer page from the app's own copy. The link's token does not leak: the page loads nothing
// from elsewhere and tells other addresses nothing about where it came from (StaticHandler: same-origin).
func viewPage(w http.ResponseWriter, r *http.Request, static http.Handler) {
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath = "/view.html", ""
	static.ServeHTTP(w, r2)
}

// dashRefuse answers a browser that did not come through the app.
func dashRefuse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>Crew</title><p>Open the dashboard from the Crew app. · Öffne das Dashboard über die Crew-App.</p>`)
}

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// dashClient is the app's client for the crew's server, or nil when there is none to talk to.
func (a *app) dashClient() *core.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.client()
	if c == nil || c.Token == "" {
		return nil
	}
	return c
}

// dashData answers the dashboard's reads and changes. Reads come live from the server and are kept; when the
// server is out of reach, the kept copy is shown (header X-PoeCrew-Copy: when it was fetched). Changes go to the
// server with the app's login; afterwards the copy is refreshed.
func (a *app) dashData(w http.ResponseWriter, r *http.Request) {
	a.awaitServer() // right after a rest the built-in Tailscale takes a few seconds (live.go)
	c := a.dashClient()
	if c == nil {
		writeJSONStatus(w, http.StatusUnauthorized, map[string]string{"error": "local.login"})
		return
	}
	m := a.mirror()
	m.use(mirrorOwner(c.Server, c.Token))
	key := r.URL.RequestURI()
	if r.Method == http.MethodGet {
		if it := m.get(key); it != nil && m.fresh(it) {
			writeItem(w, r, it, m.isDown())
			return
		}
		it, err := fetchItem(c, key)
		m.setDown(err != nil)
		if err != nil {
			if old := m.get(key); old != nil {
				writeItem(w, r, old, true)
				return
			}
			writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "server.unreachable"})
			return
		}
		// A further page of a list (before=…, the log of map runs) is not kept: every page would be a file of its
		// own, and nothing ever removes them. The first page is kept like any answer.
		if it.Status < 300 && r.URL.Query().Get("before") == "" {
			m.put(key, it)
			if key == "/api/v2/me" {
				a.liveMe(it.Body)
			}
		}
		writeItem(w, r, it, false)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, dashMaxBody+1))
	if err != nil || len(body) > dashMaxBody {
		// The same code as the server's for a file over its limit: the pages know it (a text, and with several files
		// at once only this one is left out). "upload.too_big" had no text and stopped the rest.
		writeJSONStatus(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file.too_big"})
		return
	}
	req, err := http.NewRequest(r.Method, c.Server+key, bytes.NewReader(body))
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "input.invalid"})
		return
	}
	for _, h := range []string{"Content-Type", "X-PoeCrew"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	hc := dashHTTP(c)
	if len(body) > 256<<10 { // a file for the crew: it has to get there first
		hc.Timeout = p2p.FileTime(int64(len(body)))
	}
	resp, err := hc.Do(req)
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "server.unreachable"})
		return
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	writeItem(w, r, &mirrorItem{Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), Body: out}, false)
	if resp.StatusCode < 300 {
		m.changed()
		m.soon()
	}
}

// dashHTTP is the client for live reads: the app's (tailnet-aware) transport with a shorter wait.
func dashHTTP(c *core.Client) *http.Client {
	hc := *c.HTTP
	hc.Timeout = dashTimeout
	if hc.Transport == nil {
		hc.Transport = http.DefaultTransport
	}
	return &hc
}

// fetchItem reads one path from the server with the app's login.
func fetchItem(c *core.Client, key string) (*mirrorItem, error) {
	req, err := http.NewRequest(http.MethodGet, c.Server+key, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := dashHTTP(c).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return nil, errors.New("server: " + resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return &mirrorItem{Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), At: time.Now().Unix(), Body: body}, nil
}

// writeItem sends a kept or fresh answer. /api/v2/info also says that this is the local dashboard, so it hides
// what belongs to the app (logging in and out).
func writeItem(w http.ResponseWriter, r *http.Request, it *mirrorItem, stale bool) {
	body := it.Body
	if r.URL.Path == "/api/v2/info" && it.Status < 300 {
		var info map[string]any
		if json.Unmarshal(body, &info) == nil {
			info["local"] = true
			if b, err := json.Marshal(info); err == nil {
				body = b
			}
		}
	}
	if it.Type != "" {
		w.Header().Set("Content-Type", it.Type)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if stale {
		w.Header().Set("X-PoeCrew-Copy", time.Unix(it.At, 0).UTC().Format(time.RFC3339))
	}
	w.WriteHeader(it.Status)
	w.Write(body)
}

// dashMediaTypes are the kinds of file a crew has (media.CheckPicture, media.Check).
var dashMediaTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".ogg": "audio/ogg", ".mp3": "audio/mpeg",
}

// dashMedia serves the crew's files from the app's copy (named by their SHA-256), fetching a missing one once.
func (a *app) dashMedia(w http.ResponseWriter, r *http.Request) {
	file := path.Base(r.URL.Path)
	ext := path.Ext(file)
	sum := strings.TrimSuffix(file, ext)
	if r.Method != http.MethodGet || len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
		http.NotFound(w, r)
		return
	}
	sc := a.mediaCache()
	data, err := a.mediaFile(sum) // the crew without a server's copy, else the server crew's cache
	if err != nil {
		a.awaitServer()
		c := a.dashClient()
		if c == nil {
			http.NotFound(w, r)
			return
		}
		data, err = c.Fetch(r.URL.Path, p2p.MaxBlob)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if _, err := sc.blobs.PutExpect(data, sum); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	// The type comes from this list and never from what the address asks for: the files are checked by their first
	// bytes only, so one that also reads as a page must not be handed out as one ("<sum>.html").
	t := dashMediaTypes[ext]
	if t == "" && ext == "" { // a player's picture (crew without a server) has no extension in its address
		if d := http.DetectContentType(data); strings.HasPrefix(d, "image/") {
			t = d
		}
	}
	if t == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", t)
	w.Header().Set("Cache-Control", "private, max-age=86400") // the name is the content: it never changes
	w.Write(data)
}

// dashPass passes a request on to the crew's server unchanged and without the app's login. tailnetOnly: only
// for a tailnet-only server (the app's Discord login); for any other server these addresses are not used.
func (a *app) dashPass(w http.ResponseWriter, r *http.Request, tailnetOnly bool) {
	a.gate.seen(&a.gate.asked) // OBS and viewer links and the login's way back keep the app awake too (live.go)
	a.awaitServer()
	a.mu.Lock()
	h, c := a.host2, a.client()
	a.mu.Unlock()
	if c == nil || (tailnetOnly && h == nil) {
		http.NotFound(w, r)
		return
	}
	target, err := url.Parse(c.Server)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			pr.Out.Header.Del("Cookie") // the key for this address stays here
		},
		Transport: dashHTTP(c).Transport,
		ModifyResponse: func(resp *http.Response) error {
			// A server sets nothing at this address: its cookies never go back to it (see above), and a service
			// worker would stay here after the crew is long left.
			resp.Header.Del("Set-Cookie")
			resp.Header.Del("Service-Worker-Allowed")
			resp.Header.Del("Content-Security-Policy") // the ones set here stand
			resp.Header.Del("X-Content-Type-Options")
			return nil
		},
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	proxy.ServeHTTP(w, r.WithContext(ctx))
}
