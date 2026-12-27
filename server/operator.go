// The operator backend for whoever runs this server.
//
// Problem reports do not come here (decided 21.12.): every app sends them to the developer itself
// (app/desktop/report.go, package report), the same for every kind of crew.
//
// Operators are listed in POECREW_OPERATORS. They can see counts and complaints about media, and block a crew or a
// single upload. They have no special rights inside crews.
package server

import (
	"net/http"
	"sort"
)

func (s *Server) operatorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v2/op/overview", s.wrap(oper, s.handleOpOverview))
	mux.HandleFunc("GET /api/v2/op/media/{id}", s.handleOpMediaFile)
	mux.HandleFunc("POST /api/v2/op/crew/block", s.wrap(oper, s.handleOpCrewBlock))
	mux.HandleFunc("POST /api/v2/op/media/block", s.wrap(oper, s.handleOpMediaBlock))
	mux.HandleFunc("POST /api/v2/op/report/done", s.wrap(oper, s.handleOpReportDone))
}

// handleOpOverview shows the operator what needs attention. Deliberately no list of all players.
func (s *Server) handleOpOverview(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	type crewLine struct {
		ID, Name   string
		Members    int
		MediaBytes int64
		LastActive int64
		Blocked    bool
	}
	var crews []crewLine
	for _, cr := range s.st.Crews {
		crews = append(crews, crewLine{cr.ID, cr.Name, len(cr.Members), cr.MediaBytes, cr.LastActive, cr.Blocked})
	}
	sort.Slice(crews, func(i, j int) bool { return crews[i].LastActive > crews[j].LastActive })
	var reports []map[string]any
	for _, rp := range s.st.Reports {
		if rp.Done {
			continue
		}
		m := s.st.Media[rp.MediaID]
		line := map[string]any{"id": rp.ID, "media_id": rp.MediaID, "crew_id": rp.CrewID, "reason": rp.Reason, "created": rp.Created}
		if m != nil {
			line["media_name"], line["kind"], line["blocked"] = m.Name, m.Kind, m.Blocked
			line["url"] = "/api/v2/op/media/" + m.ID // operators are not crew members, so they get their own file route
		}
		if cr := s.st.Crews[rp.CrewID]; cr != nil {
			line["crew_name"] = cr.Name
		}
		reports = append(reports, line)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": len(s.st.Accounts), "crews": crews, "reports": reports,
	})
	return nil
}

// handleOpMediaFile lets an operator open a reported upload of any crew.
func (s *Server) handleOpMediaFile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	c := s.session(r)
	var m *Media
	if c.acc != nil && s.isOperator(c.acc) {
		m = s.st.Media[r.PathValue("id")]
	}
	var p string
	if m != nil {
		if dir, err := s.mediaDir(m.CrewID); err == nil {
			p, _ = dataPath(dir, m.Hash+"."+m.Ext)
		}
	}
	s.mu.Unlock()
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, p)
}

func (s *Server) handleOpCrewBlock(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID      string `json:"id"`
		Blocked bool   `json:"blocked"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	cr := s.st.Crews[in.ID]
	if cr == nil {
		return errNotFound
	}
	cr.Blocked = in.Blocked
	if in.Blocked {
		cr.JoinCode = s.uniqueJoinCode() // a leaked code stops working
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) handleOpMediaBlock(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID      string `json:"id"`
		Blocked bool   `json:"blocked"`
		Delete  bool   `json:"delete"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	m := s.st.Media[in.ID]
	if m == nil {
		return errNotFound
	}
	if in.Delete {
		s.deleteMedia(m)
	} else {
		m.Blocked = in.Blocked
	}
	if cr := s.st.Crews[m.CrewID]; cr != nil {
		cr.Edits++ // as after a change by the creator (crewRev)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) handleOpReportDone(w http.ResponseWriter, r *http.Request, c *reqCtx) error {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	for _, rp := range s.st.Reports {
		if rp.ID == in.ID {
			rp.Done = true
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return nil
		}
	}
	return errNotFound
}
