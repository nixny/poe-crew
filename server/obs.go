// OBS view for streamers (decision G, 18.12.): a read-only link that shows the whole crew's events in an OBS
// browser source, so viewers see them even when OBS captures only the game (game capture does not record the
// overlay window). The streamer picks building blocks (latest events, last death, deaths per player, levels).
//
// Rules:
//   - any member can create a link; it shows the whole crew, or (only_me) just the member who made it: then nothing
//     of the others leaves the server;
//   - it ends when the member who made it leaves the crew (Server.removeMember);
//   - the link is a secret (only its hash is stored); it can be revoked by whoever made it, by admins and the creator;
//   - the link only reads; it shows names, characters, levels, deaths and areas, nothing else.
//
// The viewer link (Zuschauer-Link) is the same kind of secret link with a page for phones: friends who do not
// play, or players away from their PC, follow the crew without Discord and without an account.
package server

import (
	"net/http"
	"net/url"
	"time"

	"poecrew/crewstate"
)

// ObsLink is one OBS link of a crew.
type ObsLink struct {
	ID        string `json:"id"`
	Kind      string `json:"kind,omitempty"` // "" (OBS) or "viewer"; both read the same data
	Hash      string `json:"hash"`           // sha256 of the secret in the URL (OnlyMe: ObsOnlyMe before it)
	CreatedBy string `json:"created_by"`
	Created   int64  `json:"created"`
	LastUsed  int64  `json:"last_used,omitempty"`
	OnlyMe    bool   `json:"only_me,omitempty"` // shows only CreatedBy
}

// ObsOnlyMe goes before the secret of an "only me" link when it is hashed. An older server, which does not know such
// links and drops OnlyMe when it saves, then finds none for the secret instead of showing the whole crew; and here
// the hash alone tells what the link may show. The app does the same for its own links (app/desktop/dashobs.go).
const ObsOnlyMe = "only_me|"

// only is the one player the link shows, "" for the whole crew.
func (l *ObsLink) only() string {
	if l.OnlyMe {
		return l.CreatedBy
	}
	return ""
}

func (s *Server) obsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/crew/obs", s.wrap(inCrew, s.handleObsList))
	mux.HandleFunc("POST /api/v2/crew/obs", s.wrap(inCrew, s.handleObsCreate))
	mux.HandleFunc("POST /api/v2/crew/obs/revoke", s.wrap(inCrew, s.handleObsRevoke))
	mux.HandleFunc("GET /obs/{token}", servePage("web/obs.html"))
	mux.HandleFunc("GET /view/{token}", servePage("web/view.html"))
	mux.HandleFunc("GET /api/v2/obs/{token}", s.handleObsData)
	mux.HandleFunc("GET /api/v2/obs/{token}/avatar/{id}", s.handleObsAvatar)
}

// obsCrew finds the crew of an OBS link by its token, or nil (also for a deleted or blocked crew, and for a link
// whose maker is not in the crew any more: data from before such links were removed). Caller holds s.mu.
func (s *Server) obsCrew(token string) (*Crew, *ObsLink) {
	h, mine := hashSecret(token), hashSecret(ObsOnlyMe+token)
	for _, c := range s.st.Crews {
		for _, l := range c.Obs {
			if l.Hash == mine {
				l.OnlyMe = true // also after an older server dropped it
			}
			if l.Hash == h || l.Hash == mine {
				if c.DeletedAt != 0 || c.Blocked || c.Members[l.CreatedBy] == nil {
					return nil, nil
				}
				return c, l
			}
		}
	}
	return nil, nil
}

// handleObsAvatar serves a member's own picture to an OBS link of their crew. OBS has no login, so the pictures
// under /avatars/ are out of its reach; through the link it sees only its own crew's.
func (s *Server) handleObsAvatar(w http.ResponseWriter, r *http.Request) {
	if !s.rl.allow("obs|"+s.clientIP(r), 2000, 15*time.Minute) {
		writeErr(w, errTooMany)
		return
	}
	s.mu.Lock()
	cr, link := s.obsCrew(r.PathValue("token"))
	var file string
	if a := s.st.Accounts[r.PathValue("id")]; cr != nil && a != nil && cr.Members[a.ID] != nil && (!link.OnlyMe || link.CreatedBy == a.ID) {
		file = a.Avatar
	}
	s.mu.Unlock()
	if file == "" || imageExtByName(file) == "" {
		http.NotFound(w, r)
		return
	}
	p, err := dataPath(s.cfg.DataDir, "avatars", file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, p)
}

// servePage serves a static page that reads its data with the secret token from its own URL.
// ObsPage serves the OBS page; the app uses it for OBS on the player's own PC (app/desktop/dash.go).
func ObsPage() http.HandlerFunc { return servePage("web/obs.html") }

