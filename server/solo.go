// Solo mode (decision F, 18.12.): the app starts this server on the player's own PC for people who play alone.
// No hosting, no Discord: one local account, one crew, everything on 127.0.0.1.
//
// How it is protected:
//   - with POECREW_SOLO=1 the server refuses to listen anywhere but on the loopback address;
//   - logging in needs the solo key, a random secret the server writes to <data>/solo.key (readable only by the
//     user). The app reads it from there; websites cannot.
//   - with POECREW_SOLO_STDIN=1 the server ends when its standard input closes, i.e. when the app that started
//     it ends, even if the app crashed. No forgotten server keeps running.
package server

import (
	"crypto/subtle"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// soloSetup prepares solo mode: checks the listen address, adjusts the settings and creates the solo key.
func (s *Server) soloSetup() error {
	host, _, err := net.SplitHostPort(s.cfg.Addr)
	if err != nil || !(host == "127.0.0.1" || host == "::1" || host == "localhost") {
		return errSoloAddr
	}
	s.cfg.DevLogin = false // there is exactly one local person
	s.cfg.InactiveDays = 0 // never clean up the player's own data
	s.cfg.MaxCrews = 1     // the solo crew
	s.cfg.Operators = map[string]bool{}
	p := filepath.Join(s.cfg.DataDir, "solo.key")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		s.soloKey = strings.TrimSpace(string(b))
		return nil
	}
	s.soloKey = randToken(32)
	return os.WriteFile(p, []byte(s.soloKey+"\n"), 0o600)
}

var errSoloAddr = errors.New("solo mode: the listen address must be 127.0.0.1, ::1 or localhost")

// watchStdin ends the server when the app that started it goes away (its end of the pipe closes).
func watchStdin(stop func()) {
	io.Copy(io.Discard, os.Stdin)
	log.Printf("solo: the app ended, stopping")
	stop()
}

// handleSoloLogin logs into the single solo account, creating it and its crew on first use.
// POST {"key": "...", "for": "app"|"web", "name": "..."}; GET ?key=... logs a browser in and opens the dashboard.
func (s *Server) handleSoloLogin(w http.ResponseWriter, r *http.Request) {
	if s.soloKey == "" {
		http.NotFound(w, r)
		return
	}
	var key, forWhat, name string
	if r.Method == http.MethodGet {
		key, forWhat = r.URL.Query().Get("key"), "web"
	} else {
		if r.Header.Get("X-PoeCrew") != "1" {
			writeErr(w, fail(http.StatusForbidden, "csrf"))
			return
		}
		var in struct {
			Key  string `json:"key"`
			For  string `json:"for"`
			Name string `json:"name"`
		}
		if readJSON(r, &in) != nil {
			writeErr(w, errBadInput)
			return
		}
		key, forWhat, name = in.Key, in.For, in.Name
	}
	if subtle.ConstantTimeCompare([]byte(key), []byte(s.soloKey)) != 1 {
		writeErr(w, errForbidden)
		return
	}
	s.mu.Lock()
	a := s.soloAccount(name)
	s.dirty = true
	var out map[string]any
	if forWhat == "app" {
		out = map[string]any{"ok": true, "token": s.newSession(a.ID, "app")}
	} else {
		s.setCookie(w, s.newSession(a.ID, "web"))
	}
	s.mu.Unlock()
	if r.Method == http.MethodGet {
		http.Redirect(w, r, "/#/", http.StatusFound)
		return
	}
	if out == nil {
		out = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

// soloAccount returns the one solo account with its crew, creating both if needed. Must hold s.mu.
func (s *Server) soloAccount(name string) *Account {
	for _, a := range s.st.Accounts {
		if a.DiscordID == "solo" {
			return a
		}
	}
	n, ok := cleanName(name, 32)
	if !ok {
		n = "Solo"
	}
	now := s.now().Unix()
	a := &Account{ID: newID(), DiscordID: "solo", Name: n, Created: now, LastSeen: now}
	cr := &Crew{ID: newID(), Name: "Solo", Members: map[string]*Member{a.ID: {Role: RoleCreator, Joined: now}},
		JoinCode: s.uniqueJoinCode(), Created: now, LastActive: now}
	a.CrewID = cr.ID
	s.st.Accounts[a.ID] = a
	s.st.Crews[cr.ID] = cr
	return a
}
