package main

// The app page changes the crew the way the dashboard does (wish 22.12.: everything that changes something lives in
// the app, the dashboard only shows). /api/crew/… on the app's own address goes, in this process, to the local
// dashboard's handler (dash.go) with its key: /api/crew/v2/me → /api/v2/me, /api/crew/avatars/… and
// /api/crew/media/… for pictures. So a crew with a server, solo and a crew without a server all answer through the
// same code as the dashboard, and nothing is built twice.

import (
	"net/http"
	"strings"
)

func (a *app) handleCrewBridge(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/crew")
	switch {
	case strings.HasPrefix(rest, "/v2/"):
		rest = "/api" + rest
	case strings.HasPrefix(rest, "/avatars/"), strings.HasPrefix(rest, "/media/"):
	default:
		http.NotFound(w, r)
		return
	}
	a.mu.Lock()
	key := a.dashKey()
	a.mu.Unlock()
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath, r2.RequestURI = rest, "", ""
	r2.Header.Del("Cookie")
	r2.Header.Del("X-PoeCrew-UI")
	r2.AddCookie(&http.Cookie{Name: dashCookie, Value: key})
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		r2.Header.Set("X-PoeCrew", "1") // the dashboard's guard against other pages; the page secret stood in for it
	}
	a.dashHandler(key, nil).ServeHTTP(w, r2)
	switch {
	case r.Method != http.MethodPost:
	case rest == "/api/v2/me/characters":
		a.logReadSoon() // a character of old has its levels and deaths only in the game log (logread.go)
	case rest == "/api/v2/me/characters/remove":
		// Taken out and added again, the characters are the ones the log was read for, and nothing would be read: the
		// character stood without its levels (found by the design session, 28.12.).
		a.mu.Lock()
		a.set.LogReadFor = ""
		a.save()
		a.mu.Unlock()
	}
	if r.Method == http.MethodPost {
		// The profile may have changed (a crew made, joined or left, a character saved): it is fetched right now
		// and the page is told. Marked as old only, the page kept the profile from before until its next look
		// half a minute later (found by the Mac session, 23.12.: "Du bist noch in keiner Crew" for 26 s after
		// creating one, and "Weiter" did nothing).
		a.mu.Lock()
		a.meAt = a.meAt.AddDate(-1, 0, 0)
		c := a.client()
		a.mu.Unlock()
		if c != nil && c.Token != "" {
			go func() {
				a.fetchMe(c)
				a.bump()
			}()
		}
	}
}