func servePage(file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Referrer-Policy", "no-referrer") // the token must not leak to other sites
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https://cdn.discordapp.com data:")
		w.Header().Set("X-Robots-Tag", "noindex")
		http.ServeFileFS(w, r, webFS, file)
	}
}

// linkPath is where a link of this kind is opened.
func linkPath(kind string) string {
	if kind == "viewer" {
		return "/view/"
	}
	return "/obs/"
}

func (s *Server) handleObsList(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	cr := s.st.crewOf(c.acc)
	role := s.st.roleOf(c.acc)
	list := []map[string]any{}
	for _, l := range cr.Obs {
		if l.CreatedBy != c.acc.ID && role == RoleMember {
			continue // members see their own links; admins and the creator see all
		}
		by := ""
		if a := s.st.Accounts[l.CreatedBy]; a != nil {
			by = a.Name
		}
		kind := l.Kind
		if kind == "" {
			kind = "obs"
		}
		list = append(list, map[string]any{"id": l.ID, "kind": kind, "by": by, "created": l.Created, "last_used": l.LastUsed, "only_me": l.OnlyMe})
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": list})
	return nil
}

func (s *Server) handleObsCreate(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		Kind   string `json:"kind"`
		OnlyMe bool   `json:"only_me"` // OBS links only
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	switch in.Kind {
	case "", "obs":
		in.Kind = ""
	case "viewer":
		if in.OnlyMe { // it is for following the crew
			return errBadInput
		}
	default:
		return fail(http.StatusBadRequest, "obs.kind")
	}
	cr, err := s.usableCrew(c)
	if err != nil {
		return err
	}
	n := 0
	for _, l := range cr.Obs {
		if l.CreatedBy == c.acc.ID {
			n++
		}
	}
	if n >= 5 {
		return fail(http.StatusTooManyRequests, "obs.limit")
	}
	tok, before := randToken(24), ""
	if in.OnlyMe {
		before = ObsOnlyMe
	}
	cr.Obs = append(cr.Obs, &ObsLink{ID: newID(), Kind: in.Kind, Hash: hashSecret(before + tok), CreatedBy: c.acc.ID, Created: s.now().Unix(), OnlyMe: in.OnlyMe})
	// The full link is shown once; for OBS the dashboard adds the chosen building blocks as ?show=…
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": s.cfg.PublicURL + linkPath(in.Kind) + tok})
	return nil
}

func (s *Server) handleObsRevoke(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	cr := s.st.crewOf(c.acc)
	role := s.st.roleOf(c.acc)
	for i, l := range cr.Obs {
		if l.ID != in.ID {
			continue
		}
		if l.CreatedBy != c.acc.ID && role == RoleMember {
			return errForbidden
		}
		cr.Obs = append(cr.Obs[:i], cr.Obs[i+1:]...)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	}
	return errNotFound
}

// handleObsData is what the OBS page polls: the crew's latest events and a per-player summary.
func (s *Server) handleObsData(w http.ResponseWriter, r *http.Request) {
	if !s.rl.allow("obs|"+s.clientIP(r), 2000, 15*time.Minute) { // the page polls every few seconds
		writeErr(w, errTooMany)
		return
	}
	token := r.PathValue("token")
	out := &answer{w: w} // sent when the mutex is free, see wrap
	defer out.send()
	s.mu.Lock()
	defer s.mu.Unlock()
	cr, link := s.obsCrew(token)
	if cr == nil {
		writeErr(out, errNotFound)
		return
	}
	now := s.now().Unix()
	if now-link.LastUsed > 60 { // remember roughly when it was used, without saving on every poll
		link.LastUsed = now
		s.later = true
	}
	// Former members keep their name in the history (the OBS page shows it).
	g := s.game(cr, nil)
	for _, f := range cr.Feed {
		if g.Member(f.Account) == nil {
			if a := s.st.Accounts[f.Account]; a != nil {
				g.Members = append(g.Members, &crewstate.Member{ID: a.ID, Name: a.Name, P: &a.Player, Gone: true})
			}
		}
	}
	view := g.Obs(cr.Name, cr.Feed, now, link.only(), func(m *crewstate.Member) string {
		a := s.st.Accounts[m.ID]
		if a.Avatar != "" { // own pictures stay behind the login; this link reaches only its crew's (handleObsAvatar)
			return "/api/v2/obs/" + url.PathEscape(token) + "/avatar/" + url.PathEscape(a.ID)
		}
		return s.avatarURL(a)
	})
	w.Header().Set("Referrer-Policy", "no-referrer")
	writeJSON(out, http.StatusOK, view)
}
