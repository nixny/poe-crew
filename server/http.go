// HTTP helpers shared by all handlers: JSON in and out, error codes, authentication, CSRF protection,
// app version check and rate limits.
//
// Errors are sent as {"error": "<code>"} with a stable code such as "crew.full". The code is translated by the
// dashboard and the app (lang/*.json), so the server never sends human text in a particular language.
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// apiErr is an error with an HTTP status and a translatable code.
type apiErr struct {
	Status int
	Code   string
}

func (e *apiErr) Error() string { return e.Code }

func fail(status int, code string) error { return &apiErr{status, code} }

// Common errors.
var (
	errAuth      = fail(http.StatusUnauthorized, "auth.required")
	errForbidden = fail(http.StatusForbidden, "auth.forbidden")
	errNoCrew    = fail(http.StatusConflict, "crew.none")
	errBadInput  = fail(http.StatusBadRequest, "input.invalid")
	errNotFound  = fail(http.StatusNotFound, "not_found")
	errTooMany   = fail(http.StatusTooManyRequests, "rate.limited")
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiErr
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]string{"error": ae.Code})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server.error"})
}

// How much a request may bring along: the JSON of the pages and the app, and the app's game events.
const (
	maxJSON   = 64 << 10
	maxEvents = 1 << 20
)

// readJSON decodes a small JSON body. Unknown fields are rejected so typos in clients show up early.
func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSON))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errBadInput
	}
	return nil
}

// ── Request context ──────────────────────────────────────────────────────────

// reqCtx is what a handler knows about the caller. Built by Server.wrap.
type reqCtx struct {
	acc   *Account // nil if not logged in
	kind  string   // "web" or "app"
	token string   // hashed session key, for logout
}

// handlerFunc is the signature of all API handlers. They run with the server mutex held, so they can read and change
// the state directly. The network never runs with it: the request is read before, the answer goes out after (type
// answer), else one connection that stalls would stop the server for everybody.
type handlerFunc func(w http.ResponseWriter, r *http.Request, c *reqCtx) error

// Access levels for routes.
const (
	open    = iota // no login needed
	auth           // any logged-in account
	inCrew         // logged in and member of a usable crew
	creator        // creator of the crew
	oper           // server operator
)

// answer keeps what a handler answers until the server mutex is free again.
type answer struct {
	w    http.ResponseWriter
	code int
	body bytes.Buffer
}

func (a *answer) Header() http.Header { return a.w.Header() }

func (a *answer) WriteHeader(code int) {
	if a.code == 0 {
		a.code = code
	}
}

func (a *answer) Write(b []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	return a.body.Write(b)
}

func (a *answer) send() {
	a.WriteHeader(http.StatusOK)
	a.w.WriteHeader(a.code)
	a.w.Write(a.body.Bytes())
}

// mayCall checks the caller against a route's access level before its body is read: nobody without a login gets to
// fill the memory. The handler's own turn checks again.
func (s *Server) mayCall(level int, r *http.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allowed(level, s.session(r))
}

// wrap turns a handler into an http.HandlerFunc: CSRF check, app version check, session lookup,
// access level check, activity tracking, error output and saving after changes.
func (s *Server) wrap(level int, h handlerFunc) http.HandlerFunc {
	return s.wrapMax(level, maxJSON, h)
}

// wrapMax is wrap for a request that may bring along up to max bytes.
func (s *Server) wrapMax(level int, max int64, h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-PoeCrew-Api", strconv.Itoa(apiVersion))
		// CSRF: every state-changing request must carry a custom header. Browsers only send custom headers
		// cross-origin after a CORS preflight, which this server never allows, so other sites cannot forge requests.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-PoeCrew") != "1" {
			writeErr(w, fail(http.StatusForbidden, "csrf"))
			return
		}
		// Too old apps get a clear "please update" instead of failing in strange ways.
		if v := r.Header.Get("X-PoeCrew-App"); v != "" && versionLess(v, s.cfg.MinApp) {
			writeJSON(w, http.StatusUpgradeRequired, map[string]string{"error": "app.outdated", "min_app": s.cfg.MinApp})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if max > maxJSON {
				if err := s.mayCall(level, r); err != nil {
					writeErr(w, err)
					return
				}
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
			if err != nil {
				writeErr(w, errBadInput)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		out := &answer{w: w}
		defer out.send() // after the mutex is free: deferred calls run last to first
		w = out
		s.mu.Lock()
		defer s.mu.Unlock()
		c := s.session(r)
		if c.acc != nil {
			now := s.now().Unix()
			c.acc.LastSeen = now
			if v := r.Header.Get("X-PoeCrew-App"); v != "" && c.kind == "app" {
				c.acc.AppVersion = clip(v, 20)
			}
			if cr := s.st.crewOf(c.acc); cr != nil && cr.DeletedAt == 0 {
				cr.LastActive = now
			}
		}
		if err := s.allowed(level, c); err != nil {
			writeErr(w, err)
			return
		}
		err := h(w, r, c)
		if err != nil {
			writeErr(w, err)
		}
		if r.Method == http.MethodGet { // reading changes no more than when somebody was last seen
			s.later = s.later || c.acc != nil
			return
		}
		s.dirty = true // cheap: the saver writes at most every few seconds
		if level == creator {
			if cr := s.st.crewOf(c.acc); cr != nil && err == nil {
				cr.Edits++ // open pages load it again (crewRev)
			}
			s.save() // rare, and final: a handover or a removal is not undone by a power cut right after
		}
	}
}

// allowed checks the access level of a route against the caller.
func (s *Server) allowed(level int, c *reqCtx) error {
	if level == open {
		return nil
	}
	if c.acc == nil {
		return errAuth
	}
	switch level {
	case oper:
		if !s.isOperator(c.acc) {
			return errForbidden
		}
	case inCrew, creator:
		cr := s.st.crewOf(c.acc)
		if cr == nil {
			return errNoCrew
		}
		if cr.Blocked {
			return fail(http.StatusForbidden, "crew.blocked")
		}
		role := s.st.roleOf(c.acc)
		if level == creator && role != RoleCreator {
			return errForbidden
		}
	}
	return nil
}

// canCreateCrew tells whether a may found a crew on this server (see POECREW_CREW_CREATE).
func (s *Server) canCreateCrew(a *Account) bool {
	return s.cfg.OpenCrews || s.isOperator(a)
}

func (s *Server) isOperator(a *Account) bool {
	return a != nil && (s.cfg.Operators[a.ID] || (a.DiscordID != "" && s.cfg.Operators[a.DiscordID]))
}

// session finds the caller's account from the app's bearer token or the browser cookie.
func (s *Server) session(r *http.Request) *reqCtx {
	tok := ""
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		tok = strings.TrimPrefix(h, "Bearer ")
	} else if ck, err := r.Cookie(cookieName); err == nil {
		tok = ck.Value
	}
	if tok == "" {
		return &reqCtx{}
	}
	key := hashSecret(tok)
	se := s.st.Sessions[key]
	if se == nil || se.Expires < s.now().Unix() {
		return &reqCtx{}
	}
	a := s.st.Accounts[se.AccountID]
	if a == nil {
		return &reqCtx{}
	}
	// Sliding expiry: a session that is used stays valid; only unused ones run out after sessionTTL.
	if exp := s.now().Add(s.sessionTTL(se.Kind)).Unix(); exp-se.Expires > 86400 {
		se.Expires = exp
	}
	return &reqCtx{acc: a, kind: se.Kind, token: key}
}

// ── Rate limits ──────────────────────────────────────────────────────────────

// limiter counts requests per key in fixed windows. Used for logins and other expensive or abusable actions.
// Normal traffic (the app's events, page loads) is not limited here.
type limiter struct {
	mu   sync.Mutex
	hits map[string]*window
}

type window struct {
	start time.Time
	n     int
}

func newLimiter() *limiter { return &limiter{hits: map[string]*window{}} }

// allow returns false once key has been used max times within per.
func (l *limiter) allow(key string, max int, per time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	w := l.hits[key]
	if w == nil || now.Sub(w.start) > per {
		w = &window{start: now}
		l.hits[key] = w
	}
	w.n++
	if len(l.hits) > 50000 { // forget everything rather than grow without bound under attack
		l.hits = map[string]*window{key: w}
	}
	return w.n <= max
}

// used returns how often key was counted in its current window, without counting this call.
func (l *limiter) used(key string, per time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.hits[key]
	if w == nil || time.Since(w.start) > per {
		return 0
	}
	return w.n
}

// clientIP returns the caller's IP for the limits. X-Forwarded-For is only trusted when the operator says a proxy sets
// it, and only from the same computer or network: straight from the internet anybody can write it. With IPv6 one
// connection has a whole /64 of addresses, which counts as one.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if f := r.Header.Get("X-Forwarded-For"); f != "" && s.cfg.TrustProxy && err == nil && (ip.Unmap().IsLoopback() || ip.Unmap().IsPrivate()) {
		host = strings.TrimSpace(f[strings.LastIndexByte(f, ',')+1:])
		ip, err = netip.ParseAddr(host)
	}
	if err != nil {
		return host
	}
	if ip = ip.Unmap(); ip.Is6() {
		if p, err := ip.WithZone("").Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// strict limits sensitive actions (creating crews, pictures, reports, logins). Logged-in callers are counted per
// account (20 per 15 minutes; in solo mode not at all: it is their own computer). The per-IP ceiling is deliberately high (300): behind Tailscale Funnel or a home
// router a whole crew can share one address, and one person must not lock out the others.
func (s *Server) strict(r *http.Request, c *reqCtx, what string) error {
	if c != nil && c.acc != nil {
		if s.soloKey != "" {
			return nil
		}
		if !s.rl.allow(what+"|acc|"+c.acc.ID, 20, 15*time.Minute) {
			return errTooMany
		}
	}
	return s.perAddr(r, what)
}

func (s *Server) perAddr(r *http.Request, what string) error {
	if !s.rl.allow(what+"|ip|"+s.clientIP(r), 300, 15*time.Minute) {
		return errTooMany
	}
	return nil
}

// ── Small helpers ────────────────────────────────────────────────────────────

// clip shortens s to at most n runes and trims spaces.
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// cleanName validates display, crew and character names: printable, 2..max runes, no control characters.
func cleanName(s string, max int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	n := len([]rune(s))
	if n < 2 || n > max {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			return "", false
		}
	}
	return s, true
}

// versionLess compares dotted versions like "2.0.10" and "2.1". Non-numeric parts count as 0.
func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}
